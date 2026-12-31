package biz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth/authn/engine"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	"github.com/liujitcn/kratos-kit/cache"
	"github.com/liujitcn/kratos-kit/database/gorm"

	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/ai"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/sessionregistry"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/username"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"

	"github.com/go-kratos/kratos/v3/log"
	"google.golang.org/protobuf/proto"

	"github.com/liujitcn/gorm-kit/repository"
)

// ConfigCase 处理基础配置查询业务。
type ConfigCase struct {
	*biz.BaseCase
	*data.BaseConfigRepository
	i18nRepo       *data.BaseI18NRepository
	i18nCustomRepo *data.BaseI18NCustomRepository
	languageRepo   *data.BaseLanguageRepository
	tenantRepo     *data.BaseTenantRepository
	translator     *ai.ModelTranslator
}

// NewConfigCase 创建配置业务实例。
func NewConfigCase(baseCase *biz.BaseCase, baseConfigRepo *data.BaseConfigRepository, i18nRepo *data.BaseI18NRepository, i18nCustomRepo *data.BaseI18NCustomRepository, languageRepo *data.BaseLanguageRepository, tenantRepo *data.BaseTenantRepository, translator *ai.ModelTranslator) *ConfigCase {
	return &ConfigCase{
		BaseCase:             baseCase,
		BaseConfigRepository: baseConfigRepo,
		i18nRepo:             i18nRepo,
		i18nCustomRepo:       i18nCustomRepo,
		languageRepo:         languageRepo,
		tenantRepo:           tenantRepo,
		translator:           translator,
	}
}

// OauthAutoRegisterEnabled 返回移动端微信自动注册配置。
func (c *ConfigCase) OauthAutoRegisterEnabled(ctx context.Context) (bool, error) {
	config, err := c.GetConfig(ctx, &basev1.GetConfigRequest{Site: basev1.BaseConfigSite_BASE_CONFIG_SITE_APP})
	if err != nil {
		return false, errorsx.Internal("读取微信登录配置失败").WithCause(err)
	}
	for _, item := range config.GetConfigs() {
		if item.GetKey() == _const.BASE_CONFIG_KEY_OAUTH_AUTO_REGISTER {
			return strings.EqualFold(item.GetValue(), "true"), nil
		}
	}
	return false, nil
}

// ValidateProfileUserName 根据系统保留用户名配置校验移动端个人资料的用户名。
func (c *ConfigCase) ValidateProfileUserName(ctx context.Context, name string) error {
	if strings.TrimSpace(name) != name {
		return errorsx.InvalidArgument("用户账号不能包含首尾空格")
	}
	query := c.Query(ctx).BaseConfig
	config, err := c.Find(ctx, repository.Where(query.Site.Eq(_const.BASE_CONFIG_SITE_SYSTEM),
		query.Key.Eq(runtimeconfig.SecurityIdentityKey), query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)))
	if err != nil {
		return errorsx.Internal("读取系统保留用户名配置失败").WithCause(err)
	}
	var reserved string
	reserved, err = username.ReservedList(config.Value)
	if err != nil {
		return err
	}
	return username.Validate(name, reserved)
}

// GetConfig 仅查询指定站点的启用运行时配置，管理端和移动端的协议正文独立下发。
func (c *ConfigCase) GetConfig(ctx context.Context, req *basev1.GetConfigRequest) (*basev1.GetConfigResponse, error) {
	translatorEnabled, err := c.translatorEnabled(ctx)
	if err != nil {
		return nil, err
	}
	site := int32(req.GetSite())
	var configs []*basev1.ConfigItem
	configs, err = c.loadRuntimeConfig(ctx, site)
	if err != nil {
		return nil, err
	}
	var localized []*basev1.ConfigItem
	localized, err = c.localizeRuntimeConfigValues(ctx, c.appendRuntimeConfig(configs, site, translatorEnabled))
	if err != nil {
		return nil, err
	}
	return &basev1.GetConfigResponse{Configs: localized}, nil
}

// loadRuntimeConfig 读取站点原文快照，缓存未命中时回查当前启用配置。
func (c *ConfigCase) loadRuntimeConfig(ctx context.Context, site int32) ([]*basev1.ConfigItem, error) {
	cached, err := c.Cache.Get(_const.BaseConfigCacheKey(site))
	if err == nil {
		var configs []*basev1.ConfigItem
		err = json.Unmarshal([]byte(cached), &configs)
		if err == nil && runtimeConfigIDsPresent(configs) {
			return configs, nil
		}
	}

	query := c.Query(ctx).BaseConfig
	opts := []repository.QueryOption{
		repository.Where(query.Site.Eq(site)),
		repository.Where(query.Type.Neq(int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM))),
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
		repository.Order(query.ID.Asc()),
	}
	var list []*models.BaseConfig
	list, err = c.List(ctx, opts...)
	if err != nil {
		return nil, err
	}
	configs := make([]*basev1.ConfigItem, 0, len(list))
	for _, item := range list {
		configs = append(configs, &basev1.ConfigItem{
			Id:    item.ID,
			Key:   item.Key,
			Value: item.Value,
		})
	}
	var payload []byte
	payload, err = json.Marshal(configs)
	if err != nil {
		log.Error(fmt.Sprintf("MarshalBaseConfigCache %v", err))
		return configs, nil
	}
	err = c.Cache.Set(_const.BaseConfigCacheKey(site), string(payload), _const.BASE_CONFIG_CACHE_EXPIRE)
	if err != nil {
		log.Error(fmt.Sprintf("SetBaseConfigCache %v", err))
	}
	return configs, nil
}

// ConfirmAgreement 核对已验证的会话用途和协议版本后，保存对应终端的确认记录。
func (c *ConfigCase) ConfirmAgreement(ctx context.Context, req *basev1.ConfirmAgreementRequest) error {
	version := req.GetAgreementVersion()
	var err error
	switch req.GetSite() {
	case basev1.BaseConfigSite_BASE_CONFIG_SITE_ADMIN:
		sessionID := sessionregistry.AdminSessionID(ctx)
		if sessionID == "" {
			return errorsx.PermissionDenied("仅管理端会话可以确认管理端协议")
		}
		if version == "" || sessionregistry.ValidatedAdminAgreement(ctx) != version {
			return sessionregistry.AdminAgreementRequired()
		}
		err = sessionregistry.SaveAdminAgreement(c.Cache, sessionID, version)
	case basev1.BaseConfigSite_BASE_CONFIG_SITE_APP:
		sessionID := sessionregistry.WechatSessionID(ctx)
		if sessionID == "" {
			return errorsx.PermissionDenied("仅微信小程序会话可以确认移动端协议")
		}
		if version == "" || sessionregistry.ValidatedAgreement(ctx, true) != version {
			return errorsx.InvalidArgument("协议内容已更新，请刷新并重新确认")
		}
		err = sessionregistry.ConfirmWechatAgreement(c.Cache, sessionID, version)
	default:
		return errorsx.InvalidArgument("终端类型必须为管理端或移动端")
	}
	if err != nil {
		return errorsx.Internal("保存协议确认失败").WithCause(err)
	}
	return nil
}

// CheckAdminAgreement 校验管理端会话已确认当前协议。
func (c *ConfigCase) CheckAdminAgreement(ctx context.Context, sessionID string) error {
	return c.checkAgreement(ctx, sessionID, _const.BASE_CONFIG_SITE_ADMIN, sessionregistry.AdminAgreementVersion)
}

// CheckWechatAgreement 校验微信会话已确认当前移动端协议。
func (c *ConfigCase) CheckWechatAgreement(ctx context.Context, sessionID string) error {
	return c.checkAgreement(ctx, sessionID, _const.BASE_CONFIG_SITE_APP, sessionregistry.WechatAgreementVersion)
}

// checkAgreement 核对站点有效正文的版本与当前会话的确认记录。
func (c *ConfigCase) checkAgreement(ctx context.Context, sessionID string, site int32, readAccepted func(cache.Cache, string) (string, error)) error {
	configs, err := c.loadRuntimeConfig(ctx, site)
	if err != nil {
		return errorsx.Internal("读取协议版本失败").WithCause(err)
	}
	current := agreementVersion(configs)
	if current == "" {
		return errorsx.Conflict("协议正文尚未配置").WithMetadata(map[string]string{sessionregistry.AgreementConfigurationMissing: "true"})
	}
	var accepted string
	accepted, err = readAccepted(c.Cache, sessionID)
	if err != nil {
		return errorsx.Internal("读取协议确认失败").WithCause(err)
	}
	if accepted != current {
		if site == _const.BASE_CONFIG_SITE_ADMIN {
			return sessionregistry.AdminAgreementRequired()
		}
		return errorsx.Conflict("协议内容已更新，请刷新并重新确认").WithMetadata(map[string]string{"agreement_confirmation_required": "true"})
	}
	return nil
}

// translatorEnabled 判断是否存在可用翻译器：优先翻译模型，未配置时回退配置文件翻译器。
func (c *ConfigCase) translatorEnabled(ctx context.Context) (bool, error) {
	if c.translator != nil {
		available, err := c.translator.Available(ctx)
		if err != nil {
			return false, err
		}
		if available {
			return true, nil
		}
	}
	return c.Translator != nil, nil
}

// GetI18nCustom 查询当前租户指定站点的启用文案，按语言和键从默认租户补齐缺失项。
func (c *ConfigCase) GetI18nCustom(ctx context.Context, req *basev1.GetI18nCustomRequest) (*basev1.GetI18nCustomResponse, error) {
	authInfo, err := c.GetAuthInfo(ctx)
	if err != nil {
		return nil, err
	}
	site := int32(req.GetSite())
	var rows []*models.BaseI18NCustom
	rows, err = c.listI18nCustom(ctx, site, authInfo.TenantId)
	if err != nil {
		return nil, err
	}
	if authInfo.TenantCode != gorm.DefaultTenantCode {
		var fallbackRows []*models.BaseI18NCustom
		fallbackRows, err = c.listDefaultI18nCustom(ctx, site)
		if err != nil {
			return nil, err
		}
		rows = mergeI18nCustomRows(rows, fallbackRows)
	}
	items := make([]*basev1.I18nCustomItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, &basev1.I18nCustomItem{Locale: row.Locale, Key: row.Key, Value: row.Value})
	}
	return &basev1.GetI18nCustomResponse{Items: items}, nil
}

// listI18nCustom 仅读取指定租户和站点已启用的语言、键及文案。
func (c *ConfigCase) listI18nCustom(ctx context.Context, site int32, tenantID int64) ([]*models.BaseI18NCustom, error) {
	query := c.i18nCustomRepo.Query(ctx).BaseI18NCustom
	opts := []repository.QueryOption{
		repository.Select(query.Locale, query.Key, query.Value),
		repository.Where(query.TenantID.Eq(tenantID), query.Site.Eq(site), query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
		repository.Order(query.Locale.Asc(), query.ID.Asc()),
	}
	return c.i18nCustomRepo.List(ctx, opts...)
}

// listDefaultI18nCustom 按固定编码定位默认租户，将回退查询限定在该租户内。
func (c *ConfigCase) listDefaultI18nCustom(ctx context.Context, site int32) ([]*models.BaseI18NCustom, error) {
	lookup := &authdata.UserTokenPayload{DataScope: gorm.DataScopeAll}
	lookupCtx := engine.ContextWithAuthClaims(ctx, lookup.MakeAuthClaims())
	query := c.tenantRepo.Query(lookupCtx).BaseTenant
	opts := []repository.QueryOption{
		repository.Select(query.ID),
		repository.Where(query.Code.Eq(gorm.DefaultTenantCode)),
	}
	tenants, err := c.tenantRepo.List(lookupCtx, opts...)
	if err != nil {
		return nil, err
	}
	if len(tenants) == 0 {
		return nil, nil
	}
	// 只携带查到的租户 ID，避免默认租户编码附带的跨租户访问能力。
	reader := &authdata.UserTokenPayload{TenantId: tenants[0].ID}
	return c.listI18nCustom(engine.ContextWithAuthClaims(ctx, reader.MakeAuthClaims()), site, reader.TenantId)
}

// mergeI18nCustomRows 将默认租户覆盖项补充到当前租户结果中，当前租户已有同语言同键项时保持不变。
func mergeI18nCustomRows(rows []*models.BaseI18NCustom, fallbackRows []*models.BaseI18NCustom) []*models.BaseI18NCustom {
	existing := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		existing[row.Locale+"\x00"+row.Key] = struct{}{}
	}
	for _, row := range fallbackRows {
		if _, ok := existing[row.Locale+"\x00"+row.Key]; ok {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

// localizeRuntimeConfigValues 将当前语言已有的文本配置值覆盖到运行时结果。
func (c *ConfigCase) localizeRuntimeConfigValues(ctx context.Context, configs []*basev1.ConfigItem) ([]*basev1.ConfigItem, error) {
	localeValue := biz.LocaleFromContext(ctx)
	if len(configs) == 0 {
		return configs, nil
	}
	var err error
	var primaryLocale string
	primaryLocale, err = c.primaryLocale(ctx)
	if err != nil {
		return nil, err
	}
	if localeValue == primaryLocale {
		return configs, nil
	}
	configIDs := make([]int64, 0, len(configs))
	for _, item := range configs {
		if item.GetId() > 0 {
			configIDs = append(configIDs, item.GetId())
		}
	}
	if len(configIDs) == 0 {
		return configs, nil
	}
	query := c.i18nRepo.Query(ctx).BaseI18N
	rows, err := c.i18nRepo.List(ctx, repository.Where(query.TargetKey.Eq(_const.I18N_TARGET_KEY_BASE_CONFIG_VALUE)), repository.Where(query.TargetID.In(configIDs...)), repository.Where(query.Locale.Eq(localeValue)))
	if err != nil {
		return nil, err
	}
	values := make(map[int64]string, len(rows))
	for _, row := range rows {
		values[row.TargetID] = row.Name
	}
	localized := make([]*basev1.ConfigItem, 0, len(configs))
	for _, item := range configs {
		copyItem := proto.Clone(item).(*basev1.ConfigItem)
		if translated := values[item.GetId()]; translated != "" {
			copyItem.Value = translated
		}
		localized = append(localized, copyItem)
	}
	return localized, nil
}

// primaryLocale 查询当前启用的主语言代码。
func (c *ConfigCase) primaryLocale(ctx context.Context) (string, error) {
	query := c.languageRepo.Query(ctx).BaseLanguage
	opts := []repository.QueryOption{
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
		repository.Where(query.IsPrimary.Is(true)),
		repository.Order(query.Sort.Asc()),
		repository.Order(query.ID.Asc()),
	}
	rows, err := c.languageRepo.List(ctx, opts...)
	if err != nil {
		return "", err
	}
	if len(rows) > 0 {
		return rows[0].LanguageCode, nil
	}
	rows, err = c.languageRepo.List(ctx,
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
		repository.Order(query.Sort.Asc()),
		repository.Order(query.ID.Asc()),
	)
	if err != nil {
		return "", err
	}
	if len(rows) > 0 {
		return rows[0].LanguageCode, nil
	}
	return "", nil
}

// runtimeConfigIDsPresent 判断缓存是否包含翻译所需的主键，停用协议不影响缓存有效性。
func runtimeConfigIDsPresent(configs []*basev1.ConfigItem) bool {
	for _, item := range configs {
		if item.GetId() == 0 {
			return false
		}
	}
	return true
}

// appendRuntimeConfig 附加宿主版本、原始协议摘要和管理端可展示的助手配置。
func (c *ConfigCase) appendRuntimeConfig(configs []*basev1.ConfigItem, site int32, enabled bool) []*basev1.ConfigItem {
	result := make([]*basev1.ConfigItem, 0, len(configs)+7)
	seen := make(map[string]bool)
	for _, item := range configs {
		switch item.GetKey() {
		case "aiAssistantName", "aiAssistantWelcomeMessage", "aiAssistantInputPlaceholder", "aiAssistantIconUrl":
			// 这些键只能来自已保存表单的展示投影。
			continue
		}
		if item.GetKey() == _const.I18N_DRAFT_CONFIG_KEY || item.GetKey() == "version" || item.GetKey() == "agreementVersion" || seen[item.GetKey()] {
			continue
		}
		seen[item.GetKey()] = true
		result = append(result, item)
	}
	var version string
	if c.Context != nil {
		version = c.GetAppInfo().GetVersion()
	}
	result = append(result,
		&basev1.ConfigItem{Key: _const.I18N_DRAFT_CONFIG_KEY, Value: strconv.FormatBool(enabled)},
		&basev1.ConfigItem{Key: "version", Value: version},
		&basev1.ConfigItem{Key: "agreementVersion", Value: agreementVersion(result)},
	)
	if site == _const.BASE_CONFIG_SITE_ADMIN {
		config := new(runtimeconfig.AiAssistantConfig)
		if err := runtimeconfig.LoadJSON(c.Cache, runtimeconfig.AiAssistantConfigKey, config); err == nil {
			result = append(result,
				&basev1.ConfigItem{Key: "aiAssistantName", Value: config.GetAssistantName()},
				&basev1.ConfigItem{Key: "aiAssistantWelcomeMessage", Value: config.GetWelcomeMessage()},
				&basev1.ConfigItem{Key: "aiAssistantInputPlaceholder", Value: config.GetInputPlaceholder()},
				&basev1.ConfigItem{Key: "aiAssistantIconUrl", Value: config.GetAssistantIconUrl()},
			)
		}
	}
	return result
}

// agreementVersion 用两份有效原文计算站点协议摘要，正文缺失时没有可确认版本。
func agreementVersion(configs []*basev1.ConfigItem) string {
	var privacy, service *basev1.ConfigItem
	for _, item := range configs {
		switch item.GetKey() {
		case _const.BASE_CONFIG_KEY_PRIVACY_PROTOCOL:
			if privacy == nil {
				privacy = item
			}
		case _const.BASE_CONFIG_KEY_SERVICE_PROTOCOL:
			if service == nil {
				service = item
			}
		}
	}
	if strings.TrimSpace(privacy.GetValue()) == "" || strings.TrimSpace(service.GetValue()) == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(privacy.GetValue() + "\x00" + service.GetValue()))
	return hex.EncodeToString(digest[:])
}
