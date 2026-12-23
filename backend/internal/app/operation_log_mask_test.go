package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	hertzserver "Printf/backend_template/internal/server/hertz"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// authz-04：操作日志里不能有密钥。走线上同一套全局中间件 + 真实路由，逐个字段真提交一次，再去库里找。
// 插件状态放内存里，不往测试库的 plugins 表写。带 paidplugins 标签跑时连收费插件一起查。
type opLogEnv struct {
	t     *testing.T
	ctx   context.Context
	h     *server.Hertz
	admin int64
	tok   string
}

// newAppServer 线上同一套全局中间件 + 全部内置模块的真实路由。要先 globals.Init。
func newAppServer(t *testing.T) *server.Hertz {
	t.Helper()
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	srv, err := hertzserver.New(globals.Cfg)
	if err != nil {
		t.Fatalf("build server: %v", err)
	}
	h := srv.Hertz()
	for _, m := range BuiltinHTTPModules() {
		m.RegisterHTTP(h)
	}
	return h
}

func newOpLogEnv(t *testing.T) *opLogEnv {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	e := &opLogEnv{t: t, ctx: context.Background()}
	pool := globals.DB.Pool

	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(e.ctx, &memPluginStore{states: map[string]plugin.State{}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	e.h = newAppServer(t)

	name := fmt.Sprintf("oplog_%d", time.Now().UnixNano())
	var role int64
	if err := pool.QueryRow(e.ctx, `INSERT INTO roles (code, name, deleted, tenant_id) VALUES ('super_admin', '日志测试超管', false, 0) RETURNING id`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(e.ctx, `INSERT INTO admins (username, password, status, deleted, tenant_id, role_id) VALUES ($1, 'x', 1, false, 0, $2) RETURNING id`, name, role).Scan(&e.admin); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM operation_records WHERE user_id = $1`, e.admin)
		_, _ = pool.Exec(bg, `DELETE FROM admins WHERE id = $1`, e.admin)
		_, _ = pool.Exec(bg, `DELETE FROM roles WHERE id = $1`, role)
	})
	e.tok, _, err = middleware.GenerateAdminToken(&entity.Admin{Id: e.admin, Username: name, RoleId: zeronull.Int8(role)})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// send 发一个请求，返回响应体和这次写进操作日志的整行（各列拼一起）。
func (e *opLogEnv) send(method, path, contentType, body string) (resp, logged string) {
	e.t.Helper()
	w := ut.PerformRequest(e.h.Engine, method, path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: contentType}, ut.Header{Key: "X-Requested-With", Value: "XMLHttpRequest"},
		ut.Header{Key: "Authorization", Value: "Bearer " + e.tok}).Result()
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(string_agg(concat_ws(' ', url, method, params, result, error, comments, description), E'\n' ORDER BY id), '')
		FROM operation_records WHERE user_id = $1`, e.admin).Scan(&logged); err != nil {
		e.t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(e.ctx, `DELETE FROM operation_records WHERE user_id = $1`, e.admin); err != nil {
		e.t.Fatal(err)
	}
	if w.StatusCode() == 404 {
		e.t.Fatalf("%s %s 没有这条路由", method, path)
	}
	if method != "GET" && logged == "" {
		e.t.Errorf("%s %s 没有写操作日志（HTTP %d）", method, path, w.StatusCode())
	}
	return string(w.Body()), logged
}

func (e *opLogEnv) json(method, path string, body any) (resp, logged string) {
	s, _ := sonic.MarshalString(body)
	return e.send(method, path, "application/json", s)
}

// 每个插件（含接入点）清单里标了 Secret 的字段逐个保存：操作日志里都找不到明文；没标的照常看得到。
func TestOperationLog_PluginSecretsMasked(t *testing.T) {
	e := newOpLogEnv(t)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM provisioner_endpoints WHERE title = '日志打码测试'`)
	})
	n, secrets := 0, 0
	for _, p := range plugin.All() {
		m := p.Manifest()
		for _, f := range m.ConfigSchema {
			n++
			val := fmt.Sprintf("FAKE%04dVALUE", n)
			reqs := [][2]string{{"PUT", "/api/v1/admin/plugins/" + m.Name + "/config"}}
			if m.Type == plugin.TypeProvisioner {
				reqs = append(reqs, [2]string{"POST", "/api/v1/admin/provisioner-endpoints"})
			}
			for _, r := range reqs {
				_, logged := e.json(r[0], r[1], map[string]any{"plugin_name": m.Name, "title": "日志打码测试", "enabled": false, "config": map[string]string{f.Key: val}})
				if !strings.Contains(logged, f.Key) {
					t.Errorf("%s %s：日志里应看得出改了 %s: %s", m.Name, r[1], f.Key, logged)
				}
				if f.Secret {
					secrets++
					if strings.Contains(logged, val) {
						t.Errorf("%s 的密钥字段 %s 明文进了操作日志（%s）", m.Name, f.Key, r[1])
					}
				}
			}
		}
		// 清单里没有的键：一律不记值
		_, logged := e.json("PUT", "/api/v1/admin/plugins/"+m.Name+"/config", map[string]any{"config": map[string]string{"not_in_manifest": "FAKEUNKNOWN1"}})
		if strings.Contains(logged, "FAKEUNKNOWN1") {
			t.Errorf("%s 清单里没有的键把值记进了日志: %s", m.Name, logged)
		}
	}
	if secrets == 0 {
		t.Fatal("一个密钥字段都没查到，测试没有意义")
	}
	t.Logf("查了 %d 个字段，其中密钥提交 %d 次", n, secrets)
}

// 对照：插件配置照常能保存、能读取；没标密钥的字段在日志里照常看得到。
func TestOperationLog_PluginConfigStillSavedAndRead(t *testing.T) {
	e := newOpLogEnv(t)
	resp, logged := e.json("PUT", "/api/v1/admin/plugins/epay/config", map[string]any{"config": map[string]string{
		"base_url": "http://127.0.0.1:9", "pid": "10086", "key": "FAKEEPAYKEY01", "pay_type": "alipay"}})
	if !strings.Contains(resp, `"success":true`) {
		t.Fatalf("保存失败: %s", resp)
	}
	if got := globals.PluginManager.Config("epay"); got["key"] != "FAKEEPAYKEY01" || got["pid"] != "10086" {
		t.Errorf("保存的配置不对: %v", got)
	}
	if strings.Contains(logged, "FAKEEPAYKEY01") {
		t.Errorf("密钥进了日志: %s", logged)
	}
	for _, want := range []string{"10086", "alipay", "http://127.0.0.1:9"} {
		if !strings.Contains(logged, want) {
			t.Errorf("没标密钥的 %s 应看得到: %s", want, logged)
		}
	}
	list, _ := e.send("GET", "/api/v1/admin/plugins", "application/json", "")
	if !strings.Contains(list, `"pid":"10086"`) || strings.Contains(list, "FAKEEPAYKEY01") {
		t.Errorf("读配置应看到商户号、看不到密钥")
	}
}

// 不是插件的写接口：入口码、授权、系统配置值、外部插件密钥；正文解析不了的只记长度。保存失败也一样。
func TestOperationLog_OtherSecretsMasked(t *testing.T) {
	if license.Global() != nil {
		t.Fatal("测试环境不该接着授权服务器：下面会提交假的授权编号")
	}
	e := newOpLogEnv(t)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM config WHERE key LIKE 'oplogtest.%'`)
	})
	const js, form = "application/json", "application/x-www-form-urlencoded"
	for i, tc := range []struct {
		name, method, path, contentType, body string
		want                                  string // 日志里还应看得到什么
	}{
		{"入口码", "PUT", "/api/v1/admin/entry-code", js, `{"code":"!%s"}`, "entry-code"}, // 带非法字符：保存会失败
		{"系统配置值", "POST", "/api/v1/admin/config", js, `{"key":"oplogtest.plain","value":"%s","title":"测试","description":"测试","type":"string"}`, "oplogtest.plain"},
		{"系统配置值（改）", "PUT", "/api/v1/admin/config", js, `{"key":"oplogtest.plain","value":"%s"}`, "oplogtest.plain"},
		{"激活授权", "POST", "/api/v1/admin/license/activate", js, `{"license_id":"%s"}`, "license_id"},
		{"离线授权", "POST", "/api/v1/admin/license/import", js, `{"token":"%s"}`, "token"},
		{"外部插件密钥", "POST", "/api/v1/admin/external-plugins", js, `{"base_url":"http://127.0.0.1:9","secret":"%s"}`, "127.0.0.1:9"},
		{"接入点没带插件名", "PUT", "/api/v1/admin/provisioner-endpoints/999999999", js, `{"title":"x","config":{"base_url":"%s"}}`, "base_url"},
		{"正文不是完整的 JSON", "PUT", "/api/v1/admin/plugins/epay/config", js, `{"config":{"key":"%s"}`, "size"},
		{"正文是纯文本", "PUT", "/api/v1/admin/plugins/epay/config", "text/plain", `key=%s`, "size"},
		{"JSON 当表单提交", "PUT", "/api/v1/admin/plugins/epay/config", form, `{"config":{"key":"%s"}}`, "size"},
		{"表单里的密钥", "PUT", "/api/v1/admin/plugins/epay/config", form, `api_v3_key=%s&title=ok`, "ok"},
		{"网址参数里的密钥", "PUT", "/api/v1/admin/plugins/epay/config?private_key=%s&page=3", js, `{}`, "page=3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			val := fmt.Sprintf("fakelog%02dzz", i)
			path, body := tc.path, tc.body
			if strings.Contains(path, "%s") {
				path = fmt.Sprintf(path, val)
			} else {
				body = fmt.Sprintf(body, val)
			}
			_, logged := e.send(tc.method, path, tc.contentType, body)
			if strings.Contains(logged, val) {
				t.Errorf("明文进了操作日志: %s", logged)
			}
			if !strings.Contains(logged, tc.want) {
				t.Errorf("日志里应还看得到 %q: %s", tc.want, logged)
			}
		})
	}
}

// 老版本已经写进库的明文：查日志的接口也打码；按网址搜索只比对路径。
func TestOperationLog_OldRowsMaskedOnRead(t *testing.T) {
	e := newOpLogEnv(t)
	insert := func(route, url, params string) (id int64) {
		if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO operation_records (user_id, module, description, url, request_method, method, params, status)
			VALUES ($1, 'plugins', '老数据', $2, 'PUT', $3, $4, 0) RETURNING id`, e.admin, url, route, params).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	plug := insert("/api/v1/admin/plugins/:name/config", "/api/v1/admin/plugins/epay/config", `{"body":{"config":{"key":"FAKEOLD1","pid":"10086"}}}`)
	insert("/api/v1/admin/entry-code", "/api/v1/admin/entry-code", `{"body":{"code":"FAKEOLD2"}}`)
	insert("/api/v1/admin/config", "/api/v1/admin/config", `{"body":{"key":"oplogtest.x","value":"FAKEOLD3"}}`)
	insert("/api/v1/admin/plugins/:name/config", "/api/v1/admin/plugins/epay/config?private_key=FAKEOLD4", `{"body":{"raw":"{\"config\":{\"key\":\"FAKEOLD5\""}}`)
	insert("/api/v1/admin/orders/:id/cancel", "/api/v1/admin/orders/7/cancel", `{"body":{"reason":"客户要求"}}`)

	get := func(path string) string {
		w := ut.PerformRequest(e.h.Engine, "GET", path, nil, ut.Header{Key: "Authorization", Value: "Bearer " + e.tok}).Result()
		return string(w.Body())
	}
	base := fmt.Sprintf("/api/v1/admin/operation-records?page=1&limit=50&userId=%d", e.admin)
	list, detail := get(base), get(fmt.Sprintf("/api/v1/admin/operation-records/%d", plug))
	for _, v := range []string{"FAKEOLD1", "FAKEOLD2", "FAKEOLD3", "FAKEOLD4", "FAKEOLD5"} {
		if strings.Contains(list, v) || strings.Contains(detail, v) {
			t.Errorf("查日志把老数据里的 %s 明文带出来了", v)
		}
	}
	for _, want := range []string{"10086", "oplogtest.x", "客户要求"} {
		if !strings.Contains(list, want) {
			t.Errorf("不敏感的内容应照常看得到 %q: %s", want, list)
		}
	}
	if !strings.Contains(detail, "10086") {
		t.Errorf("详情应照常看得到商户号: %s", detail)
	}
	count := func(path string) float64 {
		var m struct {
			Data struct {
				Count float64 `json:"count"`
			} `json:"data"`
		}
		_ = sonic.UnmarshalString(get(path), &m)
		return m.Data.Count
	}
	if n := count(base + "&url=FAKEOLD4"); n != 0 {
		t.Errorf("按网址搜索能搜出打码前的密钥：%v 条", n)
	}
	if n := count(base + "&url=orders/7"); n != 1 {
		t.Errorf("照常能按路径搜索，应 1 条，得到 %v", n)
	}
	if n := count(base); n != 5 {
		t.Errorf("不带条件应列出全部 5 条，得到 %v", n)
	}
}
