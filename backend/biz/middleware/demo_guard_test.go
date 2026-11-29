package middleware

import (
	"testing"

	"Printf/backend_template/pkg/license"
)

func TestIsAdminAccountMutation(t *testing.T) {
	cases := []struct {
		path, method string
		want         bool
		why          string
	}{
		{"/api/v1/admin/password", "PUT", true, "管理员改自己的密码"},
		{"/api/v1/admin/profile", "PUT", true, "管理员改自己的资料（含邮箱）"},
		{"/api/v1/admin/admins", "POST", true, "新建管理员"},
		{"/api/v1/admin/admins/12", "PUT", true, "改别的管理员"},
		{"/api/v1/admin/admins/12", "DELETE", true, "删管理员——把我们自己删掉演示站就没人管了"},
		{"/api/v1/admin/admins", "GET", false, "只是看看管理员列表，没有理由拦"},
		{"/api/v1/admin/admins/12", "GET", false, "看单个管理员"},
		{"/api/v1/admin/login", "POST", false, "登录必须放行，否则演示站进不去"},
		{"/api/v1/admin/products", "POST", false, "建商品是演示站的正常玩法"},
		{"/api/v1/user/password", "PUT", false, "终端用户改自己的密码与管理员账号无关"},
		{"/api/v1/admin/passwordless", "PUT", false, "前缀相同但不是同一个接口，不能误伤"},
	}
	for _, c := range cases {
		if got := isAdminAccountMutation(c.path, c.method); got != c.want {
			t.Errorf("%s %s = %v, want %v（%s）", c.method, c.path, got, c.want, c.why)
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
