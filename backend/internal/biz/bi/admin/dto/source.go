package dto

import "github.com/liujitcn/kratos-admin/backend/pkg/bi"

// ConfiguredSourceSchema 表示可配置数据源的字段语义和物理列映射。
type ConfiguredSourceSchema struct {
	// ModelRevision 标识查询结构及字段元数据修订。
	ModelRevision int64 `json:"model_revision"`
	// BaseTable 是事实表的结构标识。
	BaseTable string `json:"baseTable"`
	// Tables 是当前语义模型选中的表。
	Tables []ConfiguredSourceTable `json:"tables"`
	// Relations 是从事实表向维度表展开的多对一关系。
	Relations []ConfiguredSourceRelation `json:"relations"`
	// Dimensions 是可供分组和过滤的维度。
	Dimensions []ConfiguredSourceDimension `json:"dimensions"`
	// Measures 是可供聚合的指标。
	Measures []ConfiguredSourceMeasure `json:"measures"`
	// ReportTimezone 用于解析源数据的业务日历。
	ReportTimezone string `json:"reportTimezone,omitempty"`
}

// ConfiguredSourceTable 表示模型画布中的一张表。
type ConfiguredSourceTable struct {
	// Fields 是发现时确认的物理字段类型，供纯编译和公式检查使用。
	Fields map[string]bi.FieldType `json:"fields"`
	// Key 是 Schema 和表名组成的结构标识。
	Key string `json:"key"`
	// SchemaName 是数据库 Schema。
	SchemaName string `json:"schemaName"`
	// Name 是数据库表或视图名称。
	Name string `json:"name"`
	// TenantColumn 是该表用于租户隔离的字段，为空表示连接级隔离或共享表。
	TenantColumn string `json:"tenantColumn"`
	// ProjectColumn 是该表经管理员确认的项目权限字段。
	ProjectColumn string `json:"projectColumn,omitempty"`
	// X 是画布横坐标。
	X int32 `json:"x"`
	// Y 是画布纵坐标。
	Y int32 `json:"y"`
}

// ConfiguredSourceRelation 表示事实表到维度表的一条多对一关联。
type ConfiguredSourceRelation struct {
	// LeftTable 是已连接表。
	LeftTable string `json:"leftTable"`
	// LeftColumn 是已连接表字段。
	LeftColumn string `json:"leftColumn"`
	// RightTable 是待连接维度表。
	RightTable string `json:"rightTable"`
	// RightColumn 是维度表唯一字段。
	RightColumn string `json:"rightColumn"`
	// JoinType 是 inner 或 left。
	JoinType string `json:"joinType"`
}

// ConfiguredSourceDimension 表示一个维度字段映射。
type ConfiguredSourceDimension struct {
	// Code 是对外语义编码。
	Code string `json:"code"`
	// Name 是展示名称。
	Name string `json:"name"`
	// Type 是字段类型。
	Type bi.FieldType `json:"type"`
	// Filterable 表示是否允许过滤。
	Filterable bool `json:"filterable"`
	// Table 是字段所属表结构标识。
	Table string `json:"table"`
	// Column 是数据库物理列名。
	Column string `json:"column"`
	// DatabaseType 记录发现时的日期列类型，用于区分本地日历值和实际时刻。
	DatabaseType string `json:"databaseType,omitempty"`
	// Hierarchy 配置相邻父子节点，以维度表关系的唯一列为节点编号。
	Hierarchy *ConfiguredSourceHierarchy `json:"hierarchy,omitempty"`
}

// ConfiguredSourceHierarchy 标识层级的父列和根编号，空编号表示 NULL 根。
type ConfiguredSourceHierarchy struct {
	ParentColumn string `json:"parentColumn"`
	RootID       string `json:"rootId"`
}

// ConfiguredSourceMeasure 表示一个指标字段映射。
type ConfiguredSourceMeasure struct {
	// Code 是对外语义编码。
	Code string `json:"code"`
	// Name 是展示名称。
	Name string `json:"name"`
	// Type 是结果类型。
	Type bi.FieldType `json:"type"`
	// Expression 是唯一固定聚合公式。
	Expression string `json:"expression"`
	// Unit 是公共展示单位。
	Unit string `json:"unit"`
	// Revision 取最近一次定义变更后的数据源版本。
	Revision int64 `json:"revision"`
}

// SupportsProjectScope 校验事实表和全部关联表是否配置可信的租户及项目字段。
func (s ConfiguredSourceSchema) SupportsProjectScope() bool {
	if len(s.Tables) == 0 {
		return false
	}
	for _, table := range s.Tables {
		if table.TenantColumn == "" || table.ProjectColumn == "" || table.TenantColumn == table.ProjectColumn || table.Fields[table.TenantColumn] != bi.FieldTypeNumber || table.Fields[table.ProjectColumn] != bi.FieldTypeNumber {
			return false
		}
	}
	return true
}

// Descriptor 将配置语义转换为统一 BI 数据源描述。
func (s ConfiguredSourceSchema) Descriptor(code, name, description string, version, maxRows int32, driver string) bi.SourceDescriptor {
	dimensions := make([]bi.FieldDescriptor, 0, len(s.Dimensions))
	for _, item := range s.Dimensions {
		field := bi.FieldDescriptor{Code: item.Code, Name: item.Name, Type: item.Type, Filterable: item.Filterable}
		if item.Type == bi.FieldTypeUnixMillis {
			field.Type = bi.FieldTypeDate
		}
		if driver == "mysql" || driver == "postgres" || driver == "tidb" || driver == "doris" && item.Type == bi.FieldTypeUnixMillis {
			// 日期维度统一授予分组粒度；旧版本保存的模型缺 databaseType，同样按日期列对待避免问数粒度被拒。
			if field.Type == bi.FieldTypeDate {
				// Unix 毫秒时刻是真实时刻，额外支持按小时（时段）分组。
				if item.Type == bi.FieldTypeUnixMillis {
					field.TimeGrains = []string{"hour", "day", "week", "month", "quarter", "year"}
				} else {
					field.TimeGrains = []string{"day", "week", "month", "quarter", "year"}
				}
			}
			if item.Hierarchy != nil {
				field.HierarchyLevels = []int32{1, 2}
			}
		}
		dimensions = append(dimensions, field)
	}
	measures := make([]bi.MeasureDescriptor, 0, len(s.Measures))
	for _, item := range s.Measures {
		measures = append(measures, bi.MeasureDescriptor{Code: item.Code, Name: item.Name, Type: item.Type, Unit: item.Unit, Revision: item.Revision})
	}
	return bi.SourceDescriptor{Code: code, Name: name, Description: description, Version: version, Dimensions: dimensions, Measures: measures, MaxRows: maxRows, ReportTimezone: s.ReportTimezone}
}
