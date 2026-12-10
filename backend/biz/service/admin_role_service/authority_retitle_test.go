package admin_role_service

// #100 第 3 项：只勾「订单-代客下单」的管理员打不开代客下单弹窗——弹窗要搜客户（租户-查看 admin:tenants:get）、
// 搜商品（商品-查看 admin:products:get）、读商品的规格和在售周期（商品-详情 admin:products::get），这三个接口各有
// 各的权限点。主人定不放宽权限，把要连带勾的写进权限点标题（角色管理页的权限树只显示标题和权限标识）。
// 老部署上这一行是旧标题（权限点只增不改），启动时库里还是旧默认标题的换成新标题，管理员自己改过的不动。

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/tools/seed/seedmenu"
)

const orderPostAuthority = "admin:orders:post"

// 代客下单弹窗离不开的查看权限（以前端 AdminCreateOrderModal 实际调的接口为准，见报告）
var orderPostPrereqs = []string{"admin:tenants:get", "admin:products:get", "admin:products::get"}

func seedTitles(t *testing.T) (byAuth map[string]string, byTitle map[string]string) {
	t.Helper()
	byAuth, byTitle = map[string]string{}, map[string]string{}
	for _, m := range seedmenu.AdminMenus() {
		byAuth[m.Authority] = m.Title
		byTitle[m.Title] = m.Authority
	}
	return
}

// 标题写明「需同时勾选：…」，列的名字和权限树上那几项的标题逐字一致（改了那几项的标题这里会红）。
func TestOrderPostTitleNamesPrerequisites(t *testing.T) {
	byAuth, byTitle := seedTitles(t)
	title := byAuth[orderPostAuthority]
	t.Logf("%s 的标题：%q（%d 个字）", orderPostAuthority, title, len([]rune(title)))
	if n := len([]rune(title)); n > 64 {
		t.Fatalf("标题 %d 个字，超过 menus.title 的 varchar(64)", n)
	}
	const marker = "需同时勾选："
	i := strings.Index(title, marker)
	if !strings.HasPrefix(title, "订单-代客下单") || i < 0 {
		t.Fatalf("标题应以「订单-代客下单」开头并写明「%s…」，得到 %q", marker, title)
	}
	listed := strings.Split(strings.TrimSuffix(title[i+len(marker):], "）"), "、")
	got := map[string]bool{}
	for _, name := range listed {
		auth, ok := byTitle[name]
		if !ok {
			t.Errorf("标题里列的「%s」在权限点清单里找不到同名的一项", name)
			continue
		}
		got[auth] = true
	}
	for _, auth := range orderPostPrereqs {
		if !got[auth] {
			t.Errorf("标题里缺了「%s」（%s）", byAuth[auth], auth)
		}
	}
	if len(got) != len(orderPostPrereqs) {
		t.Errorf("标题里列了 %d 项，应正好是 %d 项：%v", len(got), len(orderPostPrereqs), listed)
	}
}

// 老部署：库里还是旧默认标题的，启动时换成新标题；管理员自己改过的不动；再启动一次不再改。
func TestEnsureAuthorityPoints_RetitlesOldDefault(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	byAuth, _ := seedTitles(t)
	want := byAuth[orderPostAuthority]
	if !strings.Contains(want, "需同时勾选：") {
		t.Fatalf("权限点清单里 %s 的标题还没写要连带勾的项：%q", orderPostAuthority, want)
	}

	var before string
	if err := pool.QueryRow(ctx, `SELECT title FROM menus WHERE authority = $1 AND deleted = false`, orderPostAuthority).Scan(&before); err != nil {
		t.Skipf("skip: 测试库里没有 %s 这一行: %v", orderPostAuthority, err)
	}
	t.Cleanup(func() {
		pool.Exec(ctx, `UPDATE menus SET title = $2 WHERE authority = $1 AND deleted = false`, orderPostAuthority, before)
	})
	title := func() string {
		var s string
		if err := pool.QueryRow(ctx, `SELECT title FROM menus WHERE authority = $1 AND deleted = false`, orderPostAuthority).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	// 升级前的老部署：旧默认标题
	if _, err := pool.Exec(ctx, `UPDATE menus SET title = '订单-代客下单' WHERE authority = $1 AND deleted = false`, orderPostAuthority); err != nil {
		t.Fatal(err)
	}
	EnsureAuthorityPoints(ctx, pool)
	if got := title(); got != want {
		t.Fatalf("旧默认标题应换成 %q，得到 %q", want, got)
	}
	EnsureAuthorityPoints(ctx, pool)
	if got := title(); got != want {
		t.Fatalf("再启动一次标题变了：%q", got)
	}

	// 管理员在菜单管理里自己改过的标题不动
	const custom = "代客下单（运营自己改的）"
	if _, err := pool.Exec(ctx, `UPDATE menus SET title = $2 WHERE authority = $1 AND deleted = false`, orderPostAuthority, custom); err != nil {
		t.Fatal(err)
	}
	EnsureAuthorityPoints(ctx, pool)
	if got := title(); got != custom {
		t.Fatalf("管理员自己改过的标题不该动，得到 %q", got)
	}
}
