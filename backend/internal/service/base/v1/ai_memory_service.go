package base

import (
	"context"
	"fmt"

	"github.com/go-kratos/kratos/v3/log"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-core/errorsx"
)

// AiMemoryService AI 助手长期记忆公共服务。
type AiMemoryService struct {
	basev1.UnimplementedAiMemoryServiceServer
	aiMemoryCase *biz.AiMemoryCase
}

// NewAiMemoryService 创建 AI 助手长期记忆公共服务。
func NewAiMemoryService(aiMemoryCase *biz.AiMemoryCase) *AiMemoryService {
	return &AiMemoryService{aiMemoryCase: aiMemoryCase}
}

// PageAiMemory 分页查询当前用户可见的 AI 记忆。
func (s *AiMemoryService) PageAiMemory(ctx context.Context, req *basev1.PageAiMemoryRequest) (*basev1.PageAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.PageAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("PageAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "查询AI记忆失败")
	}
	return res, nil
}

// GetAiMemory 查询单条 AI 记忆。
func (s *AiMemoryService) GetAiMemory(ctx context.Context, req *basev1.GetAiMemoryRequest) (*basev1.GetAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.GetAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("GetAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "查询AI记忆详情失败")
	}
	return res, nil
}

// CreateAiMemory 创建用户明确要求记住的 AI 记忆。
func (s *AiMemoryService) CreateAiMemory(ctx context.Context, req *basev1.CreateAiMemoryRequest) (*basev1.CreateAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.CreateAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("CreateAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "创建AI记忆失败")
	}
	return res, nil
}

// UpdateAiMemory 更新 AI 记忆。
func (s *AiMemoryService) UpdateAiMemory(ctx context.Context, req *basev1.UpdateAiMemoryRequest) (*basev1.UpdateAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.UpdateAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("UpdateAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "更新AI记忆失败")
	}
	return res, nil
}

// DecideAiMemory 确认或拒绝 AI 记忆候选。
func (s *AiMemoryService) DecideAiMemory(ctx context.Context, req *basev1.DecideAiMemoryRequest) (*basev1.DecideAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.DecideAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("DecideAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "处理AI记忆候选失败")
	}
	return res, nil
}

// DeleteAiMemory 删除 AI 记忆。
func (s *AiMemoryService) DeleteAiMemory(ctx context.Context, req *basev1.DeleteAiMemoryRequest) (*basev1.DeleteAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.DeleteAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("DeleteAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "删除AI记忆失败")
	}
	return res, nil
}

// ClearAiMemory 清空当前用户指定作用域下的 AI 记忆。
func (s *AiMemoryService) ClearAiMemory(ctx context.Context, req *basev1.ClearAiMemoryRequest) (*basev1.ClearAiMemoryResponse, error) {
	res, err := s.aiMemoryCase.ClearAiMemory(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("ClearAiMemory %v", err))
		return nil, errorsx.WrapInternal(err, "清空AI记忆失败")
	}
	return res, nil
}

// PageAiMemoryAudit 分页查询 AI 记忆审计记录。
func (s *AiMemoryService) PageAiMemoryAudit(ctx context.Context, req *basev1.PageAiMemoryAuditRequest) (*basev1.PageAiMemoryAuditResponse, error) {
	res, err := s.aiMemoryCase.PageAiMemoryAudit(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("PageAiMemoryAudit %v", err))
		return nil, errorsx.WrapInternal(err, "查询AI记忆审计失败")
	}
	return res, nil
}

// PageAiMemoryJob 分页查询 AI 记忆提取任务。
func (s *AiMemoryService) PageAiMemoryJob(ctx context.Context, req *basev1.PageAiMemoryJobRequest) (*basev1.PageAiMemoryJobResponse, error) {
	res, err := s.aiMemoryCase.PageAiMemoryJob(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("PageAiMemoryJob %v", err))
		return nil, errorsx.WrapInternal(err, "查询AI记忆任务失败")
	}
	return res, nil
}

// RetryAiMemoryJob 重试 AI 记忆提取任务。
func (s *AiMemoryService) RetryAiMemoryJob(ctx context.Context, req *basev1.RetryAiMemoryJobRequest) (*basev1.RetryAiMemoryJobResponse, error) {
	res, err := s.aiMemoryCase.RetryAiMemoryJob(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("RetryAiMemoryJob %v", err))
		return nil, errorsx.WrapInternal(err, "重试AI记忆任务失败")
	}
	return res, nil
}
