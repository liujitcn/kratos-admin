package biz

import (
	"encoding/json"
	"net/http"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	adminv1 "github.com/liujitcn/kratos-admin/backend/api/gen/go/system/admin/v1"
	"github.com/liujitcn/kratos-admin/backend/internal/data/datatest"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/data"
	"github.com/liujitcn/kratos-admin/backend/internal/data/gen/models"
	"github.com/liujitcn/kratos-core/biz"
)

// TestBaseMenuFormMapperUsesValidJSON 验证空菜单表单映射不会生成非法 JSON。
func TestBaseMenuFormMapperUsesValidJSON(t *testing.T) {
	menuCase := NewBaseMenuCase(nil, nil, nil, nil, nil, nil)
	item := menuCase.formMapper.ToEntity(&adminv1.BaseMenuForm{})
	normalizeBaseMenuJSON(item)
	if item.Meta != "{}" || item.API != "[]" {
		t.Fatalf("空表单归一化结果 = meta:%q api:%q，期望 {} 和 []", item.Meta, item.API)
	}
	for _, value := range []string{"", "null"} {
		item.Meta = value
		item.API = value
		normalizeBaseMenuJSON(item)
		if item.Meta != "{}" || item.API != "[]" {
			t.Fatalf("输入 %q 归一化结果 = meta:%q api:%q，期望 {} 和 []", value, item.Meta, item.API)
		}
		for field, value := range map[string]string{"meta": item.Meta, "api": item.API} {
			if !json.Valid([]byte(value)) {
				t.Fatalf("%s 不是合法 JSON: %q", field, value)
			}
		}
	}
}

// TestMobileMenuButtonChildren 验证仅含按钮的页面可展开，且不能转为按钮。
func TestMobileMenuButtonChildren(t *testing.T) {
	client, store := datatest.NewScopedData(t, &models.BaseMenu{})
	menus := NewBaseMenuCase(&biz.BaseCase{}, data.NewTransaction(store), data.NewBaseMenuRepository(store), nil, nil, nil)
	tab := &models.BaseMenu{ID: 99100000, ParentID: 99000000, Type: 2, Status: 1, Path: "app/my", Meta: "{}", API: "[]"}
	page := &models.BaseMenu{ID: 99100100, ParentID: tab.ID, Type: 2, Status: 1, Path: "app/profile", Meta: "{}", API: "[]"}
	err := client.Create([]*models.BaseMenu{tab, page}).Error
	if err != nil {
		t.Fatal(err)
	}
	button := &models.BaseMenu{ParentID: page.ID, Type: 3, Status: 1, Path: "profile:edit", Meta: "{}", API: "[]"}
	if err = menus.createBaseMenu(t.Context(), button); err != nil {
		t.Fatal(err)
	}
	for _, allowed := range [][]int64{{page.ID, button.ID}, {page.ID}} {
		var parents map[int64]struct{}
		parents, err = menus.listBaseMenuParentIDsWithChildren(t.Context(), []*models.BaseMenu{page}, allowed, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, found := parents[page.ID]; found != (len(allowed) == 2) {
			t.Fatalf("按钮可见性与父节点展开状态不一致，授权 %v，父节点 %v", allowed, parents)
		}
	}
	err = menus.UpdateBaseMenu(t.Context(), &adminv1.BaseMenuForm{
		Id: page.ID, ParentId: &tab.ID, Type: adminv1.BaseMenuType_BASE_MENU_TYPE_BUTTON, Path: "profile:view",
	})
	if kratoserrors.Code(err) != http.StatusConflict {
		t.Fatalf("有子项的页面转按钮应返回冲突，实际为 %v", err)
	}
}

// TestBaseMenuTreePreservesSourceTitle 验证管理菜单树保留源文且导航树仍按请求语言展示。
func TestBaseMenuTreePreservesSourceTitle(t *testing.T) {
	menuCase := NewBaseMenuCase(nil, nil, nil, nil, nil, nil)
	menus := []*models.BaseMenu{{ID: 1, Meta: `{"title":"主语言"}`}}
	i18ns := map[int64][]*adminv1.BaseI18n{1: {{Locale: "en-US", Name: "Translated"}}}
	tree := menuCase.buildBaseMenuTree(menus, 0, false, nil, i18ns)
	if title := tree[0].GetMeta().GetTitle(); title != "主语言" {
		t.Fatalf("管理菜单标题 = %q，期望主语言源文", title)
	}
	if title := tree[0].GetI18ns()[0].GetName(); title != "Translated" {
		t.Fatalf("管理菜单译文 = %q，期望 Translated", title)
	}
	routes := menuCase.buildRouteTree(menus, 0, map[int64]string{1: "Translated"})
	if title := routes[0].GetMeta().GetTitle(); title != "Translated" {
		t.Fatalf("导航菜单标题 = %q，期望 Translated", title)
	}
}

// TestMobileMenuButton 移动端根目录仅接受标签，页面可新增按钮，按钮不能再挂子项。
func TestMobileMenuButton(t *testing.T) {
	var err error
	for _, tc := range []struct {
		id                    int64
		parentType, childType int32
		allowed               bool
	}{
		{99000000, 1, 3, false},
		{99010000, 2, 3, true},
		{99010100, 2, 3, true},
		{99010100, 3, 2, false},
		{99010101, 2, 3, false},
	} {
		err = validateBaseMenuChild(&models.BaseMenu{ID: tc.id, Type: tc.parentType}, tc.childType)
		if (err == nil) != tc.allowed {
			t.Fatalf("父节点 %d 子类型 %d 校验结果 %v", tc.id, tc.childType, err)
		}
	}
}
