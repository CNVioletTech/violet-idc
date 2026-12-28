package middleware

import (
	"context"
	"encoding/json"
	"testing"

	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/common/test/mock"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/http1/req"
	"github.com/cloudwego/hertz/pkg/route"
)

func TestDemoGuardDefaultDenyAndAllowlist(t *testing.T) {
	cases := []struct {
		method, path string
		wantBlocked  bool
		why          string
	}{
		// 原有必须拦截的账号与插件安装面
		{"PUT", "/api/v1/admin/password", true, "管理员改自己的密码"},
		{"PUT", "/api/v1/admin/profile", true, "管理员改自己的资料"},
		{"POST", "/api/v1/admin/admins", true, "新建管理员"},
		{"PUT", "/api/v1/admin/admins/12", true, "改别的管理员"},
		{"DELETE", "/api/v1/admin/admins/12", true, "删管理员"},
		{"POST", "/api/v1/admin/wasm-plugins/install", true, "装 wasm 插件"},
		{"POST", "/api/v1/admin/external-plugins", true, "登记外部插件"},

		// cont-10 审查发现的高危写入口（系统/权限/插件/授权/更新/备份/官网/外发/导入导出/迁移）
		{"PUT", "/api/v1/admin/entry-code", true, "换后台入口码"},
		{"PUT", "/api/v1/admin/role/1", true, "改角色"},
		{"PUT", "/api/v1/admin/role/1/menus", true, "改角色权限"},
		{"DELETE", "/api/v1/admin/role/1", true, "删角色"},
		{"DELETE", "/api/v1/admin/menus/1", true, "删菜单"},
		{"PUT", "/api/v1/admin/plugins/alipay/config", true, "改支付插件配置"},
		{"POST", "/api/v1/admin/plugins/alipay/disable", true, "停用插件"},
		{"POST", "/api/v1/admin/config", true, "改系统配置"},
		{"PUT", "/api/v1/admin/config", true, "新建系统配置"},
		{"DELETE", "/api/v1/admin/config/site.name", true, "删系统配置"},
		{"POST", "/api/v1/admin/license/import", true, "导入非 demo 证书关掉演示保护"},
		{"POST", "/api/v1/admin/license/activate", true, "重新激活授权"},
		{"POST", "/api/v1/admin/update/start", true, "发起在线更新"},
		{"POST", "/api/v1/admin/update/rollback", true, "发起版本回滚"},
		{"POST", "/api/v1/admin/backups", true, "创建数据库备份"},
		{"DELETE", "/api/v1/admin/backups/db-20261226-manual.sql.gz", true, "删除数据库备份"},
		{"GET", "/api/v1/admin/backups/db-20261226-manual.sql.gz", true, "下载本地整库备份"},
		{"HEAD", "/api/v1/admin/backups/db-20261226-manual.sql.gz", true, "HEAD 探测备份下载"},
		{"POST", "/api/v1/admin/site/templates/upload", true, "上传商店模板"},
		{"POST", "/api/v1/admin/site/upload", true, "上传官网文件"},
		{"PUT", "/api/v1/admin/site/configs", true, "改官网配置"},
		{"POST", "/api/v1/admin/notifications/test", true, "发测试通知"},
		{"POST", "/api/v1/admin/notify/templates/1/test", true, "模板发测试通知"},
		{"POST", "/api/v1/admin/data/export", true, "导出整表数据"},
		{"POST", "/api/v1/admin/data/import", true, "导入数据"},
		{"POST", "/api/v1/admin/migration/jobs/1/probe", true, "迁移探测外网数据库"},
		{"POST", "/api/v1/admin/provisioner-endpoints/test", true, "探测上游接入点"},
		{"POST", "/api/v1/admin/products/import-upstream", true, "从上游导入商品"},
		{"POST", "/api/v1/admin/products/1/sync-upstream-specs", true, "同步上游规格"},
		{"DELETE", "/api/v1/admin/products/1", true, "删除商品（keepTables 不重置）"},
		{"POST", "/api/v1/admin/products/batch-delete", true, "批量删除商品"},
		{"POST", "/api/v1/admin/tickets/1/ai-suggest", true, "消耗 AI 密钥"},
		{"POST", "/api/v1/admin/ticket-attachments", true, "后台上传工单附件"},
		{"POST", "/api/v1/admin/refunds/1/approve", true, "审批原路退款触发支付渠道"},
		{"POST", "/api/v1/admin/payments/1/duplicate-refund", true, "重复收款原路退款"},
		{"POST", "/api/v1/admin/service-instances/1/terminate", true, "销毁上游机器"},
		{"POST", "/api/v1/admin/online/force-logout", true, "强踢会话"},
		{"POST", "/api/v1/admin/totp/setup", true, "绑定管理员 TOTP"},
		{"DELETE", "/api/v1/admin/operation-records/1", true, "删操作日志"},

		// 审批中心绝不放行 refund / offline_payment / 未知类型的 approve
		{"POST", "/api/v1/admin/approvals/refund/1/approve", true, "审批中心绕过拦截原路退款"},
		{"POST", "/api/v1/admin/approvals/offline_payment/1/approve", true, "审批中心确认收款触发开通"},
		{"POST", "/api/v1/admin/approvals/unknown/1/approve", true, "审批中心未知类型默认拒绝"},
		{"POST", "/api/v1/admin/approvals/unknown/1/reject", true, "审批中心未知类型驳回默认拒绝"},

		// 直写 keepTables 的商品/计价/规格/优惠券模板写接口一律拒绝（每日重置不还原）
		{"POST", "/api/v1/admin/products", true, "新建商品写 keepTables 不重置"},
		{"PUT", "/api/v1/admin/products/9", true, "编辑/下架/涂鸦商品写 keepTables 不重置"},
		{"POST", "/api/v1/admin/products/9/clone", true, "克隆商品写 keepTables 不重置"},
		{"POST", "/api/v1/admin/products/9/pricing-plans", true, "新建计价方案写 keepTables"},
		{"PUT", "/api/v1/admin/pricing-plans/1", true, "编辑计价方案写 keepTables"},
		{"POST", "/api/v1/admin/pricing-plans/1/items", true, "全量覆盖计价项可 confirm_empty 清空定价"},
		{"POST", "/api/v1/admin/pricing-items/1/tiers", true, "全量覆盖阶梯可 confirm_empty 清空阶梯"},
		{"POST", "/api/v1/admin/products/9/spec-templates", true, "新建规格模板写 keepTables"},
		{"PUT", "/api/v1/admin/spec-templates/1", true, "编辑规格模板写 keepTables"},
		{"POST", "/api/v1/admin/spec-templates/1/options", true, "全量覆盖规格选项可 confirm_empty 清空规格"},
		{"POST", "/api/v1/admin/coupon-templates/1/generate", true, "累加 coupon_templates.issued_count 永久打满"},
		{"POST", "/api/v1/admin/coupon-templates/1/issue", true, "累加 coupon_templates.issued_count 永久打满"},

		// 触发外部支付查单/上游开通/上游绑定/代登录的写接口一律拒绝
		{"POST", "/api/v1/admin/payments/1/confirm", true, "人工确认收款触发真实上游开通"},
		{"POST", "/api/v1/admin/orders/1/pay-balance", true, "余额支付触发真实上游开通与网关查单"},
		{"POST", "/api/v1/admin/orders/1/adjust", true, "订单调价触发外部网关查单"},
		{"POST", "/api/v1/admin/orders/1/cancel", true, "订单取消触发外部网关查单"},
		{"POST", "/api/v1/admin/tenants/2/impersonate", true, "后台代登录绕过管理端限制操作实例"},
		{"PUT", "/api/v1/admin/service-instances/1", true, "直接写实例 extra 可绑定任意上游资源"},
		{"POST", "/api/v1/admin/service-instances/1/activate", true, "手工激活调用 AdminUpdateHost 绑定上游"},

		// 敏感只读与带副作用 GET 接口拦截
		{"GET", "/api/v1/admin/logs/system", true, "读宿主机应用日志文件"},
		{"GET", "/api/v1/admin/migration/files", true, "列宿主机迁移目录"},
		{"GET", "/api/v1/admin/real-name/pending/1/full", true, "读明文实名证件"},
		{"GET", "/api/v1/admin/real-name/verifications/2/full-cert", true, "读明文实名证书"},
		{"GET", "/api/v1/admin/reals/kyc/3", true, "读明文 KYC"},
		{"GET", "/api/v1/admin/service-instances/1/console", true, "向上游申请控制台并签发 noVNC 令牌"},
		{"GET", "/api/v1/admin/service-instances/1/credentials", true, "读实例明文密码"},
		{"GET", "/api/v1/admin/service-instances/1/panel-url", true, "取上游免登面板直达链接"},
		{"GET", "/api/v1/admin/service-instances/1/ssl/download", true, "下载 SSL 私钥证书包"},
		{"GET", "/api/v1/admin/service-instances/1/ssl/certificate", true, "读 SSL 私钥证书"},
		{"GET", "/api/v1/admin/ticket-attachments/12", true, "下载其他访客的私有工单附件"},
		{"GET", "/api/v1/admin/ticket-attachments/12/link", true, "签发其他访客的私有工单附件链接"},
		{"GET", "/api/v1/admin/config/admin.entry_code", true, "按单键读后台入口码"},
		{"GET", "/api/v1/admin/entry-code", true, "读后台入口码"},

		// 路径变形、%3f / ? / 反斜杠与未知未来写接口（默认拒绝）
		{"PUT", "//api/v1/admin/entry-code", true, "双斜杠绕过"},
		{"PUT", "/api/v1/admin/products/../entry-code", true, "点点穿越绕过"},
		{"GET", "//api/v1/admin/backups/db.sql.gz/", true, "双斜杠加尾斜杠下载备份"},
		{"GET", "/api/v1/admin/backups/?db.sql.gz", true, "路径内夹带字面问号绕过"},
		{"GET", "/api/v1/admin/backups/%3fdb.sql.gz", true, "路径内夹带 %3f 绕过"},
		{"POST", "/api/v1/admin/future-new-dangerous-api", true, "未来新增写接口默认拒绝"},
		{"POST", "/api/v1/admin/tickets/1/reply/extra", true, "精确段匹配不宽放行子路径"},

		// 正常演示路径必须放行
		{"GET", "/api/v1/admin/admins", false, "看管理员列表"},
		{"GET", "/api/v1/admin/admins/12", false, "看单个管理员"},
		{"GET", "/api/v1/admin/backups", false, "看备份列表页（不含具体下载）"},
		{"GET", "/api/v1/admin/backups/", false, "看备份列表页带尾斜杠"},
		{"GET", "/api/v1/admin/plugins", false, "看插件列表（密钥已掩码）"},
		{"GET", "/api/v1/admin/real-name/pending", false, "看脱敏待审实名列表"},
		{"GET", "/api/v1/admin/ticket-attachments/policy", false, "读工单附件策略配置"},
		{"GET", "/api/v1/admin/ticket-attachments/settings", false, "读工单附件设置"},
		{"GET", "/api/v1/admin/config/list", false, "看系统配置列表（入口码在服务层掩码）"},
		{"GET", "/api/v1/admin/config/site.name", false, "读非敏感配置键"},
		{"OPTIONS", "/api/v1/admin/entry-code", false, "CORS 预检放行"},
		{"POST", "/api/v1/admin/login", false, "管理员登录"},
		{"POST", "/api/v1/admin/logout", false, "管理员退出"},
		{"POST", "/api/v1/admin/messages/read-all", false, "铃铛一键已读"},
		{"POST", "/api/v1/admin/orders", false, "创建演示订单"},
		{"POST", "/api/v1/admin/tickets/5/reply", false, "后台回复演示工单"},
		{"POST", "/api/v1/admin/approvals/withdrawal/1/approve", false, "审批中心提现通过（纯本地）"},
		{"POST", "/api/v1/admin/approvals/fapiao/1/approve", false, "审批中心开票通过（纯本地）"},
		{"POST", "/api/v1/admin/approvals/refund/1/reject", false, "审批中心退款驳回（纯本地）"},
		{"POST", "/api/v1/admin/approvals/offline_payment/1/reject", false, "审批中心线下入款驳回（纯本地）"},
		{"PUT", "/api/v1/admin/service-instances/1/billing", false, "编辑实例本地账务字段"},
		{"PUT", "/api/v1/admin/service-instances/1/suspend-reason", false, "编辑暂停说明"},
		{"PUT", "/api/v1/user/password", false, "客户改自己密码不归管理端管"},
		{"POST", "/api/v1/orders", false, "客户下单正常放行"},
	}
	for _, c := range cases {
		if got := isDemoBlocked(c.path, c.path, "", c.method); got != c.wantBlocked {
			t.Errorf("%s %s = %v, want %v（%s）", c.method, c.path, got, c.wantBlocked, c.why)
		}
	}
}

// runRawHertzRequest 通过与生产 server.go 一致的 Hertz 引擎与原始 HTTP 报文 parser 执行请求，
// 真实还原 %3f / %5c / 双斜杠 / 真实 query string / c.FullPath() 路由模板解析。
func runRawHertzRequest(t *testing.T, eng *route.Engine, method, rawURI string) (int, []byte) {
	t.Helper()
	raw := method + " " + rawURI + " HTTP/1.1\r\nHost: demo.example.com\r\n\r\n"
	c := eng.NewContext()
	zr := mock.NewZeroCopyReader(raw)
	if err := req.Read(&c.Request, zr); err != nil {
		t.Fatalf("parse raw http request %s %s: %v", method, rawURI, err)
	}
	eng.ServeHTTP(context.Background(), c)
	return c.Response.StatusCode(), append([]byte(nil), c.Response.Body()...)
}

// TestDemoGuardRealHertzEngineRoutingBypass 校验路径编码、审批类型、敏感读与静态子路由
// 在真实 Hertz 引擎（WithRemoveExtraSlash + 全局 h.Use(DemoGuard)）下的拦截行为。
func TestDemoGuardRealHertzEngineRoutingBypass(t *testing.T) {
	hlog.SetLevel(hlog.LevelError)
	buildEngine := func() (*route.Engine, *string) {
		eng := route.NewEngine(config.NewOptions([]config.Option{server.WithRemoveExtraSlash(true)}))
		eng.Use(DemoGuard())
		var hitRoute string
		mark := func(label string) app.HandlerFunc {
			return func(ctx context.Context, c *app.RequestContext) {
				hitRoute = label
				c.String(200, "OK:"+label)
			}
		}
		// 注册与生产一致的参数化及静态路由
		eng.GET("/api/v1/admin/backups", mark("backups.list"))
		eng.GET("/api/v1/admin/backups/:name", mark("backups.download"))
		eng.POST("/api/v1/admin/backups", mark("backups.create"))
		eng.DELETE("/api/v1/admin/backups/:name", mark("backups.delete"))
		eng.PUT("/api/v1/admin/products/:id", mark("products.update"))
		eng.PUT("/api/v1/admin/products/:id/markup", mark("products.markup"))
		eng.PUT("/api/v1/admin/service-instances/:id/host", mark("si.host"))
		eng.PUT("/api/v1/admin/service-instances/:id/billing", mark("si.billing"))
		eng.GET("/api/v1/admin/service-instances/:id/console", mark("si.console"))
		eng.GET("/api/v1/admin/service-instances/:id/credentials", mark("si.credentials"))
		eng.GET("/api/v1/admin/service-instances/:id/panel-url", mark("si.panel-url"))
		eng.GET("/api/v1/admin/service-instances/:id/ssl/download", mark("si.ssl.download"))
		eng.GET("/api/v1/admin/service-instances/:id/ssl/certificate", mark("si.ssl.cert"))
		eng.GET("/api/v1/admin/real-name/pending/:tenant_id/full", mark("rn.pending.full"))
		eng.GET("/api/v1/admin/real-name/verifications/:id/full-cert", mark("rn.verif.full"))
		eng.POST("/api/v1/admin/approvals/:type/:id/approve", mark("approvals.approve"))
		eng.POST("/api/v1/admin/approvals/:type/:id/reject", mark("approvals.reject"))
		eng.GET("/api/v1/admin/ticket-attachments/policy", mark("ta.policy"))
		eng.GET("/api/v1/admin/ticket-attachments/settings", mark("ta.settings"))
		eng.GET("/api/v1/admin/ticket-attachments/:id", mark("ta.download"))
		eng.GET("/api/v1/admin/ticket-attachments/:id/link", mark("ta.link"))
		eng.GET("/api/v1/admin/config/:key", mark("config.get"))
		eng.GET("/api/v1/admin/entry-code", mark("entry-code.get"))
		eng.PUT("/api/v1/admin/users/:id", mark("users.update"))
		// 模拟未来新增的静态子路径与 :id 同层，验证 MatchDemoRouteTemplate 不会误放行
		eng.PUT("/api/v1/admin/users/admin-sync", mark("users.admin-sync"))
		return eng, &hitRoute
	}

	// 1. 演示模式：绕过用例、高危写接口、敏感 GET 全部拦回 71006 且绝不触达 handler
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{license.FeatureDemo}})
	defer license.SetStatusForTest(nil)

	blockedCases := []struct {
		method, rawURI, why string
	}{
		// %3f / %5c 等路径变形校验
		{"GET", "/api/v1/admin/backups/%3fdb.sql.gz", "%3f 绕过备份下载拦截"},
		{"GET", "/api/v1/admin/backups/%3Fdb.sql.gz", "大写 %3F 绕过备份下载拦截"},
		{"GET", "/api/v1/admin/backups/db.sql.gz?from=oss", "带真实 query 下载对象存储备份"},
		{"PUT", "/api/v1/admin/products/1%3f/markup", "%3f 绕过商品加价拦截"},
		{"PUT", "/api/v1/admin/service-instances/1%3f/host", "%3f 绕过实例绑定主机拦截"},
		{"GET", "/api/v1/admin/real-name/pending/1%3f/full", "%3f 绕过明文实名拦截"},
		{"GET", "/api/v1/admin/real-name/verifications/1%3f/full-cert", "%3f 绕过明文实名证书拦截"},
		{"GET", "/api/v1/admin/backups/%5cdb.sql.gz", "%5c 反斜杠编码"},
		{"PUT", "/api/v1/admin/service-instances/1%3f/billing", "即便是白名单路由带 %3f 也拒绝"},
		// 审批中心仅放行安全类型
		{"POST", "/api/v1/admin/approvals/refund/1/approve", "审批中心原路退款"},
		{"POST", "/api/v1/admin/approvals/offline_payment/1/approve", "审批中心线下入款确认"},
		// 静态子路径与 :id 同层，靠 c.FullPath() 双重校验拦截
		{"PUT", "/api/v1/admin/users/admin-sync", "静态子路由不借 PUT /users/:id 放行"},
		// 敏感/带副作用 GET 拦截
		{"GET", "/api/v1/admin/service-instances/1/console", "实例控制台签发 noVNC 令牌"},
		{"GET", "/api/v1/admin/service-instances/1/credentials", "实例明文凭据"},
		{"GET", "/api/v1/admin/service-instances/1/panel-url", "实例上游免登面板链接"},
		{"GET", "/api/v1/admin/service-instances/1/ssl/download", "SSL 私钥下载"},
		{"GET", "/api/v1/admin/service-instances/1/ssl/certificate", "SSL 证书私钥"},
		{"GET", "/api/v1/admin/ticket-attachments/9", "工单附件下载"},
		{"GET", "/api/v1/admin/ticket-attachments/9/link", "工单附件签发直链"},
		{"GET", "/api/v1/admin/config/admin.entry_code", "单键读后台入口码"},
		{"GET", "/api/v1/admin/config/admin%2eentry_code", "%2e 编码读后台入口码"},
		{"GET", "/api/v1/admin/entry-code", "读后台入口码接口"},
	}
	for _, tc := range blockedCases {
		eng, hit := buildEngine()
		_, body := runRawHertzRequest(t, eng, tc.method, tc.rawURI)
		if *hit != "" {
			t.Errorf("演示模式被绕过（命中 %s）：%s %s（%s）", *hit, tc.method, tc.rawURI, tc.why)
		}
		var resp struct {
			Code int `json:"code"`
		}
		if err := json.Unmarshal(body, &resp); err != nil || resp.Code != code.DemoReadOnlyAdmin {
			t.Errorf("%s %s 应回业务码 %d，实际 %s（%s）", tc.method, tc.rawURI, code.DemoReadOnlyAdmin, string(body), tc.why)
		}
	}

	// 演示模式下正常白名单与安全 GET（含带真实 query string）必须放行
	allowedCases := []struct {
		method, rawURI, wantHit string
	}{
		{"GET", "/api/v1/admin/backups?page=1&limit=20", "backups.list"},
		{"GET", "/api/v1/admin/ticket-attachments/policy", "ta.policy"},
		{"GET", "/api/v1/admin/ticket-attachments/settings", "ta.settings"},
		{"GET", "/api/v1/admin/config/site.name", "config.get"},
		{"PUT", "/api/v1/admin/users/42", "users.update"},
		{"PUT", "/api/v1/admin/service-instances/7/billing", "si.billing"},
		{"POST", "/api/v1/admin/approvals/withdrawal/10/approve", "approvals.approve"},
		{"POST", "/api/v1/admin/approvals/fapiao/10/approve", "approvals.approve"},
		{"POST", "/api/v1/admin/approvals/refund/10/reject", "approvals.reject"},
		{"POST", "/api/v1/admin/approvals/offline_payment/10/reject", "approvals.reject"},
	}
	for _, tc := range allowedCases {
		eng, hit := buildEngine()
		status, body := runRawHertzRequest(t, eng, tc.method, tc.rawURI)
		if status != 200 || *hit != tc.wantHit {
			t.Errorf("演示模式误拦：%s %s status=%d hit=%q want=%q body=%s",
				tc.method, tc.rawURI, status, *hit, tc.wantHit, string(body))
		}
	}

	// 2. 正式客户站（非 demo 证书）：上述受限路径全部透传，零影响
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{"epay"}})
	for _, tc := range blockedCases {
		eng, hit := buildEngine()
		status, _ := runRawHertzRequest(t, eng, tc.method, tc.rawURI)
		if status != 200 || *hit == "" {
			t.Errorf("正式站不该拦截：%s %s status=%d hit=%q", tc.method, tc.rawURI, status, *hit)
		}
	}
}

func TestDemoGuardMiddlewareHTTP(t *testing.T) {
	// 1. 演示模式：拦受限接口回 71006，放行白名单与非管理端
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{license.FeatureDemo}})
	defer license.SetStatusForTest(nil)

	blockedCases := [][2]string{
		{"PUT", "/api/v1/admin/entry-code"},
		{"GET", "/api/v1/admin/backups/db.sql.gz"},
		{"POST", "/api/v1/admin/backups"},
		{"DELETE", "/api/v1/admin/backups/db.sql.gz"},
		{"PUT", "/api/v1/admin/plugins/alipay/config"},
		{"POST", "/api/v1/admin/license/import"},
		{"POST", "/api/v1/admin/site/templates/upload"},
		{"POST", "/api/v1/admin/notifications/test"},
	}
	for _, c := range blockedCases {
		r := route.NewEngine(config.NewOptions(nil))
		hit := false
		r.Handle(c[0], c[1], DemoGuard(), func(ctx context.Context, rc *app.RequestContext) { hit = true })
		w := ut.PerformRequest(r, c[0], c[1], nil)
		if hit {
			t.Errorf("演示模式没拦：%s %s", c[0], c[1])
		}
		var body struct {
			Code int `json:"code"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Code != code.DemoReadOnlyAdmin {
			t.Errorf("%s %s 应回业务码 %d，实际 %s", c[0], c[1], code.DemoReadOnlyAdmin, w.Body.String())
		}
	}

	// 2. 正式客户站（非 demo 证书）：同一批接口全部放行，零影响
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{"epay"}})
	for _, c := range blockedCases {
		r := route.NewEngine(config.NewOptions(nil))
		hit := false
		r.Handle(c[0], c[1], DemoGuard(), func(ctx context.Context, rc *app.RequestContext) { hit = true })
		ut.PerformRequest(r, c[0], c[1], nil)
		if !hit {
			t.Errorf("正式站不该拦截：%s %s", c[0], c[1])
		}
	}
}

// TestDemoModeOffByDefault 未启用授权 / 证书没带 demo 时绝不能进演示模式。
// 判错方向的后果是客户站每天自动清空自己的数据。
func TestDemoModeOffByDefault(t *testing.T) {
	license.SetStatusForTest(nil)
	if license.DemoMode() {
		t.Fatal("未启用授权时不该是演示站")
	}
	// 老证书没有 features 字段 —— 绝不能被解释成「什么都包含」
	license.SetStatusForTest(&license.Status{State: license.StateActive})
	defer license.SetStatusForTest(nil)
	if license.DemoMode() {
		t.Fatal("features 为空的证书不该被判成演示站")
	}
	license.SetStatusForTest(&license.Status{
		State: license.StateActive, Features: []string{"epay", "usdt"},
	})
	if license.DemoMode() {
		t.Fatal("features 里没有 demo 时不该是演示站")
	}
	license.SetStatusForTest(&license.Status{
		State: license.StateActive, Features: []string{"epay", license.FeatureDemo},
	})
	if !license.DemoMode() {
		t.Fatal("features 里有 demo 时应判为演示站")
	}
}
