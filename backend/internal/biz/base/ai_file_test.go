package biz

import (
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/data"
)

// TestAiFileTenantBoundary 验证文件仍按租户共享且跨租户不可访问，不擅自改成仅创建者可见。
func TestAiFileTenantBoundary(t *testing.T) {
	c, ctx, _, _ := newAiEventTestCase(t)
	file := &models.AiFile{ID: 301, TenantID: 7, CreatedBy: 99, Status: aiFileStatusActive}
	err := c.aiFileCase.Create(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.aiFileCase.ownedAiFile(ctx, file.ID, aiFileStatusActive); err != nil {
		t.Fatal("同租户文件共享语义被改变", err)
	}
	other := engine.ContextWithAuthClaims(ctx, (&data.UserTokenPayload{TenantId: 8, UserId: 3}).MakeAuthClaims())
	if _, err = c.aiFileCase.ownedAiFile(other, file.ID, aiFileStatusActive); err == nil {
		t.Fatal("跨租户文件读取成功")
	}
}
