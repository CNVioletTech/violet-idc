package alert

import (
	"testing"
	"time"
)

func TestFailOpenLogThrottlePerGuard(t *testing.T) {
	failOpenMu.Lock()
	failOpenLast = map[string]time.Time{}
	failOpenMu.Unlock()

	base := time.Now()
	if !failOpenShouldLog("a", base) {
		t.Fatal("首条应打日志")
	}
	if failOpenShouldLog("a", base.Add(time.Minute)) {
		t.Fatal("5 分钟内同一闸不应重复打")
	}
	if !failOpenShouldLog("b", base.Add(time.Minute)) {
		t.Fatal("不同闸各自节流")
	}
	if !failOpenShouldLog("a", base.Add(failOpenLogInterval+time.Second)) {
		t.Fatal("超过间隔应再打")
	}
}
