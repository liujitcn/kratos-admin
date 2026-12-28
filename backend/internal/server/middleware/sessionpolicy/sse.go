package sessionpolicy

import (
	"net/http"
	"strings"

	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-core/errorsx"
	coresse "github.com/liujitcn/kratos-core/sse"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	"github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/transport/sse"
)

// NewStreamResolver 将小程序会话限制应用到绕过 RPC 中间件的原生 SSE 订阅。
func NewStreamResolver(registry *coresse.Registry, authenticator engine.Authenticator, userToken *data.UserToken, baseCase *biz.BaseCase) sse.StreamIDResolver {
	resolve := coresse.NewStreamResolver(registry, authenticator, userToken)
	return func(request *http.Request) (string, error) {
		if request.URL.Query().Get("stream") != sessionregistry.WechatMiniNotificationStream {
			parts := strings.Fields(request.Header.Get("Authorization"))
			if len(parts) != 2 || !strings.EqualFold(parts[0], engine.BearerWord) {
				return "", errorsx.Unauthenticated("当前会话已失效")
			}
			claims, err := authenticator.AuthenticateToken(parts[1])
			if err != nil {
				return "", errorsx.Unauthenticated("当前会话已失效").WithCause(err)
			}
			var userID int64
			userID, err = claims.GetInt64(data.ClaimFieldUserID)
			if err != nil {
				return "", errorsx.Unauthenticated("当前会话已失效").WithCause(err)
			}
			var record sessionregistry.Record
			record, err = sessionregistry.FindByAccessToken(baseCase.Cache, userToken, userID, parts[1])
			if err != nil {
				return "", errorsx.Unauthenticated("当前会话已失效").WithCause(err)
			}
			if record.WechatMini {
				return "", errorsx.PermissionDenied("微信小程序会话仅可访问应用端接口")
			}
		}
		return resolve(request)
	}
}
