package logmiddleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
)

type agreementTestTransport struct {
	transport.Transporter
}

type agreementTestHeader struct {
	transport.Header
}

// TestConfirmAgreementAuditsSelectedSite 验证公共确认接口按终端校验正文，并且只审计成功确认。
func TestConfirmAgreementAuditsSelectedSite(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseConfig))
	err := client.Create([]*models.BaseConfig{
		{ID: 1, Site: 2, Key: "privacyProtocol", Value: "管理端隐私政策", Status: 1},
		{ID: 2, Site: 2, Key: "serviceProtocol", Value: "管理端服务条款", Status: 1},
		{ID: 3, Site: 3, Key: "privacyProtocol", Value: "移动端隐私政策", Status: 1},
		{ID: 4, Site: 3, Key: "serviceProtocol", Value: "移动端服务条款", Status: 1},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	adminDigest := sha256.Sum256([]byte("管理端隐私政策\x00管理端服务条款"))
	appDigest := sha256.Sum256([]byte("移动端隐私政策\x00移动端服务条款"))
	user := &authdata.UserTokenPayload{UserId: 1}
	for _, test := range []struct {
		name       string
		site       basev1.BaseConfigSite
		digest     [32]byte
		auditSite  string
		wantStatus int
	}{
		{name: "管理端", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, digest: adminDigest, auditSite: "2", wantStatus: http.StatusOK},
		{name: "移动端", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP, digest: appDigest, auditSite: "3", wantStatus: http.StatusOK},
		{name: "跨端版本", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, digest: appDigest, wantStatus: http.StatusConflict},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := engine.ContextWithAuthClaims(t.Context(), user.MakeAuthClaims())
			ctx = transport.NewServerContext(ctx, agreementTestTransport{})
			m := &Middleware{logQuery: store.Query(ctx), tasks: make(chan adminTask, 2)}
			version := hex.EncodeToString(test.digest[:])
			called := false
			handle := m.Handle(func(ctx context.Context, _ any) (any, error) {
				called = true
				validated := sessionregistry.ValidatedAdminAgreement(ctx)
				if test.site == basev1.BaseConfigSite_BASE_CONFIG_SITE_APP {
					validated = sessionregistry.ValidatedAgreement(ctx, true)
				}
				if validated != version {
					t.Fatalf("传给业务层的协议版本为 %q，期望 %q", validated, version)
				}
				return nil, nil
			})
			_, err := handle(ctx, &basev1.ConfirmAgreementRequest{Site: test.site, AgreementVersion: version})
			if errors.Code(err) != test.wantStatus || called != (test.wantStatus == http.StatusOK) {
				t.Fatalf("协议校验后 handler 执行状态为 %v，错误为 %v", called, err)
			}
			close(m.tasks)
			var sites []string
			for task := range m.tasks {
				if task.Kind == "consent" {
					sites = append(sites, task.Request.AgreementSite)
					if task.Request.AgreementVersion != version {
						t.Fatalf("审计记录的协议版本为 %q，期望 %q", task.Request.AgreementVersion, version)
					}
				}
			}
			if (test.auditSite == "" && len(sites) != 0) || (test.auditSite != "" && (len(sites) != 1 || sites[0] != test.auditSite)) {
				t.Fatalf("审计记录的终端为 %v，期望 %q", sites, test.auditSite)
			}
		})
	}
}

// TestBuildEventRedactsAiAssistantInstructions 验证通用系统配置审计同时遮蔽助手配置的前后值。
func TestBuildEventRedactsAiAssistantInstructions(t *testing.T) {
	middleware := &Middleware{}
	const before = "修改前的助手行为指令"
	const after = "修改后的助手行为指令"
	config := &adminv1.UpdateBaseConfigRequest{BaseConfig: &adminv1.BaseConfigForm{
		Id: 1060, Key: "aiAssistantConfig", Type: adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM,
		Value: &commonv1.SecretCrypto{Text: `{"assistant_instructions":"` + after + `"}`},
	}}
	beforeData, _ := logSnapshot(&models.BaseConfig{
		ID: 1060, Key: "aiAssistantConfig", Type: int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM),
		Value: `{"assistant_instructions":"` + before + `"}`,
	})
	for _, result := range []adminv1.BaseLogResult{
		adminv1.BaseLogResult_BASE_LOG_RESULT_SUCCESS, adminv1.BaseLogResult_BASE_LOG_RESULT_FAILURE,
	} {
		event, ok, err := middleware.buildEvent(adminTask{
			Kind: "operation", Payload: config, Snapshot: resourceSnapshot{BeforeData: beforeData},
			Request: request{UserID: 1, Operation: adminv1.OperationBaseConfigServiceUpdateBaseConfig, Method: http.MethodPut, Result: int32(result)},
		})
		if err != nil || !ok {
			t.Fatalf("构造 AI 助手配置审计载荷失败：%v", err)
		}
		var item models.BaseOperationLog
		if err = json.Unmarshal(event.Payload, &item); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(item.BeforeData, `"value":"[REDACTED]"`) ||
			!strings.Contains(item.AfterData, `"value":"[REDACTED]"`) ||
			!strings.Contains(item.ChangedFields, `"base_config"`) ||
			strings.Contains(string(event.Payload), before) || strings.Contains(string(event.Payload), after) {
			t.Fatalf("结果 %v 的操作日志脱敏和字段记录不完整", result)
		}
	}
}

// TestBuildEventConsentUsesValidJSON 验证协议确认审计事件的 JSON 字段始终可入库。
func TestBuildEventConsentUsesValidJSON(t *testing.T) {
	middleware := &Middleware{}
	event, ok, err := middleware.buildEvent(adminTask{
		EventID: "event-1",
		Kind:    "consent",
		Request: request{AgreementVersion: "version", AgreementSite: "2", UserID: 1, UserName: "super"},
	})
	if err != nil {
		t.Fatalf("构造协议确认审计事件失败: %v", err)
	}
	if !ok {
		t.Fatal("协议确认审计事件未生成")
	}

	var item models.BaseOperationLog
	err = json.Unmarshal(event.Payload, &item)
	if err != nil {
		t.Fatalf("解析协议确认审计载荷失败: %v", err)
	}
	for field, value := range map[string]string{
		"changed_fields": item.ChangedFields,
		"before_data":    item.BeforeData,
		"after_data":     item.AfterData,
	} {
		if !json.Valid([]byte(value)) {
			t.Fatalf("%s 不是合法 JSON: %q", field, value)
		}
	}
	if item.ChangedFields != "[]" {
		t.Fatalf("changed_fields = %q，期望 []", item.ChangedFields)
	}
	if item.BeforeData != "{}" {
		t.Fatalf("before_data = %q，期望 {}", item.BeforeData)
	}
}

// TestNormalizeAdminLogJSONFillsEmptyValues 验证历史审计载荷的空 JSON 字段可以安全重放。
func TestNormalizeAdminLogJSONFillsEmptyValues(t *testing.T) {
	operation := &models.BaseOperationLog{}
	permission := &models.BasePermissionLog{}
	dataAccess := &models.BaseDataAccessLog{}

	normalizeAdminLogJSON(operation)
	normalizeAdminLogJSON(permission)
	normalizeAdminLogJSON(dataAccess)

	if operation.ChangedFields != "[]" || operation.BeforeData != "{}" || operation.AfterData != "{}" {
		t.Fatalf("操作日志 JSON 默认值错误: %+v", operation)
	}
	if permission.OldValue != "{}" || permission.NewValue != "{}" {
		t.Fatalf("权限日志 JSON 默认值错误: %+v", permission)
	}
	if dataAccess.FieldScope != "[]" {
		t.Fatalf("数据访问日志 JSON 默认值错误: %q", dataAccess.FieldScope)
	}
}

// Operation 返回公共协议确认操作。
func (agreementTestTransport) Operation() string {
	return basev1.OperationConfigServiceConfirmAgreement
}

// RequestHeader 返回空的测试请求头。
func (agreementTestTransport) RequestHeader() transport.Header {
	return agreementTestHeader{}
}

// Get 返回测试请求未设置的头字段。
func (agreementTestHeader) Get(string) string {
	return ""
}
