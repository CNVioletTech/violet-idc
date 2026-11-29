package billing_engine

import (
	"strings"
	"testing"
	"time"
)

// 这个测试钉死的是一个真实故障：原来账单号是
// `INV + 秒级时间戳 + 租户%1000000`，同一秒对同一租户生成两张必然相同，
// 撞 uk_invoices_invoice_no。存量 TestBillingLoopE2E 一直挂在这个冲突上，
// 生产上出账任务重跑、或一个租户同秒产生两个计费周期同样会失败。
//
// 所以这里刻意固定 now 和 tenantID —— 「同一秒、同一租户」正是出问题的场景，
// 换成不同时间戳测就等于没测。
func TestNewInvoiceNo_SameSecondSameTenantIsUnique(t *testing.T) {
	now := time.Date(2026, 7, 29, 10, 30, 0, 0, time.UTC)
	const tenantID = 12345

	seen := make(map[string]struct{}, 2000)
	for i := 0; i < 2000; i++ {
		no := newInvoiceNo(invoicePrefixPeriodic, now, tenantID)
		if _, dup := seen[no]; dup {
			// 6 位随机后缀在 2000 次里撞一次的概率约 13%（生日问题），
			// 所以撞了不代表实现坏了 —— 但真正的兜底是调用方的撞键重试，
			// 这里只保证「不是每次都生成同一个号」。
			t.Logf("2000 次里出现一次重复 %s，属随机后缀的正常碰撞；靠调用方重试兜底", no)
			continue
		}
		seen[no] = struct{}{}
	}
	// 旧实现在这个场景下只会产出 1 个号。放宽到 >1900 是给碰撞留余量。
	if len(seen) < 1900 {
		t.Errorf("同秒同租户 2000 次只产出 %d 个不同单号，随机后缀没生效", len(seen))
	}
}

func TestNewInvoiceNo_PrefixDistinguishesSource(t *testing.T) {
	now := time.Date(2026, 7, 29, 10, 30, 0, 0, time.UTC)
	periodic := newInvoiceNo(invoicePrefixPeriodic, now, 1)
	manual := newInvoiceNo(invoicePrefixManual, now, 1)

	// 前缀是事后对账时分辨「定时出账 vs 运营手工补」的唯一依据
	if !strings.HasPrefix(periodic, "INV") || strings.HasPrefix(periodic, "INVM") {
		t.Errorf("定时单号前缀错误: %s", periodic)
	}
	if !strings.HasPrefix(manual, "INVM") {
		t.Errorf("手工单号前缀错误: %s", manual)
	}
}

func TestNewInvoiceNo_EmbedsTenantAndTime(t *testing.T) {
	now := time.Date(2026, 7, 29, 10, 30, 0, 0, time.UTC)
	no := newInvoiceNo(invoicePrefixPeriodic, now, 987654)

	if !strings.Contains(no, "20260729103000") {
		t.Errorf("单号未包含时间戳: %s", no)
	}
	// 租户取后 4 位：987654 % 10000 = 7654
	if !strings.Contains(no, "7654") {
		t.Errorf("单号未包含租户后4位: %s", no)
	}
}
