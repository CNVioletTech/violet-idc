package risk_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// 下单黑名单：资料里填的、团队主账号绑定的都查，手机号加空格也认得出来（#124 plug-04）。
func TestCheckOrder_Contacts(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	seq := time.Now().UnixNano() % 1_0000_0000
	badMail, badPhone := fmt.Sprintf("bad%d@example.com", seq), fmt.Sprintf("139%08d", seq)
	id := func(sql string, args ...any) (v int64) {
		t.Helper()
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	b1 := id(`INSERT INTO risk_blacklists (kind, value) VALUES ('email', $1) RETURNING id`, badMail)
	b2 := id(`INSERT INTO risk_blacklists (kind, value) VALUES ('phone', $1) RETURNING id`, badPhone)
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM risk_blacklists WHERE id IN ($1, $2)`, b1, b2) })

	for i, tc := range []struct {
		name, accMail, accPhone, mail, phone string
		want                                 int
	}{
		{"对照：都不在黑名单", "ok%d@example.com", "", "fine@example.com", "13800000000", code.Success},
		{"资料里填的邮箱在黑名单", "", "", badMail, "", code.RiskBlacklisted},
		{"注册邮箱在黑名单、资料里换了一个", badMail, "", "fine@example.com", "", code.RiskBlacklisted},
		{"注册邮箱在黑名单、资料没填", badMail, "", "", "", code.RiskBlacklisted},
		{"手机号加了空格和横线", "", "", "", badPhone[:3] + " " + badPhone[3:7] + "-" + badPhone[7:], code.RiskBlacklisted},
		{"注册手机在黑名单", "", badPhone, "", "13800000000", code.RiskBlacklisted},
	} {
		acc := tc.accMail
		if acc == "ok%d@example.com" {
			acc = fmt.Sprintf(acc, seq)
		}
		uid := id(`INSERT INTO users (username, password, status, email, phone) VALUES ($1, '', 1, NULLIF($2, ''), NULLIF($3, '')) RETURNING id`,
			fmt.Sprintf("riskord_%d_%d", seq, i), acc, tc.accPhone)
		tid := id(`INSERT INTO tenants (user_id, name, type, status, contact_email, contact_phone) VALUES ($1, 'riskord', 1, 1, NULLIF($2, ''), NULLIF($3, '')) RETURNING id`, uid, tc.mail, tc.phone)
		if got := CheckOrder(ctx, tid, ""); got != tc.want {
			t.Errorf("%s：code=%d，应该 %d", tc.name, got, tc.want)
		}
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}
}
