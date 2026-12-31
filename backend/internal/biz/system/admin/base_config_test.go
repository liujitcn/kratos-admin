package biz

import (
	"net/http"
	"testing"

	"github.com/go-kratos/kratos/v3/errors"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	basebiz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	"github.com/liujitcn/kratos-kit/cache/memory"
)

// TestRequiredProtocolRejectsDestructiveEdits 验证两端协议都不能删除、停用、移走或改为空正文。
func TestRequiredProtocolRejectsDestructiveEdits(t *testing.T) {
	client, database := newSecurityData(t, new(models.BaseConfig))
	config := NewBaseConfigCase(&biz.BaseCase{}, nil, data.NewBaseConfigRepository(database), nil, nil)
	ctx := t.Context()
	for _, site := range []basev1.BaseConfigSite{basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, basev1.BaseConfigSite_BASE_CONFIG_SITE_APP} {
		id := int64(site)
		original := &models.BaseConfig{ID: id, Site: int32(site), Key: "privacyProtocol", Type: 3, Value: "现有协议", Status: 1}
		err := client.DB.Create(original).Error
		if err != nil {
			t.Fatal(err)
		}
		if err = config.DeleteBaseConfig(ctx, "2,3"); errors.Code(err) != http.StatusBadRequest {
			t.Fatalf("应拒绝批量删除必需协议: %v", err)
		}
		if err = config.SetBaseConfigStatus(ctx, &adminv1.SetBaseConfigStatusRequest{Id: id, Status: 2}); errors.Code(err) != http.StatusBadRequest {
			t.Fatalf("应拒绝停用必需协议: %v", err)
		}
		for _, test := range []struct {
			site   basev1.BaseConfigSite
			key    string
			typ    adminv1.BaseConfigType
			value  string
			status commonv1.Status
		}{
			{site: site, key: "renamed", typ: 3, value: "内容", status: 1},
			{site: basev1.BaseConfigSite_BASE_CONFIG_SITE_SYSTEM, key: original.Key, typ: 3, value: "内容", status: 1},
			{site: site, key: original.Key, typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_FILE, status: 1},
			{site: site, key: original.Key, typ: 3, value: "  ", status: 1},
			{site: site, key: original.Key, typ: 3, value: "内容", status: 2},
		} {
			err = config.UpdateBaseConfig(ctx, &adminv1.BaseConfigForm{
				Id: id, Site: test.site, Key: test.key, Type: test.typ, Value: &commonv1.SecretCrypto{Text: test.value}, Status: test.status,
			})
			if errors.Code(err) != http.StatusBadRequest {
				t.Fatalf("应拒绝破坏协议可用性的编辑 %+v: %v", test, err)
			}
		}
		var stored *models.BaseConfig
		stored, err = config.FindByID(ctx, id)
		if err != nil || stored.Status != original.Status || stored.Value != original.Value {
			t.Fatalf("拒绝编辑后协议内容或状态发生变化: %v", err)
		}
	}
}

// TestRefreshFormBaseConfigPreservesDatabaseName 验证刷新表单配置时保留数据库名称。
func TestRefreshFormBaseConfigPreservesDatabaseName(t *testing.T) {
	client, database := newSecurityData(t, new(models.BaseConfig))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	value, err := runtimeconfig.DefaultJSON(runtimeconfig.SecurityScriptKey)
	if err != nil {
		t.Fatal(err)
	}
	err = client.DB.Create(&models.BaseConfig{
		Site:   _const.BASE_CONFIG_SITE_SYSTEM,
		Name:   "数据库中的名称",
		Type:   int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM),
		Key:    runtimeconfig.SecurityScriptKey,
		Value:  value,
		Status: 1,
	}).Error
	if err != nil {
		t.Fatal(err)
	}

	configCase := &BaseConfigCase{
		BaseCase:             &biz.BaseCase{Cache: cache},
		BaseConfigRepository: data.NewBaseConfigRepository(database),
	}
	err = configCase.refreshFormBaseConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	query := database.Query(t.Context()).BaseConfig
	item, err := query.WithContext(t.Context()).Where(query.Key.Eq(runtimeconfig.SecurityScriptKey)).First()
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "数据库中的名称" {
		t.Fatalf("表单配置名称 = %q，期望保留数据库名称", item.Name)
	}
}

// TestRefreshBaseConfigInvokesSecurityReloader 验证配置刷新后调用安全运行时重载回调。
func TestRefreshBaseConfigInvokesSecurityReloader(t *testing.T) {
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	_, database := newSecurityData(t, new(models.BaseConfig))
	configCase := &BaseConfigCase{
		BaseCase:             &biz.BaseCase{Cache: cache},
		BaseConfigRepository: data.NewBaseConfigRepository(database),
	}
	calls := 0
	configCase.SetSecurityConfigReloader(func() error {
		calls++
		return nil
	})
	if err = configCase.RefreshBaseConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("security reloader 调用次数 = %d，期望 1", calls)
	}
}

// TestValidateBaseConfigValue 验证新增 JSON、动态列表和多文本配置的持久化结构。
func TestValidateBaseConfigValue(t *testing.T) {
	for _, test := range []struct {
		name  string
		typ   adminv1.BaseConfigType
		value string
		valid bool
	}{
		{name: "json", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_JSON, value: `{"hosts":[]}`, valid: true},
		{name: "dynamic list", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_DYNAMIC_LIST, value: `["127.0.0.1/32"]`, valid: true},
		{name: "multi text", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_MULTI_TEXT, value: `[{"key":"name","value":"value"}]`, valid: true},
		{name: "invalid json", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_JSON, value: `{`, valid: false},
		{name: "invalid list", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_DYNAMIC_LIST, value: `{"value":"x"}`, valid: false},
		{name: "empty multi text key", typ: adminv1.BaseConfigType_BASE_CONFIG_TYPE_MULTI_TEXT, value: `[{"key":"","value":"value"}]`, valid: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateBaseConfigValue(&models.BaseConfig{Type: int32(test.typ), Value: test.value})
			if (err == nil) != test.valid {
				t.Fatalf("校验结果 = %v, valid = %v", err, test.valid)
			}
		})
	}
}

// TestAdminProtocolConfigIsolation 验证管理端协议独立下发、停用和刷新，移动端缓存互不影响。
func TestAdminProtocolConfigIsolation(t *testing.T) {
	client, database := newSecurityData(t, new(models.BaseConfig), new(models.BaseLanguage), new(models.BaseI18N))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	err = client.DB.Create([]*models.BaseConfig{
		{ID: 1161, Site: 2, Name: "隐私政策", Type: 3, Key: "privacyProtocol", Value: "管理端隐私政策", Status: 1},
		{ID: 1162, Site: 2, Name: "服务条款", Type: 3, Key: "serviceProtocol", Value: "管理端服务条款", Status: 0},
		{ID: 1230, Site: 3, Name: "隐私政策", Type: 3, Key: "privacyProtocol", Value: "移动端隐私政策", Status: 1},
		{ID: 1240, Site: 3, Name: "服务条款", Type: 3, Key: "serviceProtocol", Value: "移动端服务条款", Status: 1},
	}).Error
	if err != nil {
		t.Fatal(err)
	}
	baseCase := &biz.BaseCase{Cache: cache}
	repository := data.NewBaseConfigRepository(database)
	public := basebiz.NewConfigCase(baseCase, repository, data.NewBaseI18NRepository(database), nil, data.NewBaseLanguageRepository(database), nil, nil)
	admin := &BaseConfigCase{BaseCase: baseCase, BaseConfigRepository: repository}
	check := func(site basev1.BaseConfigSite, privacy, service string) {
		t.Helper()
		var response *basev1.GetConfigResponse
		response, err = public.GetConfig(t.Context(), &basev1.GetConfigRequest{Site: site})
		if err != nil {
			t.Fatal(err)
		}
		values := make(map[string]string)
		for _, item := range response.GetConfigs() {
			values[item.GetKey()] = item.GetValue()
		}
		if values["privacyProtocol"] != privacy || values["serviceProtocol"] != service {
			t.Fatalf("站点 %d 协议串用：%v", site, values)
		}
	}
	for range 2 {
		check(basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, "管理端隐私政策", "")
		check(basev1.BaseConfigSite_BASE_CONFIG_SITE_APP, "移动端隐私政策", "移动端服务条款")
	}
	query := repository.Query(t.Context()).BaseConfig
	_, err = query.WithContext(t.Context()).Where(query.ID.Eq(1162)).UpdateSimple(query.Status.Value(1))
	if err != nil {
		t.Fatal(err)
	}
	err = admin.refreshBaseConfigSite(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	check(basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, "管理端隐私政策", "管理端服务条款")
	var snapshot string
	snapshot, err = cache.Get(_const.BaseConfigCacheKey(2))
	if err != nil {
		t.Fatal(err)
	}
	err = admin.refreshBaseConfigSite(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}
	var refreshed string
	refreshed, err = cache.Get(_const.BaseConfigCacheKey(2))
	if err != nil || refreshed != snapshot {
		t.Fatalf("移动端刷新影响了管理端配置缓存：%v", err)
	}
}
