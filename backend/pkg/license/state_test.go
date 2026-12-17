package license

import (
	"testing"
	"time"

	"Printf/backend_template/pkg/licensecore"
)

func payloadExpiring(in time.Duration) *licensecore.Payload {
	return &licensecore.Payload{
		Ver: 1, Jti: "abc", Product: "smart", Sub: "某某科技",
		Iat: time.Now().Unix(), Exp: time.Now().Add(in).Unix(),
	}
}

func TestUnlicensed(t *testing.T) {
	st := evaluate(nil, 0, time.Now(), "")
	if st.State != StateUnlicensed {
		t.Fatalf("无证书应为 unlicensed，实际 %s", st.State)
	}
	if st.Message == "" {
		t.Error("未激活时必须给管理员一句话说明")
	}
}

// 离线导入的证书从没回连过，不能因此判它降级。
func TestNeverCheckedInButValid(t *testing.T) {
	st := evaluate(payloadExpiring(30*24*time.Hour), 0, time.Now(), "")
	if st.State != StateActive {
		t.Fatalf("离线证书应为 active，实际 %s", st.State)
	}
}

func TestActiveWithRecentCheckin(t *testing.T) {
	now := time.Now()
	st := evaluate(payloadExpiring(10*24*time.Hour), now.Add(-1*time.Hour).Unix(), now, "")
	if st.State != StateActive {
		t.Fatalf("刚回连过应为 active，实际 %s", st.State)
	}
	if st.Message != "" {
		t.Errorf("正常状态不该弹提示，却给了 %q", st.Message)
	}
}

// 正常节奏是 7 天一次。第 7 天当天不该弹横幅 —— 天天见就没人看了。
func TestNoNagAtNormalInterval(t *testing.T) {
	now := time.Now()
	st := evaluate(payloadExpiring(10*24*time.Hour),
		now.Add(-7*24*time.Hour-time.Hour).Unix(), now, "")
	if st.State != StateActive {
		t.Fatalf("刚过一个回连周期就报警了：%s / %s", st.State, st.Message)
	}
}

func TestGraceAfterMissedCheckins(t *testing.T) {
	now := time.Now()
	st := evaluate(payloadExpiring(10*24*time.Hour),
		now.Add(-9*24*time.Hour).Unix(), now, "网络不通")
	if st.State != StateGrace {
		t.Fatalf("9 天没回连应为 grace，实际 %s", st.State)
	}
	if st.DaysLeft < 4 || st.DaysLeft > 5 {
		t.Errorf("剩余天数应为 5 天左右，实际 %d", st.DaysLeft)
	}
	if st.Message == "" {
		t.Error("宽限期必须提示剩余天数")
	}
}

// 宽限期边界：第 14 天差一点 = 还在宽限；过了 = 降级。
func TestGraceBoundary(t *testing.T) {
	now := time.Now()
	pl := payloadExpiring(30 * 24 * time.Hour)

	justInside := now.Add(-GraceDuration + time.Minute).Unix()
	if st := evaluate(pl, justInside, now, ""); st.State != StateGrace {
		t.Fatalf("差 1 分钟满 14 天应仍在宽限，实际 %s", st.State)
	}
	justOutside := now.Add(-GraceDuration - time.Minute).Unix()
	if st := evaluate(pl, justOutside, now, ""); st.State != StateUnavailable {
		t.Fatalf("超过 14 天应降级，实际 %s", st.State)
	}
}

// 证书本身过期：不管回连状态如何都降级。
// 证书有 14 天有效期，它过期意味着续签已经失败了至少 14 天。
func TestExpiredTokenAlwaysOff(t *testing.T) {
	now := time.Now()
	st := evaluate(payloadExpiring(-time.Hour), now.Add(-time.Minute).Unix(), now, "")
	if st.State != StateUnavailable {
		t.Fatalf("证书过期应降级，实际 %s", st.State)
	}
	// 过期了也要能读出是谁的授权，否则管理员不知道该找谁续费
	if st.Licensee != "某某科技" {
		t.Errorf("过期证书仍应展示被授权方，实际 %q", st.Licensee)
	}
}

// 宽限期从"最后成功回连"算，不是从"证书过期"算。
// 若从证书过期算，实际容忍度会变成 14+14=28 天。
func TestGraceCountsFromLastCheckinNotExpiry(t *testing.T) {
	now := time.Now()
	// 证书还有 5 天才过期，但已经 20 天没回连了
	st := evaluate(payloadExpiring(5*24*time.Hour), now.Add(-20*24*time.Hour).Unix(), now, "")
	if st.State != StateUnavailable {
		t.Fatalf("20 天没回连即使证书未过期也应降级，实际 %s", st.State)
	}
}

func TestDegraded(t *testing.T) {
	for _, s := range []State{StateUnlicensed, StateGrace, StateUnavailable} {
		if !(&Status{State: s}).Degraded() {
			t.Errorf("%s 应视为降级", s)
		}
	}
	if (&Status{State: StateActive}).Degraded() {
		t.Error("active 不应视为降级")
	}
}
