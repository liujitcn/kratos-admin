package admin

import (
	"cmp"
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/dto"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/bi/admin/query"
	"github.com/liujitcn/kratos-admin/backend/pkg/bi"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// TestConfiguredProjectScope 验证配置型数据源的项目身份绑定和实际查询隔离。
func TestConfiguredProjectScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE orders (tenant_id integer, project_id integer, amount integer, dept_id integer)",
		"CREATE TABLE departments (tenant_id integer, project_id integer, id integer, parent_id integer, name text)",
		"INSERT INTO orders VALUES (1, 42, 10, 1), (1, 43, 100, 1), (1, 44, 999, 1), (2, 42, 1000, 1)",
		"INSERT INTO departments VALUES (1, 42, 2, 0, 'A-root'), (1, 42, 1, 2, 'A'), (1, 43, 2, 0, 'B-root'), (1, 43, 1, 2, 'B'), (1, 44, 2, 0, 'D-root'), (1, 44, 1, 2, 'D'), (2, 42, 2, 0, 'C-root'), (2, 42, 1, 2, 'C')",
	} {
		if err = db.Exec(statement).Error; err != nil { //nolint:forbidigo // 固定隔离测试的数据库夹具。
			t.Fatal(err)
		}
	}
	fields := map[string]bi.FieldType{"tenant_id": bi.FieldTypeNumber, "project_id": bi.FieldTypeNumber, "amount": bi.FieldTypeNumber, "dept_id": bi.FieldTypeNumber, "id": bi.FieldTypeNumber, "parent_id": bi.FieldTypeNumber, "name": bi.FieldTypeString}
	model := dto.ConfiguredSourceSchema{
		BaseTable: "orders",
		Tables: []dto.ConfiguredSourceTable{
			{Key: "orders", Name: "orders", TenantColumn: "tenant_id", ProjectColumn: "project_id", Fields: fields},
			{Key: "departments", Name: "departments", TenantColumn: "tenant_id", ProjectColumn: "project_id", Fields: fields},
		},
		Relations:  []dto.ConfiguredSourceRelation{{LeftTable: "orders", LeftColumn: "dept_id", RightTable: "departments", RightColumn: "id", JoinType: "left"}},
		Dimensions: []dto.ConfiguredSourceDimension{{Code: "department", Table: "departments", Column: "name", Type: bi.FieldTypeString}},
		Measures:   []dto.ConfiguredSourceMeasure{{Code: "amount", Name: "金额", Expression: "SUM(amount)", Type: bi.FieldTypeNumber, Revision: 1}},
	}
	spec := bi.QuerySpec{SourceCode: "orders", Dimensions: []string{"department"}, Measures: []bi.MeasureSpec{{Code: "amount"}}}
	var execution *dto.CardExecution
	execution, err = query.CompileScoped("mysql", 100, model, spec, 1)
	if err != nil {
		t.Fatal(err)
	}
	scope := bi.Scope{TenantID: 1, ProjectID: 42}
	var args []any
	args, err = bindExecutionParameters(execution, spec, scope, 0, time.Now())
	if err != nil || !slices.Equal(args, []any{int64(1), int64(1), int64(42)}) {
		t.Fatalf("项目参数绑定错误: %v, %v", args, err)
	}
	var sqlDB *sql.DB
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sqlDB.Close() }()
	var result bi.QueryResult
	result, err = executeConfiguredDefinition(t.Context(), &configuredDatabase{db: sqlDB, driver: "mysql"}, execution, args, 100)
	if err != nil || len(result.Rows) != 1 || !slices.Equal(result.Rows[0], []string{"A", "10"}) {
		t.Fatalf("查询结果未遵循项目与租户范围: %v, %v", result.Rows, err)
	}
	if _, err = bindExecutionParameters(execution, spec, bi.Scope{TenantID: 1}, 0, time.Now()); err == nil {
		t.Fatal("项目执行定义不能直接供全租户范围执行")
	}
	scope = bi.Scope{TenantID: 1, ProjectIDs: []int64{42, 43}}
	execution, err = query.CompileScoped("mysql", 100, model, spec, scope.ProjectCount())
	if err != nil {
		t.Fatal(err)
	}
	args, err = bindExecutionParameters(execution, spec, scope, 0, time.Now())
	if err != nil || !slices.Equal(args, []any{int64(1), int64(1), int64(42), int64(43)}) {
		t.Fatalf("多项目参数绑定错误: %v, %v", args, err)
	}
	result, err = executeConfiguredDefinition(t.Context(), &configuredDatabase{db: sqlDB, driver: "mysql"}, execution, args, 100)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(result.Rows, func(a, b []string) int { return cmp.Compare(a[0], b[0]) })
	if len(result.Rows) != 2 || !slices.Equal(result.Rows[0], []string{"A", "10"}) || !slices.Equal(result.Rows[1], []string{"B", "100"}) {
		t.Fatalf("联合查询违反项目隔离或关联表归属: %v", result.Rows)
	}
	if _, err = bindExecutionParameters(execution, spec, bi.Scope{TenantID: 1, ProjectID: 42}, 0, time.Now()); err == nil {
		t.Fatal("多项目执行定义不能供单项目范围执行")
	}
	model.Dimensions[0].Hierarchy = &dto.ConfiguredSourceHierarchy{ParentColumn: "parent_id", RootID: "0"}
	spec.GroupingOptions = []bi.GroupingOption{{Field: "department", HierarchyLevel: 1}}
	execution, err = query.CompileScoped("mysql", 100, model, spec, scope.ProjectCount())
	if err != nil {
		t.Fatal(err)
	}
	args, err = bindExecutionParameters(execution, spec, scope, 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	result, err = executeConfiguredDefinition(t.Context(), &configuredDatabase{db: sqlDB, driver: "mysql"}, execution, args, 100)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(result.Rows, func(a, b []string) int { return cmp.Compare(a[0], b[0]) })
	if len(result.Rows) != 2 || !slices.Equal(result.Rows[0], []string{"A-root (#2)", "10"}) || !slices.Equal(result.Rows[1], []string{"B-root (#2)", "100"}) {
		t.Fatalf("项目内部门层级聚合错误: %v", result.Rows)
	}
	model.Tables[1].ProjectColumn = ""
	if _, err = query.CompileScoped("mysql", 100, model, spec, 1); err == nil {
		t.Fatal("关联表缺少项目隔离时必须拒绝查询")
	}
}
