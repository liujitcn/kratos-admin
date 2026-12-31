package biz

import (
	"maps"
	"net/http"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"github.com/go-kratos/kratos/v3/errors"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
	"github.com/liujitcn/kratos-kit/database/gorm"
)

// TestGetI18nCustom 验证按语言和键补齐默认文案，保留当前租户、站点、启用状态和软删除边界。
func TestGetI18nCustom(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseTenant), new(models.BaseI18NCustom))
	config := NewConfigCase(&biz.BaseCase{}, nil, nil, data.NewBaseI18NCustomRepository(store), nil, data.NewBaseTenantRepository(store), nil)
	user := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "tenant-b", UserId: 9, DataScope: gorm.DataScopeSelfUser}
	ctx := engine.ContextWithAuthClaims(t.Context(), user.MakeAuthClaims())
	err := client.Create([]*models.BaseI18NCustom{
		{ID: 1, TenantID: 2, Site: 2, Locale: "zh-CN", Key: "title", Value: "本地", Status: 1, CreatedBy: 7},
		{ID: 2, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "title", Value: "默认", Status: 1, CreatedBy: 7},
		{ID: 3, TenantID: 5, Site: 2, Locale: "en-US", Key: "title", Value: "Title", Status: 1, CreatedBy: 7},
		{ID: 4, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "help", Value: "帮助", Status: 1, CreatedBy: 7},
		{ID: 5, TenantID: 5, Site: 3, Locale: "zh-CN", Key: "app", Status: 1, CreatedBy: 7},
		{ID: 6, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "disabled", Status: 2, CreatedBy: 7},
		{ID: 7, TenantID: 5, Site: 2, Locale: "zh-CN", Key: "deleted", Status: 1, DeletedAt: 1, CreatedBy: 7},
		{ID: 8, TenantID: 3, Site: 2, Locale: "zh-CN", Key: "other", Status: 1, CreatedBy: 9},
		{ID: 9, TenantID: 0, Site: 2, Locale: "zh-CN", Key: "zero", Status: 1, CreatedBy: 9},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	check := func(expected map[string]string) {
		t.Helper()
		var response *basev1.GetI18nCustomResponse
		response, err = config.GetI18nCustom(ctx, &basev1.GetI18nCustomRequest{Site: basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN})
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string)
		for _, item := range response.GetItems() {
			got[item.GetLocale()+"/"+item.GetKey()] = item.GetValue()
		}
		if len(response.GetItems()) != len(expected) || !maps.Equal(got, expected) {
			t.Errorf("文案为 %v，期望 %v", got, expected)
		}
	}
	check(map[string]string{"zh-CN/title": "本地"})
	if err = client.Create(&models.BaseTenant{ID: 5, Code: gorm.DefaultTenantCode, Status: 1, CreatedBy: 7}).Error; err != nil {
		t.Fatal(err)
	}
	check(map[string]string{"zh-CN/title": "本地", "en-US/title": "Title", "zh-CN/help": "帮助"})
	query := store.Query(ctx)
	var total int64
	total, err = query.BaseI18NCustom.WithContext(ctx).Count()
	if err != nil || total != 1 {
		t.Fatalf("普通查询应只读取本租户文案，数量 %d，错误 %v", total, err)
	}
	total, err = query.BaseTenant.WithContext(ctx).Count()
	if err != nil || total != 0 {
		t.Fatalf("回退查询不应放开租户表，数量 %d，错误 %v", total, err)
	}
}

// TestGetConfigAppAgreementUsesProjectContent 验证协议原文变化会同步改变版本，管理端正文保持独立。
func TestGetConfigAppAgreementUsesProjectContent(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseConfig), new(models.BaseLanguage), new(models.BaseI18N))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	config := NewConfigCase(&biz.BaseCase{Cache: cache}, data.NewBaseConfigRepository(store), data.NewBaseI18NRepository(store), nil, data.NewBaseLanguageRepository(store), nil, nil)
	const appSite = basev1.BaseConfigSite_BASE_CONFIG_SITE_APP
	const adminSite = basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN
	ctx := t.Context()
	err = client.Create([]*models.BaseConfig{
		{ID: 1, Site: int32(appSite), Key: "privacyProtocol", Value: "<p>宿主隐私政策</p>", Type: 3, Status: 1},
		{ID: 2, Site: int32(appSite), Key: "serviceProtocol", Value: "<p>宿主服务条款</p>", Type: 3, Status: 1},
		{ID: 3, Site: int32(adminSite), Key: "privacyProtocol", Value: "<p>后台隐私政策</p>", Type: 3, Status: 1},
		{ID: 4, Site: int32(adminSite), Key: "serviceProtocol", Value: "<p>后台服务条款</p>", Type: 3, Status: 1},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	load := func(site basev1.BaseConfigSite) map[string]string {
		t.Helper()
		response, err := config.GetConfig(ctx, &basev1.GetConfigRequest{Site: site})
		if err != nil {
			t.Fatal(err)
		}
		values := make(map[string]string, len(response.GetConfigs()))
		for _, item := range response.GetConfigs() {
			values[item.GetKey()] = item.GetValue()
		}
		return values
	}
	appBefore := load(appSite)
	adminBefore := load(adminSite)
	query := store.Query(ctx).BaseConfig
	_, err = query.WithContext(ctx).Where(query.ID.Eq(1)).UpdateSimple(query.Value.Value("<p>宿主新版隐私政策</p>"))
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.Del(_const.BaseConfigCacheKey(int32(appSite))); err != nil {
		t.Fatal(err)
	}
	appAfter := load(appSite)
	if appAfter["privacyProtocol"] != "<p>宿主新版隐私政策</p>" || appAfter["serviceProtocol"] != "<p>宿主服务条款</p>" ||
		appAfter["agreementVersion"] == "" || appAfter["agreementVersion"] == appBefore["agreementVersion"] {
		t.Fatalf("协议内容和版本没有同步更新：更新前 %v，更新后 %v", appBefore, appAfter)
	}
	if adminAfter := load(adminSite); !maps.Equal(adminBefore, adminAfter) {
		t.Fatalf("移动端更新影响了管理端协议: %v", adminAfter)
	}
}

// TestAdminAgreementConfirmationKeepsSessionScope 验证更新后必须重新确认，其他会话不能共享确认。
func TestAdminAgreementConfirmationKeepsSessionScope(t *testing.T) {
	client, store := datatest.NewScopedData(t, new(models.BaseConfig))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	config := NewConfigCase(&biz.BaseCase{Cache: cache}, data.NewBaseConfigRepository(store), nil, nil, nil, nil, nil)
	ctx := t.Context()
	const site = int32(basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN)
	err = client.Create([]*models.BaseConfig{
		{ID: 1, Site: site, Key: "privacyProtocol", Value: "隐私政策", Type: 3, Status: 1},
		{ID: 2, Site: site, Key: "serviceProtocol", Value: "旧版服务条款", Type: 3, Status: 1},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	const sessionID = "admin-1"
	var items []*basev1.ConfigItem
	items, err = config.loadRuntimeConfig(ctx, site)
	if err != nil {
		t.Fatal(err)
	}
	oldVersion := agreementVersion(items)
	if err = sessionregistry.SaveAdminAgreement(cache, sessionID, oldVersion); err != nil {
		t.Fatal(err)
	}
	if err = config.CheckAdminAgreement(ctx, sessionID); err != nil {
		t.Fatalf("登录已确认的版本应放行: %v", err)
	}
	query := store.Query(ctx).BaseConfig
	_, err = query.WithContext(ctx).Where(query.ID.Eq(2)).UpdateSimple(query.Value.Value("新版服务条款"))
	if err != nil {
		t.Fatal(err)
	}
	if err = cache.Del(_const.BaseConfigCacheKey(site)); err != nil {
		t.Fatal(err)
	}
	err = config.CheckAdminAgreement(ctx, sessionID)
	if err == nil || errors.FromError(err).Metadata["agreement_confirmation_required"] != "true" {
		t.Fatalf("更新后没有要求确认: %v", err)
	}
	items, err = config.loadRuntimeConfig(ctx, site)
	if err != nil {
		t.Fatal(err)
	}
	currentVersion := agreementVersion(items)
	adminSite := basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN
	confirm := &basev1.ConfirmAgreementRequest{Site: adminSite, AgreementVersion: currentVersion}
	validated := sessionregistry.WithValidatedAdminAgreement(ctx, currentVersion)
	if err = config.ConfirmAgreement(validated, confirm); errors.Code(err) != http.StatusForbidden {
		t.Fatal("无当前管理端会话时不能确认")
	}
	wechatCtx := sessionregistry.ContextWithWechatSession(validated, "wechat-1")
	if err = config.ConfirmAgreement(wechatCtx, confirm); errors.Code(err) != http.StatusForbidden {
		t.Fatalf("小程序会话不能确认管理端协议: %v", err)
	}
	adminCtx := sessionregistry.ContextWithAdminSession(ctx, sessionID)
	if err = config.ConfirmAgreement(adminCtx, confirm); errors.Code(err) != http.StatusConflict {
		t.Fatal("未经正文校验的版本不能确认")
	}
	adminCtx = sessionregistry.WithValidatedAdminAgreement(adminCtx, currentVersion)
	if err = config.ConfirmAgreement(adminCtx, &basev1.ConfirmAgreementRequest{Site: adminSite, AgreementVersion: oldVersion}); errors.Code(err) != http.StatusConflict {
		t.Fatalf("管理端旧版本不能确认: %v", err)
	}
	if err = config.ConfirmAgreement(adminCtx, confirm); err != nil {
		t.Fatal(err)
	}
	if err = config.CheckAdminAgreement(ctx, sessionID); err != nil {
		t.Fatalf("确认后当前会话应放行: %v", err)
	}
	if err = config.CheckAdminAgreement(ctx, "admin-2"); err == nil {
		t.Fatal("另一个会话不能共享确认记录")
	}
}

// TestWechatAgreementUsesCurrentVersion 验证移动端只接受会话已确认的当前版本。
func TestWechatAgreementUsesCurrentVersion(t *testing.T) {
	store, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	config := &ConfigCase{BaseCase: &biz.BaseCase{Cache: store}}
	cacheKey := _const.BaseConfigCacheKey(_const.BASE_CONFIG_SITE_APP)
	err = store.Set(cacheKey, `[{"id":1,"key":"privacyProtocol","value":"隐私政策"}]`, _const.BASE_CONFIG_CACHE_EXPIRE)
	if err != nil {
		t.Fatal(err)
	}
	err = config.CheckWechatAgreement(t.Context(), "wechat")
	if errors.Code(err) != http.StatusConflict || errors.FromError(err).Metadata[sessionregistry.AgreementConfigurationMissing] != "true" {
		t.Fatalf("正文缺失时应阻止业务请求: %v", err)
	}
	err = store.Set(cacheKey, `[{"id":1,"key":"privacyProtocol","value":"隐私政策"},{"id":2,"key":"serviceProtocol","value":"服务条款"}]`, _const.BASE_CONFIG_CACHE_EXPIRE)
	if err != nil {
		t.Fatal(err)
	}
	if err = sessionregistry.ConfirmWechatAgreement(store, "wechat", strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	err = config.CheckWechatAgreement(t.Context(), "wechat")
	if errors.Code(err) != http.StatusConflict || errors.FromError(err).Metadata["agreement_confirmation_required"] != "true" {
		t.Fatalf("应拦截未确认当前协议的微信会话: %v", err)
	}
	var items []*basev1.ConfigItem
	items, err = config.loadRuntimeConfig(t.Context(), _const.BASE_CONFIG_SITE_APP)
	if err != nil {
		t.Fatal(err)
	}
	request := &basev1.ConfirmAgreementRequest{Site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP, AgreementVersion: agreementVersion(items)}
	ctx := sessionregistry.WithValidatedAgreement(sessionregistry.ContextWithWechatSession(t.Context(), "wechat"), request.GetAgreementVersion(), true)
	if err = config.ConfirmAgreement(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err = config.CheckWechatAgreement(t.Context(), "wechat"); err != nil {
		t.Fatalf("已确认当前协议应放行: %v", err)
	}
}

// TestConfirmAgreementRequestValidation 验证确认请求只接受管理端或移动端及有效版本摘要。
func TestConfirmAgreementRequestValidation(t *testing.T) {
	version := strings.Repeat("a", 64)
	for _, test := range []struct {
		name    string
		site    basev1.BaseConfigSite
		version string
		valid   bool
	}{
		{name: "管理端", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, version: version, valid: true},
		{name: "移动端", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP, version: version, valid: true},
		{name: "缺少终端", version: version},
		{name: "系统内置", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_SYSTEM, version: version},
		{name: "未知终端", site: 4, version: version},
		{name: "版本格式错误", site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP, version: "v1"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := protovalidate.Validate(&basev1.ConfirmAgreementRequest{Site: test.site, AgreementVersion: test.version})
			if (err == nil) != test.valid {
				t.Fatalf("请求校验结果不符合预期: %v", err)
			}
		})
	}
}
