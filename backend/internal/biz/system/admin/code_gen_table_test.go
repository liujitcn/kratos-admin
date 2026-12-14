package biz

import (
	"encoding/json"
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
)

// TestNormalizeCodeGenTableJSONUsesObject 验证代码生成表的空左树配置使用合法 JSON 对象。
func TestNormalizeCodeGenTableJSONUsesObject(t *testing.T) {
	for _, value := range []string{"", "null"} {
		item := &models.CodeGenTable{LeftTreeConfig: value, I18NConfig: value}
		normalizeCodeGenTableJSON(item)
		if item.LeftTreeConfig != "{}" || item.I18NConfig != "{}" {
			t.Fatalf("输入 %q 归一化结果 = left_tree_config:%q i18n_config:%q，期望 {}", value, item.LeftTreeConfig, item.I18NConfig)
		}
		if !json.Valid([]byte(item.LeftTreeConfig)) || !json.Valid([]byte(item.I18NConfig)) {
			t.Fatalf("输入 %q 归一化后不是合法 JSON", value)
		}
	}
}
