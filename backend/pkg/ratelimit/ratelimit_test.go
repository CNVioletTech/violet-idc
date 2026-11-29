package ratelimit

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// TestAllow_BurstThenRefill 基本行为：先放 burst 个，再拒，等一会儿又放。
// 上限改造不能把最基本的限流语义改坏。
func TestAllow_BurstThenRefill(t *testing.T) {
	tb := NewTokenBucket(100, 3, time.Minute)
	defer tb.Close()

	for i := 0; i < 3; i++ {
		if !tb.Allow("1.2.3.4") {
			t.Fatalf("第 %d 次应放行", i+1)
		}
	}
	if tb.Allow("1.2.3.4") {
		t.Fatal("burst 用尽后应拒绝")
	}

	time.Sleep(30 * time.Millisecond) // 100/s 下够攒回至少 1 个令牌
	if !tb.Allow("1.2.3.4") {
		t.Fatal("等待后应重新放行")
	}
}

// TestAllow_KeysAreIsolated 不同 key 各自计数，别因为加了全局上限就串桶
func TestAllow_KeysAreIsolated(t *testing.T) {
	tb := NewTokenBucket(0.2, 1, time.Minute)
	defer tb.Close()

	if !tb.Allow("a") || !tb.Allow("b") {
		t.Fatal("两个不同 key 的首次请求都应放行")
	}
	if tb.Allow("a") {
		t.Fatal("key a 的令牌已用尽，应拒绝")
	}
	if tb.Allow("b") {
		t.Fatal("key b 的令牌已用尽，应拒绝")
	}
}

// TestMaxKeys_MapDoesNotGrowUnbounded 本次改造的核心：
// 无穷多个不同 key 打进来，map 不能跟着无穷长。
// 这是原来那版的内存风险 —— 分布式源 IP 每个建一个桶，只进不出。
func TestMaxKeys_MapDoesNotGrowUnbounded(t *testing.T) {
	const maxKeys = 50
	// rate=0：令牌永不回满，从而屏蔽"回满即可删"这条淘汰路径，
	// 逼出真正的上限行为（否则测的是淘汰而不是上限）
	tb := NewTokenBucketWithMaxKeys(0, 1, time.Hour, maxKeys)
	defer tb.Close()

	for i := 0; i < maxKeys*20; i++ {
		tb.Allow(fmt.Sprintf("ip-%d", i))
	}

	if got := tb.Len(); got > maxKeys {
		t.Fatalf("map 条目数 %d 超过上限 %d", got, maxKeys)
	}
	if tb.OverflowCount() == 0 {
		t.Fatal("撑满后应记录溢出次数，否则限流降级了也没人知道")
	}
}

// TestMaxKeys_OverflowFailsOpen 撑满之后新 key 走"放行"而不是"拒绝"。
//
// 这是本次改造唯一需要权衡的默认值，也是最容易被后人"顺手改成拒绝"的地方，
// 所以用测试钉死：拒绝会把限流器变成 DoS 放大器 —— 攻击者用 maxKeys 个 IP 灌满 map，
// 之后每一个没进过 map 的正常用户都会被 100% 拒绝（全局限流挂在所有路由上，
// 那就是整站不可用）。放行的代价只是"map 满期间新 key 不受限"，
// 即退化回加上限之前的行为，而占着名额的恰恰是仍在消耗配额的攻击源，它们依然被限着。
func TestMaxKeys_OverflowFailsOpen(t *testing.T) {
	const maxKeys = 10
	tb := NewTokenBucketWithMaxKeys(0, 1, time.Hour, maxKeys)
	defer tb.Close()

	// 先把 map 灌满，且每个桶的令牌都耗光（rate=0，永远回不满，淘汰不掉）
	for i := 0; i < maxKeys; i++ {
		key := fmt.Sprintf("filler-%d", i)
		tb.Allow(key)
		tb.Allow(key)
	}

	before := tb.OverflowCount()
	for i := 0; i < 100; i++ {
		if !tb.Allow(fmt.Sprintf("newcomer-%d", i)) {
			t.Fatal("map 满时新 key 必须放行：拒绝等于让攻击者用一把 IP 关掉整个服务")
		}
	}
	if tb.OverflowCount()-before != 100 {
		t.Errorf("100 次溢出放行应被计数, 实际增加 %d", tb.OverflowCount()-before)
	}

	// 关键：溢出放行只影响新 key，已经在 map 里、正在消耗配额的老 key 仍然被限
	if tb.Allow("filler-0") {
		t.Fatal("已在 map 中的 key 不该因为溢出而跟着被放行")
	}
}

// TestMaxKeys_FullBucketsAreEvicted 令牌已回满的桶与"不存在"完全等价，
// 撑到上限时优先删它们，删掉不损失任何限流效果。
// 这条淘汰路径是让上限极少被真正触到的原因：攻击者换 IP 打一枪就走，
// 那些桶几秒后就回满，自然被回收。
func TestMaxKeys_FullBucketsAreEvicted(t *testing.T) {
	const maxKeys = 20
	tb := NewTokenBucketWithMaxKeys(1000, 2, time.Hour, maxKeys)
	defer tb.Close()

	for i := 0; i < maxKeys; i++ {
		tb.Allow(fmt.Sprintf("hit-and-run-%d", i))
	}
	if tb.Len() != maxKeys {
		t.Fatalf("此时应正好装满, 实际 %d", tb.Len())
	}

	// 等令牌回满（rate=1000/s，几毫秒足够），且越过 evictInterval 的清扫节流
	time.Sleep(evictInterval + 100*time.Millisecond)

	before := tb.OverflowCount()
	if !tb.Allow("newcomer") {
		t.Fatal("新 key 应放行")
	}
	if tb.OverflowCount() != before {
		t.Error("回满的桶应被淘汰腾出位置，不该走溢出降级")
	}
	if tb.Len() > maxKeys {
		t.Errorf("淘汰后条目数 %d 仍超上限", tb.Len())
	}
}

// TestSweep_CountStaysConsistent 计数必须跟着 map 一起减，
// 只增不减的话跑一阵子就永远处于"满员"状态，限流等于全局关闭。
func TestSweep_CountStaysConsistent(t *testing.T) {
	tb := NewTokenBucketWithMaxKeys(1000, 5, time.Hour, 1000)
	defer tb.Close()

	for i := 0; i < 100; i++ {
		tb.Allow(fmt.Sprintf("k-%d", i))
	}
	if tb.Len() != 100 {
		t.Fatalf("应有 100 条, 实际 %d", tb.Len())
	}

	time.Sleep(50 * time.Millisecond) // 令牌回满
	tb.sweep(time.Now())

	if tb.Len() != 0 {
		t.Errorf("回满的桶应全部清掉, 实际 %d", tb.Len())
	}
	var n int
	tb.buckets.Range(func(_, _ any) bool { n++; return true })
	if n != tb.Len() {
		t.Errorf("计数 %d 与 map 实际条目 %d 不一致", tb.Len(), n)
	}
}

// TestSweep_IdleFallbackForZeroRate rate<=0 时令牌永远回不满，
// "回满即删"这条路走不通，得靠闲置时间兜底，否则那种配置下 map 只进不出。
func TestSweep_IdleFallbackForZeroRate(t *testing.T) {
	tb := NewTokenBucketWithMaxKeys(0, 1, 10*time.Millisecond, 1000)
	defer tb.Close()

	tb.Allow("stale")
	if tb.Len() != 1 {
		t.Fatalf("应有 1 条, 实际 %d", tb.Len())
	}

	time.Sleep(30 * time.Millisecond)
	tb.sweep(time.Now())

	if tb.Len() != 0 {
		t.Errorf("闲置超过 TTL 的桶应被清掉, 实际 %d", tb.Len())
	}
}

// TestAllow_NormalUserUnaffectedByFloodedMap 正常用户不受牵连：
// 哪怕有人在旁边狂灌不同 key 把 map 打满，一个低频的正常 key 该放行还是放行。
// 这正是登录限流的现场 —— 被扫号的同时管理员还得能登进来。
func TestAllow_NormalUserUnaffectedByFloodedMap(t *testing.T) {
	// 参数照搬登录限流：每 5 秒 1 个令牌，突发 5
	tb := NewTokenBucketWithMaxKeys(0.2, 5, 10*time.Minute, 100)
	defer tb.Close()

	for i := 0; i < 10000; i++ {
		tb.Allow(fmt.Sprintf("attacker-%d", i))
	}

	if !tb.Allow("normal-user") {
		t.Fatal("map 被打满时正常用户的首次请求仍必须放行")
	}
	if tb.Len() > 100 {
		t.Errorf("map 条目数 %d 超过上限", tb.Len())
	}
}

// TestAllow_ConcurrentDoesNotExceedCapMuch 并发下 count 与 map 不是同一把锁，
// 允许短暂超出上限，但必须是"多几条"而不是"没有上限"。
func TestAllow_ConcurrentDoesNotExceedCapMuch(t *testing.T) {
	const maxKeys = 200
	tb := NewTokenBucketWithMaxKeys(0, 1, time.Hour, maxKeys)
	defer tb.Close()

	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				tb.Allow(fmt.Sprintf("g%d-i%d", g, i))
			}
		}(g)
	}
	wg.Wait()

	// 16 个 goroutine 各自可能在同一瞬间越过检查，容忍这个量级的超出
	if got := tb.Len(); got > maxKeys+64 {
		t.Fatalf("并发下条目数 %d 远超上限 %d", got, maxKeys)
	}
	var n int
	tb.buckets.Range(func(_, _ any) bool { n++; return true })
	if n > maxKeys+64 {
		t.Fatalf("map 实际条目 %d 远超上限 %d", n, maxKeys)
	}
}

// TestClose_Idempotent Close 重复调用不能 panic（关闭已关闭的 channel）
func TestClose_Idempotent(t *testing.T) {
	tb := NewTokenBucket(1, 1, time.Minute)
	tb.Close()
	tb.Close()
}
