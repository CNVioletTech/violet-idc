package notify_service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// 群发：站内信人人有；一个人发失败不影响后面的人；运营群里只响一次，不按客户数刷屏（#124 cont-11）。

type bcSink struct {
	name string
	mu   sync.Mutex
	to   []string
	fail string // 发给它就报错
}

func (f *bcSink) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: f.name, Type: plugin.TypeNotification, Title: "假" + f.name, Version: "1.0.0"}
}
func (f *bcSink) Send(_ context.Context, m plugin.NotifyMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != "" && m.To == f.fail {
		return errors.New("mailbox unavailable")
	}
	f.to = append(f.to, m.To)
	return nil
}

func TestBroadcast(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, true)()
	oldPause := broadcastPause
	broadcastPause = time.Millisecond
	t.Cleanup(func() { broadcastPause = oldPause })
	mail := &bcSink{name: "email"}
	plugin.Register(mail)
	if err := globals.PluginManager.SetEnabled(ctx, "email", true); err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("bc%d", time.Now().UnixNano())
	const total = broadcastBatch + 5 // 跨一批
	var ids []int64
	for i := 0; i < total; i++ {
		var uid, tid int64
		if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO users (username, password, status, email) VALUES ($1, '', 1, $2) RETURNING id`,
			fmt.Sprintf("%s_%d", tag, i), fmt.Sprintf("%s_%d@example.com", tag, i)).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, tag).Scan(&tid); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tid)
	}
	t.Cleanup(func() {
		for _, q := range []string{`DELETE FROM tenant_messages WHERE tenant_id = ANY($1)`, `DELETE FROM notification_logs WHERE tenant_id = ANY($1)`,
			`WITH t AS (DELETE FROM tenants WHERE id = ANY($1) RETURNING user_id) DELETE FROM users WHERE id IN (SELECT user_id FROM t)`} {
			if _, err := globals.DB.Pool.Exec(ctx, q, ids); err != nil {
				t.Logf("清理: %v", err)
			}
		}
	})
	mail.fail = fmt.Sprintf("%s_3@example.com", tag)

	// 用 order.created：默认的运营推送清单里就有它
	res := Broadcast(ctx, ids, Notice{Event: EventOrderCreated, Subject: "公告", Content: "正文", SkipNoRcp: true})
	if res.Total != total || res.Inbox != total || res.Sent != total-1 {
		t.Errorf("应发 %d、站内信 %d、外发成功 %d；应该 %d / %d / %d", res.Total, res.Inbox, res.Sent, total, total, total-1)
	}
	if len(mail.to) != total-1 {
		t.Errorf("邮件发了 %d 封，应该 %d 封", len(mail.to), total-1)
	}
	if n := fake.count(); n != 1 {
		t.Errorf("运营群里响了 %d 次，应该只响一次", n)
	}
	var inbox int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = ANY($1)`, ids).Scan(&inbox); err != nil {
		t.Fatal(err)
	}
	if inbox != total {
		t.Errorf("站内信 %d 条，应该每人一条共 %d 条", inbox, total)
	}
}
