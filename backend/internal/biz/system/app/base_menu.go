package biz

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/go-kratos/kratos/v3/log"
	"github.com/liujitcn/go-utils/mapper"
	"github.com/liujitcn/gorm-kit/repository"
	appv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/app/v1"
	adminbiz "github.com/liujitcn/kratos-admin/backend/internal/biz/system/admin"
	_const "github.com/liujitcn/kratos-admin/backend/internal/const"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
	coreconst "github.com/liujitcn/kratos-core/const"
	"github.com/liujitcn/kratos-core/errorsx"
	"github.com/liujitcn/kratos-kit/auth"
	"github.com/liujitcn/kratos-kit/cache"
)

// BaseMenuCase 移动端菜单业务处理对象。
type BaseMenuCase struct {
	*biz.BaseCase
	*data.BaseMenuRepository
	baseUserCase *BaseUserCase
	baseRoleCase *BaseRoleCase
	baseI18nCase *adminbiz.BaseI18nCase
	mapper       *mapper.CopierMapper[appv1.BaseMenu, models.BaseMenu]
}

// NewBaseMenuCase 创建移动端菜单业务处理对象。
func NewBaseMenuCase(baseCase *biz.BaseCase, baseMenuRepo *data.BaseMenuRepository, baseUserCase *BaseUserCase, baseRoleCase *BaseRoleCase, baseI18nCase *adminbiz.BaseI18nCase) *BaseMenuCase {
	menuMapper := mapper.NewCopierMapper[appv1.BaseMenu, models.BaseMenu]()
	menuMapper.AppendConverters(mapper.NewJSONTypeConverter[*appv1.BaseMenuMeta]().NewConverterPair())
	return &BaseMenuCase{
		BaseCase:           baseCase,
		BaseMenuRepository: baseMenuRepo,
		baseUserCase:       baseUserCase,
		baseRoleCase:       baseRoleCase,
		baseI18nCase:       baseI18nCase,
		mapper:             menuMapper,
	}
}

// ListBaseMenu 按当前会话筛选已启用的页面和按钮，再应用请求语言。
func (c *BaseMenuCase) ListBaseMenu(ctx context.Context) ([]*appv1.BaseMenu, error) {
	identity, err := auth.FromContext(ctx)
	if err != nil && !errors.Is(err, auth.ErrMissingJwtToken) {
		return nil, errorsx.Unauthenticated("用户认证失败").WithCause(err)
	}
	var allowed map[int64]bool
	if identity != nil {
		ctx = selfServiceContext(ctx, identity)
		allowed, err = c.roleMenuIDs(ctx, identity.TenantId, identity.UserId)
		if err != nil {
			return nil, err
		}
		if allowed != nil && !allowed[_const.BASE_MENU_APP_ROOT_ID] {
			return []*appv1.BaseMenu{}, nil
		}
	}
	var rows []*models.BaseMenu
	rows, err = c.enabledMenus(ctx)
	if err != nil {
		return nil, err
	}
	pages := make(map[int64]*appv1.BaseMenu)
	items := make([]*appv1.BaseMenu, 0, len(rows))
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		parent := pages[row.ParentID]
		if row.ParentID != _const.BASE_MENU_APP_ROOT_ID && parent == nil {
			continue
		}
		if allowed != nil && !allowed[row.ID] {
			continue
		}
		item := c.mapper.ToDTO(row)
		access := item.GetMeta().GetApp().GetAccess()
		if identity == nil && access != "PUBLIC" && access != "GUEST_ONLY" {
			continue
		}
		if identity != nil && access == "GUEST_ONLY" {
			continue
		}
		if row.Type == _const.BASE_MENU_TYPE_BUTTON {
			if parent != nil {
				parent.Buttons = append(parent.Buttons, row.Path)
			}
			continue
		}
		pages[row.ID] = item
		items = append(items, item)
		ids = append(ids, row.ID)
	}
	var titles map[int64]string
	titles, err = c.baseI18nCase.GetBaseI18nNameMapByLocale(ctx, _const.I18N_TARGET_KEY_BASE_MENU_META_TITLE, biz.LocaleFromContext(ctx), ids)
	if err != nil {
		return nil, err
	}
	for id, title := range titles {
		if meta := pages[id].GetMeta(); meta != nil {
			meta.Title = title
		}
	}
	return items, nil
}

// roleMenuIDs 以当前租户中仍启用的账号和角色为准，仅超级管理员不限定菜单编号。
func (c *BaseMenuCase) roleMenuIDs(ctx context.Context, tenantID, userID int64) (map[int64]bool, error) {
	userQuery := c.baseUserCase.Query(ctx).BaseUser
	user, err := c.baseUserCase.Find(ctx,
		repository.Select(userQuery.RoleID, userQuery.Status),
		repository.Where(userQuery.ID.Eq(userID), userQuery.TenantID.Eq(tenantID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}
	if user.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("账号已被禁用")
	}
	roleQuery := c.baseRoleCase.Query(ctx).BaseRole
	var role *models.BaseRole
	role, err = c.baseRoleCase.Find(ctx,
		repository.Select(roleQuery.Code, roleQuery.Menus, roleQuery.Status),
		repository.Where(roleQuery.ID.Eq(user.RoleID), roleQuery.TenantID.Eq(tenantID)),
	)
	if err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}
	if role.Status != coreconst.STATUS_STATUS_ENABLE {
		return nil, errorsx.PermissionDenied("角色已被禁用")
	}
	if role.Code == coreconst.BASE_ROLE_CODE_SUPER {
		return nil, nil
	}
	var ids []int64
	if err = json.Unmarshal([]byte(role.Menus), &ids); err != nil {
		return nil, errorsx.Internal("获取用户菜单失败").WithCause(err)
	}
	allowed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		allowed[id] = true
	}
	return allowed, nil
}

// enabledMenus 仅缓存与会话和语言无关的原始配置，逐层查询保证父页面先于子项。
func (c *BaseMenuCase) enabledMenus(ctx context.Context) ([]*models.BaseMenu, error) {
	revision, cacheEnabled := cache.ReadRevision(c.Cache, _const.APP_MENU_CACHE_REVISION_KEY)
	key := _const.AppMenuCacheKey(revision)
	var err error
	if cacheEnabled {
		var cached string
		cached, err = c.Cache.Get(key)
		if err == nil {
			var rows []*models.BaseMenu
			if err = json.Unmarshal([]byte(cached), &rows); err == nil {
				return rows, nil
			}
		}
	}
	query := c.Query(ctx).BaseMenu
	var roots int64
	roots, err = c.Count(ctx,
		repository.Where(query.ID.Eq(_const.BASE_MENU_APP_ROOT_ID)),
		repository.Where(query.Type.Eq(_const.BASE_MENU_TYPE_FOLDER)),
		repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
	)
	if err != nil || roots == 0 {
		return nil, err
	}
	rows := make([]*models.BaseMenu, 0)
	parents := []int64{_const.BASE_MENU_APP_ROOT_ID}
	visited := map[int64]bool{_const.BASE_MENU_APP_ROOT_ID: true}
	for len(parents) > 0 {
		opts := []repository.QueryOption{
			repository.Select(query.ID, query.ParentID, query.Type, query.Path, query.Name, query.Meta),
			repository.Where(query.ParentID.In(parents...)),
			repository.Where(query.Type.In(_const.BASE_MENU_TYPE_MENU, _const.BASE_MENU_TYPE_BUTTON)),
			repository.Where(query.Status.Eq(coreconst.STATUS_STATUS_ENABLE)),
			repository.Order(query.Sort.Asc(), query.ID.Asc()),
		}
		var children []*models.BaseMenu
		children, err = c.List(ctx, opts...)
		if err != nil {
			return nil, err
		}
		parents = nil
		for _, child := range children {
			if visited[child.ID] {
				continue
			}
			visited[child.ID] = true
			rows = append(rows, child)
			if child.Type == _const.BASE_MENU_TYPE_MENU {
				parents = append(parents, child.ID)
			}
		}
	}
	if cacheEnabled {
		var payload []byte
		payload, err = json.Marshal(rows)
		if err != nil {
			log.Error("MarshalAppBaseMenuCache", "error", err)
		} else if err = c.Cache.Set(key, string(payload), _const.APP_DATA_CACHE_EXPIRE); err != nil {
			log.Error("SetAppBaseMenuCache", "error", err)
		}
	}
	return rows, nil
}
