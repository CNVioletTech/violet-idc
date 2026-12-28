package transfer_service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// InstanceBrief 过户单上展示的实例信息。
//
// Live=true 是实时数据（待处理的过户、或看的人现在就是实例主人）；
// Live=false 是发起时的快照——过户完成后 A 回头看这条，看到的是当时的样子，
// 看不到 B 之后改的名字、续的到期时间。
type InstanceBrief struct {
	Id           int64  `json:"id"`
	Name         string `json:"name"`
	InstanceNo   string `json:"instance_no"`
	ProductName  string `json:"product_name"`
	ProductLine  string `json:"product_line"` // 业务线 key（不给开通渠道 id）
	Status       int16  `json:"status"`
	BillingCycle string `json:"billing_cycle"`
	RenewalPrice string `json:"renewal_price"`
	ExpiresAt    string `json:"expires_at"`
	AutoRenew    bool   `json:"auto_renew"`
	Live         bool   `json:"live"`
}

// Actions 当前查看人能做的操作。
type Actions struct {
	Cancel bool `json:"cancel"`
	Accept bool `json:"accept"`
	Reject bool `json:"reject"`
}

// View 一条过户（客户侧）。
type View struct {
	Id         int64         `json:"id"`
	TransferNo string        `json:"transfer_no"`
	Status     string        `json:"status"`
	Direction  string        `json:"direction"` // outgoing（我发起的）/ incoming（待我接受的）
	Instance   InstanceBrief `json:"instance"`
	TargetHint string        `json:"target_hint,omitempty"` // 只给发起方：自己填的对方标识（打码）
	FromName   string        `json:"from_name,omitempty"`   // 只给接收方：发起方名称（打码）
	Remark     string        `json:"remark"`
	Deadline   string        `json:"deadline"`
	CreatedAt  string        `json:"created_at"`
	HandledAt  string        `json:"handled_at"`
	HandleNote string        `json:"handle_note"`
	Actions    Actions       `json:"actions"`
	// MayRestart 接受以后上游要跟着改归属：机器会关机重启一次，内网 IP 也可能变（只在待处理时给）
	MayRestart bool `json:"may_restart"`
	// 生效时作废的发起方账单（只给发起方看）
	VoidedInvoiceIds []int64 `json:"voided_invoice_ids,omitempty"`
}

func jt(t entity.InstanceTransfer) (created, deadline, handled string) {
	c := time.Time(t.CreatedAt)
	d := time.Time(t.ExpiresAt)
	h := time.Time(t.HandledAt)
	return fmtTime(&c), fmtTime(&d), fmtTime(&h)
}

func snapshotBrief(t *entity.InstanceTransfer) InstanceBrief {
	exp := time.Time(t.InstanceExpiresAt)
	return InstanceBrief{
		Id: t.ServiceInstanceId, Name: t.InstanceName, InstanceNo: t.InstanceNo,
		BillingCycle: t.BillingCycle, RenewalPrice: money.Normalize(t.RenewalPrice), ExpiresAt: fmtTime(&exp),
	}
}

func liveBrief(ctx context.Context, si *instRow) InstanceBrief {
	b := InstanceBrief{
		Id: si.ID, Name: si.Name, InstanceNo: si.instanceNo(), ProductName: si.ProductName,
		ProductLine: lineOf(ctx, si.ResourceTypeID), Status: si.Status, BillingCycle: si.BillingCycle,
		RenewalPrice: si.renewalPrice(ctx, globals.DB.Pool), ExpiresAt: fmtTime(si.ExpiresAt), AutoRenew: si.AutoRenew, Live: true,
	}
	return b
}

// lineOf 实例所在的业务线 key（渠道 → 业务线）。
func lineOf(ctx context.Context, resourceTypeID int64) string {
	if resourceTypeID <= 0 {
		return ""
	}
	return productline_service.LineKeyOf(productline_service.ChannelLineKeys(ctx), resourceTypeID)
}

// buildView 按查看人所在一方组装。fromName 由调用方批量查好传入（接收方视角才用）。
func buildView(ctx context.Context, t *entity.InstanceTransfer, viewerTenant int64, viewerRole, fromName string) *View {
	if t == nil {
		return nil
	}
	created, deadline, handled := jt(*t)
	v := &View{
		Id: t.Id, TransferNo: t.TransferNo, Status: t.Status, Remark: t.Remark,
		Deadline: deadline, CreatedAt: created, HandledAt: handled, HandleNote: t.HandleNote,
	}
	pending := t.Status == entity.TransferStatusPending && !expiredNow(t)
	if t.Status == entity.TransferStatusPending && expiredNow(t) {
		v.Status = entity.TransferStatusExpired // 定时任务还没扫到，按失效展示
	}
	manager := isManager(viewerRole)
	if viewerTenant == t.FromTenantId {
		v.Direction = "outgoing"
		v.TargetHint = t.TargetHint
		v.Actions.Cancel = pending && manager
		v.VoidedInvoiceIds = parseIDs(t.VoidedInvoiceIds)
	} else {
		v.Direction = "incoming"
		v.FromName = fromName
		v.Actions.Accept = pending && manager
		v.Actions.Reject = pending && manager
	}
	v.MayRestart = pending && service_instance_service.PlanOwnerChange(ctx, t.ServiceInstanceId).Needed
	v.Instance = snapshotBrief(t)
	if si, err := loadInstance(ctx, globals.DB.Pool, t.ServiceInstanceId, false); err == nil {
		// 实时数据只给：待处理期间的双方，或者现在的实例主人
		if (pending && si.TenantID == t.FromTenantId) || si.TenantID == viewerTenant {
			v.Instance = liveBrief(ctx, si)
		} else {
			v.Instance.ProductName = si.ProductName
			v.Instance.ProductLine = lineOf(ctx, si.ResourceTypeID)
		}
	}
	return v
}

func parseIDs(v any) []int64 {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int64, 0, len(list))
	for _, x := range list {
		switch n := x.(type) {
		case float64:
			out = append(out, int64(n))
		case int64:
			out = append(out, n)
		}
	}
	return out
}

// sweepFor 先把与这个租户相关、已超时的待处理过户关掉（让列表里看到的状态是准的）。
func sweepFor(ctx context.Context, tenantID int64) {
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE instance_transfers
		   SET status = 'expired', handled_at = NOW(), handled_by_type = 'system', updated_at = NOW()
		 WHERE status = 'pending' AND expires_at <= NOW() AND (from_tenant_id = $1 OR to_tenant_id = $1)
		 RETURNING *`, tenantID)
	if err != nil {
		return
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		return
	}
	for i := range list {
		afterClosed(ctx, &list[i], logActor{Type: entity.ActorSystem})
	}
}

// tenantNames 批量取租户名称。
func tenantNames(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(NULLIF(name, ''), '') FROM tenants WHERE id = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

// ListQuery 列表筛选。
type ListQuery struct {
	Status string
	Page   int
	Limit  int
}

func pageOf(q ListQuery) (int, int) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 || q.Limit > 50 {
		q.Limit = 20
	}
	return q.Limit, (q.Page - 1) * q.Limit
}

// list 发起方 / 接收方列表。
func list(ctx context.Context, a Actor, side string, q ListQuery) ([]*View, int64, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, 0, code.TransferIdentityMissing
	}
	sweepFor(ctx, a.TenantID)
	col := "from_tenant_id"
	if side == "to" {
		col = "to_tenant_id"
	}
	where := col + " = $1"
	args := []any{a.TenantID}
	if s := strings.TrimSpace(q.Status); s != "" {
		args = append(args, s)
		where += " AND status = $2"
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_transfers WHERE `+where, args...).Scan(&total); err != nil {
		hlog.CtxWarnf(ctx, "transfer: count: %v", err)
		return []*View{}, 0, code.Success
	}
	limit, offset := pageOf(q)
	args = append(args, limit, offset)
	n := len(args)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM instance_transfers WHERE `+where+
		` ORDER BY id DESC LIMIT $`+strconv.Itoa(n-1)+` OFFSET $`+strconv.Itoa(n), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer: list: %v", err)
		return []*View{}, total, code.Success
	}
	items, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer: list scan: %v", err)
		return []*View{}, total, code.Success
	}
	names := map[int64]string{}
	if side == "to" {
		ids := make([]int64, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.FromTenantId)
		}
		names = tenantNames(ctx, ids)
	}
	out := make([]*View, 0, len(items))
	for i := range items {
		out = append(out, buildView(ctx, &items[i], a.TenantID, a.Role, maskName(names[items[i].FromTenantId])))
	}
	return out, total, code.Success
}

// ListOutgoing 我发起的。
func ListOutgoing(ctx context.Context, a Actor, q ListQuery) ([]*View, int64, int) {
	return list(ctx, a, "from", q)
}

// ListIncoming 转给我的（待我接受的 + 历史）。
func ListIncoming(ctx context.Context, a Actor, q ListQuery) ([]*View, int64, int) {
	return list(ctx, a, "to", q)
}

// Get 一条过户详情（双方都能看，别人看不到）。
func Get(ctx context.Context, a Actor, id int64) (*View, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.TransferIdentityMissing
	}
	t, err := loadTransfer(ctx, globals.DB.Pool, id, false)
	if err != nil || (t.FromTenantId != a.TenantID && t.ToTenantId != a.TenantID) {
		return nil, code.TransferNotFound
	}
	if expiredNow(t) {
		sweepFor(ctx, a.TenantID)
		if fresh, err := loadTransfer(ctx, globals.DB.Pool, id, false); err == nil {
			t = fresh
		}
	}
	fromName := ""
	if t.ToTenantId == a.TenantID {
		fromName = maskName(tenantNames(ctx, []int64{t.FromTenantId})[t.FromTenantId])
	}
	return buildView(ctx, t, a.TenantID, a.Role, fromName), code.Success
}
