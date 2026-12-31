package runtimeconfig

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/liujitcn/kratos-admin/backend/migration"
	"google.golang.org/protobuf/encoding/protojson"
)

// TestAssistantInstructionsMatchSeeds 防止两种数据库初始化指令与清空后恢复的指令不一致。
func TestAssistantInstructionsMatchSeeds(t *testing.T) {
	want := DefaultAiAssistantConfig().GetAssistantInstructions()
	if want == "" {
		t.Fatal("助手默认行为指令不能为空")
	}
	for _, dialect := range []string{"mysql", "postgres"} {
		sql, err := fs.ReadFile(migration.Assets(), "v0.0.1/"+dialect+"/default_data.up.sql")
		if err != nil {
			t.Fatal(err)
		}
		_, tail, found := strings.Cut(string(sql), "'"+AiAssistantConfigKey+"', '")
		if !found {
			t.Fatalf("%s 缺少助手配置", dialect)
		}
		value, _, _ := strings.Cut(tail, "', ")
		if dialect == "mysql" {
			// MySQL 在解析字符串字面量时先处理一层反斜线转义。
			value = strings.ReplaceAll(value, `\\`, `\`)
		}
		config := new(AiAssistantConfig)
		if err = protojson.Unmarshal([]byte(value), config); err != nil {
			t.Fatalf("%s 助手配置 JSON 错误：%v", dialect, err)
		}
		if config.GetAssistantInstructions() != want {
			t.Fatalf("%s 的 aiAssistantConfig.assistant_instructions 与 assistant_instructions.txt 不一致", dialect)
		}
		if err = ValidateJSON(AiAssistantConfigKey, value); err != nil {
			t.Fatalf("%s 助手配置未通过校验：%v", dialect, err)
		}
	}
}
