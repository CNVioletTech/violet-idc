package vmops

// 2.6.1 #110 A2：客户备注。
//   - PUT /api/v1/service-instances/:id/customer-note：只能改自己名下的（别人的回 60501），暂停中也能改，
//     去首尾空白后最多 100 个字（超了 68229、不落库），空串 = 清空；
//   - 每次改记一条实例操作记录 customer-note.update；
//   - 存在 service_instance_customer_notes，不动管理员内部备注 admin_notes。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

func TestNormalizeCustomerNote(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"  生产库，别乱重启 \n", "生产库，别乱重启", true},
		{"   ", "", true}, // 空白 = 清空
		{strings.Repeat("备", 100), strings.Repeat("备", 100), true},
		{strings.Repeat("备", 101), "", false},
		{" " + strings.Repeat("a", 100) + " ", strings.Repeat("a", 100), true}, // 首尾空白不算字数
		{strings.Repeat("😀", 100), strings.Repeat("😀", 100), true},             // 按字符算，emoji 算 1 个
	}
	for _, tc := range cases {
		got, ok := service_instance_service.NormalizeCustomerNote(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("NormalizeCustomerNote(%q) = %q,%v，想要 %q,%v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

// noteFixture 一个租户 + 一台实例（状态可选），清理登记在 t.Cleanup。
func noteFixture(t *testing.T, status int16) (tenantID, siID int64) {
	t.Helper()
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	var steps []func()
	t.Cleanup(func() {
		for i := len(steps) - 1; i >= 0; i-- {
			steps[i]()
		}
	})
	id := func(sql string, args ...any) int64 {
		t.Helper()
		var v int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`, "cn_u_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
	tenantID = id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "cn_t_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID) })
	cat := id(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, "cn_c_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	rt := id(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1) RETURNING id`, "cn_rt_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt) })
	pid := id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
		cat, rt, "cn_p_"+sfx)
	steps = append(steps, func() { _, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid) })
	siID = id(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, admin_notes)
		VALUES ($1, $2, 'x', '{}'::jsonb, $3, 'prepaid', '管理员内部备注') RETURNING id`, tenantID, pid, status)
	steps = append(steps, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1`, siID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_customer_notes WHERE service_instance_id = $1`, siID)
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, siID)
	})
	return tenantID, siID
}

// noteEngine 带 i18n + ActionLog 的路由（同 common_routes 用户端 vmOps 组），tenant 由请求头 X-T 模拟 TenantResolver。
func noteEngine() *route.Engine {
	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath:         root,
		AcceptLanguage:   []language.Tag{language.Chinese, language.English},
		DefaultLanguage:  language.Chinese,
		FormatBundleFile: "json",
		UnmarshalFunc:    sonic.Unmarshal,
		Loader:           hertzI18n.LoaderFunc(loader),
	})))
	r.Use(func(ctx context.Context, c *app.RequestContext) {
		var tid int64
		_, _ = fmt.Sscan(string(c.GetHeader("X-T")), &tid)
		c.Set("tenant_id", tid)
		c.Set("user_id", int64(42))
		c.Set("username", "customer-note-test")
		c.Next(ctx)
	})
	g := r.Group("/api/v1/service-instances", ActionLog(entity.ActorUser))
	g.PUT("/:id/customer-note", UpdateCustomerNote)
	return r
}

func TestCustomerNoteUpdate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	// 暂停中的实例也能改
	tenantID, siID := noteFixture(t, 2)
	otherTenant, _ := noteFixture(t, 1)
	r := noteEngine()

	put := func(tid int64, body string) map[string]any {
		t.Helper()
		w := ut.PerformRequest(r, "PUT", fmt.Sprintf("/api/v1/service-instances/%d/customer-note", siID),
			&ut.Body{Body: strings.NewReader(body), Len: -1},
			ut.Header{Key: "Content-Type", Value: "application/json"}, ut.Header{Key: "X-T", Value: fmt.Sprint(tid)})
		var m map[string]any
		if err := sonic.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatalf("响应不是 JSON: %s", w.Body.String())
		}
		return m
	}
	saved := func() (string, bool) {
		var note string
		err := pool.QueryRow(ctx, `SELECT note FROM service_instance_customer_notes WHERE service_instance_id = $1`, siID).Scan(&note)
		return note, err == nil
	}

	m := put(tenantID, `{"note":"  生产库，别乱重启  "}`)
	if m["code"] != float64(code.Success) {
		t.Fatalf("改备注失败: %v", m)
	}
	if d, _ := m["data"].(map[string]any); d["note"] != "生产库，别乱重启" {
		t.Fatalf("回包应是去了首尾空白的备注: %v", m)
	}
	if n, ok := saved(); !ok || n != "生产库，别乱重启" {
		t.Fatalf("库里的备注不对: %q %v", n, ok)
	}
	var admin string
	_ = pool.QueryRow(ctx, `SELECT COALESCE(admin_notes, '') FROM service_instances WHERE id = $1`, siID).Scan(&admin)
	if admin != "管理员内部备注" {
		t.Fatalf("管理员内部备注被改了: %q", admin)
	}
	if got := service_instance_service.CustomerNoteOf(ctx, siID); got != "生产库，别乱重启" {
		t.Fatalf("CustomerNoteOf = %q", got)
	}
	// 客户端实例列表每项带 customer_note
	lines := service_instance_service.WithProductLines(ctx, &service_instance.ListServiceInstanceResp{
		List: []*service_instance.ServiceInstanceInfo{{Id: siID, Name: "x"}}, Count: 1})
	raw, _ := sonic.Marshal(lines)
	if !strings.Contains(string(raw), `"customer_note":"生产库，别乱重启"`) || !strings.Contains(string(raw), `"name":"x"`) {
		t.Fatalf("列表项应平铺带 customer_note: %s", raw)
	}

	// 改备注记操作记录
	var action, result string
	if err := pool.QueryRow(ctx, `SELECT action, result FROM instance_action_logs WHERE service_instance_id = $1 ORDER BY id DESC LIMIT 1`,
		siID).Scan(&action, &result); err != nil || action != "customer-note.update" || result != "ok" {
		t.Fatalf("应记一条 customer-note.update 成功记录: action=%q result=%q err=%v", action, result, err)
	}

	// 超长：68229，不落库
	m = put(tenantID, fmt.Sprintf(`{"note":%q}`, strings.Repeat("长", 101)))
	if m["code"] != float64(code.VMNoteTooLong) {
		t.Fatalf("101 个字应回 68229: %v", m)
	}
	if n, _ := saved(); n != "生产库，别乱重启" {
		t.Fatalf("超长时不该改库: %q", n)
	}

	// 别人的实例：当作不存在
	m = put(otherTenant, `{"note":"抢"}`)
	if m["code"] != float64(code.ServiceInstanceNotFound) {
		t.Fatalf("别人的实例应回 60501: %v", m)
	}
	if n, _ := saved(); n != "生产库，别乱重启" {
		t.Fatalf("别人改不了: %q", n)
	}

	// 空白 = 清空
	m = put(tenantID, `{"note":"   "}`)
	if m["code"] != float64(code.Success) {
		t.Fatalf("清空失败: %v", m)
	}
	if n, _ := saved(); n != "" {
		t.Fatalf("清空后应为空串: %q", n)
	}
	if got := service_instance_service.CustomerNoteOf(ctx, siID); got != "" {
		t.Fatalf("清空后 CustomerNoteOf 应为空: %q", got)
	}
}
