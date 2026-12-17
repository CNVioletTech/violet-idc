package transfer_service

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// Party 管理端看到的一方。
type Party struct {
	TenantId int64  `json:"tenant_id"`
	Name     string `json:"name"`
}

// AdminView 管理端一条过户记录（不打码）。
type AdminView struct {
	Id               int64         `json:"id"`
	TransferNo       string        `json:"transfer_no"`
	Status           string        `json:"status"`
	Instance         InstanceBrief `json:"instance"`
	From             Party         `json:"from"`
	To               Party         `json:"to"`
	FromUserId       int64         `json:"from_user_id"`
	ToUserId         int64         `json:"to_user_id"`
	TargetHint       string        `json:"target_hint"`
	Remark           string        `json:"remark"`
	Deadline         string        `json:"deadline"`
	CreatedAt        string        `json:"created_at"`
	HandledAt        string        `json:"handled_at"`
	HandledByType    string        `json:"handled_by_type"`
	HandledById      int64         `json:"handled_by_id"`
	HandleNote       string        `json:"handle_note"`
	VoidedInvoiceIds []int64       `json:"voided_invoice_ids"`
	CanCancel        bool          `json:"can_cancel"`
}

func adminView(t *entity.InstanceTransfer, names map[int64]string) AdminView {
	created, deadline, handled := jt(*t)
	status := t.Status
	if expiredNow(t) {
		status = entity.TransferStatusExpired
	}
	ids := parseIDs(t.VoidedInvoiceIds)
	if ids == nil {
		ids = []int64{}
	}
	return AdminView{
		Id: t.Id, TransferNo: t.TransferNo, Status: status, Instance: snapshotBrief(t),
		From:       Party{TenantId: t.FromTenantId, Name: names[t.FromTenantId]},
		To:         Party{TenantId: t.ToTenantId, Name: names[t.ToTenantId]},
		FromUserId: t.FromUserId, ToUserId: t.ToUserId, TargetHint: t.TargetHint, Remark: t.Remark,
		Deadline: deadline, CreatedAt: created, HandledAt: handled,
		HandledByType: t.HandledByType, HandledById: t.HandledById, HandleNote: t.HandleNote,
		VoidedInvoiceIds: ids, CanCancel: status == entity.TransferStatusPending,
	}
}

// AdminQuery 管理端筛选。
type AdminQuery struct {
	Status     string
	TenantID   int64 // 发起方或接收方
	InstanceID int64
	Keyword    string // 过户单号 / 实例名称快照
	Page       int
	Limit      int
}

// AdminList 全部过户记录。
func AdminList(ctx context.Context, q AdminQuery) ([]AdminView, int64) {
	out := []AdminView{}
	SweepExpired(ctx)
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if q.Status != "" {
		add("status = ?", q.Status)
	}
	if q.TenantID > 0 {
		add("(from_tenant_id = ? OR to_tenant_id = ?)", q.TenantID)
	}
	if q.InstanceID > 0 {
		add("service_instance_id = ?", q.InstanceID)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(kw)
		args = append(args, kw, "%"+esc+"%")
		where = append(where, "(transfer_no = $"+strconv.Itoa(len(args)-1)+" OR instance_name ILIKE $"+strconv.Itoa(len(args))+` ESCAPE '\')`)
	}
	cond := strings.Join(where, " AND ")
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_transfers WHERE `+cond, args...).Scan(&total); err != nil {
		hlog.CtxWarnf(ctx, "transfer admin: count: %v", err)
		return out, 0
	}
	limit, offset := pageOf(ListQuery{Page: q.Page, Limit: q.Limit})
	args = append(args, limit, offset)
	n := len(args)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM instance_transfers WHERE `+cond+
		` ORDER BY id DESC LIMIT $`+strconv.Itoa(n-1)+` OFFSET $`+strconv.Itoa(n), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer admin: list: %v", err)
		return out, total
	}
	items, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer admin: scan: %v", err)
		return out, total
	}
	ids := []int64{}
	for _, it := range items {
		ids = append(ids, it.FromTenantId, it.ToTenantId)
	}
	names := tenantNames(ctx, ids)
	for i := range items {
		out = append(out, adminView(&items[i], names))
	}
	return out, total
}

// AdminGet 一条详情。
func AdminGet(ctx context.Context, id int64) (*AdminView, int) {
	t, err := loadTransfer(ctx, globals.DB.Pool, id, false)
	if err != nil {
		return nil, code.TransferNotFound
	}
	v := adminView(t, tenantNames(ctx, []int64{t.FromTenantId, t.ToTenantId}))
	return &v, code.Success
}

// AdminCancel 管理员强制取消一条待处理的过户。
func AdminCancel(ctx context.Context, a AdminActor, id int64, reason string) (*AdminView, int) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxRemarkRunes {
		return nil, code.TransferRemarkTooLong
	}
	var closed *entity.InstanceTransfer
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		t, err := loadTransfer(ctx, tx, id, true)
		if err != nil {
			result = code.TransferNotFound
			return nil
		}
		if t.Status != entity.TransferStatusPending {
			result = code.TransferStateInvalid
			return nil
		}
		closed, err = closeTransfer(ctx, tx, t.Id, entity.TransferStatusAdminCancelled, entity.ActorAdmin, a.AdminID, reason)
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "transfer admin: cancel id=%d: %v", id, err)
		return nil, code.TransferFailed
	}
	if result != code.Success {
		return nil, result
	}
	afterClosed(ctx, closed, logActor{Type: entity.ActorAdmin, ID: a.AdminID, Name: a.Name, IP: a.IP})
	v := adminView(closed, tenantNames(ctx, []int64{closed.FromTenantId, closed.ToTenantId}))
	return &v, code.Success
}

// Settings 后台设置。
type Settings struct {
	Enabled bool `json:"enabled"`
}

// GetSettings 读设置。
func GetSettings(ctx context.Context) Settings { return Settings{Enabled: Enabled(ctx)} }

// SaveSettings 写设置。
func SaveSettings(ctx context.Context, s Settings) int {
	if err := SetEnabled(ctx, s.Enabled); err != nil {
		hlog.CtxErrorf(ctx, "transfer: save settings: %v", err)
		return code.TransferFailed
	}
	return code.Success
}

// RegisterJobs 把过户的定时任务挂到应用调度器上（随应用统一启停，见 internal/app/optional_modules.go）。
//
//	instance_transfer_expiry  每 5 分钟  关掉超过 72 小时没人处理的过户并通知双方
//
// 72 小时的期限，晚几分钟关单无所谓；客户 / 管理员打开列表时还会顺手把自己相关的超时单
// 先关掉（sweepFor）。多副本同时跑也安全：UPDATE ... WHERE status='pending' 只有一个副本
// 改得到同一行，通知只由改到的那个副本发。
func RegisterJobs(s *cron.Scheduler) []string {
	if s == nil {
		return nil
	}
	const name = "instance_transfer_expiry"
	if err := s.AddJob(name, "0 */5 * * * *", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if n := SweepExpired(ctx); n > 0 {
			hlog.CtxInfof(ctx, "%s: expired %d", name, n)
		}
	}); err != nil {
		hlog.Errorf("transfer jobs: register %s: %v", name, err)
		return nil
	}
	return []string{name}
}
