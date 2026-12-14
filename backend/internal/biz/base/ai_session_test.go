package biz

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	databasegorm "github.com/liujitcn/kratos-kit/database/gorm"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestAiSessionUpdatedAtPostgres 验证 PostgreSQL 会话更新只写入一次框架生成的更新时间。
func TestAiSessionUpdatedAtPostgres(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	db, err := gorm.Open(postgres.Open("host=127.0.0.1 port=1 user=test dbname=test sslmode=disable"), &gorm.Config{
		DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true,
		NowFunc: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	var sqlDB *sql.DB
	sqlDB, err = db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	var updateSQL string
	var updateVars []any
	err = db.Callback().Update().After("gorm:update").Register("ai_session_test:update", func(tx *gorm.DB) {
		updateSQL = tx.Statement.SQL.String()
		updateVars = tx.Statement.Vars
	})
	if err != nil {
		t.Fatal(err)
	}
	var store *data.Data
	store, err = data.NewData(map[string]*databasegorm.Client{databasegorm.DefaultClientName: {DB: db}})
	if err != nil {
		t.Fatal(err)
	}
	c := &AiSessionCase{AiSessionRepository: data.NewAiSessionRepository(store)}
	session := &models.AiSession{ID: 2, TenantID: 1}
	if err = c.UpdateSessionSummary(t.Context(), session, "你好"); err != nil {
		t.Fatal(err)
	}
	set, _, _ := strings.Cut(updateSQL, " WHERE ")
	if count := strings.Count(set, `"updated_at"=`); count != 1 {
		t.Fatalf("updated_at 赋值次数为 %d，期望 1: %s", count, updateSQL)
	}
	if len(updateVars) < 2 || updateVars[1] != now || session.Summary != "你好" || !session.UpdatedAt.Equal(now) {
		t.Fatalf("更新后的会话摘要或时间戳不匹配: 参数 %v，会话摘要 %q，会话更新时间 %v", updateVars, session.Summary, session.UpdatedAt)
	}
	now = now.Add(time.Second)
	if err = c.RefreshSessionUpdatedAt(t.Context(), session); err != nil {
		t.Fatal(err)
	}
	set, _, _ = strings.Cut(updateSQL, " WHERE ")
	if set != `UPDATE "ai_session" SET "updated_at"=$1` || !session.UpdatedAt.Equal(now) {
		t.Fatalf("会话排序时间未按预期刷新: %s, %v", updateSQL, session.UpdatedAt)
	}
}

// TestNormalizeAiMessageJSONUsesValidDefaults 验证分支复制的空消息 JSON 使用正确默认值。
func TestNormalizeAiMessageJSONUsesValidDefaults(t *testing.T) {
	item := &models.AiMessage{}
	normalizeAiMessageJSON(item)
	values := map[string]string{
		"input_content":  item.InputContent,
		"output_content": item.OutputContent,
		"attachments":    item.Attachments,
		"tools":          item.Tools,
		"token":          item.Token,
	}
	for field, value := range values {
		if !json.Valid([]byte(value)) {
			t.Fatalf("%s 不是合法 JSON: %q", field, value)
		}
	}
	if item.Attachments != "[]" || item.Tools != "[]" {
		t.Fatalf("数组字段默认值错误: attachments=%q tools=%q", item.Attachments, item.Tools)
	}
}

// TestAiBranchOriginSurvivesRegeneration 验证编辑输入和替换回复后，历史读取仍返回分支来源。
func TestAiBranchOriginSurvivesRegeneration(t *testing.T) {
	message := &models.AiMessage{
		InputContent: `{"content":"原来的问题","branch_origin":{"type":"branch_origin","title":"库存预警","excerpt":"平日与活动日分别统计"}}`,
	}
	input := ai.ParseInputContent(message.InputContent)
	input.Content = "新问题"
	message.InputContent = ai.MarshalInputContentPayload(input)
	message.OutputContent = ai.MarshalReplyContent(&ai.Response{Content: "重新生成的正文", BlocksJSON: `[{"type":"bi_query_result"}]`})
	output := toAiMessageDTO(message).GetOutputContent()

	var blocks []map[string]string
	err := json.Unmarshal([]byte(output.GetBlocksJson()), &blocks)
	if err != nil || len(blocks) != 2 || blocks[0]["type"] != "bi_query_result" ||
		blocks[1]["type"] != "branch_origin" || blocks[1]["title"] != "库存预警" || blocks[1]["excerpt"] != "平日与活动日分别统计" {
		t.Fatalf("分支来源或业务块丢失: %s, %v", output.GetBlocksJson(), err)
	}
}
