package migration_service

// 先试迁移、后来又拿新备份重跑：老系统里变过的余额和到期日要列成错误，不能悄悄停在试迁移那天。

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// drift 报告里的核对结果：「编码 老编号」→ 文案。
func (fx *jobFx) drift(j *Job) map[string]string {
	out := map[string]string{}
	for _, code := range []string{IssueBalanceChanged, IssueDueChanged} {
		for src := int64(1); src < 100; src++ {
			for _, m := range fx.issues(j, func(level, _, c, _ string, s int64) bool { return c == code && s == src && level == "error" }) {
				out[fmt.Sprintf("%s %d", code, src)] += m
			}
		}
	}
	return out
}

func driftKeys(m map[string]string) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func (fx *jobFx) driftTotal(j *Job) (balances, dues int) {
	m, _ := j.Report["drift"].(map[string]any)
	b, _ := m["balances"].(float64)
	d, _ := m["dues"].(float64)
	return int(b), int(d)
}

func TestRerunReportsWhatChangedInOldSystem(t *testing.T) {
	fx := newJobFx(t)
	due := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	s := fx.site()
	s.clients = []oldClient{
		{id: 1, username: fx.tag + "a", email: fx.mail("a"), credit: "2000.00"},
		{id: 2, username: fx.tag + "b", email: fx.mail("b"), credit: "50.00"},
		{id: 3, username: fx.tag + "c", email: fx.mail("c"), credit: "70.00"},
		{id: 4, username: fx.tag + "d", email: fx.mail("d"), credit: "0.00"},
	}
	s.hosts = []oldHost{{id: 3, client: 1, due: due}, {id: 4, client: 2, due: due}, {id: 5, client: 3, due: due}}
	fx.run(s, ModeRun)

	// 同一份备份再跑：什么都没变，不能乱报
	same := fx.dryThenRun(s)
	if got := fx.drift(same); len(got) != 0 {
		t.Fatalf("同一份备份重跑不该有核对错误：%v", got)
	}
	if _, ok := same.Report["drift"]; ok {
		t.Error("没有对不上的就不带 drift")
	}

	// 客户 3 在本平台续了费、花了钱，老系统那边没动过：不算
	fx.exec(`UPDATE asset_accounts SET balance = 10 WHERE tenant_id = $1`, fx.link("client", 3))
	fx.exec(`UPDATE service_instances SET expires_at = expires_at + interval '1 year' WHERE id = $1`, fx.link("host", 5))

	// 老系统：客户 1 花 1000 续了一年，客户 2 的余额清零，客户 4 充了 30，新来一个客户 5
	s.clients[0].credit, s.clients[1].credit, s.clients[3].credit = "1000.00", "0.00", "30.00"
	s.clients = append(s.clients, oldClient{id: 5, username: fx.tag + "e", email: fx.mail("e"), credit: "77.00"})
	s.hosts[0].due = due.AddDate(1, 0, 0)
	j := fx.dryThenRun(s)
	got := fx.drift(j)
	want := map[string]bool{"balance_changed 1": true, "balance_changed 2": true, "due_changed 3": true}
	if !reflect.DeepEqual(driftKeys(got), want) {
		t.Fatalf("核对结果 %v，想要 %v", got, want)
	}
	if b, d := fx.driftTotal(j); b != 2 || d != 1 {
		t.Errorf("总数应为余额 2、到期日 1，得到 %d %d", b, d)
	}
	if n, _ := j.Report["errors_total"].(float64); n != 3 {
		t.Errorf("要算进错误数，得到 %v", n)
	}
	for _, part := range []string{"当初入账 2000.00", "备份里是 1000.00", "现在是 2000.00"} {
		if !strings.Contains(got["balance_changed 1"], part) {
			t.Errorf("余额那条要写明三个数，缺「%s」：%s", part, got["balance_changed 1"])
		}
	}
	for _, day := range []time.Time{due, due.AddDate(1, 0, 0)} {
		if !strings.Contains(got["due_changed 3"], day.Format("2006-01-02")) {
			t.Errorf("到期日那条缺 %s：%s", day.Format("2006-01-02"), got["due_changed 3"])
		}
	}
	// 只列不改；没登记过的照常补
	if fx.balance(fx.link("client", 1)) != "2000.00" || fx.balance(fx.link("client", 4)) != "30.00" || fx.balance(fx.link("client", 5)) != "77.00" {
		t.Errorf("余额 %s / %s / %s，想要 2000 / 30 / 77", fx.balance(fx.link("client", 1)), fx.balance(fx.link("client", 4)), fx.balance(fx.link("client", 5)))
	}
	if n := fx.count(`SELECT COUNT(*) FROM service_instances WHERE id = $1 AND expires_at = $2`, fx.link("host", 3), due); n != 1 {
		t.Error("到期日不该被改")
	}

	// 站长手工改成和备份一样以后不再列
	fx.exec(`UPDATE asset_accounts SET balance = 1000 WHERE tenant_id = $1`, fx.link("client", 1))
	fx.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, fx.link("host", 3), due.AddDate(1, 0, 0))
	if got := driftKeys(fx.drift(fx.dryThenRun(s))); !reflect.DeepEqual(got, map[string]bool{"balance_changed 2": true}) {
		t.Errorf("改过来的不该再列：%v", got)
	}
}

// 导入时记下到期日：老系统后来把到期日改早了，只有靠它才看得出来。
func TestRerunReportsEarlierDue(t *testing.T) {
	fx := newJobFx(t)
	due := time.Now().AddDate(0, 3, 0).Truncate(time.Second)
	s := fx.site()
	s.hosts = []oldHost{{id: 3, client: 1, due: due}, {id: 4, client: 1, due: due}}
	fx.run(s, ModeRun)
	if n := fx.count(`SELECT COUNT(*) FROM service_instances WHERE id = $1 AND (extra->>'imported_due')::bigint = $2`, fx.link("host", 3), due.Unix()); n != 1 {
		t.Error("要记下导入时的到期日")
	}
	s.hosts[0].due = due.AddDate(0, -2, 0)
	if got := driftKeys(fx.drift(fx.dryThenRun(s))); !reflect.DeepEqual(got, map[string]bool{"due_changed 3": true}) {
		t.Errorf("得到 %v", got)
	}
}

// 老版本导入的机器没有记导入时的到期日：老系统更晚的列出来，本平台更晚的当成在这边续过费。
func TestRerunDueCheckWithoutMark(t *testing.T) {
	fx := newJobFx(t)
	due := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	s := fx.site()
	s.hosts = []oldHost{{id: 3, client: 1, due: due}, {id: 4, client: 1, due: due}, {id: 5, client: 1, due: due}}
	fx.run(s, ModeRun)
	for _, h := range []int64{3, 4, 5} {
		fx.exec(`UPDATE service_instances SET extra = extra - 'imported_due' WHERE id = $1`, fx.link("host", h))
	}
	fx.exec(`UPDATE service_instances SET expires_at = expires_at + interval '1 year' WHERE id = $1`, fx.link("host", 4))
	s.hosts[0].due = due.AddDate(0, 3, 0)
	if got := driftKeys(fx.drift(fx.dryThenRun(s))); !reflect.DeepEqual(got, map[string]bool{"due_changed 3": true}) {
		t.Errorf("得到 %v", got)
	}
}

// 推荐的割接办法：撤回试迁移，再用最新备份正式执行，数就都对了。
func TestRollbackThenRunLatestBackup(t *testing.T) {
	fx := newJobFx(t)
	due := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	s := fx.site()
	s.hosts[0].due = due
	trial := fx.run(s, ModeRun)
	if _, err := Rollback(fx.ctx, trial.ID, 1); err != nil {
		t.Fatal(err)
	}
	s.clients[0].credit, s.hosts[0].due = "1000.00", due.AddDate(1, 0, 0)
	j := fx.run(s, ModeRun)
	if got := fx.drift(j); len(got) != 0 {
		t.Errorf("不该有核对错误：%v", got)
	}
	if fx.balance(fx.link("client", 1)) != "1000.00" || fx.count(`SELECT COUNT(*) FROM service_instances WHERE id = $1 AND expires_at = $2`, fx.link("host", 3), due.AddDate(1, 0, 0)) != 1 {
		t.Errorf("余额 %s，到期日没有跟上", fx.balance(fx.link("client", 1)))
	}
}
