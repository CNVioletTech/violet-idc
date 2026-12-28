package migration_service

// 重跑时的核对：登记过的客户、机器不会再写第二遍，老系统里后来变过的余额和到期日也就不会自动跟过来。
// 这里只比对、列成错误，不改数据——机器到没到期、停没停机要连着状态一起定，光改两个数不够。
// 想要最新的数据：先撤回，再用最新备份正式执行。

import (
	"fmt"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/money"
)

// Issue 编码：登记过、但和这份备份对不上的
const (
	IssueBalanceChanged = "balance_changed"
	IssueDueChanged     = "due_changed"
)

// Drift 上次导入以后老系统里又变过、本平台没有跟着变的数量（逐条在 issues 里，清单有上限，这里是全数）。
type Drift struct {
	Balances int `json:"balances"`
	Dues     int `json:"dues"`
}

type bookedBalance struct {
	booked  *string // 当初入账的金额；流水找不到了是 nil
	balance string  // 现在的余额
}

func (w *writer) loadBookedBalances() (map[int64]bookedBalance, error) {
	rows, err := globals.DB.Pool.Query(w.ctx, `SELECT cl.source_id, a.balance::numeric::text,
		(SELECT SUM(x.amount)::numeric::text FROM asset_transactions x WHERE x.account_id = a.id AND `+openingEntry+`)
		FROM migration_links cl JOIN asset_accounts a ON a.id = cl.target_id
		WHERE cl.source_table = $1 AND cl.source_system = $2`, "client_balance", w.sys)
	if err != nil {
		return nil, fmt.Errorf("读取已入账的期初余额: %w", err)
	}
	defer rows.Close()
	out := map[int64]bookedBalance{}
	for rows.Next() {
		var id int64
		var b bookedBalance
		if err := rows.Scan(&id, &b.balance, &b.booked); err != nil {
			return nil, err
		}
		out[id] = b
	}
	return out, rows.Err()
}

// checkBalance 期初余额入过账的客户：老系统的余额后来变了就列出来。客户在本平台花掉、充进来的不算。
func (w *writer) checkBalance(cl *migrate.Client, b bookedBalance) {
	now, was, known := money.Normalize(cl.Credit), b.balance, "当初入账多少已经查不到"
	if b.booked != nil {
		was, known = *b.booked, "当初入账 "+money.Normalize(*b.booked)
	}
	// 站长已经手工调成和备份一样的，不再列；挂在已有客户名下的余额里有他自己的钱，不能这么比
	adjusted := w.links.m[linkKey{"client", cl.SrcID}].kind == LinkCreated && money.Cmp(b.balance, now) == 0
	if money.Cmp(was, now) == 0 || adjusted {
		return
	}
	w.report.drift().Balances++
	w.report.issueCode("error", "balances", cl.SrcID, IssueBalanceChanged, fmt.Sprintf(
		"客户 %s 的余额没有更新：%s，这份备份里是 %s，本平台现在是 %s。重跑不会改已经入过账的余额", cl.Username, known, now, money.Normalize(b.balance)))
}

type importedDue struct {
	expiresAt int64  // 0 = 没有到期日
	imported  *int64 // 导入时的到期日；老版本导入的没有记，是 nil
}

func (w *writer) loadImportedDues() (map[int64]importedDue, error) {
	rows, err := globals.DB.Pool.Query(w.ctx, `SELECT cl.source_id, COALESCE(extract(epoch FROM si.expires_at), 0)::bigint, si.extra->>'imported_due'
		FROM migration_links cl JOIN service_instances si ON si.id = cl.target_id AND si.deleted_at IS NULL
		WHERE cl.source_system = $1 AND cl.source_table = 'host'`, w.sys)
	if err != nil {
		return nil, fmt.Errorf("读取已导入机器的到期日: %w", err)
	}
	defer rows.Close()
	out := map[int64]importedDue{}
	for rows.Next() {
		var id int64
		var d importedDue
		var mark *string
		if err := rows.Scan(&id, &d.expiresAt, &mark); err != nil {
			return nil, err
		}
		if mark != nil {
			if n, err := strconv.ParseInt(*mark, 10, 64); err == nil {
				d.imported = &n
			}
		}
		out[id] = d
	}
	return out, rows.Err()
}

// checkDue 导入过的机器：老系统的到期日后来变了就列出来。客户在本平台续费改的到期日不算。
func (w *writer) checkDue(h *migrate.Host, d importedDue) {
	now := max(h.DueAt, 0)
	if now == d.expiresAt {
		return
	}
	was := ""
	if d.imported != nil {
		if *d.imported == now {
			return
		}
		was = "导入时是 " + dueText(*d.imported) + "，"
	} else if now < d.expiresAt || d.expiresAt == 0 {
		return // 没记导入时的到期日，分不清是哪边改的：只认老系统更晚的（在那边续过费）
	}
	w.report.drift().Dues++
	w.report.issueCode("error", "hosts", h.SrcID, IssueDueChanged, fmt.Sprintf(
		"机器 %s 的到期日没有更新：%s这份备份里是 %s，本平台现在是 %s。重跑不会改已经导入的机器，到了本平台的到期日会照常停机", h.Name, was, dueText(now), dueText(d.expiresAt)))
}

func dueText(unix int64) string {
	if unix <= 0 {
		return "没有到期日"
	}
	return time.Unix(unix, 0).Format("2006-01-02 15:04")
}

func (r *Report) drift() *Drift {
	if r.Drift == nil {
		r.Drift = &Drift{}
	}
	return r.Drift
}
