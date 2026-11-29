package middleware

import "testing"

// 拦什么、不拦什么是这个中间件的全部。写错任何一边后果都很重：
// 拦多了把客户生产系统搞停摆，拦少了授权形同虚设。
func TestLicenseExempt(t *testing.T) {
	cases := []struct {
		path, method string
		exempt       bool
		why          string
	}{
		// —— 必须放行 ——
		{"/api/v1/admin/license", "POST", true, "只读模式唯一的出路就是改授权，拦了会死锁"},
		{"/api/v1/admin/license/activate", "POST", true, "同上"},
		{"/api/v1/setup/init", "POST", true, "安装引导"},
		// 登录端点散落在三处，漏一个就是死锁 —— 这几条是实测发现被拦后补的，
		// 原先只写了 /api/v1/auth，管理员根本登不进后台
		{"/api/v1/admin/login", "POST", true, "管理端登录 —— 漏了它就登不进后台，死锁"},
		{"/api/v1/admin/logout", "POST", true, "管理端登出"},
		{"/api/v1/auth/logout", "POST", true, "租户登出"},
		{"/api/v1/captcha", "POST", true, "验证码，登录要用"},
		{"/api/v1/captcha/verify", "POST", true, "验证码校验"},
		{"/api/v1/admin/update/start", "POST", true, "授权过期常常正是该升级的信号"},
		{"/api/v1/auth/login", "POST", true, "租户登录"},
		{"/api/v1/orders", "GET", true, "读操作一律放行"},
		{"/api/v1/invoices", "GET", true, "账单要能查"},
		{"/healthz", "GET", true, "健康检查"},
		{"/api/v1/service-instances/12/power", "POST", true, "已开通实例的电源操作"},
		{"/api/v1/service-instances/12/snapshots", "POST", true, "建快照"},
		{"/api/v1/service-instances/12/snapshots/snap1/rollback", "POST", true, "回滚快照（路径中段匹配）"},
		{"/api/v1/service-instances/12/backups/restore", "POST", true, "恢复备份"},
		{"/api/v1/service-instances/12/terminate", "POST", true, "退订是缩小范围，没理由拦"},

		// —— 必须拦住 ——
		{"/api/v1/orders", "POST", false, "下单是扩大使用范围"},
		{"/api/v1/orders/5/pay", "POST", false, "支付"},
		{"/api/v1/service-instances/12/upgrade", "POST", false, "升配是新的采购"},
		{"/api/v1/service-instances/12/renew", "POST", false, "续费是新的采购"},
		{"/api/v1/service-instances/12/downgrade", "POST", false, "降配也走订单"},
		{"/api/v1/cart/checkout", "POST", false, "结算"},
		{"/api/v1/admin/products", "POST", false, "管理端新建商品"},
		{"/open/v1/orders", "POST", false, "开放 API 下单"},
		{"/api/v1/admin/products/3", "DELETE", false, "删除也是写"},
	}
	for _, c := range cases {
		if got := isLicenseExempt(c.path, c.method); got != c.exempt {
			t.Errorf("%s %s: 期望 exempt=%v 实际 %v —— %s",
				c.method, c.path, c.exempt, got, c.why)
		}
	}
}

// 未激活状态的白名单：**少一条就是把客户锁在门外**（激活不了，只能找我们远程处理），
// 多一条就是白送功能。所以正反两面都要钉死。
func TestUnlicensedExempt(t *testing.T) {
	// 必须放行：这些少任何一条，管理员就走不到"填激活码"那一步
	mustAllow := []string{
		"/api/v1/admin/login",            // 登录本身
		"/api/v1/captcha",                // 登录页开了验证码时要用
		"/api/v1/auth/options",           // 登录页一打开就问的"显示什么"；拦了会在登录前触发跳转落进 404
		"/api/v1/admin/info",             // 登录后拉身份与权限，没有它进不了后台框架
		"/api/v1/admin/license",          // 授权状态
		"/api/v1/admin/license/status",   // 授权状态（新地址：宝塔会把以 license 结尾的网址拦成 404）
		"/api/v1/admin/license/activate", // 填码激活
		"/api/v1/admin/setup/status",     // 首页引导条
		"/api/v1/admin/update/badge",     // 版本角标；未激活也允许升级
		"/api/v1/admin/backups",          // 备份任何时候都该允许
		"/api/v1/admin/password",         // 首次登录强制改密码
		"/api/v1/site/version",           // 前端每 5 分钟问一次，拦了控制台一直弹错
		"/health", "/metrics",
		"/", "/console/", "/console/assets/index-abc.js", // 页面与静态资源：拦了连登录页都打不开
		"/uploads/logo.png", // 站点 logo/头像
	}
	for _, p := range mustAllow {
		if !isUnlicensedExempt(p) {
			t.Errorf("未激活时 %s 被拦了 —— 管理员会被锁在门外，激活不了", p)
		}
	}

	// 必须拦住：未激活的系统不该能对外营业，也不该能配置业务
	mustBlock := []string{
		"/api/v1/admin/products", // 管理端业务（含读）
		"/api/v1/admin/tenants",
		"/api/v1/admin/orders/1/pay",
		"/api/v1/products",   // 用户端业务
		"/api/v1/auth/login", // 终端用户登录：未激活的站点不该开门
		"/api/v1/orders",
		"/zjmf/cart/all",            // 供货兼容层：这是对外营业
		"/shop", "/shop/index.html", // 独立商店入口
		"/templates/default/style.css", // 商店/官网模板资源
	}
	for _, p := range mustBlock {
		if isUnlicensedExempt(p) {
			t.Errorf("未激活时 %s 仍放行 —— 授权形同虚设", p)
		}
	}
}

// 只读降级与未激活是两套尺度，别把其中一套的判断混用到另一套上。
func TestReadOnlyStillAllowsBusinessReads(t *testing.T) {
	// 只读模式下 GET 业务数据是放行的（客户的生意还在跑）
	if !isLicenseExempt("/api/v1/admin/products", "GET") {
		t.Error("只读模式不该拦读操作")
	}
	// 而未激活时同一个请求要拦掉
	if isUnlicensedExempt("/api/v1/admin/products") {
		t.Error("未激活时不该放行业务读接口")
	}
}
