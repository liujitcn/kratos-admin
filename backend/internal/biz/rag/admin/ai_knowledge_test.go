package biz

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/rag/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	ragdata "github.com/liujitcn/kratos-admin/backend/internal/data/gen/rag/data"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oss/local"
)

// newKnowledgeTestCase 使用隔离的业务库和本地对象存储创建知识库管理实例。
func newKnowledgeTestCase(t *testing.T, root string) (*AiKnowledgeCase, *gorm.Client) {
	t.Helper()
	client, store := datatest.NewScopedData(t, append(ragdata.Models(), new(models.AiModel), new(models.AiProvider))...)
	clients := map[string]*gorm.Client{gorm.DefaultClientName: client, ragdata.RagGormClientName: client}
	rag, err := ragdata.NewData(clients)
	if err != nil {
		t.Fatal(err)
	}
	knowledge := ai.NewKnowledgeEngine(clients, rag, nil, nil)
	if err = knowledge.CreateKnowledge(t.Context(), &ai.Knowledge{ID: 1, Name: "docs", ModelID: 1, EmbeddingDimensions: 1536}); err != nil {
		t.Fatal(err)
	}
	return NewAiKnowledgeCase(&biz.BaseCase{OSS: local.NewOSS(root)}, knowledge, data.NewAiModelRepository(store), data.NewAiProviderRepository(store)), client
}

// TestUpdateAiKnowledgeModel 验证空库切换维度以及文档查询失败时不得更换模型。
func TestUpdateAiKnowledgeModel(t *testing.T) {
	c, client := newKnowledgeTestCase(t, t.TempDir())
	enabled := int32(commonv1.Status_STATUS_ENABLE)
	err := client.Create(&models.AiProvider{ID: 1, Status: enabled}).Error
	if err != nil {
		t.Fatal(err)
	}
	if err = client.Create(&models.AiModel{ID: 2, ProviderID: 1, Status: enabled, Category: aiModelCategoryEmbedding, Config: `{"dimensions":768}`}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := engine.ContextWithAuthClaims(t.Context(), (&authdata.UserTokenPayload{UserId: 1, TenantId: 1, TenantCode: "0000", RoleCode: "super"}).MakeAuthClaims())
	form := &adminv1.AiKnowledgeForm{Id: 1, Name: "docs", ModelId: 2}
	if err = client.Migrator().DropTable(&ai.Doc{}); err != nil {
		t.Fatal(err)
	}
	if err = c.UpdateAiKnowledge(ctx, form); err == nil || !strings.Contains(err.Error(), "检查知识库文档失败") {
		t.Fatalf("文档查询失败时应阻止模型切换：%v", err)
	}
	if err = client.AutoMigrate(&ai.Doc{}); err != nil {
		t.Fatal(err)
	}
	if err = c.UpdateAiKnowledge(ctx, form); err != nil {
		t.Fatal(err)
	}
	var got *ai.Knowledge
	got, err = c.engine.GetKnowledge(ctx, 1)
	if err != nil || got.ModelID != 2 || got.EmbeddingDimensions != 768 {
		t.Fatalf("切换后模型与维度不一致：%+v, %v", got, err)
	}
}

// TestDeleteAiKnowledgeFiles 验证回滚不动原件，成功删除后仅清理本库文档。
func TestDeleteAiKnowledgeFiles(t *testing.T) {
	root := t.TempDir()
	c, client := newKnowledgeTestCase(t, root)
	docs := []ai.Doc{{ID: 1, KnowledgeBaseID: 1, FilePath: "a.txt"}, {ID: 2, KnowledgeBaseID: 1, FilePath: "b.txt"}, {ID: 3, KnowledgeBaseID: 2, FilePath: "other.txt"}}
	err := client.Create(&docs).Error
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range docs {
		if err = os.WriteFile(filepath.Join(root, doc.FilePath), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = client.Migrator().DropTable(&ai.Chunk{}); err != nil {
		t.Fatal(err)
	}
	if err = c.DeleteAiKnowledge(t.Context(), 1); err == nil {
		t.Fatal("删除切片失败时应回滚")
	}
	for _, doc := range docs {
		if _, err = os.Stat(filepath.Join(root, doc.FilePath)); err != nil {
			t.Fatal(err)
		}
	}
	if err = client.AutoMigrate(&ai.Chunk{}); err != nil {
		t.Fatal(err)
	}
	if err = c.DeleteAiKnowledge(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	for _, doc := range docs {
		_, err = os.Stat(filepath.Join(root, doc.FilePath))
		if doc.KnowledgeBaseID == 1 && !errors.Is(err, os.ErrNotExist) || doc.KnowledgeBaseID != 1 && err != nil {
			t.Fatalf("清理范围错误：%s, %v", doc.FilePath, err)
		}
	}
}
