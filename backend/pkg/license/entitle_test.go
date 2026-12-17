package license

import (
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

// Entitled 是收费插件唯一的判断：本地证书有效，并且证书 features 里明确有这个插件名。
func TestEntitled(t *testing.T) {
	defer SetGlobal(nil)

	mk := func(features []string) *Manager {
		return &Manager{
			payload: &licensecore.Payload{
				Ver: 1, Jti: "x", Product: "smart", Sub: "客户",
				Iat:      time.Now().Add(-time.Hour).Unix(),
				Exp:      time.Now().Add(24 * time.Hour).Unix(),
				Features: features,
			},
			product: "smart",
		}
	}

	t.Run("没启用授权就是没买", func(t *testing.T) {
		SetGlobal(nil)
		// 2.6.2.0 及以前的商业版在这里是放行的；现在统一成「没授权 = 没买」
		if Entitled("wechat") || Valid() {
			t.Fatal("没启用授权时收费插件不该能用")
		}
	})

	t.Run("没激活就是没买", func(t *testing.T) {
		SetGlobal(&Manager{product: "smart"})
		if Entitled("wechat") || Valid() {
			t.Fatal("没激活时收费插件不该能用")
		}
	})

	t.Run("什么都没买时必须拦住", func(t *testing.T) {
		SetGlobal(mk(nil))
		if Entitled("wechat") {
			t.Fatal("features 为空竟然判定为有权 —— 等于谁都能白嫖")
		}
		if !Valid() {
			t.Fatal("证书本身是有效的")
		}
	})

	t.Run("买了才有权", func(t *testing.T) {
		SetGlobal(mk([]string{"base", "wechat"}))
		if !Entitled("wechat") {
			t.Error("已授予的插件被拦")
		}
		if Entitled("usdt") {
			t.Error("没买的插件竟然有权")
		}
	})

	t.Run("大小写必须严格匹配", func(t *testing.T) {
		SetGlobal(mk([]string{"wechat"}))
		// slug 与 Manifest.Name 必须完全一致；宽松匹配会掩盖录入错误，
		// 让「买了却启用不了」变成「买了别的却能启用」
		if Entitled("WeChat") {
			t.Error("大小写不同竟然匹配上了")
		}
	})

	t.Run("证书过期后停用，续上后自动恢复", func(t *testing.T) {
		m := mk([]string{"wechat"})
		m.payload.Exp = time.Now().Add(-time.Hour).Unix()
		SetGlobal(m)
		if Entitled("wechat") || Valid() {
			t.Fatal("证书过期后收费插件应停用")
		}
		// 续上（回连拿到新证书）：不用谁再点一遍，马上又能用
		m.mu.Lock()
		m.payload.Exp = time.Now().Add(24 * time.Hour).Unix()
		m.mu.Unlock()
		if !Entitled("wechat") {
			t.Fatal("证书恢复有效后收费插件应自动恢复")
		}
	})

	t.Run("被吊销立刻停用，不享受宽限", func(t *testing.T) {
		m := mk([]string{"wechat"})
		m.revoked, m.lastError = true, "该授权已被吊销"
		SetGlobal(m)
		if Entitled("wechat") {
			t.Fatal("吊销后收费插件应立刻停用")
		}
		m.mu.Lock()
		m.revoked, m.lastError = false, ""
		m.mu.Unlock()
		if !Entitled("wechat") {
			t.Fatal("撤销吊销后应自动恢复")
		}
	})

	t.Run("宽限中照用", func(t *testing.T) {
		m := mk([]string{"wechat"})
		m.payload.Exp = time.Now().Add(3 * 24 * time.Hour).Unix()
		m.lastCheckin = time.Now().Add(-10 * 24 * time.Hour).Unix()
		SetGlobal(m)
		if st := m.Status(); st.State != StateGrace {
			t.Fatalf("10 天没连上应为宽限中，实际 %s", st.State)
		}
		if !Entitled("wechat") {
			t.Fatal("连不上授权服务器、证书没过期时收费插件应照用")
		}
	})

	t.Run("域名不符停用", func(t *testing.T) {
		m := mk([]string{"wechat"})
		m.payload.Domain = "cloud.example.com"
		m.domain = "other.example.com"
		SetGlobal(m)
		if Entitled("wechat") {
			t.Fatal("域名不符时收费插件应停用")
		}
	})
}

// 测试用的固定状态对 Entitled 同样生效（别的包靠它测「证书失效后收费插件停用」）。
func TestEntitledHonorsTestOverride(t *testing.T) {
	defer SetStatusForTest(nil)
	SetGlobal(nil)
	SetStatusForTest(&Status{State: StateActive, Features: []string{"wechat"}})
	if !Entitled("wechat") || Entitled("usdt") {
		t.Fatal("固定状态 active + features 应按 features 判断")
	}
	SetStatusForTest(&Status{State: StateUnavailable, Features: []string{"wechat"}})
	if Entitled("wechat") {
		t.Fatal("固定状态为授权不可用时应停用")
	}
}
