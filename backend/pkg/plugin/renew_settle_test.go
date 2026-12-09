package plugin

// 续完重读到期日，上游异步处理续费时先等一会儿再判（复查第四轮 N-1）。
//
// 本平台作为上游开了消息队列时，付完款由后台消费者去延长到期时间，下游马上读常常还是旧值，原来会被判成
// 「到期日没往后走」转待人工并告警（误报）。现在没往后走就隔一两秒再读，读到往后走了就算续上；
// 等满上限（一次续费同步合计 10 秒）还没变才转人工。

import (
	"context"
	"errors"
	"testing"
	"time"
)

// lagReader 假上游的到期日：apply 之后要再被读 lag 次才看得到新值（模拟后台异步处理）。
type lagReader struct {
	due     time.Time
	pending time.Time // 已付款、还没生效的新到期日
	waiting int       // 还要被读几次才生效
	lag     int
	reads   int
}

func (r *lagReader) apply(next time.Time) { r.pending, r.waiting = next, r.lag }

func (r *lagReader) read() (time.Time, error) {
	r.reads++
	if !r.pending.IsZero() {
		if r.waiting == 0 {
			r.due, r.pending = r.pending, time.Time{}
		} else {
			r.waiting--
		}
	}
	return r.due, nil
}

func TestRenewSettleDelaysBounded(t *testing.T) {
	var sum time.Duration
	for _, d := range RenewSettleDelays {
		if d < time.Second || d > 3*time.Second {
			t.Fatalf("每次隔一两秒再读，得到 %s", d)
		}
		sum += d
	}
	if sum > 10*time.Second || len(RenewSettleDelays) < 3 {
		t.Fatalf("一次续费同步里合计最多等 10 秒、至少再读 3 次: 合计 %s，%d 次", sum, len(RenewSettleDelays))
	}
}

func TestReadAdvanced(t *testing.T) {
	shortSettle(t)
	ctx := context.Background()
	before := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	after := before.AddDate(0, 1, 0)

	// 前两次读到旧值、第三次读到新值：算续上了，读了 3 次
	r := &lagReader{due: before, lag: 2}
	r.apply(after)
	if got, err := ReadAdvanced(ctx, before, r.read); err != nil || !got.Equal(after) || r.reads != 3 {
		t.Fatalf("第三次读到新值应算续上: got=%v err=%v reads=%d", got, err, r.reads)
	}

	// 一直是旧值：等满上限再判，一共读 1 + 间隔数 次，返回旧值（调用方转人工）
	r = &lagReader{due: before}
	start := time.Now()
	if got, err := ReadAdvanced(ctx, before, r.read); err != nil || !got.Equal(before) || r.reads != 1+len(RenewSettleDelays) {
		t.Fatalf("一直是旧值应读满 %d 次后返回旧值: got=%v err=%v reads=%d", 1+len(RenewSettleDelays), got, err, r.reads)
	}
	if el := time.Since(start); el > time.Second {
		t.Fatalf("等待应受间隔之和约束，实际 %s", el)
	}

	// 马上就往后走了：只读一次，不等
	r = &lagReader{due: after}
	if _, err := ReadAdvanced(ctx, before, r.read); err != nil || r.reads != 1 {
		t.Fatalf("已经往后走了应只读一次: reads=%d err=%v", r.reads, err)
	}

	// 等的时候读失败：马上返回错误，不再读
	reads := 0
	_, err := ReadAdvanced(ctx, before, func() (time.Time, error) {
		reads++
		if reads == 2 {
			return time.Time{}, errors.New("读上游超时（测试）")
		}
		return before, nil
	})
	if err == nil || reads != 2 {
		t.Fatalf("读失败应马上返回: reads=%d err=%v", reads, err)
	}

	// ctx 结束：不等了，返回 ctx 的错误
	RenewSettleDelays = []time.Duration{time.Hour}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ReadAdvanced(cctx, before, (&lagReader{due: before}).read); !errors.Is(err, context.Canceled) {
		t.Fatalf("ctx 结束应返回 ctx 的错误: %v", err)
	}
}

// 一期一期续：每期付完都要等两次读才生效，照样续得正好，不转人工。
func TestRenewOneByOneWaitsForAsyncUpstream(t *testing.T) {
	shortSettle(t)
	from := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	r := &lagReader{due: from, lag: 2}
	renewed := 0
	out, err := RenewOneByOne(context.Background(), from, RenewTarget{Until: from.AddDate(0, 3, 0), LocalFrom: from}, MonthsStep(from, 1),
		r.read, func() error { renewed++; r.apply(r.due.AddDate(0, 1, 0)); return nil })
	if err != nil || out.Periods != 3 || renewed != 3 || !out.UpstreamAfter.Equal(from.AddDate(0, 3, 0)) {
		t.Fatalf("上游异步处理时应等到生效再判，续 3 期: out=%+v renewed=%d err=%v", out, renewed, err)
	}
}

// 合计等待有上限：每期都要等很久才生效时，等待额度用完就不再等，按「没往后走」转人工，不会无限拖下去。
func TestRenewOneByOneSettleBudget(t *testing.T) {
	old := RenewSettleDelays
	RenewSettleDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond} // 合计 3 毫秒
	t.Cleanup(func() { RenewSettleDelays = old })
	from := time.Date(2027, 1, 10, 14, 30, 0, 0, time.UTC)
	r := &lagReader{due: from, lag: 2} // 每期要等两次
	renewed := 0
	_, err := RenewOneByOne(context.Background(), from, RenewTarget{Until: from.AddDate(0, 3, 0), LocalFrom: from}, MonthsStep(from, 1),
		r.read, func() error { renewed++; r.apply(r.due.AddDate(0, 1, 0)); return nil })
	// 第 1 期用掉 2 毫秒，第 2 期只剩 1 毫秒、等一次后额度用完，判成没往后走
	if !errors.Is(err, ErrNeedsManual) || renewed != 2 {
		t.Fatalf("等待额度用完应转人工: renewed=%d err=%v", renewed, err)
	}
}
