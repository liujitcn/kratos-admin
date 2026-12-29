package base

import (
	"context"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	biz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-core/errorsx"
	"google.golang.org/protobuf/types/known/emptypb"
)

// PasswordRecoveryService 提供应用端密码找回接口。
type PasswordRecoveryService struct {
	basev1.UnimplementedPasswordRecoveryServiceServer
	recoveryCase *biz.PasswordRecoveryCase
}

// NewPasswordRecoveryService 创建密码找回服务。
func NewPasswordRecoveryService(recoveryCase *biz.PasswordRecoveryCase) *PasswordRecoveryService {
	return &PasswordRecoveryService{recoveryCase: recoveryCase}
}

// RequestPasswordRecovery 受理邮件重置申请。
func (s *PasswordRecoveryService) RequestPasswordRecovery(ctx context.Context, req *basev1.RequestPasswordRecoveryRequest) (*emptypb.Empty, error) {
	err := s.recoveryCase.RequestPasswordRecovery(ctx, req)
	return &emptypb.Empty{}, errorsx.WrapInternal(err, "申请密码重置失败")
}

// InspectPasswordRecovery 获取重置链接的当前校验要求。
func (s *PasswordRecoveryService) InspectPasswordRecovery(ctx context.Context, req *basev1.PasswordRecoveryTicketRequest) (*basev1.PasswordRecoveryChallenge, error) {
	result, err := s.recoveryCase.InspectPasswordRecovery(ctx, req)
	return result, errorsx.WrapInternal(err, "校验密码重置链接失败")
}

// ConfirmPasswordRecovery 完成密码重置。
func (s *PasswordRecoveryService) ConfirmPasswordRecovery(ctx context.Context, req *basev1.ConfirmPasswordRecoveryRequest) (*basev1.ConfirmPasswordRecoveryResponse, error) {
	result, err := s.recoveryCase.ConfirmPasswordRecovery(ctx, req)
	return result, errorsx.WrapInternal(err, "设置密码失败")
}
