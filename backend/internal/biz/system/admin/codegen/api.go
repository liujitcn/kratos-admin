package codegen

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"

	"github.com/liujitcn/go-utils/stringcase"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
)

// Generation 汇总一次预览或写入使用的完整生成结果。
type Generation struct {
	Table            *Table                        // 应用本次输出路径后的生成对象
	GormTableNames   []string                      // 本次需要生成的 GORM 数据表
	GeneratedMethods []*Proto                      // 本次实际参与生成的方法
	OutputPaths      *adminv1.CodeGenOutputPaths   // 校验后的输出路径
	Files            []*adminv1.CodeGenPreviewFile // 已完成增量合并的预览文件
}

// PrepareGeneration 准备一次预览或写入所需的全部纯生成内容。
func PrepareGeneration(
	table *Table,
	columns []*CodeGenColumn,
	methods []*Proto,
	requestedPaths *adminv1.CodeGenOutputPaths,
	tableComment string,
	localeState LocaleState,
) (*Generation, error) {
	return PrepareGenerationWithMigrationVersion(table, columns, methods, requestedPaths, tableComment, "", localeState)
}

// PrepareGenerationWithMigrationVersion 按数据库迁移版本准备代码生成内容。
func PrepareGenerationWithMigrationVersion(
	table *Table,
	columns []*CodeGenColumn,
	methods []*Proto,
	requestedPaths *adminv1.CodeGenOutputPaths,
	tableComment string,
	migrationVersion string,
	localeState LocaleState,
) (*Generation, error) {
	return prepareGenerationWithRenderer(table, columns, methods, requestedPaths, localeState, &renderer{
		tableComment:     tableComment,
		migrationVersion: migrationVersion,
	})
}

// prepareGenerationWithRenderer 使用指定文件视图准备单次预览或批次内合并结果。
func prepareGenerationWithRenderer(
	table *Table,
	columns []*CodeGenColumn,
	methods []*Proto,
	requestedPaths *adminv1.CodeGenOutputPaths,
	localeState LocaleState,
	renderer *renderer,
) (*Generation, error) {
	renderer.localeState = localeState
	outputPaths, err := renderer.resolveCodeGenOutputPaths(table, requestedPaths)
	if err != nil {
		return nil, err
	}
	generationTable, generationMethods := renderer.applyCodeGenOutputPaths(table, methods, outputPaths)
	generatedMethods := renderer.generatedProtoMethods(generationTable, columns, generationMethods)
	// 写入前校验 HTTP 映射，避免生成后才暴露为路由冲突。
	if err = renderer.validateGeneratedProtoHTTPRoutes(generationTable, generatedMethods); err != nil {
		return nil, err
	}
	var files []*adminv1.CodeGenPreviewFile
	files, err = renderer.buildPreviewFiles(generationTable, columns, generationMethods, outputPaths, localeState)
	if err != nil {
		return nil, err
	}
	return &Generation{
		Table:            generationTable,
		GormTableNames:   renderer.gormTableNames(generationTable, generatedMethods),
		GeneratedMethods: generatedMethods,
		OutputPaths:      outputPaths,
		Files:            files,
	}, nil
}

// gormTableNames 收集主表及补齐选项接口所需的关联表，并支持模型生成失败后的重试。
func (c *renderer) gormTableNames(table *Table, methods []*Proto) []string {
	if table.GenBackend != 1 {
		return nil
	}
	tableNames := []string{table.TableName_}
	leftTreeConfig := LeftTreeConfigFromTable(table)
	for _, method := range methods {
		entity := method.TargetEntityName
		if entity == "" || entity == table.EntityName || !IsOptionProtoMethod(method) {
			continue
		}
		tableName := stringcase.ToSnakeCase(entity)
		if method.TriggerType == TriggerLeftTree && leftTreeConfig.SourceValue != "" {
			tableName = leftTreeConfig.SourceValue
		}
		if slices.Contains(tableNames, tableName) {
			continue
		}
		if method.GenerateWhenMissing != 1 {
			// 上次生成可能已写入 Proto 和 Biz，但 GORM 步骤失败。只补齐本地 Biz 实际依赖的缺失 Repository。
			_, err := c.readRepoFile(filepath.ToSlash(filepath.Join("backend/internal/data/gen/data", stringcase.ToSnakeCase(entity)+".go")))
			if !os.IsNotExist(err) {
				continue
			}
			protoTarget, ok := ProtoTargetForProtoPath(method.ProtoFilePath)
			if !ok {
				continue
			}
			var content []byte
			content, err = c.readRepoFile(protoTarget.BackendBizFilePath(entity))
			if err != nil || !bytes.Contains(content, []byte("*data."+entity+"Repository")) {
				continue
			}
		}
		tableNames = append(tableNames, tableName)
	}
	slices.Sort(tableNames[1:])
	return tableNames
}

// applySavedProtoMethod 使用已保存的 Proto 配置覆盖模板推导值。
func applySavedProtoMethod(check *ProtoCheck, saved *Proto) {
	check.GenerateWhenMissing = saved.GenerateWhenMissing == 1
	check.TargetBusinessName = saved.TargetBusinessName
	if saved.ParentColumn != "" {
		check.ParentColumn = saved.ParentColumn
	}
	if saved.LabelColumn != "" {
		check.LabelColumn = saved.LabelColumn
	}
	if saved.ValueColumn != "" {
		check.ValueColumn = saved.ValueColumn
	}
	check.OptionStatusColumn = saved.OptionStatusColumn
	check.OptionStatusEnabledValue = saved.OptionStatusEnabledValue
	check.Lazy = saved.Lazy
	if saved.APIKind == APIKindStatus && saved.Name != "" {
		check.Name = saved.Name
	}
}
