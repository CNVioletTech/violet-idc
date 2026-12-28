package migration_service

// 认人：只按邮箱、手机，不按用户名；预演和执行的结论一致。

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
)

// dryThenRun 先预演再执行同一个任务，两次的客户计数和问题清单必须一样，返回执行后的任务。
func (fx *jobFx) dryThenRun(s oldSite) *Job {
	fx.t.Helper()
	dry := fx.run(s, ModeDryRun)
	real := fx.start(dry.ID, ModeRun)
	count := func(j *Job, k string) any { return j.Report["counts"].(map[string]any)[k] }
	for _, k := range []string{"clients", "balances", "hosts"} {
		if !reflect.DeepEqual(count(dry, k), count(real, k)) {
			fx.t.Errorf("%s 计数预演和执行不一致：%v / %v", k, count(dry, k), count(real, k))
		}
	}
	if d, r := fx.codes(dry), fx.codes(real); !reflect.DeepEqual(d, r) {
		fx.t.Errorf("问题清单预演和执行不一致：%v / %v", d, r)
	}
	return real
}

// codes 客户问题：老客户编号 → 编码（级别）。
func (fx *jobFx) codes(j *Job) map[int64]string {
	out := map[int64]string{}
	fx.issues(j, func(level, entity, code, _ string, src int64) bool {
		if entity == "clients" {
			out[src] += code + "/" + level + " "
		}
		return false
	})
	return out
}

func (fx *jobFx) counts(j *Job, entity, field string) int {
	fx.t.Helper()
	m, _ := j.Report["counts"].(map[string]any)[entity].(map[string]any)
	n, _ := m[field].(float64)
	return int(n)
}

func TestClientsWithSameUsernameStaySeparate(t *testing.T) {
	fx := newJobFx(t)
	s := fx.site()
	s.clients = []oldClient{
		{id: 1, username: fx.tag, email: fx.mail("a"), phone: fx.phone("139"), credit: "10.00"},
		{id: 2, username: fx.tag, email: fx.mail("b"), phone: fx.phone("138"), credit: "5000.00"},
		{id: 4, username: fx.tag}, // 没有邮箱手机也不能靠用户名并过去
	}
	s.hosts[0].client = 2
	j := fx.dryThenRun(s)

	ta, tb, tc := fx.link("client", 1), fx.link("client", 2), fx.link("client", 4)
	if ta == tb || ta == tc || fx.balance(ta) != "10.00" || fx.balance(tb) != "5000.00" || fx.balance(tc) != "0.00" {
		t.Errorf("用户名相同的三个人应当各有各的账号：%d %s / %d %s / %d %s", ta, fx.balance(ta), tb, fx.balance(tb), tc, fx.balance(tc))
	}
	if n := fx.count(`SELECT COUNT(*) FROM service_instances WHERE id = $1 AND tenant_id = $2`, fx.link("host", 3), tb); n != 1 {
		t.Error("乙的机器应当在乙名下")
	}
	if got := fx.codes(j); got[2] != "username_renamed/warn " || got[4] != "username_renamed/warn " || got[1] != "" {
		t.Errorf("同一批里的重名要列出来：%v", got)
	}
	var name string
	fx.one(&name, `SELECT u.username FROM users u JOIN tenants t ON t.user_id = u.id WHERE t.id = $1`, tb)
	msgs := fx.issues(j, func(_, _, code, _ string, src int64) bool { return code == IssueUsernameRenamed && src == 2 })
	if name == fx.tag || len(msgs) != 1 || !strings.Contains(msgs[0], "「"+name+"」") {
		t.Errorf("提醒里要写明新用户名 %q：%v", name, msgs)
	}
}

// 有人先在新站用老客户的用户名注册：老客户的钱和机器不能进他的账号。
func TestClientNotMatchedToPreRegisteredUsername(t *testing.T) {
	fx := newJobFx(t)
	squatter := fx.newLocalClient(fx.tag+"a", fx.mail("squatter"), "")
	fx.dryThenRun(fx.site())
	tid := fx.link("client", 1)
	if tid == squatter || fx.balance(squatter) != "0.00" || fx.balance(tid) != "100.00" {
		t.Errorf("老客户应当有自己的账号：老客户租户 %d 余额 %s，先注册的租户 %d 余额 %s", tid, fx.balance(tid), squatter, fx.balance(squatter))
	}
}

// 对照：同一个人先在新站注册过，邮箱（大小写不同）或手机对得上，沿用他的账号。
func TestClientMatchedByEmailOrPhone(t *testing.T) {
	t.Run("邮箱不分大小写", func(t *testing.T) {
		fx := newJobFx(t)
		local := fx.newLocalClient(fx.tag+"mine", fx.mail("a"), "")
		s := fx.site()
		s.clients[0].email = strings.ToUpper(s.clients[0].email)
		j := fx.dryThenRun(s)
		if fx.link("client", 1) != local || fx.balance(local) != "100.00" || fx.codes(j)[1] != "matched_account/warn " {
			t.Errorf("应当沿用已有账号 %d，得到 %d，余额 %s，%v", local, fx.link("client", 1), fx.balance(local), fx.codes(j))
		}
	})
	t.Run("手机，注册过还没进过控制台", func(t *testing.T) {
		fx := newJobFx(t)
		var uid int64
		fx.one(&uid, `INSERT INTO users (username, password, phone, status, permission) VALUES ($1, 'x', $2, 1, 2) RETURNING id`, fx.tag+"mine", fx.phone("139"))
		fx.dryThenRun(fx.site())
		tid := fx.link("client", 1)
		if n := fx.count(`SELECT COUNT(*) FROM tenants WHERE id = $1 AND user_id = $2`, tid, uid); n != 1 || fx.balance(tid) != "100.00" {
			t.Errorf("应当沿用手机对上的账号并补建客户资料：租户 %d 余额 %s", tid, fx.balance(tid))
		}
	})
}

func TestClientMatchingTwoAccountsIsReported(t *testing.T) {
	fx := newJobFx(t)
	byMail := fx.newLocalClient(fx.tag+"m", fx.mail("a"), "")
	byPhone := fx.newLocalClient(fx.tag+"p", "", fx.phone("139"))
	j := fx.dryThenRun(fx.site())
	if fx.link("client", 1) != 0 || fx.balance(byMail) != "0.00" || fx.balance(byPhone) != "0.00" {
		t.Errorf("对上两个账号时不能随便挑一个：登记到 %d，余额 %s / %s", fx.link("client", 1), fx.balance(byMail), fx.balance(byPhone))
	}
	if fx.codes(j)[1] != "account_conflict/error " || fx.counts(j, "clients", "failed") != 1 || fx.counts(j, "clients", "created") != 1 {
		t.Errorf("应当报错、别的客户照常导入：%v %v", fx.codes(j), j.Report["counts"])
	}
	if n, _ := j.Report["errors_total"].(float64); n != 1 {
		t.Errorf("errors_total 应为 1，得到 %v", j.Report["errors_total"])
	}
}

func TestClientMatchingDeletedUserIsReported(t *testing.T) {
	fx := newJobFx(t)
	gone := fx.newLocalClient(fx.tag+"b", fx.mail("a"), "")
	fx.exec(`UPDATE users SET deleted_at = NOW() WHERE id = (SELECT user_id FROM tenants WHERE id = $1)`, gone)
	j := fx.dryThenRun(fx.site())
	got := fx.codes(j)
	if fx.link("client", 1) != 0 || got[1] != "deleted_account/error " {
		t.Errorf("邮箱被已删除用户占着时应当明确报错：登记到 %d，%v", fx.link("client", 1), got)
	}
	// 只是用户名被已删除用户占着，不妨碍新建
	if tid := fx.link("client", 2); tid == 0 || tid == gone || got[2] != "username_renamed/warn " {
		t.Errorf("用户名被占应当换名新建：%d，%v", tid, got)
	}
}

func TestClientsSharingContactInOneBackup(t *testing.T) {
	fx := newJobFx(t)
	s := oldSite{clients: []oldClient{
		{id: 1, username: fx.tag + "a", email: fx.mail("same"), phone: "0", credit: "10.00"},
		{id: 2, username: fx.tag + "b", email: fx.mail("same"), phone: "0", credit: "20.00"},        // 同邮箱：同一个人开的两个号
		{id: 3, username: fx.tag + "c", email: fx.mail("c"), phone: "0", credit: "30.00"},           // 手机填 0 的不是同一个人
		{id: 4, username: fx.tag + "d", email: fx.mail("same"), phone: fx.phone("137")},             // 先占下手机的人在后面
		{id: 5, username: fx.tag + "e", email: fx.mail("e"), phone: fx.phone("137"), credit: "5.0"}, // 4 并进了 1，手机没有落库，不算冲突
	}}
	j := fx.dryThenRun(s)
	a := fx.link("client", 1)
	if fx.link("client", 2) != a || fx.link("client", 4) != a || fx.balance(a) != "30.00" {
		t.Errorf("同邮箱的应当并到一个账号：%d %d %d 余额 %s", a, fx.link("client", 2), fx.link("client", 4), fx.balance(a))
	}
	if c := fx.link("client", 3); c == a || fx.balance(c) != "30.00" || fx.count(`SELECT COUNT(*) FROM tenants WHERE id = $1 AND contact_phone = '0'`, c) != 1 {
		t.Errorf("手机都填 0 的不能当成一个人：%d / %d", a, c)
	}
	if e := fx.link("client", 5); e == a || fx.balance(e) != "5.00" {
		t.Errorf("第五位应当有自己的账号：%d", e)
	}
	want := map[int64]string{2: "same_contact/warn ", 3: "contact_dropped/warn ", 4: "same_contact/warn "}
	if got := fx.codes(j); !reflect.DeepEqual(got, want) {
		t.Errorf("问题清单 %v，想要 %v", got, want)
	}
}

func TestClientPhoneKey(t *testing.T) {
	for _, c := range []struct {
		phone, cc, want string
		valid           bool
	}{
		{"13900001234", "86", "13900001234", true},
		{" 139-0000 1234 ", "", "13900001234", true},
		{"+8613900001234", "", "13900001234", true},
		{"13900001234", "+86", "13900001234", true},
		{"5551234567", "1", "+15551234567", true},
		{"5551234567", "44", "+445551234567", true},
		{"+15551234567", "1", "+15551234567", true},
		{"0571-88888888", "86", "0571-88888888", false},
		{"0", "86", "0", false},
		{"", "86", "", false},
	} {
		if got := clientPhone(&migrate.Client{Phone: c.phone, PhoneCode: c.cc}); got.val != c.want || got.valid != c.valid {
			t.Errorf("%q（国家码 %q）→ %+v，想要 %q %v", c.phone, c.cc, got, c.want, c.valid)
		}
	}
}

func TestFreeUsername(t *testing.T) {
	w := &writer{sys: "mofang3", report: &Report{Counts: map[string]*Counter{}}, known: &accountIndex{name: map[string]*account{}, email: map[string]*account{}, phone: map[string]*account{}}}
	take := func(n string) { w.known.add(&account{uid: 1}, n, "", "") }
	long := strings.Repeat("甲", 64)
	take("alice")
	take("alice_7")
	take(long)
	for in, want := range map[string]string{"bob": "bob", "alice": "alice_7_2", "": "mig_mofang3_7", long: strings.Repeat("甲", 62) + "_7"} {
		if got := w.freeUsername(&migrate.Client{SrcID: 7, Username: in}); got != want {
			t.Errorf("%q → %q，想要 %q", in, got, want)
		}
	}
}

func TestReportKeepsErrorsWhenFull(t *testing.T) {
	r := &Report{}
	for i := 0; i < maxIssues+10; i++ {
		r.issue("warn", "hosts", int64(i+1), "提醒")
	}
	r.issue("error", "clients", 9001, "错误一")
	r.issueCode("error", "clients", 9002, IssueAccountConflict, "错误二")
	last := r.Issues[len(r.Issues)-2:]
	if len(r.Issues) != maxIssues || last[0].SrcID != 9001 || last[1].Code != IssueAccountConflict || r.IssuesTotal != maxIssues+12 || r.ErrorsTotal != 2 {
		t.Errorf("清单满了错误也要留得住：%d 条，末尾 %+v，共 %d，错误 %d", len(r.Issues), last, r.IssuesTotal, r.ErrorsTotal)
	}
}

// 联系方式对上的是别人团队里的子账号：给他单独建客户资料的话，他就进不了原来的团队了，所以不导入、报出来。
func TestClientMatchingSubAccountIsReported(t *testing.T) {
	fx := newJobFx(t)
	boss := fx.newLocalClient(fx.tag+"boss", fx.mail("boss"), "")
	var sub int64
	fx.one(&sub, `INSERT INTO users (username, password, status, permission, email) VALUES ($1, 'x', 1, 2, $2) RETURNING id`, fx.tag+"sub", fx.mail("a"))
	fx.exec(`INSERT INTO tenant_members (tenant_id, user_id, role) VALUES ($1, $2, 'readonly')`, boss, sub)
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM tenant_members WHERE user_id = $1`, sub) })
	j := fx.dryThenRun(fx.site())
	got := fx.issues(j, func(level, entity, code, _ string, src int64) bool {
		return level == "error" && entity == "clients" && code == "sub_account" && src == 1
	})
	if len(got) != 1 || !strings.Contains(got[0], fmt.Sprintf("客户 #%d", boss)) {
		t.Errorf("应当报出来并写明是谁的子账号，得到 %v", got)
	}
	if n := fx.count(`SELECT COUNT(*) FROM tenants WHERE user_id = $1`, sub); n != 0 {
		t.Error("不该给子账号单独建客户资料")
	}
	if fx.link("client", 1) != 0 || fx.link("host", 3) != 0 {
		t.Error("这位客户和他的机器都不该导入")
	}
	if fx.link("client", 2) == 0 {
		t.Error("别的客户要照常导入")
	}

	// 对照：自己有客户资料、同时又是别人子账号的，本来就进自己那份，照旧沿用
	own := fx.newLocalClient(fx.tag+"own", fx.mail("own"), "")
	var uid int64
	fx.one(&uid, `SELECT user_id FROM tenants WHERE id = $1`, own)
	fx.exec(`INSERT INTO tenant_members (tenant_id, user_id, role) VALUES ($1, $2, 'readonly')`, boss, uid)
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM tenant_members WHERE user_id = $1`, uid) })
	fx.run(oldSite{clients: []oldClient{{id: 6, username: fx.tag + "x", email: fx.mail("own"), credit: "5.00"}}}, ModeRun)
	if fx.link("client", 6) != own || fx.balance(own) != "5.00" {
		t.Errorf("应当沿用他自己的客户资料 #%d，得到 #%d", own, fx.link("client", 6))
	}
}
