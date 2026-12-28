package service_instance_service

// 管理端实例控制台的服务层：主机信息手改 / 手工激活 / 凭据 / 财务字段 / 改配 /
// 转移租户 / 关联订单 / 插件自定义动作 / 面板直达 / 列表按主机筛选。

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// HostPatchInput 管理端手改主机信息的入参（nil = 不改）。
type HostPatchInput struct {
	Provisioner *string        `json:"provisioner"`
	EndpointId  *int64         `json:"endpoint_id"`
	ExternalId  *string        `json:"external_id"`
	MainIp      *string        `json:"main_ip"`
	ExtraIps    []string       `json:"extra_ips"`
	Ipv6        []string       `json:"ipv6"`
	Hostname    *string        `json:"hostname"`
	Username    *string        `json:"username"`
	Password    *string        `json:"password"`
	Port        *int           `json:"port"`
	OsName      *string        `json:"os_name"`
	PanelUrl    *string        `json:"panel_url"`
	Raw         map[string]any `json:"raw"`
}

func (in HostPatchInput) toPatch() hostPatch {
	p := hostPatch{
		Provisioner: in.Provisioner, EndpointId: in.EndpointId, ExternalId: in.ExternalId,
		MainIp: in.MainIp, ExtraIps: in.ExtraIps, Ipv6: in.Ipv6, Hostname: in.Hostname,
		Username: in.Username, Password: in.Password, Port: in.Port, OsName: in.OsName,
		PanelUrl: in.PanelUrl, Raw: in.Raw,
	}
	if in.OsName != nil {
		icon := guessOSIcon(*in.OsName)
		p.OsIcon = &icon
	}
	return p
}

// AdminUpdateHost 手改主机信息。渠道名只接受已注册的 provisioner 或 manual。
func AdminUpdateHost(ctx context.Context, si *entity.ServiceInstance, in HostPatchInput) int {
	if si == nil {
		return code.ServiceInstanceNotFound
	}
	if in.Provisioner != nil {
		name := strings.TrimSpace(*in.Provisioner)
		if name != "" && name != "manual" {
			if p, ok := plugin.Get(name); !ok || p.Manifest().Type != plugin.TypeProvisioner {
				return code.InvalidRequest
			}
		}
		in.Provisioner = &name
	}
	if err := upsertHost(ctx, si.Id, in.toPatch()); err != nil {
		hlog.CtxErrorf(ctx, "admin update host si=%d: %v", si.Id, err)
		return code.HostUpdateFailed
	}
	return code.Success
}

// AdminActivate 手工激活：只允许待开通的实例。写主机信息 → 取消未完成的开通任务 →
// 翻成运行中并发 service.activated。没填渠道的记为 manual。
func AdminActivate(ctx context.Context, si *entity.ServiceInstance, in HostPatchInput) int {
	if si == nil {
		return code.ServiceInstanceNotFound
	}
	if si.Status != repo.ServiceInstanceStatusPending {
		return code.VMNotPending
	}
	if ret := AdminUpdateHost(ctx, si, in); ret != code.Success {
		return ret
	}
	h := GetHost(ctx, si.Id)
	prov := ""
	ext := ""
	if h != nil {
		prov, ext = h.Provisioner, h.ExternalId
	}
	if prov == "" {
		prov = "manual"
	}
	status := entity.ProvisionStatusNone
	if prov != "manual" && ext != "" {
		status = entity.ProvisionStatusActive
	}
	empty := ""
	if err := upsertHost(ctx, si.Id, hostPatch{Provisioner: &prov, ProvisionStatus: &status, ProvisionError: &empty}); err != nil {
		return code.HostUpdateFailed
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE provision_tasks SET status = 'cancelled', last_error = 'manually activated', finished_at = NOW(), updated_at = NOW()
		 WHERE service_instance_id = $1 AND verb = 'provision' AND status IN ('queued','failed','polling')`, si.Id); err != nil {
		hlog.CtxWarnf(ctx, "activate: cancel pending tasks si=%d: %v", si.Id, err)
	}
	// extra 里的重装残留也一并清掉，避免对账任务把它当卡住的重装
	_, _ = globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances SET extra = COALESCE(extra,'{}'::jsonb) - 'reinstalling_at' - 'reinstall_failed'
		 WHERE id = $1`, si.Id)
	if !activateInstance(ctx, si, purchaseOrderIDOf(ctx, si.Id), "purchase") {
		return code.VMNotPending
	}
	return code.Success
}

// HostCredentials 解密后的登录信息（调用方负责权限点与留痕）。
func HostCredentials(ctx context.Context, si *entity.ServiceInstance) map[string]any {
	h, _ := hostOrLegacy(ctx, si)
	if h == nil {
		return map[string]any{}
	}
	pw := hostPassword(h)
	if pw == "" && h.PasswordEnc == "" {
		// 兼容：主机行没密码但 extra.access 里有密文
		if m, ok := any(si.Extra).(map[string]any); ok {
			if access, ok := m["access"].(map[string]any); ok {
				clone, _ := deepCloneJSON(access, 0).(map[string]any)
				revealAccessMap(clone, 0)
				norm := plugin.NormalizeAccess(clone)
				pw = plugin.AccessString(norm, plugin.AccessPassword)
			}
		}
	}
	return map[string]any{
		"main_ip":      h.MainIp,
		"port":         h.Port,
		"username":     h.Username,
		"password":     pw,
		"has_password": pw != "",
	}
}

// BillingPatch 财务区块可改字段。
type BillingPatch struct {
	ExpireAt     *string `json:"expire_at"`
	CurrentPrice *string `json:"current_price"`
	BillingCycle *string `json:"billing_cycle"`
	AutoRenew    *bool   `json:"auto_renew"`
	Reason       string  `json:"reason"`
}

var priceRe = regexp.MustCompile(`^\d{1,12}(\.\d{1,4})?$`)

var knownCycles = map[string]bool{"hourly": true, "monthly": true, "quarterly": true, "semi_annually": true,
	"annually": true, "yearly": true, "biennially": true, "triennially": true}

// AdminUpdateBilling 改到期时间 / 续费金额 / 付款周期 / 自动续费。
//
// 到期时间怎么联动下次扣费时间（weba2-01）：
//   - 预付费：到期时间、next_billing_at、current_cycle_end 是同一条时间线，一起改；
//   - 后付费（含按小时）：next_billing_at 是「收到哪儿了」的游标，由出账 / 小时扣费自己往前推，到期时间只是首期结束。
//     改到期时间只改到期时间，不动游标——游标往回拨，已经收过的时段会重新收一遍；往后拨，中间那段不收钱；
//   - 传来的和库里同一秒的当没改：页面上只到秒、库里到微秒，表单整份提交时会把没改过的到期时间一起带回来。
//
// 判断写在同一句 UPDATE 里，按库里这一刻的值算。
func AdminUpdateBilling(ctx context.Context, si *entity.ServiceInstance, p BillingPatch) int {
	if si == nil {
		return code.ServiceInstanceNotFound
	}
	sets := []string{"updated_at = NOW()"}
	args := []any{si.Id}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if p.ExpireAt != nil {
		t, err := parseAdminTime(*p.ExpireAt)
		if err != nil {
			return code.BillingPatchInvalid
		}
		args = append(args, t)
		at := "$" + itoa(len(args)) + "::timestamptz"
		changed := "date_trunc('second', expires_at) IS DISTINCT FROM date_trunc('second', " + at + ")"
		sets = append(sets, "expires_at = CASE WHEN "+changed+" THEN "+at+" ELSE expires_at END")
		for _, col := range []string{"next_billing_at", "current_cycle_end"} {
			sets = append(sets, col+" = CASE WHEN billing_type IS DISTINCT FROM 'postpaid' AND "+changed+" THEN "+at+" ELSE "+col+" END")
		}
	}
	if p.CurrentPrice != nil {
		s := strings.TrimSpace(*p.CurrentPrice)
		if !priceRe.MatchString(s) {
			return code.BillingPatchInvalid
		}
		add("current_price", s)
	}
	if p.BillingCycle != nil {
		c := strings.TrimSpace(*p.BillingCycle)
		if !knownCycles[c] {
			return code.BillingPatchInvalid
		}
		add("billing_cycle", c)
	}
	if p.AutoRenew != nil {
		add("auto_renew", *p.AutoRenew)
	}
	if len(sets) == 1 {
		return code.Success
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE service_instances SET `+strings.Join(sets, ", ")+` WHERE id = $1 AND deleted_at IS NULL`, args...); err != nil {
		hlog.CtxErrorf(ctx, "admin update billing si=%d: %v", si.Id, err)
		return code.ServiceInstanceUpdateFailed
	}
	return code.Success
}

func parseAdminTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05Z07:00", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, errors.New("bad time")
}

// AdminChangeSpecs 管理端改配：specs 合并写入（不产生订单、不扣费）；
// syncRemote 时落一条 changeplan 任务把新规格推到渠道。
// AdminChangeSpecsWarnings 后台直接改实例配置前，按改后的完整配置看违反了哪些组合规则。
// 只提示不拦：这是管理员改正数据的工具，本地与上游对不上时要能改；勾了同步到上游的，上游自己会拒。
func AdminChangeSpecsWarnings(ctx context.Context, si *entity.ServiceInstance, specs map[string]any) []string {
	if si == nil || len(specs) == 0 {
		return nil
	}
	merged := map[string]any{}
	if m, ok := any(si.Specs).(map[string]any); ok {
		for k, v := range m {
			merged[k] = v
		}
	}
	for k, v := range specs {
		merged[k] = v
	}
	return specrules.Violations(ctx, si.ProductId, merged)
}

func AdminChangeSpecs(ctx context.Context, si *entity.ServiceInstance, specs map[string]any, syncRemote bool, actor TaskActor) (int64, int) {
	if si == nil {
		return 0, code.ServiceInstanceNotFound
	}
	if len(specs) == 0 {
		return 0, code.InvalidRequest
	}
	raw, err := sonic.Marshal(specs)
	if err != nil {
		return 0, code.InvalidRequest
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances SET specs = COALESCE(specs,'{}'::jsonb) || $2::jsonb, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL`, si.Id, string(raw)); err != nil {
		hlog.CtxErrorf(ctx, "admin change specs si=%d: %v", si.Id, err)
		return 0, code.ServiceInstanceUpdateFailed
	}
	if !syncRemote {
		return 0, code.Success
	}
	fresh := repo.NewServiceInstanceRepo().FindByID(ctx, si.Id)
	if fresh == nil {
		fresh = si
	}
	merged, _ := any(fresh.Specs).(map[string]any)
	// 走同一套排队规则：这台机器上还没做完的旧变配并进来（同一项以这次为准），旧任务作废
	id, err := EnqueueRemote(ctx, fresh, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerAdminSpecs, Specs: merged,
		Actor: actor, MaxAttempts: 3})
	if err != nil {
		hlog.CtxErrorf(ctx, "admin change specs enqueue si=%d: %v", si.Id, err)
		return 0, code.ServiceInstanceUpdateFailed
	}
	return id, code.Success
}

// AdminTransfer 把实例转移到另一个租户。历史订单/账单不动。
// 机器开在客户自己的上游用户名下的，同一个事务里落一条到上游改归属的任务（见 owner_change.go），返回它的提示。
func AdminTransfer(ctx context.Context, si *entity.ServiceInstance, tenantID int64, actor TaskActor) (*SyncNotice, int) {
	if si == nil {
		return nil, code.ServiceInstanceNotFound
	}
	if tenantID <= 0 || tenantID == si.TenantId {
		return nil, code.TransferTenantInvalid
	}
	t := repo.NewTenantRepo().FindByID(ctx, tenantID)
	if t == nil || t.Status == 2 { // 2 = 冻结（tenant_service.tenantStatusFrozen）
		return nil, code.TransferTenantInvalid
	}
	plan := PlanOwnerChange(ctx, si.Id)
	var taskID int64
	ret := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var from int64
		err := tx.QueryRow(ctx, `SELECT tenant_id FROM service_instances WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, si.Id).Scan(&from)
		if errors.Is(err, pgx.ErrNoRows) {
			ret = code.ServiceInstanceNotFound
			return nil
		}
		if err != nil {
			return err
		}
		if from == tenantID {
			ret = code.TransferTenantInvalid
			return nil
		}
		// 正在开通：这一次会用旧主人的上游用户开出来，这时又还没有机器编号、改不了归属，等它开完再转
		var provisioning bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provision_tasks
			WHERE service_instance_id = $1 AND verb = 'provision' AND status = 'running')`, si.Id).Scan(&provisioning); err != nil {
			return err
		}
		if provisioning {
			ret = code.TransferTaskRunning
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE service_instances SET tenant_id = $2, updated_at = NOW() WHERE id = $1`, si.Id, tenantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE service_instance_configs SET updated_at = NOW() WHERE service_instance_id = $1`, si.Id); err != nil {
			return err
		}
		taskID, err = plan.EnqueueTx(ctx, tx, si.Id, from, tenantID, actor)
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "admin transfer si=%d → tenant %d: %v", si.Id, tenantID, err)
		return nil, code.ServiceInstanceUpdateFailed
	}
	if ret != code.Success || taskID == 0 {
		return nil, ret
	}
	KickTask(taskID)
	return &SyncNotice{RemoteSync: "queued", TaskID: taskID, Verb: VerbTransfer, VerbLabel: verbLabel(VerbTransfer)}, code.Success
}

// RelatedOrderRow 实例关联的一条订单。
type RelatedOrderRow struct {
	Id            int64  `db:"id" json:"id"`
	OrderNo       string `db:"order_no" json:"order_no"`
	Type          string `db:"type" json:"type"`
	ItemType      string `db:"item_type" json:"item_type"`
	Status        int16  `db:"status" json:"status"`
	PayableAmount string `db:"payable_amount" json:"payable_amount"`
	PaidAmount    string `db:"paid_amount" json:"paid_amount"`
	PaymentMethod string `db:"payment_method" json:"payment_method"`
	CouponId      int64  `db:"coupon_id" json:"coupon_id"`
	CouponCode    string `db:"coupon_code" json:"coupon_code"`
	PaidAt        string `db:"paid_at" json:"paid_at"`
	CreatedAt     string `db:"created_at" json:"created_at"`
}

// RelatedOrders 实例的订单（购买单 + 续费/变配单，新→旧）与首单摘要。
func RelatedOrders(ctx context.Context, siID int64) map[string]any {
	out := map[string]any{"orders": []RelatedOrderRow{}, "purchase": nil}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT o.id, o.order_no, o.type, oi.type AS item_type, o.status, o.payable_amount, o.paid_amount,
		       COALESCE(o.payment_method,'') AS payment_method, COALESCE(o.coupon_id,0) AS coupon_id,
		       COALESCE(c.code,'') AS coupon_code,
		       COALESCE(to_char(o.paid_at,'YYYY-MM-DD HH24:MI:SS'),'') AS paid_at,
		       to_char(o.created_at,'YYYY-MM-DD HH24:MI:SS') AS created_at
		  FROM order_items oi
		  JOIN orders o ON o.id = oi.order_id
		  LEFT JOIN coupons c ON c.id = o.coupon_id
		 WHERE oi.service_instance_id = $1
		 ORDER BY o.id DESC LIMIT 50`, siID)
	if err != nil {
		hlog.CtxWarnf(ctx, "related orders si=%d: %v", siID, err)
		return out
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[RelatedOrderRow])
	if err != nil {
		hlog.CtxWarnf(ctx, "related orders scan si=%d: %v", siID, err)
		return out
	}
	out["orders"] = list
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].ItemType == "new" || list[i].ItemType == "" {
			out["purchase"] = list[i]
			break
		}
	}
	return out
}

// ListVMActions 插件自定义动作（按 scope 过滤：admin 看 admin/both，user 看 user/both）。
func ListVMActions(ctx context.Context, si *entity.ServiceInstance, scope string) ([]plugin.ActionSpec, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return []plugin.ActionSpec{}, code.Success // 不可操作的实例：没有动作，不算错
	}
	cap, ok := pp.(plugin.CustomActionProvider)
	if !ok {
		return []plugin.ActionSpec{}, code.Success
	}
	list, err := cap.Actions(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vm actions si=%d: %v", si.Id, err)
		return []plugin.ActionSpec{}, code.VMOpFailed
	}
	out := make([]plugin.ActionSpec, 0, len(list))
	for _, a := range list {
		if !actionVisibleTo(a, scope) {
			continue
		}
		if a.Key == plugin.ActionPanelLogin && a.Enabled && panelWaiting(ctx, si) {
			a.Enabled, a.Hint = false, panelWaitHint
		}
		out = append(out, a)
	}
	return out, code.Success
}

// actionVisibleTo 动作对这一端可不可见：scope 为空按管理端算（不给客户），both 两端都给。
// 客户端（scope=user）只能看到、只能执行 user / both 的动作（2.6.1 #110 A12 核对点）。
func actionVisibleTo(a plugin.ActionSpec, scope string) bool {
	s := a.Scope
	if s == "" {
		s = plugin.ActionScopeAdmin
	}
	return s == plugin.ActionScopeBoth || s == scope
}

var actionKeyRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

// RunVMAction 执行插件自定义动作；key 必须在 Actions 列表里且 Enabled。
func RunVMAction(ctx context.Context, si *entity.ServiceInstance, scope, key string, params map[string]any) (*plugin.ActionResult, int) {
	if !actionKeyRe.MatchString(key) {
		return nil, code.VMActionNotFound
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	cap, ok := pp.(plugin.CustomActionProvider)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := cap.Actions(ctx, ref)
	if err != nil {
		return nil, code.VMOpFailed
	}
	allowed := false
	for _, a := range list {
		if a.Key == key && a.Enabled && actionVisibleTo(a, scope) {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, code.VMActionNotFound
	}
	if key == plugin.ActionPanelLogin && panelWaiting(ctx, si) {
		return nil, code.VMPanelTransferring
	}
	res, err := cap.RunAction(ctx, ref, key, params)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vm action %s si=%d: %v", key, si.Id, err)
		return nil, code.VMOpFailed
	}
	if res == nil {
		res = &plugin.ActionResult{}
	}
	return res, code.Success
}

// PanelURLOf 原厂面板直达：插件 PanelLinker 优先，其次主机行里存的。
func PanelURLOf(ctx context.Context, si *entity.ServiceInstance) (string, int) {
	if pp, ref, ret := boundPlugin(ctx, si); ret == code.Success {
		if pl, ok := pp.(plugin.PanelLinker); ok {
			if u, err := pl.PanelURL(ctx, ref); err == nil && u != "" {
				return u, code.Success
			}
		}
	}
	if h, _ := hostOrLegacy(ctx, si); h != nil && h.PanelUrl != "" {
		return h.PanelUrl, code.Success
	}
	return "", code.VMFeatureUnsupported
}

// ListHostViews 批量取主机视图（列表页补 IP/渠道/开通状态列）。
func ListHostViews(ctx context.Context, ids []int64) map[int64]*HostView {
	out := map[int64]*HostView{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM service_instance_hosts WHERE service_instance_id = ANY($1)`, ids)
	if err != nil {
		return out
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ServiceInstanceHost])
	if err != nil {
		return out
	}
	for i := range list {
		h := &list[i]
		out[h.ServiceInstanceId] = &HostView{
			ServiceInstanceId: h.ServiceInstanceId, Provisioner: h.Provisioner, EndpointId: h.EndpointId,
			ExternalId: h.ExternalId, MainIp: h.MainIp, ExtraIps: anyToStrings(h.ExtraIps), Ipv6: anyToStrings(h.Ipv6),
			Hostname: h.Hostname, Username: h.Username, HasPassword: h.PasswordEnc != "", Port: h.Port,
			OsName: h.OsName, OsIcon: h.OsIcon, PowerStatus: h.PowerStatus, ProvisionStatus: h.ProvisionStatus,
			ProvisionError: h.ProvisionError, PanelUrl: h.PanelUrl, LastSyncedAt: formatTime(time.Time(h.LastSyncedAt)),
			Raw: anyToMap(h.Raw),
		}
	}
	return out
}

// HostFilter 列表按主机字段筛选。
type HostFilter struct {
	IP              string
	ExternalID      string
	Provisioner     string
	ProvisionStatus string
}
