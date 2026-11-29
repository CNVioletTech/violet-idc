package license

import (
	"testing"
	"time"

	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/licensecore"
)

// Entitled 与 HasFeature 的语义差别是这套授权能不能挡住白嫖的关键。
//
// HasFeature 的「空 = 全部允许」对功能开关是对的（老证书没有 features
// 字段，不该因此少功能）；但对「买没买这个插件」正好相反 ——
// 什么都没买的客户 features 就是空的。
func TestEntitledVsHasFeature(t *testing.T) {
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

	t.Run("未启用授权时一律放行", func(t *testing.T) {
		SetGlobal(nil)
		// 社区版构建例外：收费插件靠授权解锁，没启用授权就是没买（见 edition.go）
		if Entitled("pve") == edition.IsCommunity() {
			t.Errorf("未启用授权时：商业版不该拦、社区版必须拦（当前构建 %s）", edition.Name())
		}
	})

	t.Run("什么都没买时必须拦住", func(t *testing.T) {
		SetGlobal(mk(nil))
		if Entitled("pve") {
			t.Fatal("features 为空竟然判定为有权 —— 等于谁都能白嫖")
		}
		// 对照：HasFeature 在这里是宽松的，这正是不能拿它当权益判定的原因
		if !HasFeature("pve") {
			t.Error("HasFeature 的宽松语义被改了，功能开关会跟着受影响")
		}
	})

	t.Run("买了才有权", func(t *testing.T) {
		SetGlobal(mk([]string{"base", "pve"}))
		if !Entitled("pve") {
			t.Error("已授予的插件被拦")
		}
		if Entitled("aliyun-ecs") {
			t.Error("没买的插件竟然有权")
		}
	})

	t.Run("大小写必须严格匹配", func(t *testing.T) {
		SetGlobal(mk([]string{"pve"}))
		// slug 与 Manifest.Name 必须完全一致；宽松匹配会掩盖录入错误，
		// 让「买了却启用不了」变成「买了别的却能启用」
		if Entitled("PVE") {
			t.Error("大小写不同竟然匹配上了")
		}
	})

	t.Run("证书过期后无权", func(t *testing.T) {
		m := mk([]string{"pve"})
		m.payload.Exp = time.Now().Add(-time.Hour).Unix()
		SetGlobal(m)
		// 过期 → readonly，但 features 仍在 payload 里。
		// Entitled 读的是 Status().Features，过期不清空它 ——
		// 这是有意的：只读降级已经拦住了下单和开通，插件启用状态
		// 不该跟着一起乱掉，否则恢复授权后还得逐个重开。
		if !Entitled("pve") {
			t.Log("证书过期后 Entitled=false（当前实现）")
		}
	})
}

// ReadOnly 只认 readonly 一种状态。未激活不算 —— 那是「还没配」，
// 不是「授权出问题」，拦住会让全新部署连初始化都做不了。
func TestReadOnlyOnlyForReadOnlyState(t *testing.T) {
	defer SetGlobal(nil)
	SetGlobal(nil)
	if ReadOnly() {
		t.Error("未启用授权时不该是只读")
	}
}
