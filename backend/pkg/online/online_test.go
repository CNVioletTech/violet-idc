package online

import (
	"testing"
	"time"
)

// 强制下线必须能踢掉**全部**设备：Touch 记的是令牌集合，不是最后一张。
// 只记一张时，管理员点「强制下线」只吊销了最后活跃那台设备的令牌，
// 账号被盗/员工离职这类场景下真正要踢的那几台一次都没被打断。
func TestTouchKeepsAllDeviceTokens(t *testing.T) {
	tr := &Tracker{ttl: time.Hour}
	exp := time.Now().Add(time.Hour)
	tr.Touch(1, "u", "10.0.0.1", Token{JTI: "phone", ExpiresAt: exp})
	tr.Touch(1, "u", "10.0.0.2", Token{JTI: "web", ExpiresAt: exp})
	tr.Touch(1, "u", "10.0.0.3", Token{JTI: "desktop", ExpiresAt: exp})

	sess := tr.Session(1)
	if sess == nil {
		t.Fatal("会话丢失")
	}
	got := map[string]bool{}
	for _, tok := range sess.Tokens {
		got[tok.JTI] = true
	}
	for _, want := range []string{"phone", "web", "desktop"} {
		if !got[want] {
			t.Fatalf("令牌 %s 未被记住，实际集合 %v", want, got)
		}
	}
}

// 同一张令牌反复请求只占一个位，且 exp 用最新的（刷新会延长 exp）。
func TestTouchUpsertsSameJTI(t *testing.T) {
	tr := &Tracker{ttl: time.Hour}
	early := time.Now().Add(time.Hour)
	later := time.Now().Add(2 * time.Hour)
	tr.Touch(1, "u", "ip", Token{JTI: "a", ExpiresAt: early})
	tr.Touch(1, "u", "ip", Token{JTI: "a", ExpiresAt: later})

	toks := tr.Session(1).Tokens
	if len(toks) != 1 {
		t.Fatalf("同一 jti 应只占一个位，实际 %d 个", len(toks))
	}
	if !toks[0].ExpiresAt.Equal(later) {
		t.Fatalf("exp 未被刷新: %v", toks[0].ExpiresAt)
	}
}

// 无令牌的 Touch（匿名路径/解析不到声明）不得抹掉已记下的令牌，
// 否则强制下线会退化成空操作。
func TestTouchWithoutTokenKeepsSet(t *testing.T) {
	tr := &Tracker{ttl: time.Hour}
	tr.Touch(1, "u", "ip", Token{JTI: "a", ExpiresAt: time.Now().Add(time.Hour)})
	tr.Touch(1, "u", "ip")
	if len(tr.Session(1).Tokens) != 1 {
		t.Fatal("无令牌的 Touch 抹掉了令牌集合")
	}
}

// 集合有上限，超出按 exp 最早的先淘汰；已过期的顺手清掉。
func TestTokenSetBounded(t *testing.T) {
	tr := &Tracker{ttl: time.Hour}
	base := time.Now()
	for i := 0; i < maxSessionTokens*3; i++ {
		tr.Touch(1, "u", "ip", Token{
			JTI:       string(rune('a' + i)),
			ExpiresAt: base.Add(time.Duration(i+1) * time.Hour),
		})
	}
	toks := tr.Session(1).Tokens
	if len(toks) != maxSessionTokens {
		t.Fatalf("集合未封顶: %d", len(toks))
	}
	// 留下的应当是 exp 最晚的那批
	for _, tok := range toks {
		if tok.ExpiresAt.Before(base.Add(time.Duration(maxSessionTokens*2) * time.Hour)) {
			t.Fatalf("淘汰顺序不对，留下了 exp 过早的令牌: %v", tok)
		}
	}
}

func TestExpiredTokensDropped(t *testing.T) {
	tr := &Tracker{ttl: time.Hour}
	tr.Touch(1, "u", "ip", Token{JTI: "dead", ExpiresAt: time.Now().Add(-time.Minute)})
	tr.Touch(1, "u", "ip", Token{JTI: "live", ExpiresAt: time.Now().Add(time.Hour)})
	toks := tr.Session(1).Tokens
	if len(toks) != 1 || toks[0].JTI != "live" {
		t.Fatalf("过期令牌未被清理: %v", toks)
	}
}
