package middleware

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestMemberRoleAllows(t *testing.T) {
	cases := []struct {
		role, method, path string
		want               bool
	}{
		// owner/admin 全放行
		{"owner", "DELETE", "/api/v1/service-instances/1", true},
		{"admin", "POST", "/api/v1/orders", true},
		// readonly：GET 放行，写一律拒（个人级除外）
		{"readonly", "GET", "/api/v1/invoices", true},
		{"readonly", "POST", "/api/v1/orders", false},
		{"readonly", "DELETE", "/api/v1/service-instances/1", false},
		// 站内消息已读 / 通知偏好看着像"个人设置"，存储却是租户级的
		// （tenant_notify_prefs 主键是 tenant_id，tenant_messages 没有"谁读过"这一维），
		// 所以写操作要求 owner/admin，读照常放行。
		{"readonly", "POST", "/api/v1/messages/3/read", false},
		{"readonly", "POST", "/api/v1/messages/read-all", false},
		{"readonly", "PUT", "/api/v1/notify-preferences", false},
		{"readonly", "GET", "/api/v1/messages", true},
		{"readonly", "GET", "/api/v1/notify-preferences", true},
		{"owner", "PUT", "/api/v1/notify-preferences", true},
		// 登出/改密是真正的个人级动作，所有角色可写
		{"readonly", "POST", "/api/v1/auth/logout", true},
		// 上传：readonly 不能写（挂上 TenantResolver 后由本函数兜住）
		{"readonly", "POST", "/api/v1/upload", false},
		// finance：GET + 财务写放行；下单/退订等拒
		{"finance", "GET", "/api/v1/orders", true},
		{"finance", "POST", "/api/v1/orders", false},
		{"finance", "POST", "/api/v1/orders/12/pay", true},
		{"finance", "POST", "/api/v1/invoices/8/pay", true},
		{"finance", "POST", "/api/v1/asset-accounts/recharge", true},
		// 提现是钱转出平台的唯一路径，从 finance 可写范围里挖掉（仅 owner）。
		// asset_service/withdraw.go 里另有一道业务层兜底。
		{"finance", "POST", "/api/v1/asset-accounts/withdraw", false},
		{"readonly", "POST", "/api/v1/asset-accounts/withdraw", false},
		{"owner", "POST", "/api/v1/asset-accounts/withdraw", true},
		// 财务要传付款凭证/开票资料，通用上传对 finance 放行
		{"finance", "POST", "/api/v1/upload", true},
		{"finance", "POST", "/api/v1/fapiao-requests", true},
		{"finance", "DELETE", "/api/v1/service-instances/1", false},
		{"finance", "POST", "/api/v1/tenant/members", false},
		{"finance", "POST", "/api/v1/tickets", false},
		// 敏感 GET：控制台凭据与证书私钥只给 owner/admin
		{"readonly", "GET", "/api/v1/service-instances/1/console", false},
		{"finance", "GET", "/api/v1/service-instances/1/console", false},
		{"readonly", "GET", "/api/v1/service-instances/1/ssl/download", false},
		{"readonly", "GET", "/api/v1/service-instances/1/ssl/certificate", false},
		{"owner", "GET", "/api/v1/service-instances/1/console", true},
		{"admin", "GET", "/api/v1/service-instances/1/ssl/download", true},
		// 同目录下的非敏感读不受影响
		{"readonly", "GET", "/api/v1/service-instances/1/ssl", true},
	}
	for _, c := range cases {
		if got := memberRoleAllows(c.role, c.method, c.path); got != c.want {
			t.Errorf("memberRoleAllows(%s, %s, %s) = %v, want %v", c.role, c.method, c.path, got, c.want)
		}
	}
}

// TestTenantRoleFromRequest 未注入 tenant_role 时的默认值。
//
// 默认 owner 是刻意的、也是唯一安全的选择：走到这一步只有两种可能 ——
// 请求没经过 TenantResolver（那就没有子账号这回事），或租户是按
// tenants.user_id 直查出来的（那就是所有者本人）。默认成 readonly 会把
// 所有者自己锁在门外；默认成空串则会让 TenantRoleIsManager 返回 false，
// 后果一样。调用方要的是"这个人是不是租户的管理者"，缺省即所有者。
func TestTenantRoleFromRequest(t *testing.T) {
	if got := TenantRoleFromRequest(nil); got != TenantRoleOwner {
		t.Errorf("nil 请求上下文 = %q, want %q", got, TenantRoleOwner)
	}

	c := app.NewContext(0)
	if got := TenantRoleFromRequest(c); got != TenantRoleOwner {
		t.Errorf("未注入 tenant_role = %q, want %q", got, TenantRoleOwner)
	}

	// 空串同样按 owner 处理：中间件在解析失败时会把 role 留空。
	c.Set("tenant_role", "")
	if got := TenantRoleFromRequest(c); got != TenantRoleOwner {
		t.Errorf("空 tenant_role = %q, want %q", got, TenantRoleOwner)
	}

	for _, role := range []string{TenantRoleAdmin, TenantRoleFinance, TenantRoleReadonly} {
		c.Set("tenant_role", role)
		if got := TenantRoleFromRequest(c); got != role {
			t.Errorf("tenant_role=%q 读回 %q", role, got)
		}
	}
}

// TestTenantRoleIsManager owner/admin 是管理者，受限子账号不是。
// 实例 root 明文密码、提现等出口都按这条判定分流。
func TestTenantRoleIsManager(t *testing.T) {
	cases := map[string]bool{
		TenantRoleOwner:    true,
		TenantRoleAdmin:    true,
		TenantRoleFinance:  false,
		TenantRoleReadonly: false,
		"":                 false,
		"unknown":          false,
	}
	for role, want := range cases {
		if got := TenantRoleIsManager(role); got != want {
			t.Errorf("TenantRoleIsManager(%q) = %v, want %v", role, got, want)
		}
	}
}
