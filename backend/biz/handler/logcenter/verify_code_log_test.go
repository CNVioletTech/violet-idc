package logcenter

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/crm"
	"Printf/backend_template/internal/globals"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// authz-04：老版本已经把验证码写进了通知外发日志。日志中心和客户详情两处读出来都不带验证码，
// 也不能拿验证码当关键字去试；其它通知照常看得到、搜得到。
func TestNotificationLogsHideVerifyCode(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	pool := globals.DB.Pool
	var uid, tid int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, fmt.Sprintf("vclog_%d", time.Now().UnixNano())).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, 'vclog', 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, uid).Scan(&tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM notification_logs WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	for _, r := range [][4]string{
		{"account.verify_code", "【重置密码】验证码：735219", "您的重置密码验证码为 735219，10 分钟内有效。", "网关拒绝：735219"},
		{"invoice.overdue", "账单 735001 已逾期", "请尽快支付账单 735001", "超时 735001"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO notification_logs (tenant_id, event, channel, recipient, subject, content, status, error, created_at)
			VALUES ($1, $2, 'email', 'a@example.com', $3, $4, 2, $5, NOW())`, tid, r[0], r[1], r[2], r[3]); err != nil {
			t.Fatal(err)
		}
	}

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	r.GET("/logs/notifications", Notifications)
	r.GET("/tenants/:id/notification-logs", crm.NotificationLogs)

	for _, base := range []string{fmt.Sprintf("/logs/notifications?tenant_id=%d", tid), fmt.Sprintf("/tenants/%d/notification-logs?page=1", tid)} {
		fetch := func(extra string) (count int, body string) {
			w := ut.PerformRequest(r, "GET", base+extra, nil)
			var resp struct {
				Data struct {
					Count int `json:"count"`
				} `json:"data"`
			}
			if err := sonic.Unmarshal(w.Body.Bytes(), &resp); err != nil {
				t.Fatalf("bad body: %s", w.Body.String())
			}
			return resp.Data.Count, w.Body.String()
		}
		n, body := fetch("")
		if n != 2 {
			t.Fatalf("%s 应有 2 条: %s", base, body)
		}
		if strings.Contains(body, "735219") {
			t.Errorf("%s 带出了验证码: %s", base, body)
		}
		for _, want := range []string{"【重置密码】验证码", "网关拒绝", "账单 735001 已逾期", "请尽快支付账单 735001"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s 应看得到 %q: %s", base, want, body)
			}
		}
		if n, _ := fetch("&keyword=7352"); n != 0 {
			t.Errorf("%s 拿验证码的前几位能搜出来：%d 条", base, n)
		}
		if n, _ := fetch("&keyword=735001"); n != 1 {
			t.Errorf("%s 普通通知照常能搜，应 1 条，得到 %d", base, n)
		}
	}
}
