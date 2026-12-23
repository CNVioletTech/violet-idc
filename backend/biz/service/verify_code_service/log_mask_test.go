package verify_code_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

type memStates map[string]plugin.State

func (m memStates) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m memStates) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// fakeMail 顶替邮件渠道，记下真正发出去的内容；fail 时把正文带进错误里（有的网关就这么回）。
type fakeMail struct {
	last plugin.NotifyMessage
	fail bool
}

func (*fakeMail) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "email", Type: plugin.TypeNotification, Title: "fake mail", Version: "0"}
}

func (f *fakeMail) Send(_ context.Context, m plugin.NotifyMessage) error {
	f.last = m
	if f.fail {
		return errors.New("网关拒绝：" + m.Content)
	}
	return nil
}

var mailbox = &fakeMail{}

func init() { plugin.Register(mailbox) }

// authz-04：验证码照常发到客户手里，通知外发日志里不留验证码。
func TestVerifyCodeNotInNotifyLog(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	oldCache, oldPM := globals.CacheClient, globals.PluginManager
	t.Cleanup(func() { globals.CacheClient, globals.PluginManager = oldCache, oldPM })
	globals.CacheClient = cache.NewMemory("vclog", time.Minute)
	pm, err := plugin.NewManager(ctx, memStates{"email": {Name: "email", Enabled: true, Config: map[string]string{}}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm

	for _, tc := range []struct {
		name string
		fail bool
		want int
	}{{"发送成功", false, code.VerifyCodeSent}, {"发送失败", true, code.VerifyCodeSendFailed}} {
		t.Run(tc.name, func(t *testing.T) {
			to := fmt.Sprintf("vclog_%d@example.com", time.Now().UnixNano())
			t.Cleanup(func() {
				_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM notification_logs WHERE recipient = $1`, to)
			})
			mailbox.last, mailbox.fail = plugin.NotifyMessage{}, tc.fail
			if got := Send(ctx, SendRequest{Channel: ChannelEmail, Target: to, Scene: SceneReset}); got != tc.want {
				t.Fatalf("Send = %d, want %d", got, tc.want)
			}
			vc := mailbox.last.Vars["code"]
			if len(vc) < 4 || !strings.Contains(mailbox.last.Subject+mailbox.last.Content, vc) {
				t.Fatalf("发出去的邮件里应有验证码: %+v", mailbox.last)
			}
			var row, subject string
			if err := globals.DB.Pool.QueryRow(ctx, `SELECT subject, concat_ws(' ', subject, content, error) FROM notification_logs WHERE recipient = $1`, to).Scan(&subject, &row); err != nil {
				t.Fatalf("应有一条外发日志: %v", err)
			}
			if strings.Contains(row, vc) {
				t.Errorf("外发日志里有验证码明文: %s", row)
			}
			if !strings.Contains(subject, "【重置密码】验证码") {
				t.Errorf("外发日志应看得出发的是哪种验证码: %s", row)
			}
			if tc.fail && !strings.Contains(row, "网关拒绝") {
				t.Errorf("失败原因应照常记下: %s", row)
			}
			if !tc.fail && !Verify(ctx, SceneReset, ChannelEmail, to, vc) {
				t.Error("客户收到的验证码应能用")
			}
		})
	}
}
