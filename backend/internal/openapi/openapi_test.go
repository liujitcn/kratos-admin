package openapi

import (
	"io/fs"
	"slices"
	"testing"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-core/data"
	"github.com/liujitcn/kratos-core/resource/biz"
)

// TestWechatMiniPasswordPermission 验证重建权限资源使用与 RPC 鉴权一致的接口标识。
func TestWechatMiniPasswordPermission(t *testing.T) {
	document, err := fs.ReadFile(Assets(), "openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var apis []*data.APIRecord
	apis, err = biz.NewBaseAPICase(nil).OpenAPIDataToBaseAPI(document)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(apis, func(api *data.APIRecord) bool {
		return api.Operation == basev1.OperationOauthServiceSetWechatMiniPassword
	})
	if index < 0 {
		t.Fatalf("接口资源未注册 %s", basev1.OperationOauthServiceSetWechatMiniPassword)
	}
	if api := apis[index]; api.Method != "PUT" || api.Path != "/api/v1/base/oauth/wechat/password" {
		t.Fatalf("首次设密资源的请求方法或路径错误：%s %s", api.Method, api.Path)
	}
}
