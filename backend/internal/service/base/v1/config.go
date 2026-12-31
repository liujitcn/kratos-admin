package base

import (
	"context"
	"fmt"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/agent/model"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-core/errorsx"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/go-kratos/kratos/v3/transport"
	"google.golang.org/protobuf/types/known/emptypb"
)

// ConfigService 系统配置公共服务
type ConfigService struct {
	basev1.UnimplementedConfigServiceServer
	configCase    *biz.ConfigCase
	modelRegistry *model.Registry
}

// NewConfigService 创建系统配置公共服务
func NewConfigService(
	configCase *biz.ConfigCase,
	modelRegistry *model.Registry,
) *ConfigService {
	var ss = ConfigService{
		configCase:    configCase,
		modelRegistry: modelRegistry,
	}
	return &ss
}

// GetConfig 获取系统配置
func (s *ConfigService) GetConfig(ctx context.Context, req *basev1.GetConfigRequest) (*basev1.GetConfigResponse, error) {
	resp, err := s.configCase.GetConfig(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("GetConfig %v", err))
		return nil, errorsx.WrapInternal(err, "获取系统配置失败")
	}
	resp.AiEnabled = s.modelRegistry != nil && s.modelRegistry.HasEnabledAssistantClient()
	if tr, ok := transport.FromServerContext(ctx); ok {
		tr.ReplyHeader().Set("Cache-Control", "no-store")
	}

	return resp, nil
}

// ConfirmAgreement 保存当前会话对对应终端协议的确认。
func (s *ConfigService) ConfirmAgreement(ctx context.Context, req *basev1.ConfirmAgreementRequest) (*emptypb.Empty, error) {
	err := s.configCase.ConfirmAgreement(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("ConfirmAgreement %v", err))
		return nil, errorsx.WrapInternal(err, "保存协议确认失败")
	}
	return new(emptypb.Empty), nil
}

// GetI18nCustom 获取当前租户的自定义国际化覆盖项。
func (s *ConfigService) GetI18nCustom(ctx context.Context, req *basev1.GetI18nCustomRequest) (*basev1.GetI18nCustomResponse, error) {
	resp, err := s.configCase.GetI18nCustom(ctx, req)
	if err != nil {
		log.Error(fmt.Sprintf("GetI18nCustom %v", err))
		return nil, errorsx.WrapInternal(err, "获取自定义国际化翻译失败")
	}
	return resp, nil
}
