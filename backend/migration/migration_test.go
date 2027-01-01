package migration

import (
	"encoding/json"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/liujitcn/kratos-admin/backend/internal/openapi"
	"github.com/liujitcn/kratos-core/data"
	"github.com/liujitcn/kratos-core/resource/biz"
)

// TestMobileButtonPermissions 验证移动端按钮绑定真实接口，撤销按钮后页面不能继续授予同一操作。
func TestMobileButtonPermissions(t *testing.T) {
	document, err := fs.ReadFile(openapi.Assets(), "openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var apis []*data.APIRecord
	apis, err = biz.NewBaseAPICase(nil).OpenAPIDataToBaseAPI(document)
	if err != nil {
		t.Fatal(err)
	}
	operations := make(map[string]bool, len(apis))
	for _, api := range apis {
		operations[api.Operation] = true
	}
	mysql := mobileButtonPermissions(t, "mysql", operations)
	postgres := mobileButtonPermissions(t, "postgres", operations)
	if len(mysql) == 0 || !maps.Equal(mysql, postgres) {
		t.Fatal("移动端按钮权限缺失或两种数据库的菜单授权不一致")
	}
}

// mobileButtonPermissions 从固定编号的移动端菜单记录提取按钮和页面授权。
func mobileButtonPermissions(t *testing.T, dialect string, operations map[string]bool) map[string]string {
	t.Helper()
	sql, err := fs.ReadFile(Assets(), "v0.0.1/"+dialect+"/default_data.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile(`VALUES \((99\d{6}), (\d+), ([123]), '([^']*)', .*?, '(\[.*?\])',`)
	buttons := make(map[string]string)
	pages := make(map[string]string)
	buttonAPIs := make(map[string]string)
	for line := range strings.SplitSeq(string(sql), "\n") {
		if !strings.Contains(line, "base_menu") {
			continue
		}
		match := row.FindStringSubmatch(strings.ReplaceAll(line, `\"`, `"`))
		if match == nil {
			continue
		}
		id, parent, kind, code, raw := match[1], match[2], match[3], match[4], match[5]
		var names []string
		if err = json.Unmarshal([]byte(raw), &names); err != nil {
			t.Fatalf("%s 菜单 %s 接口列表错误 %v", dialect, id, err)
		}
		if kind != "3" {
			for _, name := range names {
				pages[name] = id
			}
			continue
		}
		if code == "" || buttons[code] != "" || len(names) == 0 {
			t.Fatalf("%s 按钮 %s 标识重复或授权为空", dialect, id)
		}
		buttons[code] = id + "/" + parent + "/" + raw
		for _, name := range names {
			if !operations[name] {
				t.Errorf("%s 按钮 %s 引用了未注册接口 %s", dialect, code, name)
			}
			buttonAPIs[name] = code
		}
	}
	for name, code := range buttonAPIs {
		if page, ok := pages[name]; ok {
			t.Errorf("%s 按钮 %s 的接口 %s 也由页面 %s 授予", dialect, code, name, page)
		}
	}
	return buttons
}

// TestSecuritySeedParity 对比新装环境的默认脱敏、归档、改密和 BI 预览授权，避免数据库方言遗漏。
func TestSecuritySeedParity(t *testing.T) {
	row := regexp.MustCompile(`^INSERT (?:IGNORE )?INTO .(base_redact_output_policy|base_redact_storage_policy|base_table_archive|base_job|base_user|base_menu). .*? VALUES \((\d+), (.*)\)(?: ON CONFLICT DO NOTHING)?;$`)
	var expected []string
	for _, dialect := range []string{"mysql", "postgres"} {
		script, err := fs.ReadFile(Assets(), "v0.0.1/"+dialect+"/default_data.up.sql")
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.SplitSeq(string(script), "\n") {
			m := row.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			if m[1] == "base_menu" && m[2] != "91050100" && m[2] != "91050200" || m[1] == "base_job" && m[2] != "1002" {
				continue
			}
			if m[1] == "base_user" {
				// 从固定的尾部列定位 must_change_password，不依赖密码历史的初始值。
				fields := strings.Split(m[3], ", ")
				if len(fields) < 10 || fields[len(fields)-10] != "1" {
					t.Errorf("%s 初始账号 %s 应要求首登改密", dialect, m[2])
				}
				got = append(got, m[1]+m[2])
				continue
			}
			got = append(got, m[1]+m[2]+m[3])
		}
		if len(got) == 0 {
			t.Fatal("未找到需验证的初始化记录")
		}
		if dialect == "mysql" {
			expected = got
		} else if !slices.Equal(expected, got) {
			t.Error("两种数据库的默认安全策略、归档或 BI 权限不一致")
		}
	}
}
