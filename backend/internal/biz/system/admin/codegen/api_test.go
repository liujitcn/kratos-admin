package codegen

import (
	"os"
	"slices"
	"testing"
)

// TestGormTableNames 验证主表及需要补齐后端的关联表均纳入模型生成，已存在的接口按需复用。
func TestGormTableNames(t *testing.T) {
	t.Chdir("../../../../../..")
	table := &Table{TableName_: "ai_automation", EntityName: "AiAutomation", BusinessModule: "system", GenBackend: 1}
	methods := []*Proto{
		{TargetEntityName: "AiAutomation", APIKind: APIKindOption, GenerateWhenMissing: 1},
		{TargetEntityName: "BaseTenant", APIKind: APIKindOption, GenerateWhenMissing: 1},
		{TargetEntityName: "BaseTenant", APIKind: APIKindOption, GenerateWhenMissing: 1},
		{TargetEntityName: "BaseDept", APIKind: APIKindTree, TriggerType: TriggerLeftTree, GenerateWhenMissing: 1},
		{TargetEntityName: "BaseUser", APIKind: APIKindOption, GenerateWhenMissing: 0},
		{TargetEntityName: "BasePost", APIKind: APIKindOption, ProtoFilePath: ProtoFilePath("system/admin/v1", "BasePost")},
		{TargetEntityName: "BaseRole", APIKind: APIKindOption, ProtoFilePath: ProtoFilePath("system/admin/v1", "BaseRole")},
	}
	files := map[string]string{
		"backend/internal/biz/system/admin/base_post.go": "type BasePostCase struct { *data.BasePostRepository }",
		"backend/internal/biz/system/admin/base_role.go": "type BaseRoleCase struct { *data.BaseRoleRepository }",
		"backend/internal/data/gen/data/base_role.go":    "type BaseRoleRepository struct {}",
	}
	renderer := &renderer{readFile: func(path string) ([]byte, error) {
		if content, ok := files[path]; ok {
			return []byte(content), nil
		}
		return nil, os.ErrNotExist
	}}
	want := []string{"ai_automation", "base_dept", "base_post", "base_tenant"}
	got := renderer.gormTableNames(table, methods)
	if !slices.Equal(got, want) {
		t.Fatalf("GORM 表清单 = %v，期望 %v", got, want)
	}
	table.GenBackend = 0
	if got = renderer.gormTableNames(table, methods); len(got) != 0 {
		t.Fatalf("仅生成前端时不应生成 GORM 模型，实际 %v", got)
	}
}
