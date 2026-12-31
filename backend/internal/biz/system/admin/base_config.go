package biz

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // 注册助手图标的 JPEG 解码器。
	_ "image/png"  // 注册助手图标的 PNG 解码器。
	"io"
	"net/http"
	"strings"
	"sync"

	_const "github.com/liujitcn/kratos-admin/backend/internal/const"

	"github.com/go-kratos/kratos/v3/transport"
	"github.com/liujitcn/kratos-admin/backend/adapter/kit"
	basev1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/base/v1"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/biz/base/runtimeconfig"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	commonv1 "github.com/liujitcn/kratos-core/api/gen/go/common/v1"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"

	"buf.build/go/protovalidate"
	"github.com/liujitcn/go-utils/mapper"
	_string "github.com/liujitcn/go-utils/string"
	"github.com/liujitcn/gorm-kit/repository"
	authdata "github.com/liujitcn/kratos-kit/auth/data"
	kitgorm "github.com/liujitcn/kratos-kit/database/gorm"
	"golang.org/x/image/riff"
	_ "golang.org/x/image/webp" // 注册助手图标的 WebP 解码器。
	"google.golang.org/protobuf/encoding/protojson"
	"gorm.io/gen/field"
	"gorm.io/gorm"
)

// BaseConfigCase 配置业务实例
type BaseConfigCase struct {
	*biz.BaseCase
	*data.BaseConfigRepository
	tx             data.Transaction
	baseFileRepo   *data.BaseFileRepository
	baseI18nCase   *BaseI18nCase
	secretFields   *kit.SecretFieldRuntime
	formMapper     *mapper.CopierMapper[adminv1.BaseConfigForm, models.BaseConfig]
	mapper         *mapper.CopierMapper[adminv1.BaseConfig, models.BaseConfig]
	reloadSecurity func() error
	refreshMu      sync.Mutex
}

// NewBaseConfigCase 创建配置业务实例
func NewBaseConfigCase(baseCase *biz.BaseCase, tx data.Transaction, baseConfigRepo *data.BaseConfigRepository, baseFileRepo *data.BaseFileRepository, baseI18nCase *BaseI18nCase, secretFields *kit.SecretFieldRuntime) *BaseConfigCase {
	return &BaseConfigCase{
		BaseCase:             baseCase,
		tx:                   tx,
		BaseConfigRepository: baseConfigRepo,
		baseFileRepo:         baseFileRepo,
		baseI18nCase:         baseI18nCase,
		secretFields:         secretFields,
		formMapper:           mapper.NewCopierMapper[adminv1.BaseConfigForm, models.BaseConfig](),
		mapper:               mapper.NewCopierMapper[adminv1.BaseConfig, models.BaseConfig](),
	}
}

// SetSecurityConfigReloader 设置安全运行配置重载回调，由模块装配层注入。
func (c *BaseConfigCase) SetSecurityConfigReloader(reloader func() error) {
	c.reloadSecurity = reloader
}

// refreshAfterWrite 刷新站点缓存并在需要时重载安全运行配置。
func (c *BaseConfigCase) refreshAfterWrite(ctx context.Context, sites ...int32) error {
	// 同一进程按顺序刷新缓存并发布快照，防止并发刷新用旧快照覆盖新配置。
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	seen := make(map[int32]struct{}, len(sites))
	for _, site := range sites {
		if _, ok := seen[site]; ok {
			continue
		}
		seen[site] = struct{}{}
		if err := c.refreshBaseConfigSite(ctx, site); err != nil {
			return err
		}
	}
	if _, ok := seen[_const.BASE_CONFIG_SITE_SYSTEM]; ok && c.reloadSecurity != nil {
		if err := c.reloadSecurity(); err != nil {
			return fmt.Errorf("重载安全运行配置失败: %w", err)
		}
	}
	return nil
}

// RefreshBaseConfig 刷新配置缓存
func (c *BaseConfigCase) RefreshBaseConfig(ctx context.Context) error {
	sites := []int32{
		_const.BASE_CONFIG_SITE_SYSTEM,
		_const.BASE_CONFIG_SITE_ADMIN,
		_const.BASE_CONFIG_SITE_APP,
	}
	return c.refreshAfterWrite(ctx, sites...)
}

// PageBaseConfig 分页查询配置并隐藏表单值和敏感配置值。
func (c *BaseConfigCase) PageBaseConfig(ctx context.Context, req *adminv1.PageBaseConfigRequest) (*adminv1.PageBaseConfigResponse, error) {
	query := c.Query(ctx).BaseConfig
	opts := make([]repository.QueryOption, 0, 6)
	opts = append(opts, repository.Order(query.CreatedAt.Desc()))
	if req.Site != nil {
		opts = append(opts, repository.Where(query.Site.Eq(int32(req.GetSite()))))
	}
	var err error
	// 传入名称关键字时，按配置名称模糊匹配。
	if req.GetName() != "" {
		var targetIds []int64
		targetIds, err = c.baseI18nCase.GetTargetIdsByName(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_NAME, req.GetName())
		if err != nil {
			return nil, err
		}
		nameCondition := query.Name.Like("%" + req.GetName() + "%")
		if len(targetIds) > 0 {
			opts = append(opts, repository.Where(field.Or(nameCondition, query.ID.In(targetIds...))))
		} else {
			opts = append(opts, repository.Where(nameCondition))
		}
	}
	if req.Type != nil {
		opts = append(opts, repository.Where(query.Type.Eq(int32(req.GetType()))))
	}
	// 传入键关键字时，按配置键模糊匹配。
	if req.GetKey() != "" {
		opts = append(opts, repository.Where(query.Key.Like("%"+req.GetKey()+"%")))
	}
	if req.Status != nil {
		opts = append(opts, repository.Where(query.Status.Eq(int32(req.GetStatus()))))
	}

	var list []*models.BaseConfig
	var total int64
	list, total, err = c.Page(ctx, req.GetPageNum(), req.GetPageSize(), opts...)
	if err != nil {
		return nil, err
	}

	resList := make([]*adminv1.BaseConfig, 0, len(list))
	targetIds := make([]int64, 0, len(list))
	for _, item := range list {
		targetIds = append(targetIds, item.ID)
	}
	var i18ns map[int64][]*adminv1.BaseI18n
	i18ns, err = c.baseI18nCase.GetBaseI18nMapByTargetKey(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_NAME, targetIds)
	if err != nil {
		return nil, err
	}
	for _, item := range list {
		baseConfig := c.mapper.ToDTO(item)
		// Mapper 会复制值，列表必须显式清除表单和敏感配置内容。
		if item.Type == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) || kit.IsSecretConfigKey(item.Key) {
			baseConfig.Value = ""
		}
		baseConfig.I18ns = i18ns[item.ID]
		resList = append(resList, baseConfig)
	}

	return &adminv1.PageBaseConfigResponse{
		BaseConfigs: resList,
		Total:       int32(total),
	}, nil
}

// GetBaseConfig 根据主键查询配置，表单仅返回仍在使用的配置项。
func (c *BaseConfigCase) GetBaseConfig(ctx context.Context, id int64) (*adminv1.BaseConfigForm, error) {
	baseConfig, err := c.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if baseConfig.Key == runtimeconfig.AiAssistantConfigKey {
		if err = c.checkAiAssistantConfigAccess(ctx); err != nil {
			return nil, err
		}
	}
	res := c.formMapper.ToDTO(baseConfig)
	res.Value = &commonv1.SecretCrypto{}
	// 敏感配置不回显明文；表单配置回脱敏 JSON；其余配置回明文供编辑。
	if baseConfig.Type == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) {
		var value string
		value, err = storedFormConfigValue(baseConfig)
		if err != nil {
			return nil, errorsx.Internal("查询系统配置失败").WithCause(err)
		}
		res.Value.Text, err = runtimeconfig.RedactJSON(baseConfig.Key, value)
		if err != nil {
			return nil, errorsx.Internal("脱敏系统配置失败").WithCause(err)
		}
	} else if !kit.IsSecretConfigKey(baseConfig.Key) {
		res.Value.Text = baseConfig.Value
	}
	var nameI18ns, valueI18ns map[int64][]*adminv1.BaseI18n
	nameI18ns, err = c.baseI18nCase.GetBaseI18nMapByTargetKey(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_NAME, []int64{id})
	if err != nil {
		return nil, err
	}
	if isTranslatableConfigType(baseConfig.Type) {
		valueI18ns, err = c.baseI18nCase.GetBaseI18nMapByTargetKey(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_VALUE, []int64{id})
		if err != nil {
			return nil, err
		}
	}
	res.NameI18ns = nameI18ns[id]
	res.ValueI18ns = valueI18ns[id]
	return res, nil
}

// checkAiAssistantConfigAccess 限制平台级助手配置只能由平台管理员查看和修改。
func (c *BaseConfigCase) checkAiAssistantConfigAccess(ctx context.Context) error {
	identity, err := c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	if identity.TenantCode != kitgorm.DefaultTenantCode ||
		(identity.RoleCode != coreconst.BASE_ROLE_CODE_SUPER && identity.RoleCode != coreconst.BASE_ROLE_CODE_ADMIN) {
		return errorsx.PermissionDenied("仅平台管理员可管理 AI 助手配置")
	}
	// 通用配置也可被代理工具加载，助手行为设置仅允许通过配置接口维护。
	if request, ok := transport.FromServerContext(ctx); ok {
		switch request.Operation() {
		case adminv1.OperationBaseConfigServiceGetBaseConfig, adminv1.OperationBaseConfigServiceUpdateBaseConfig:
			return nil
		}
	}
	return errorsx.PermissionDenied("请通过 AI 助手配置或系统配置页面操作")
}

// GetConfigValue 读取启用状态的系统配置值并解密为明文，仅供服务端消费使用。
func (c *BaseConfigCase) GetConfigValue(ctx context.Context, site int32, key string) (string, error) {
	query := c.Query(ctx).BaseConfig
	list, err := c.List(ctx,
		repository.Where(query.Site.Eq(site)),
		repository.Where(query.Key.Eq(key)),
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
	)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "", nil
	}
	return c.secretFields.DecryptConfigValue(list[0].Value)
}

// SetConfigValue 更新服务端消费的系统配置值并保护必需的协议正文。
func (c *BaseConfigCase) SetConfigValue(ctx context.Context, site int32, key, value string) error {
	if isRequiredProtocol(site, key) && strings.TrimSpace(value) == "" {
		return requiredProtocolError()
	}
	var err error
	if runtimeconfig.IsSupportedKey(key) {
		value, err = runtimeconfig.CanonicalJSON(key, value)
		if err != nil {
			return err
		}
	}
	query := c.Query(ctx).BaseConfig
	var list []*models.BaseConfig
	list, err = c.List(ctx,
		repository.Where(query.Site.Eq(site)),
		repository.Where(query.Key.Eq(key)),
	)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return fmt.Errorf("系统配置不存在: %s", key)
	}
	err = c.UpdateByID(ctx, &models.BaseConfig{ID: list[0].ID, Value: value})
	if err != nil {
		return err
	}
	return c.refreshAfterWrite(ctx, site)
}

// CreateBaseConfig 创建配置并校验协议和表单配置的值域。
func (c *BaseConfigCase) CreateBaseConfig(ctx context.Context, req *adminv1.BaseConfigForm) error {
	entity := c.formMapper.ToEntity(req)
	if entity.Key == runtimeconfig.AiAssistantConfigKey {
		return errorsx.InvalidArgument("AI 助手配置由系统初始化，请编辑已有配置")
	}
	entity.Value = req.GetValue().GetText()
	if entity.Value == "" {
		return errorsx.InvalidArgument("配置值不能为空")
	}
	if err := validateRequiredProtocol(entity, nil); err != nil {
		return err
	}
	if err := validateFormConfig(entity, nil); err != nil {
		return err
	}
	if err := validateBaseConfigValue(entity); err != nil {
		return err
	}
	// 主记录与翻译写入同一事务，失败时不产生半成品；缓存刷新在事务提交后执行。
	err := c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err := c.Create(txCtx, entity); err != nil {
			// 命中配置键唯一索引冲突时，返回稳定的业务冲突错误。
			if errorsx.IsDuplicateKey(err) {
				return errorsx.UniqueConflict("同一位置的配置键重复", "base_config", "site,key", "unique_base_config").WithCause(err)
			}
			return err
		}
		return c.saveBaseI18n(txCtx, req, entity)
	})
	if err != nil {
		return err
	}
	return c.refreshAfterWrite(ctx, entity.Site)
}

// UpdateBaseConfig 更新配置，保护协议配置身份并刷新运行缓存。
func (c *BaseConfigCase) UpdateBaseConfig(ctx context.Context, req *adminv1.BaseConfigForm) error {
	oldConfig, err := c.FindByID(ctx, req.GetId())
	if err != nil {
		return err
	}
	if oldConfig.Key == runtimeconfig.AiAssistantConfigKey {
		if err = c.checkAiAssistantConfigAccess(ctx); err != nil {
			return err
		}
	} else if req.GetKey() == runtimeconfig.AiAssistantConfigKey {
		return errorsx.InvalidArgument("AI 助手配置由系统初始化，请编辑已有配置")
	}

	entity := c.formMapper.ToEntity(req)
	entity.ID = req.GetId()
	// 值留空表示保留现有值；文件类型允许用空值清除已上传文件。
	entity.Value = req.GetValue().GetText()
	if entity.Value == "" && entity.Type != int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FILE) {
		entity.Value = oldConfig.Value
	}
	if err = validateRequiredProtocol(entity, oldConfig); err != nil {
		return err
	}
	// 表单配置内嵌的 SecretCrypto 密文先解密为明文，再进入校验与合并。
	entity.Value, err = c.secretFields.DecryptConfigEmbeddedCrypto(entity.Key, entity.Value)
	if err != nil {
		return err
	}
	if err := validateFormConfig(entity, oldConfig); err != nil {
		return err
	}
	if entity.Key == runtimeconfig.AiAssistantConfigKey {
		if err = c.validateAiAssistantIcon(ctx, entity.Value); err != nil {
			return err
		}
	}
	if err := validateBaseConfigValue(entity); err != nil {
		return err
	}
	// 主记录与翻译写入同一事务，失败时不产生半成品；缓存刷新在事务提交后执行。
	err = c.tx.Transaction(ctx, func(txCtx context.Context) error {
		if err := c.UpdateByID(txCtx, entity); err != nil {
			// 命中配置键唯一索引冲突时，返回稳定的业务冲突错误。
			if errorsx.IsDuplicateKey(err) {
				return errorsx.UniqueConflict("同一位置的配置键重复", "base_config", "site,key", "unique_base_config").WithCause(err)
			}
			return err
		}
		return c.saveBaseI18n(txCtx, req, entity)
	})
	if err != nil {
		return err
	}
	if err := c.refreshAfterWrite(ctx, oldConfig.Site, entity.Site); err != nil {
		return err
	}
	return nil
}

// validateAiAssistantIcon 校验已通过表单校验的助手图标对应的文件和归属。
func (c *BaseConfigCase) validateAiAssistantIcon(ctx context.Context, value string) error {
	config := new(runtimeconfig.AiAssistantConfig)
	err := protojson.Unmarshal([]byte(value), config)
	if err != nil {
		return wrapRuntimeConfigValidationError(err)
	}
	if config.GetAssistantIconUrl() == "" {
		return nil
	}
	var identity *authdata.UserTokenPayload
	identity, err = c.GetAuthInfo(ctx)
	if err != nil {
		return err
	}
	objectPath := strings.TrimPrefix(config.GetAssistantIconUrl(), "/data/")
	query := c.baseFileRepo.Query(ctx).BaseFile
	opts := []repository.QueryOption{
		repository.Where(query.LinkURL.Eq(objectPath)),
		repository.Where(query.TenantID.Eq(identity.TenantId)),
		repository.Where(query.AccessMode.Eq(int32(basev1.BaseFileAccessMode_BASE_FILE_ACCESS_MODE_PUBLIC))),
	}
	var file *models.BaseFile
	file, err = c.baseFileRepo.Find(ctx, opts...)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return errorsx.InvalidArgument("请上传有效的 AI 助手图标")
	}
	if err != nil {
		return errorsx.Internal("查询 AI 助手图标失败").WithCause(err)
	}
	if file.Size <= 0 || file.Size > 2<<20 {
		return errorsx.InvalidArgument("AI 助手图标不能超过 2 MB")
	}
	var content []byte
	content, err = c.OSS.GetFileByte(objectPath)
	if err != nil {
		return errorsx.Internal("读取 AI 助手图标失败").WithCause(err)
	}
	return validateAiAssistantIconContent(file.MimeType, content)
}

// DeleteBaseConfig 删除允许移除的配置。
func (c *BaseConfigCase) DeleteBaseConfig(ctx context.Context, id string) error {
	ids := _string.ConvertStringToInt64Array(id)
	list, err := c.ListByIDs(ctx, ids)
	if err != nil {
		return err
	}

	for _, item := range list {
		if isRequiredProtocol(item.Site, item.Key) {
			return requiredProtocolError()
		}
		if item.Type == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) {
			return errorsx.WithMessageKey(errorsx.InvalidArgument("表单配置不允许删除或停用"), "system.admin.base.config.form.protected", nil)
		}
	}
	err = c.tx.Transaction(ctx, func(ctx context.Context) error {
		err = c.DeleteByIDs(ctx, ids)
		if err != nil {
			return err
		}
		return c.deleteBaseI18n(ctx, ids)
	})
	if err != nil {
		return err
	}

	sites := make(map[int32]struct{}, len(list))
	for _, item := range list {
		sites[item.Site] = struct{}{}
	}
	siteList := make([]int32, 0, len(sites))
	for site := range sites {
		siteList = append(siteList, site)
	}
	return c.refreshAfterWrite(ctx, siteList...)
}

// SetBaseConfigStatus 设置配置状态，必需的协议配置只能保持启用。
func (c *BaseConfigCase) SetBaseConfigStatus(ctx context.Context, req *adminv1.SetBaseConfigStatusRequest) error {
	baseConfig, err := c.FindByID(ctx, req.GetId())
	if err != nil {
		return err
	}
	if isRequiredProtocol(baseConfig.Site, baseConfig.Key) &&
		(req.GetStatus() != coreconst.STATUS_STATUS_ENABLE || strings.TrimSpace(baseConfig.Value) == "" || !isTranslatableConfigType(baseConfig.Type)) {
		return requiredProtocolError()
	}
	if baseConfig.Type == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) && req.GetStatus() != coreconst.STATUS_STATUS_ENABLE {
		return errorsx.WithMessageKey(errorsx.InvalidArgument("表单配置不允许删除或停用"), "system.admin.base.config.form.protected", nil)
	}
	err = c.UpdateByID(ctx, &models.BaseConfig{
		ID:     req.GetId(),
		Status: req.GetStatus(),
	})
	if err != nil {
		return err
	}

	baseConfig = nil
	baseConfig, err = c.FindByID(ctx, req.GetId())
	if err != nil {
		return err
	}

	err = c.refreshAfterWrite(ctx, baseConfig.Site)
	if err != nil {
		return err
	}
	return nil
}

// saveBaseI18n 保存翻译信息
func (c *BaseConfigCase) saveBaseI18n(ctx context.Context, req *adminv1.BaseConfigForm, entity *models.BaseConfig) error {
	err := c.baseI18nCase.SaveBaseI18n(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_NAME, entity.ID, entity.Name, req.GetNameI18ns(), func(ctx context.Context, name string) error {
		return c.UpdateByID(ctx, &models.BaseConfig{
			ID:   entity.ID,
			Name: name,
		})
	})
	if err != nil {
		return err
	}
	if !isTranslatableConfigType(entity.Type) {
		return nil
	}
	return c.baseI18nCase.SaveBaseI18n(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_VALUE, entity.ID, entity.Value, req.GetValueI18ns(), func(ctx context.Context, value string) error {
		return c.UpdateByID(ctx, &models.BaseConfig{
			ID:    entity.ID,
			Value: value,
		})
	})
}

// deleteBaseI18n 删除翻译信息
func (c *BaseConfigCase) deleteBaseI18n(ctx context.Context, ids []int64) error {
	err := c.baseI18nCase.DeleteBaseI18n(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_NAME, ids)
	if err != nil {
		return err
	}
	return c.baseI18nCase.DeleteBaseI18n(ctx, _const.I18N_TARGET_KEY_BASE_CONFIG_VALUE, ids)
}

// refreshBaseConfigSite 仅刷新指定站点的启用配置，协议正文和缓存均不跨站点共用。
func (c *BaseConfigCase) refreshBaseConfigSite(ctx context.Context, site int32) error {
	query := c.Query(ctx).BaseConfig
	opts := []repository.QueryOption{
		repository.Where(query.Site.Eq(site)),
		repository.Where(query.Type.Neq(int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM))),
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
		repository.Order(query.ID.Asc()),
	}
	list, err := c.List(ctx, opts...)
	if err != nil {
		return err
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
		return err
	}
	err = c.Cache.Set(_const.BaseConfigCacheKey(site), string(payload), _const.BASE_CONFIG_CACHE_EXPIRE)
	if err != nil {
		return err
	}
	if site == _const.BASE_CONFIG_SITE_SYSTEM {
		return c.refreshFormBaseConfig(ctx)
	}
	return nil
}

// refreshFormBaseConfig 初始化表单配置并将有效字段刷新到缓存。
func (c *BaseConfigCase) refreshFormBaseConfig(ctx context.Context) error {
	query := c.Query(ctx).BaseConfig
	var err error
	for _, key := range runtimeconfig.Keys() {
		var list []*models.BaseConfig
		list, err = c.List(ctx,
			repository.Where(query.Site.Eq(_const.BASE_CONFIG_SITE_SYSTEM)),
			repository.Where(query.Key.Eq(key)),
		)
		if err != nil {
			return fmt.Errorf("查询表单系统配置失败: %w", err)
		}
		var entity *models.BaseConfig
		if len(list) == 0 {
			var value string
			value, err = runtimeconfig.DefaultJSON(key)
			if err != nil {
				return err
			}
			entity = &models.BaseConfig{
				Site:   _const.BASE_CONFIG_SITE_SYSTEM,
				Name:   key,
				Type:   int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM),
				Key:    key,
				Value:  value,
				Status: coreconst.STATUS_STATUS_ENABLE,
			}
			if key == runtimeconfig.AiAssistantConfigKey {
				entity.Name = "AI 助手配置"
			}
			err = c.Create(ctx, entity)
			if err != nil {
				return fmt.Errorf("初始化表单系统配置失败: %w", err)
			}
		} else {
			entity = list[0]
		}
		if entity.Type != int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) {
			return fmt.Errorf("系统配置 %s 未标记为表单配置", key)
		}
		if entity.Status != coreconst.STATUS_STATUS_ENABLE {
			return fmt.Errorf("系统配置 %s 未启用", key)
		}
		var value string
		value, err = storedFormConfigValue(entity)
		if err != nil {
			return fmt.Errorf("读取表单系统配置失败: %w", err)
		}
		if err = runtimeconfig.SaveJSON(c.Cache, key, value); err != nil {
			return fmt.Errorf("刷新表单系统配置缓存失败: %w", err)
		}
	}
	return nil
}

// storedFormConfigValue 移除存量助手说明，使编辑表单与对话缓存读取相同的有效指令。
func storedFormConfigValue(config *models.BaseConfig) (string, error) {
	if config.Key != runtimeconfig.AiAssistantConfigKey {
		return config.Value, nil
	}
	var fields map[string]json.RawMessage
	err := json.Unmarshal([]byte(config.Value), &fields)
	if err != nil {
		return "", fmt.Errorf("解析助手配置失败: %w", err)
	}
	delete(fields, "welcome_description")
	delete(fields, "welcomeDescription")
	var data []byte
	data, err = json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("序列化助手配置失败: %w", err)
	}
	return runtimeconfig.CanonicalJSON(config.Key, string(data))
}

// wrapRuntimeConfigValidationError 将运行配置 Proto 校验错误转换为可国际化的业务错误。
func wrapRuntimeConfigValidationError(err error) error {
	if validationErr, ok := errors.AsType[*protovalidate.ValidationError](err); ok && len(validationErr.Violations) > 0 {
		violation := validationErr.Violations[0].Proto
		message := violation.GetMessage()
		if message == "" {
			message = "系统配置内容无效"
		}
		messageKey := violation.GetRuleId()
		if messageKey == "" {
			messageKey = "system.admin.runtime_config.invalid_json"
		}
		field := "value"
		fields := make([]string, 0, len(violation.GetField().GetElements()))
		for _, element := range violation.GetField().GetElements() {
			if element.GetFieldName() != "" {
				fields = append(fields, element.GetFieldName())
			}
		}
		if len(fields) > 0 {
			field = strings.Join(fields, ".")
		}
		return errorsx.WithMessageKey(errorsx.InvalidArgument(message), messageKey, map[string]string{"Field": field}).WithCause(err)
	}
	return errorsx.WithMessageKey(errorsx.InvalidArgument("系统配置内容无效"), "system.admin.runtime_config.invalid_json", nil).WithCause(err)
}

// isTranslatableConfigType 判断配置值是否支持机器翻译和动态译文。
func isTranslatableConfigType(configType int32) bool {
	return configType == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_TEXT) || configType == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_RICH_TEXT)
}

// isRequiredProtocol 判断配置是否为用户必须阅读的协议正文。
func isRequiredProtocol(site int32, key string) bool {
	return (site == _const.BASE_CONFIG_SITE_ADMIN || site == _const.BASE_CONFIG_SITE_APP) &&
		(key == _const.BASE_CONFIG_KEY_PRIVACY_PROTOCOL || key == _const.BASE_CONFIG_KEY_SERVICE_PROTOCOL)
}

// validateRequiredProtocol 允许发布正文，禁止改名、迁移、停用或将正文变为不可读。
func validateRequiredProtocol(entity, previous *models.BaseConfig) error {
	if previous != nil && isRequiredProtocol(previous.Site, previous.Key) &&
		(entity.Site != previous.Site || entity.Key != previous.Key) {
		return requiredProtocolError()
	}
	if isRequiredProtocol(entity.Site, entity.Key) &&
		(entity.Status != coreconst.STATUS_STATUS_ENABLE || !isTranslatableConfigType(entity.Type) || strings.TrimSpace(entity.Value) == "") {
		return requiredProtocolError()
	}
	return nil
}

// requiredProtocolError 返回破坏协议配置可用性时的业务错误。
func requiredProtocolError() error {
	return errorsx.InvalidArgument("协议配置必须启用并保留可阅读的正文，不能删除或修改位置和编码")
}

// validateFormConfig 校验表单配置归属、不可变标识和 JSON，并保留未修改的敏感值。
func validateFormConfig(entity, previous *models.BaseConfig) error {
	if previous != nil && previous.Type == int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) {
		if entity.Type != previous.Type || entity.Site != previous.Site || entity.Key != previous.Key {
			return errorsx.WithMessageKey(errorsx.InvalidArgument("表单配置的位置、类型和编码不可修改"), "system.admin.base.config.form.identity", nil)
		}
	}
	if entity.Type != int32(adminv1.BaseConfigType_BASE_CONFIG_TYPE_FORM) {
		if entity.Site == _const.BASE_CONFIG_SITE_SYSTEM && runtimeconfig.IsSupportedKey(entity.Key) {
			return errorsx.WithMessageKey(errorsx.InvalidArgument("该配置编码必须使用表单类型"), "system.admin.base.config.form.required", nil)
		}
		return nil
	}
	if entity.Site != _const.BASE_CONFIG_SITE_SYSTEM || !runtimeconfig.IsSupportedKey(entity.Key) {
		return errorsx.WithMessageKey(errorsx.InvalidArgument("请选择已注册的系统配置表单"), "system.admin.base.config.form.unsupported", nil)
	}
	if entity.Status != coreconst.STATUS_STATUS_ENABLE {
		return errorsx.WithMessageKey(errorsx.InvalidArgument("表单配置不允许删除或停用"), "system.admin.base.config.form.protected", nil)
	}
	var err error
	if previous != nil {
		entity.Value, err = runtimeconfig.MergeSensitiveJSON(entity.Key, previous.Value, entity.Value)
		if err != nil {
			return wrapRuntimeConfigValidationError(err)
		}
	}
	err = runtimeconfig.ValidateJSON(entity.Key, entity.Value)
	if err != nil {
		return wrapRuntimeConfigValidationError(err)
	}
	return nil
}

// validateBaseConfigValue 校验新增基础配置类型的持久化结构。
func validateBaseConfigValue(entity *models.BaseConfig) error {
	var value any
	var err error
	switch adminv1.BaseConfigType(entity.Type) {
	case adminv1.BaseConfigType_BASE_CONFIG_TYPE_JSON:
		err = json.Unmarshal([]byte(entity.Value), &value)
	case adminv1.BaseConfigType_BASE_CONFIG_TYPE_DYNAMIC_LIST:
		var items []string
		err = json.Unmarshal([]byte(entity.Value), &items)
	case adminv1.BaseConfigType_BASE_CONFIG_TYPE_MULTI_TEXT:
		var items []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		}
		err = json.Unmarshal([]byte(entity.Value), &items)
		if err == nil {
			for _, item := range items {
				if strings.TrimSpace(item.Key) == "" {
					return errorsx.InvalidArgument("多文本配置的键不能为空")
				}
			}
		}
	}
	if err != nil {
		return errorsx.InvalidArgument("配置值格式无效").WithCause(err)
	}
	return nil
}

// validateAiAssistantIconContent 拒绝超限、无法解码及带动画的助手图标。
func validateAiAssistantIconContent(mime string, content []byte) error {
	if len(content) == 0 || len(content) > 2<<20 {
		return errorsx.InvalidArgument("AI 助手图标不能超过 2 MB")
	}
	if http.DetectContentType(content) != mime {
		return errorsx.InvalidArgument("AI 助手图标格式不正确")
	}
	switch mime {
	case "image/jpeg":
	case "image/png":
		for chunks := content[8:]; len(chunks) >= 12; {
			size := uint64(binary.BigEndian.Uint32(chunks[:4])) + 12
			if size > uint64(len(chunks)) {
				return errorsx.InvalidArgument("AI 助手图标格式不正确")
			}
			kind := string(chunks[4:8])
			if kind == "acTL" {
				return errorsx.InvalidArgument("AI 助手图标仅支持静态图片")
			}
			if kind == "IDAT" {
				break
			}
			chunks = chunks[size:]
		}
	case "image/webp":
		if err := validateStaticAiAssistantWebP(content); err != nil {
			return err
		}
	default:
		return errorsx.InvalidArgument("AI 助手图标仅支持静态 PNG、JPG 或 WebP")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return errorsx.InvalidArgument("AI 助手图标格式不正确")
	}
	// 先限制像素尺寸，再完整解码，避免压缩图片的解码内存远超文件大小。
	if config.Width <= 0 || config.Height <= 0 || config.Width > 2048 || config.Height > 2048 {
		return errorsx.InvalidArgument("AI 助手图标宽高均不能超过 2048 像素")
	}
	if _, _, err = image.Decode(bytes.NewReader(content)); err != nil {
		return errorsx.InvalidArgument("AI 助手图标格式不正确")
	}
	return nil
}

// validateStaticAiAssistantWebP 检查 WebP 动画标志及动画数据块。
func validateStaticAiAssistantWebP(content []byte) error {
	_, reader, err := riff.NewReader(bytes.NewReader(content))
	if err != nil {
		return errorsx.InvalidArgument("AI 助手图标格式不正确")
	}
	for {
		var kind riff.FourCC
		var chunk io.Reader
		kind, _, chunk, err = reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return errorsx.InvalidArgument("AI 助手图标格式不正确")
		}
		switch string(kind[:]) {
		case "ANIM", "ANMF":
			return errorsx.InvalidArgument("AI 助手图标仅支持静态图片")
		case "VP8X":
			var flags [1]byte
			if _, err = io.ReadFull(chunk, flags[:]); err != nil {
				return errorsx.InvalidArgument("AI 助手图标格式不正确")
			}
			if flags[0]&0x02 != 0 {
				return errorsx.InvalidArgument("AI 助手图标仅支持静态图片")
			}
		}
	}
}
