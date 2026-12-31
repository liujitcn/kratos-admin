package biz

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"strconv"
	"strings"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	basebiz "github.com/liujitcn/kratos-admin/backend/internal/biz/base"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache/memory"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"github.com/liujitcn/kratos-kit/oss/local"
)

// TestRequiredProtocolRejectsDestructiveEdits 验证两端协议都不能删除、停用、移走或改为空正文。
func TestRequiredProtocolRejectsDestructiveEdits(t *testing.T) {
	client, database := newSecurityData(t, new(models.BaseConfig))
	config := NewBaseConfigCase(&biz.BaseCase{}, nil, data.NewBaseConfigRepository(database), nil, nil, nil)
	ctx := t.Context()
	for _, site := range []basev1.BaseConfigSite{basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, basev1.BaseConfigSite_BASE_CONFIG_SITE_APP} {
		id := int64(site)
		original := &models.BaseConfig{ID: id, Site: int32(site), Key: "privacyProtocol", Type: 3, Value: "现有协议", Status: 1}
		err := client.DB.Create(original).Error
		if err != nil {
			t.Fatal(err)
		}
		if err = config.DeleteBaseConfig(ctx, "2,3"); kratoserrors.Code(err) != http.StatusBadRequest {
			t.Fatalf("应拒绝批量删除必需协议: %v", err)
		}
		if err = config.SetBaseConfigStatus(ctx, &adminv1.SetBaseConfigStatusRequest{Id: id, Status: 2}); kratoserrors.Code(err) != http.StatusBadRequest {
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
			if kratoserrors.Code(err) != http.StatusBadRequest {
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

// TestAiAssistantConfigSharedEditors 验证存量配置、双入口编辑、清空恢复和工作台展示范围。
func TestAiAssistantConfigSharedEditors(t *testing.T) {
	client, database := newSecurityData(t, new(models.BaseConfig), new(models.BaseLanguage), new(models.BaseI18N), new(models.BaseFile))
	cache, cleanup, err := memory.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	ossClient := local.NewOSS(t.TempDir())
	var icon bytes.Buffer
	if err = png.Encode(&icon, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	const iconDirectory = "ai-assistant-icon/images/2026/12/31"
	const iconURL = "/data/" + iconDirectory + "/123.png"
	if _, err = ossClient.UploadByByte("123.png", iconDirectory, icon.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = client.DB.Create(&models.BaseFile{
		TenantID: 1, LinkURL: iconDirectory + "/123.png", MimeType: "image/png",
		Size: int64(icon.Len()), AccessMode: int32(basev1.BaseFileAccessMode_BASE_FILE_ACCESS_MODE_PUBLIC),
	}).Error; err != nil {
		t.Fatal(err)
	}
	baseCase := &biz.BaseCase{Cache: cache, OSS: ossClient}
	tx := data.NewTransaction(database)
	configRepo := data.NewBaseConfigRepository(database)
	languageRepo := data.NewBaseLanguageRepository(database)
	i18nRepo := data.NewBaseI18NRepository(database)
	languages := NewBaseLanguageCase(baseCase, tx, languageRepo)
	i18nCase := NewBaseI18nCase(baseCase, i18nRepo, languages, nil)
	admin := NewBaseConfigCase(baseCase, tx, configRepo, data.NewBaseFileRepository(database), i18nCase, new(kit.SecretFieldRuntime))
	if err = admin.RefreshBaseConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	identity := &authdata.UserTokenPayload{TenantId: 1, TenantCode: kitgorm.DefaultTenantCode, UserId: 1, RoleCode: coreconst.BASE_ROLE_CODE_ADMIN}
	authCtx := engine.ContextWithAuthClaims(t.Context(), identity.MakeAuthClaims())
	readCtx := transport.NewServerContext(authCtx, assistantConfigTransport{operation: adminv1.OperationBaseConfigServiceGetBaseConfig})
	writeCtx := transport.NewServerContext(authCtx, assistantConfigTransport{operation: adminv1.OperationBaseConfigServiceUpdateBaseConfig})
	var page *adminv1.PageBaseConfigResponse
	page, err = admin.PageBaseConfig(authCtx, &adminv1.PageBaseConfigRequest{
		Site: new(basev1.BaseConfigSite_BASE_CONFIG_SITE_SYSTEM), Type: new(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM),
		Status: new(commonv1.Status_STATUS_ENABLE), Key: new(runtimeconfig.AiAssistantConfigKey), PageNum: 1, PageSize: 100,
	})
	if err != nil || len(page.GetBaseConfigs()) != 1 || page.GetBaseConfigs()[0].GetValue() != "" {
		t.Fatalf("通用列表应定位唯一的助手表单且不返回表单值：%v，错误 %v", page, err)
	}
	recordID := page.GetBaseConfigs()[0].GetId()
	if err = configRepo.UpdateByID(t.Context(), &models.BaseConfig{
		ID: recordID, Value: `{"welcome_message":"开始问数","welcome_description":"旧说明","input_placeholder":"输入楼栋名称"}`,
	}); err != nil {
		t.Fatal(err)
	}
	if err = admin.RefreshBaseConfig(t.Context()); err != nil {
		t.Fatal(err)
	}
	var form *adminv1.BaseConfigForm
	form, err = admin.GetBaseConfig(readCtx, recordID)
	if err != nil {
		t.Fatal(err)
	}
	text := form.GetValue().GetText()
	defaultInstructions := runtimeconfig.DefaultAiAssistantConfig().GetAssistantInstructions()
	if !strings.Contains(text, strconv.Quote(defaultInstructions)) {
		t.Fatal("缺少行为指令的存量配置应回填默认指令")
	}
	if strings.Contains(text, "welcome_description") || !strings.Contains(text, "开始问数") || !strings.Contains(text, "输入楼栋名称") {
		t.Fatalf("助手配置未正确移除废弃说明：%s", text)
	}
	form.Value.Text = `{"assistant_name":"能源助手","welcome_message":"开始问数","input_placeholder":"输入楼栋名称","assistant_instructions":"只使用已授权的数据。","assistant_icon_url":"` + iconURL + `"}`
	if err = admin.UpdateBaseConfig(writeCtx, form); err != nil {
		t.Fatal(err)
	}
	page, err = admin.PageBaseConfig(authCtx, &adminv1.PageBaseConfigRequest{
		Key: new(runtimeconfig.AiAssistantConfigKey), PageNum: 1, PageSize: 100,
	})
	if err != nil || len(page.GetBaseConfigs()) != 1 || page.GetBaseConfigs()[0].GetValue() != "" {
		t.Fatal("通用列表不应返回已经填写的助手表单内容")
	}
	form, err = admin.GetBaseConfig(readCtx, recordID)
	if err != nil {
		t.Fatal(err)
	}
	text = form.GetValue().GetText()
	if !strings.Contains(text, "能源助手") || !strings.Contains(text, iconURL) ||
		!strings.Contains(text, "开始问数") || !strings.Contains(text, "输入楼栋名称") {
		t.Fatalf("通用详情未读取到已保存助手配置：%v", form)
	}
	form.Value.Text = `{"assistant_name":"问数助手","input_placeholder":"请输入月份","assistant_instructions":"按权限读取数据。","assistant_icon_url":"` + iconURL + `"}`
	if err = admin.UpdateBaseConfig(writeCtx, form); err != nil {
		t.Fatal(err)
	}
	saved := new(runtimeconfig.AiAssistantConfig)
	err = runtimeconfig.LoadJSON(cache, runtimeconfig.AiAssistantConfigKey, saved)
	if err != nil || saved.GetAssistantName() != "问数助手" || saved.GetWelcomeMessage() != "" ||
		saved.GetInputPlaceholder() != "请输入月份" ||
		saved.GetAssistantInstructions() != "按权限读取数据。" || saved.GetAssistantIconUrl() != iconURL {
		t.Fatalf("运行配置缓存未读取到通用表单保存值：%v，错误 %v", saved, err)
	}

	public := basebiz.NewConfigCase(baseCase, configRepo, i18nRepo, nil, languageRepo, nil, nil)
	for _, site := range []basev1.BaseConfigSite{basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN, basev1.BaseConfigSite_BASE_CONFIG_SITE_APP} {
		var result *basev1.GetConfigResponse
		result, err = public.GetConfig(t.Context(), &basev1.GetConfigRequest{Site: site})
		if err != nil {
			t.Fatal(err)
		}
		values := make(map[string]string)
		for _, item := range result.GetConfigs() {
			values[item.GetKey()] = item.GetValue()
			if item.GetKey() == runtimeconfig.AiAssistantConfigKey || strings.Contains(item.GetValue(), "按权限读取数据。") {
				t.Fatalf("站点 %d 下发了助手私有配置", site)
			}
		}
		for key, want := range map[string]string{
			"aiAssistantName": "问数助手", "aiAssistantIconUrl": iconURL, "aiAssistantWelcomeMessage": "",
			"aiAssistantInputPlaceholder": "请输入月份",
		} {
			got, found := values[key]
			if site == basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN && (!found || got != want) ||
				site == basev1.BaseConfigSite_BASE_CONFIG_SITE_APP && found {
				t.Errorf("站点 %d 返回的助手配置 %s 不符合预期，存在 %t，值 %q", site, key, found, got)
			}
		}
	}

	form.Value.Text = `{"assistant_name":"问数助手","welcome_message":"","input_placeholder":"请输入月份","assistant_instructions":""}`
	if err = admin.UpdateBaseConfig(writeCtx, form); err != nil {
		t.Fatal(err)
	}
	if err = runtimeconfig.LoadJSON(cache, runtimeconfig.AiAssistantConfigKey, saved); err != nil {
		t.Fatal(err)
	}
	if saved.GetAssistantInstructions() != defaultInstructions || saved.GetWelcomeMessage() != "" || saved.GetInputPlaceholder() != "请输入月份" {
		t.Fatal("清空行为指令应只恢复通用指令，不应改变展示配置")
	}
	form, err = admin.GetBaseConfig(readCtx, recordID)
	if err != nil || !strings.Contains(form.GetValue().GetText(), strconv.Quote(defaultInstructions)) {
		t.Fatalf("编辑表单没有回填恢复后的默认指令：%v", err)
	}

	other := &authdata.UserTokenPayload{TenantId: 2, TenantCode: "other", UserId: 2, RoleCode: coreconst.BASE_ROLE_CODE_ADMIN}
	otherCtx := engine.ContextWithAuthClaims(t.Context(), other.MakeAuthClaims())
	if _, err = admin.GetBaseConfig(otherCtx, recordID); kratoserrors.Code(err) != 403 {
		t.Fatalf("其他租户应无权读取助手配置，错误 %v", err)
	}
	if err = admin.UpdateBaseConfig(authCtx, form); kratoserrors.Code(err) != 403 {
		t.Fatalf("非配置接口的调用应无权保存助手配置，错误 %v", err)
	}
}

// assistantConfigTransport 为配置权限测试提供真实操作名。
type assistantConfigTransport struct {
	transport.Transporter
	operation string
}

// Operation 返回调用的配置接口操作名。
func (tr assistantConfigTransport) Operation() string { return tr.operation }

// TestAiAssistantConfigValidation 验证助手文案长度、空白、上传路径和图标限制。
func TestAiAssistantConfigValidation(t *testing.T) {
	for _, test := range []struct {
		value string
		valid bool
	}{
		{value: `{}`, valid: true},
		{value: `{"assistant_name":"能源助手","assistant_icon_url":"/data/ai-assistant-icon/images/2026/12/31/123.png"}`, valid: true},
		{value: `{"assistant_name":"　 "}`},
		{value: `{"assistant_name":"` + strings.Repeat("能", 33) + `"}`},
		{value: `{"welcome_description":"旧说明"}`},
		{value: `{"welcome_message":"` + strings.Repeat("问", 100) + `","input_placeholder":"` + strings.Repeat("答", 100) + `"}`, valid: true},
		{value: `{"welcome_message":"` + strings.Repeat("问", 101) + `"}`},
		{value: `{"input_placeholder":"` + strings.Repeat("答", 101) + `"}`},
		{value: `{"assistant_icon_url":"https://example.invalid/icon.png"}`},
		{value: `{"assistant_icon_url":"/data/config/images/2026/12/31/123.png"}`},
	} {
		err := runtimeconfig.ValidateJSON(runtimeconfig.AiAssistantConfigKey, test.value)
		if (err == nil) != test.valid {
			t.Errorf("表单 %s 校验结果：%v", test.value, err)
		}
	}
	var pngIcon, jpegIcon, oversized bytes.Buffer
	pixel := image.NewRGBA(image.Rect(0, 0, 1, 1))
	err := png.Encode(&pngIcon, pixel)
	if err != nil {
		t.Fatal(err)
	}
	if err = jpeg.Encode(&jpegIcon, pixel, nil); err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(&oversized, image.NewRGBA(image.Rect(0, 0, 2049, 1))); err != nil {
		t.Fatal(err)
	}
	var webp, animatedWebP []byte
	webp, err = base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAdQsUo0qP+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	animatedWebP, err = base64.StdEncoding.DecodeString("UklGRogAAABXRUJQVlA4WAoAAAACAAAAAAAAAAAAQU5JTQYAAAAAAAAAAABBTk1GKgAAAAAAAAAAAAAAAAAAAHgAAAJWUDhMEQAAAC8AAAAAB1CxSjSo/4GI6H8AAEFOTUYqAAAAAAAAAAAAAAAAAAAAeAAAAFZQOEwRAAAALwAAAAAHUPP+N73/gYjofwAA")
	if err != nil {
		t.Fatal(err)
	}
	content := pngIcon.Bytes()
	animated := append(append(append([]byte(nil), content[:33]...), []byte{0, 0, 0, 0, 'a', 'c', 'T', 'L', 0, 0, 0, 0}...), content[33:]...)
	for _, test := range []struct {
		name, mime string
		content    []byte
		valid      bool
	}{
		{name: "静态 PNG", mime: "image/png", content: content, valid: true},
		{name: "静态 JPEG", mime: "image/jpeg", content: jpegIcon.Bytes(), valid: true},
		{name: "静态 WebP", mime: "image/webp", content: webp, valid: true},
		{name: "缺少 PNG 结尾", mime: "image/png", content: content[:len(content)-12]},
		{name: "仅有 JPEG 签名", mime: "image/jpeg", content: jpegIcon.Bytes()[:3]},
		{name: "截断 WebP", mime: "image/webp", content: webp[:24]},
		{name: "包含 PNG 动画块", mime: "image/png", content: animated},
		{name: "动态 WebP", mime: "image/webp", content: animatedWebP},
		{name: "PNG 宽度超限", mime: "image/png", content: oversized.Bytes()},
	} {
		err = validateAiAssistantIconContent(test.mime, test.content)
		if (err == nil) != test.valid {
			t.Errorf("%s：校验结果 %v，期望合法 %t", test.name, err, test.valid)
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
