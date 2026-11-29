package selfupdate

import (
	"strconv"
	"strings"
	"testing"
)

// 与授权服务器 internal/release 的同名测试保持一致 ——
// 两边比出不同结果的话，会出现「服务端说有新版、客户端说已是最新」
// 这种谁也说不清的状态。
func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"v1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.1.0", "1.0.9", 1},
		{"2.0.0", "1.99.99", 1},
		{"1.0.0", "1.0.1", -1},
		// 字典序会把 1.10.0 判在 1.2.0 之前，这里必须按数字比
		{"1.10.0", "1.2.0", 1},
		{"1.2", "1.2.0", 0},
		{"1.2", "1.2.1", -1},
		{"1.0.0-rc1", "1.0.0", -1},
		{"1.0.0", "1.0.0-rc1", 1},
		{"1.0.0-rc1", "1.0.0-rc2", -1},
		{"1.0.1-rc1", "1.0.0", 1},
		// 构建元数据（+...）按 SemVer 2.0 不影响版本大小（与授权服务器一致）
		{"1.0.0+20130313", "1.0.0", 0},
		{"1.0.0-rc1+build1", "1.0.0-rc1+build2", 0},
		// 四段：代.功能.小版.修复（2.4.0.0 起）；三段等价于第四段为 0
		{"2.4.0", "2.4.0.0", 0},
		{"2.4.0.1", "2.4.0", 1},
		{"2.4.1.0", "2.4.0.9", 1},
		{"2.5.0.0", "2.4.9.9", 1},
		{"3.2.6.1", "3.2.6.0", 1},
		{"2.4.0.10", "2.4.0.9", 1},
		{"2.4.0.1-rc1", "2.4.0.1", -1},
		{"2.4.0.1-rc1", "2.4.0.0", 1},
		{"2.4.0.1+build7", "2.4.0.1", 0},
		// 超过四段的部分忽略
		{"1.2.3.4.5", "1.2.3.4", 0},
		// 脏输入不该 panic
		{"", "1.0.0", -1},
		{"abc", "1.0.0", -1},
		{"1.x.3", "1.0.3", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q,%q)=%d 期望 %d", c.a, c.b, got, c.want)
		}
	}
}

// legacyCompare 是 2.4.0.0 之前客户端里的比较逻辑（只认三段，SplitN(v, ".", 3)），
// 原样留在这里锁住一个结论：已装 2.3.x 的客户拿到四段号时仍能判断出「有新版」。
func legacyCompare(a, b string) int {
	split := func(v string) [3]int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, "-+"); i >= 0 {
			v = v[:i]
		}
		var out [3]int
		for i, part := range strings.SplitN(v, ".", 3) {
			out[i], _ = strconv.Atoi(strings.TrimSpace(part))
		}
		return out
	}
	an, bn := split(a), split(b)
	for i := 0; i < 3; i++ {
		if an[i] != bn[i] {
			if an[i] < bn[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func TestLegacyClientSeesFourPartUpgrade(t *testing.T) {
	for _, latest := range []string{"2.4.0.0", "2.4.1.0", "2.5.2.1", "3.0.0.0"} {
		if legacyCompare(latest, "2.3.4") <= 0 {
			t.Errorf("2.3.4 的老客户端看不到 %s", latest)
		}
	}
	// 反例：同一「功能」位上第三段非 0 的四段号，老客户端会读错（2.3.5.0 → 2.3.0）。
	// 所以 2.3 及更早版本线不能再发四段号。
	if legacyCompare("2.3.5.0", "2.3.4") > 0 {
		t.Error("老客户端居然认得 2.3.5.0，这条注意事项可以删了")
	}
}
