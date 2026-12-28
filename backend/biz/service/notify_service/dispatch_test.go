package notify_service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"
)

// ---- 测试替身：内存态插件管理器 + 假企微插件 ----

type memStore struct{ states map[string]plugin.State }

func (m *memStore) LoadAll(context.Context) (map[string]plugin.State, error) {
	out := map[string]plugin.State{}
	for k, v := range m.states {
		out[k] = v
	}
	return out, nil
}
func (m *memStore) Save(_ context.Context, s plugin.State) error { m.states[s.Name] = s; return nil }

// fakeWecom 顶着运营渠道的名字（IsOpsChannel 按名字判定），记录 Send 调用。
type fakeWecom struct {
	mu    sync.Mutex
	calls []plugin.NotifyMessage
	err   error
}

func (*fakeWecom) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "wecom", Type: plugin.TypeNotification, Title: "fake wecom", Version: "0"}
}
func (f *fakeWecom) Send(_ context.Context, msg plugin.NotifyMessage) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, msg)
	return f.err
}
func (f *fakeWecom) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.calls) }

var (
	fakeOnce sync.Once
	fake     = &fakeWecom{}
)

// useFakeWecom 注册假企微插件（进程内只注册一次），并把全局插件管理器换成内存态；
// enabled 决定假插件是否启用。返回恢复函数。
func useFakeWecom(t *testing.T, enabled bool) func() {
	t.Helper()
	fakeOnce.Do(func() { plugin.Register(fake) })
	fake.mu.Lock()
	fake.calls, fake.err = nil, nil
	fake.mu.Unlock()
	store := &memStore{states: map[string]plugin.State{
		"wecom": {Name: "wecom", Enabled: enabled, Config: map[string]string{"key": "x"}},
	}}
	m, err := plugin.NewManager(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = m
	return func() { globals.PluginManager = old }
}

type logRow struct {
	Channel, Recipient, Error string
	Status                    int
}

func readLogs(t *testing.T, ctx context.Context, event string) []logRow {
	t.Helper()
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT channel, recipient, status, error FROM notification_logs WHERE event = $1 ORDER BY id`, event)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []logRow
	for rows.Next() {
		var r logRow
		if err := rows.Scan(&r.Channel, &r.Recipient, &r.Status, &r.Error); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func needDB(t *testing.T) context.Context {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: no db")
	}
	return context.Background()
}

// 运营渠道被 notify.ops_events 白名单挡住时：不发送，但要落一条"已跳过"日志说明原因。
// 这是"新订单企微没通知"最常见的成因，没日志根本查不到。
func TestDispatch_OpsWhitelistBlockedWritesSkippedLog(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, true)()
	// 用一个不可能出现在白名单里的事件名（既不在默认清单，也不会有人配进 config 表）
	event := "unit.test.blocked." + time.Now().Format("150405.000")
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1`, event)

	ok, results := DispatchResults(ctx, &Notice{Event: event, Subject: "s", Content: "c"})
	if ok {
		t.Fatal("被白名单挡住不应算成功")
	}
	if fake.count() != 0 {
		t.Fatalf("被挡住不应调用插件 Send，实际调用 %d 次", fake.count())
	}
	logs := readLogs(t, ctx, event)
	if len(logs) != 1 {
		t.Fatalf("应落 1 条跳过日志，实际 %d 条: %+v", len(logs), logs)
	}
	if logs[0].Channel != "wecom" || logs[0].Status != pushSkipped || logs[0].Error != skipOpsNotWanted {
		t.Fatalf("跳过日志内容不对: %+v", logs[0])
	}
	if len(results) != 1 || !results[0].Skipped || results[0].Channel != "wecom" || results[0].Error != skipOpsNotWanted {
		t.Fatalf("结果明细不对: %+v", results)
	}
}

// notify.test 不受白名单限制：后台「通知测试」必须能到企微，并留成功日志。
func TestDispatch_NotifyTestBypassesOpsWhitelist(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, true)()
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1 AND channel = 'wecom' AND subject = $2`,
		EventNotifyTest, "unit-test-subject")

	ok, results := DispatchResults(ctx, &Notice{
		Event: EventNotifyTest, Subject: "unit-test-subject", Content: "c",
		Channels: []string{"wecom"}, SkipNoRcp: true,
	})
	if !ok {
		t.Fatalf("notify.test 应发送成功: %+v", results)
	}
	if fake.count() != 1 {
		t.Fatalf("插件 Send 应被调用 1 次，实际 %d", fake.count())
	}
	if len(results) != 1 || !results[0].OK || results[0].Channel != "wecom" {
		t.Fatalf("结果明细不对: %+v", results)
	}
	var st int
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status FROM notification_logs WHERE event = $1 AND channel = 'wecom' AND subject = $2 ORDER BY id DESC LIMIT 1`,
		EventNotifyTest, "unit-test-subject").Scan(&st); err != nil {
		t.Fatalf("应有成功日志: %v", err)
	}
	if st != pushSuccess {
		t.Fatalf("日志状态 = %d，期望成功", st)
	}
}

// 插件 Send 报错：错误原话进结果明细（通知测试接口据此回显给管理员）。
func TestDispatch_SendErrorSurfacedInResults(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, true)()
	fake.mu.Lock()
	fake.err = errors.New("wecom: errcode=93000 invalid webhook url")
	fake.mu.Unlock()
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1 AND channel = 'wecom' AND subject = $2`,
		EventNotifyTest, "unit-test-err")

	ok, results := DispatchResults(ctx, &Notice{
		Event: EventNotifyTest, Subject: "unit-test-err", Content: "c", Channels: []string{"wecom"}, SkipNoRcp: true,
	})
	if ok || len(results) != 1 || results[0].OK || results[0].Error != "wecom: errcode=93000 invalid webhook url" {
		t.Fatalf("发送失败应原样带回错误: ok=%v %+v", ok, results)
	}
}

// 一个通知插件都没启用：留一条 channel="-" 的跳过日志；指定了渠道则点名是哪个插件没启用。
func TestDispatch_NoEnabledPluginWritesSkippedLog(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, false)()
	event := "unit.test.noplugin." + time.Now().Format("150405.000")
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1`, event)

	if ok, _ := DispatchResults(ctx, &Notice{Event: event, Subject: "s", Content: "c"}); ok {
		t.Fatal("无插件不应算成功")
	}
	ok, results := DispatchResults(ctx, &Notice{Event: event, Subject: "s", Content: "c", Channels: []string{"wecom"}})
	if ok || len(results) != 1 || !results[0].Skipped {
		t.Fatalf("指定渠道未启用应跳过: %+v", results)
	}
	logs := readLogs(t, ctx, event)
	if len(logs) != 2 {
		t.Fatalf("应落 2 条跳过日志，实际 %d: %+v", len(logs), logs)
	}
	if logs[0].Channel != "-" || logs[0].Status != pushSkipped || logs[0].Error != skipNoEnabledPlugin {
		t.Fatalf("无插件跳过日志不对: %+v", logs[0])
	}
	if logs[1].Channel != "wecom" || logs[1].Status != pushSkipped || logs[1].Error != "通知插件未启用: wecom" {
		t.Fatalf("指定渠道跳过日志不对: %+v", logs[1])
	}
}

// 演示站保护（#124 cont-10）：演示模式下绝不调用任何外部通知插件 Send（含普通分发与模板测试），
// 仅写跳过日志且保留站内信能力；非演示模式下恢复正常发送。
func TestDispatch_DemoModeSkipsExternalSend(t *testing.T) {
	ctx := needDB(t)
	defer useFakeWecom(t, true)()
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{license.FeatureDemo}})
	defer license.SetStatusForTest(nil)

	event := EventNotifyTest
	subj := "unit-test-demo-skip-" + time.Now().Format("150405.000")
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM notification_logs WHERE event = $1 AND subject = $2`, event, subj)

	ok, results := DispatchResults(ctx, &Notice{
		Event: event, Subject: subj, Content: "demo-body",
		Channels: []string{"wecom"}, SkipNoRcp: true,
	})
	if ok {
		t.Fatalf("演示模式下外发不应成功: %+v", results)
	}
	if fake.count() != 0 {
		t.Fatalf("演示模式下绝不能调用插件 Send，实际调用 %d 次", fake.count())
	}
	if len(results) != 1 || !results[0].Skipped || results[0].Error != skipDemoMode {
		t.Fatalf("演示模式结果明细不对: %+v", results)
	}
	var st int
	var errMsg string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status, error FROM notification_logs WHERE event = $1 AND subject = $2 ORDER BY id DESC LIMIT 1`,
		event, subj).Scan(&st, &errMsg); err != nil {
		t.Fatalf("演示模式应留跳过日志: %v", err)
	}
	if st != pushSkipped || errMsg != skipDemoMode {
		t.Fatalf("演示模式日志不对: status=%d error=%q", st, errMsg)
	}

	if _, err := SendTemplateTest(ctx, 1, ChannelEmail, event, "test@example.com", ""); err == nil || err.Error() != skipDemoMode {
		t.Fatalf("演示模式模板测试应直接拦截，实际 err=%v", err)
	}
	if fake.count() != 0 {
		t.Fatalf("模板测试被拦截后插件 Send 仍应为 0 次，实际 %d", fake.count())
	}
}
