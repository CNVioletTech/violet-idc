package order_service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

// 「新订单已创建」外发有上限：同一客户一小时最多 5 条，超过的合并（#124 plug-04）。站内信每单都有。

type noticeSink struct {
	name string
	mu   sync.Mutex
	got  []plugin.NotifyMessage
}

func (f *noticeSink) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: f.name, Type: plugin.TypeNotification, Title: "假" + f.name, Version: "1.0.0"}
}
func (f *noticeSink) Send(_ context.Context, m plugin.NotifyMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, m)
	return nil
}
func (f *noticeSink) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

type noticeStore struct{}

func (noticeStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	return map[string]plugin.State{}, nil
}
func (noticeStore) Save(context.Context, plugin.State) error { return nil }

func TestOrderCreatedNotice_HourlyLimit(t *testing.T) {
	s := newShop(t, "ordnotice")
	ctx := context.Background()
	pm, err := plugin.NewManager(ctx, noticeStore{})
	if err != nil {
		t.Fatal(err)
	}
	oldPM, oldCache := globals.PluginManager, globals.CacheClient
	globals.PluginManager, globals.CacheClient = pm, cache.NewMemory("ordnotice", time.Minute)
	t.Cleanup(func() { globals.PluginManager, globals.CacheClient = oldPM, oldCache })
	mail, sms, ops := &noticeSink{name: "email"}, &noticeSink{name: "sms"}, &noticeSink{name: "webhook"}
	for _, f := range []*noticeSink{mail, sms, ops} {
		plugin.Register(f)
		if err := pm.SetEnabled(ctx, f.name, true); err != nil {
			t.Fatal(err)
		}
	}
	s.Exec(`UPDATE tenants SET contact_email = 'buyer@example.com', contact_phone = '13900009999' WHERE id = $1`, s.tid)
	pid := s.Product("manual", nil, "10")
	inbox := func() (n int) {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1 AND event = 'order.created'`, s.tid).Scan(&n)
		return n
	}
	buy := func(n, total int) {
		t.Helper()
		for i := 0; i < n; i++ {
			if _, _, rc := s.order(pid, nil, 1); rc != code.OrderSuccess {
				t.Fatalf("下单被拦 code=%d", rc)
			}
		}
		// 通知在后台协程里发：等运营渠道收齐（它每单都有）
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && (inbox() < total || ops.count() < total); {
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
	}
	buy(3, 3)
	if mail.count() != 3 || sms.count() != 3 {
		t.Errorf("对照：下 3 单，邮件 %d 封、短信 %d 条，应该各 3", mail.count(), sms.count())
	}
	buy(20, 23)
	if mail.count() != 5 || sms.count() != 5 {
		t.Errorf("一小时下 23 单，邮件 %d 封、短信 %d 条，应该各 5", mail.count(), sms.count())
	}
	if n := inbox(); n != 23 {
		t.Errorf("站内信 %d 条，应该每单一条共 23 条", n)
	}
	if n := ops.count(); n != 23 {
		t.Errorf("运营渠道 %d 条，应该每单一条共 23 条", n)
	}
}
