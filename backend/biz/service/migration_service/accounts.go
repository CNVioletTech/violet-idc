package migration_service

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/contact"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/jackc/pgx/v5"
)

// 认人：老系统的一个客户对应本平台哪个账号。
//
// 只看邮箱和手机。用户名是自己随便填的，两边重名多半是两个人，拿它认人会把一个人的余额和机器
// 放进另一个人的账号。撞了用户名就换一个名字新建。
//
// 预演不写库，所以「已经有谁」不能只问数据库：本批前面的客户（预演时是占位 id）也记在同一份
// 索引里，预演和执行看到的结果才一样。

// 客户相关的报告编码（Issue.Code），前端按它分组显示
const (
	IssueMatchedAccount  = "matched_account"  // 邮箱 / 手机和现有账号相同，沿用
	IssueSameContact     = "same_contact"     // 同一批里两个老客户邮箱 / 手机相同，并到一个账号
	IssueUsernameRenamed = "username_renamed" // 用户名被占，换了名字新建
	IssueAccountConflict = "account_conflict" // 邮箱和手机分别对上两个账号，没导入
	IssueDeletedAccount  = "deleted_account"  // 对上已删除的用户，没导入
	IssueSubAccount      = "sub_account"      // 对上别人团队里的子账号，没导入
	IssueContactDropped  = "contact_dropped"  // 邮箱 / 手机格式不对又和别人重复，没写进登录账号
)

// contactKey 一项联系方式。valid 才拿来认人：老系统里「0」「无」、座机这类填法会被很多人共用。
type contactKey struct {
	val   string
	valid bool
}

func clientEmail(cl *migrate.Client) contactKey {
	if v, ok := contact.NormalizeEmail(cl.Email); ok {
		return contactKey{v, true}
	}
	return contactKey{trunc(cl.Email, 128), false}
}

// clientPhone 大陆号码存 11 位；老系统的国家码单独一列，不是 86 的拼成带国家码的写法，
// 免得两个国家的同号被当成一个人。
func clientPhone(cl *migrate.Client) contactKey {
	raw := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(cl.Phone))
	if cc := strings.TrimLeft(strings.TrimSpace(cl.PhoneCode), "+0"); raw != "" && cc != "" && cc != "86" && !strings.HasPrefix(raw, "+") {
		raw = "+" + cc + raw
	}
	if k := phoneKey(raw); k.valid {
		return k
	}
	return contactKey{trunc(cl.Phone, 32), false}
}

func phoneKey(s string) contactKey {
	if v, ok := contact.NormalizePhone(strings.TrimPrefix(strings.TrimSpace(s), "+86")); ok {
		return contactKey{v, true}
	}
	if v, ok := contact.NormalizePhone(s); ok {
		return contactKey{v, true}
	}
	return contactKey{strings.TrimSpace(s), false}
}

// account 一个已有的账号：库里的，或本批前面刚建的。
type account struct {
	uid     int64
	deleted bool
	srcID   int64 // 本批哪个老客户建的，0 = 本来就在库里
}

// describe 给人看的称呼。
func (a *account) describe() string {
	switch {
	case a.srcID != 0:
		return fmt.Sprintf("本批老客户 #%d", a.srcID)
	case a.deleted:
		return fmt.Sprintf("已删除的用户 #%d", a.uid)
	}
	return fmt.Sprintf("现有用户 #%d", a.uid)
}

// accountIndex 全部账号按用户名 / 邮箱 / 手机的索引。已删除的也在里面：users 上三列的唯一键连软删的行一起算。
type accountIndex struct {
	name, email, phone map[string]*account
}

func (ix *accountIndex) add(a *account, name, email, phone string) {
	put := func(m map[string]*account, k string) {
		// 同一个键只有大小写不同的老数据才会撞：留没删除的那个
		if old := m[k]; k != "" && (old == nil || old.deleted && !a.deleted) {
			m[k] = a
		}
	}
	put(ix.name, name)
	put(ix.email, strings.ToLower(strings.TrimSpace(email)))
	put(ix.phone, phoneKey(phone).val)
}

func (w *writer) loadAccounts() error {
	ix := &accountIndex{name: map[string]*account{}, email: map[string]*account{}, phone: map[string]*account{}}
	rows, err := globals.DB.Pool.Query(w.ctx, `SELECT id, username, COALESCE(email, ''), COALESCE(phone, ''), deleted_at IS NOT NULL FROM users`)
	if err != nil {
		return fmt.Errorf("读取现有账号: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		a := &account{}
		var name, email, phone string
		if err := rows.Scan(&a.uid, &name, &email, &phone, &a.deleted); err != nil {
			return err
		}
		ix.add(a, name, email, phone)
	}
	w.known = ix
	return rows.Err()
}

// accountRefusal 这个客户不能导入：哪个账号对上了、为什么不行。
type accountRefusal struct{ code, msg string }

func (e *accountRefusal) Error() string { return e.msg }

// findAccount 按邮箱、手机找这个客户已有的账号；没有返回 nil。
func (w *writer) findAccount(cl *migrate.Client) (*account, string, error) {
	email, phone := clientEmail(cl), clientPhone(cl)
	var byEmail, byPhone *account
	if email.valid {
		byEmail = w.known.email[email.val]
	}
	if phone.valid {
		byPhone = w.known.phone[phone.val]
	}
	who := "客户 " + cl.Username
	if byEmail != nil && byPhone != nil && byEmail.uid != byPhone.uid {
		return nil, "", &accountRefusal{IssueAccountConflict, fmt.Sprintf("%s 的邮箱属于%s、手机属于%s，是两个账号，不知道该放进哪个，没有导入。请先核对清楚、改掉其中一项再重跑",
			who, byEmail.describe(), byPhone.describe())}
	}
	found, by := byEmail, "邮箱"
	switch {
	case byEmail != nil && byPhone != nil:
		by = "邮箱和手机"
	case byPhone != nil:
		found, by = byPhone, "手机"
	}
	if found == nil {
		return nil, "", nil
	}
	if found.deleted {
		return nil, "", &accountRefusal{IssueDeletedAccount, fmt.Sprintf("%s 的%s还被%s占着，建不了新账号，没有导入。可以在老系统里给他换一个%s再重跑；要用原来的，得让技术人员在数据库里把那个已删除用户的%s清掉",
			who, by, found.describe(), by, by)}
	}
	return found, by, nil
}

// adoptAccount 沿用已有账号，返回它的租户。
func (w *writer) adoptAccount(cl *migrate.Client, a *account, by string) (int64, error) {
	tid := w.tenantByUser[a.uid]
	if tid == 0 {
		var closed bool
		_ = globals.DB.Pool.QueryRow(w.ctx, `SELECT id, deleted_at IS NOT NULL FROM tenants WHERE user_id = $1`, a.uid).Scan(&tid, &closed)
		if closed {
			return 0, &accountRefusal{IssueDeletedAccount, fmt.Sprintf("客户 %s 的%s属于%s，但那个账号的客户资料已经删除，没有导入。可以在老系统里给他换一个%s再重跑", cl.Username, by, a.describe(), by)}
		}
		if tid == 0 {
			// 子账号没有自己的客户资料。给他补建一份的话，他以后登录就进自己那份，再也进不了原来的团队
			var boss int64
			if err := globals.DB.Pool.QueryRow(w.ctx, `SELECT tenant_id FROM tenant_members WHERE user_id = $1`, a.uid).Scan(&boss); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return 0, fmt.Errorf("查%s是不是子账号: %w", a.describe(), err)
			}
			if boss != 0 {
				return 0, &accountRefusal{IssueSubAccount, fmt.Sprintf("客户 %s 的%s属于%s，他是客户 #%d 团队里的子账号，并进去会让他离开原来的团队，没有导入。请先在老系统里给他换一个%s，或者把他移出团队，再重跑", cl.Username, by, a.describe(), boss, by)}
			}
		}
		// 注册过、还没进过控制台的账号没有租户，平时是首次登录时补建的
		if tid == 0 && w.opt.DryRun {
			tid = w.nextFake()
		} else if tid == 0 {
			if tid = middleware.EnsureTenantForUser(w.ctx, a.uid, ""); tid == 0 {
				return 0, fmt.Errorf("客户 %s 的%s属于%s，给它补建客户资料失败", cl.Username, by, a.describe())
			}
		}
		w.tenantByUser[a.uid] = tid
	}
	if a.srcID != 0 {
		w.report.issueCode("warn", "clients", cl.SrcID, IssueSameContact, fmt.Sprintf("客户 %s 和%s的%s相同，并进同一个账号（余额相加、机器放一起）。不是同一个人的话，先在老系统改掉再重跑", cl.Username, a.describe(), by))
	} else {
		w.report.issueCode("warn", "clients", cl.SrcID, IssueMatchedAccount, fmt.Sprintf("客户 %s 和%s的%s相同，沿用现有账号", cl.Username, a.describe(), by))
	}
	return tid, nil
}

// freeUsername 没被占用的用户名：撞了加「_来源id」，还撞就再加序号。
func (w *writer) freeUsername(cl *migrate.Client) string {
	name := trunc(cl.Username, 64)
	if name == "" {
		name = "mig_" + w.sys + "_" + strconv.FormatInt(cl.SrcID, 10)
	}
	taken := w.known.name[name]
	if taken == nil {
		return name
	}
	free := ""
	for i := 1; ; i++ {
		suffix := "_" + strconv.FormatInt(cl.SrcID, 10)
		if i > 1 {
			suffix += "_" + strconv.Itoa(i)
		}
		free = trunc(name, 64-len(suffix)) + suffix
		if w.known.name[free] == nil {
			break
		}
	}
	w.report.issueCode("warn", "clients", cl.SrcID, IssueUsernameRenamed, fmt.Sprintf("用户名「%s」已经被%s用了，这位客户的账号改名为「%s」，请通知他用邮箱、手机或新用户名登录", name, taken.describe(), free))
	return free
}

// loginContact 写进登录账号的邮箱 / 手机。格式不对的不拿来认人，但列上有唯一键：和别人重复就留空，原文仍留在客户资料里。
func (w *writer) loginContact(cl *migrate.Client, k contactKey, taken map[string]*account, label string) string {
	if a := taken[strings.ToLower(k.val)]; !k.valid && k.val != "" && a != nil {
		w.report.issueCode("warn", "clients", cl.SrcID, IssueContactDropped, fmt.Sprintf("%s「%s」格式不对，又和%s重复，没有写进登录账号，原文留在客户资料里", label, k.val, a.describe()))
		return ""
	}
	return k.val
}
