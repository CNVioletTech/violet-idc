package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/speckeys"
	"Printf/backend_template/pkg/suspendreason"

	"google.golang.org/protobuf/types/known/structpb"
)

// billingTypeStrToInt 将实体存储的字符串 → 协议层 int32
func billingTypeStrToInt(s string) int32 {
	switch s {
	case "prepaid":
		return 1
	case "postpaid":
		return 2
	case "one_time":
		return 3
	}
	return 0
}

// billingTypeIntToStr 协议层 int32 → 实体存储的字符串（billingTypeStrToInt 的反向）；认不出返回空串
func billingTypeIntToStr(v int32) string {
	switch v {
	case 1:
		return "prepaid"
	case 2:
		return "postpaid"
	case 3:
		return "one_time"
	}
	return ""
}

// statusEntityToProto 数据库 status 直接传出（含义对齐）
func statusEntityToProto(s int16) int32 {
	return int32(s)
}

// formatTime 将 time.Time 输出为统一字符串
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

// anyToStruct 任意 JSON 对象 → google.protobuf.Struct
// revealedExtra 返回一份把 extra.access 里的密码密文解回明文的副本。
//
// 只在**用户端的实例详情**这一个出口调用（见 instanceToProtoWithSecrets）。
// 初始密码是"给机器主人看一次"的东西，不该出现在：
//   - 列表接口 —— 一次请求就把整页实例的口令全批量吐出来，
//     前端把它渲染在哪、有没有存进本地缓存都不可控；
//   - 管理端接口 —— 客服/运维不需要知道用户机器的 root 密码，
//     知道了反而让"密码泄漏是谁看的"这件事查无可查。
//
// 拷贝是必须的——entity 里的 map 可能被其它调用方复用，
// 就地改写会把明文密码渗到不打算展示它的地方。
//
// 而且必须是**深**拷贝。此前只拷了顶层和 extra.access 这一层，但
// revealAccessMap 是递归的：access.panel = {url, user, password_enc} 这种
// 嵌套结构会被就地解密（access["panel"] 拷贝出来的仍是同一个 map 指针）。
// 于是明文密码被写回 entity 自己的 map —— 同一个 entity 若被列表接口或
// 管理端接口复用，那些"明确不该展示密码"的出口就跟着把明文吐出去了。
func revealedExtra(v any) any {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 {
		return v
	}
	out, _ := deepCloneJSON(m, 0).(map[string]any)
	if out == nil {
		return v
	}
	revealAccessInfo(out)
	return out
}

// maxExtraCloneDepth 深拷贝的层数上限，防御自引用结构导致的无限递归。
//
// 超过之后原样共享而不是丢弃：这一层只负责"别改到别人的数据"，
// 而唯一会就地改写的 revealAccessMap 在 maxAccessDepth(8) 就停了，
// 比这里浅得多 —— 共享的部分不会被写。
const maxExtraCloneDepth = 32

// deepCloneJSON 递归复制 JSON 形态的值（map / slice），标量原样返回。
func deepCloneJSON(v any, depth int) any {
	if depth > maxExtraCloneDepth {
		return v
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = deepCloneJSON(val, depth+1)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = deepCloneJSON(val, depth+1)
		}
		return out
	}
	return v
}

func anyToStruct(v any) *structpb.Struct {
	if v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		// 兼容 ANY 别名（可能是 []byte / string）：尝试装入 wrapper
		return nil
	}
	st, err := structpb.NewStruct(m)
	if err != nil {
		return nil
	}
	return st
}

// instanceToProto 把 entity.ServiceInstance 转成 hertz pb 信息
func instanceToProto(e *entity.ServiceInstance) *service_instance.ServiceInstanceInfo {
	if e == nil {
		return nil
	}
	autoRenew := int32(0)
	if e.AutoRenew {
		autoRenew = 1
	}
	return &service_instance.ServiceInstanceInfo{
		Id:         e.Id,
		TenantId:   e.TenantId,
		ProductId:  e.ProductId,
		InstanceNo: string(e.Identifier),
		Name:       e.Name,
		// 返回给外面的规格去掉 _route_id / _domain_id 等内部键（线路、可用区另有字段），库里的不动；
		// _addons（增值服务明细）是已发布开发者文档里的字段、没有替代，保留
		Specs:        anyToStruct(speckeys.ResponseAny(any(e.Specs))),
		BillingType:  billingTypeStrToInt(e.BillingType),
		BillingCycle: pricing_service.CycleCodeLoose(string(e.BillingCycle)),
		Status:       statusEntityToProto(e.Status),
		StartAt:      formatTime(time.Time(e.PurchasedAt)),
		ExpireAt:     formatTime(time.Time(e.ExpiresAt)),
		AutoRenew:    autoRenew,
		DomainId:     int64(e.DomainId),
		Remark:       string(e.AdminNotes),
		Extra:        anyToStruct(e.Extra),
		CreatedAt:    formatTime(time.Time(e.CreatedAt)),
		UpdatedAt:    formatTime(time.Time(e.UpdatedAt)),
		// 已终止实例前端要显示「已退订 · 退订时间」；未终止时 formatTime 对零值给空串
		TerminatedAt:      formatTime(time.Time(e.TerminatedAt)),
		TerminationReason: string(e.TerminationReason),
		// 给客户看的暂停原因（#100）：只有已暂停时有值；不读 admin_notes（管理员内部备注，客户端出口清空，见 hideAdminFields）
		SuspendReason: suspendreason.Text(e.Status, e.BillingStatus, e.Extra),
	}
}

// customerHiddenInstanceExtraKeys service_instances.extra 里的凭据和管理员内部信息，客户端实例出口去掉（#100 第 5 项）：
//
//   - upstream_token：数据迁移来的实例，老系统下单时给上游的推送令牌（凭据，migration_service/writer.go）；
//   - raw、suspend_reason、suspend_type、module：数据迁移带来的老系统原始行、老系统暂停原因原文（可能是管理员写的；
//     给客户看的暂停原因见接口字段 suspend_reason）、老系统暂停类型、老系统开通模块；
//   - endpoint_id：开通用的接入点编号（平台内部配置）；
//   - last_renew：管理员后台手工续费的记录，原因是管理员自己填的（repo.renewExtend）；
//   - terminate_error、reinstall_failed_reason：退订 / 重装失败时渠道的原话，可能带上游地址（失败标记和时间照旧给）；
//   - reinstall_mark_failed、reinstall_mark_failed_at、reinstall_mark_failed_what、reinstall_mark_failed_reason：
//     重装收尾写库失败的内部标记（reconcile_reinstall.go）；
//   - overdue_causes：欠费起因（计费内部记账用，2.6.3.1 R2c，见 repo/overdue_cause.go）；
//   - legacy_suspend、overdue_retain_from：老暂停到期标记、欠费终止保留期起算时刻（计费内部用，R3-3、R3-4）；
//   - upstream_first_noticed：上游先到期已经提醒过管理员的记号（见 upstream_notice.go）。
//
// access 另外只留白名单（filterCustomerAccess，2.6.3.1 B3）：规范键和它们的别名。以前原样给，转售渠道开通回来的
// upstream_order_id、upstream_name、upstream_invoice_id，PVE 的 node / vmid 之类的渠道内部键跟着出去了
// （renew-04 只剥了 remote-status 那一处）。
//
// 其余键照旧：provisioner、external_id（开放接口文档里列了）、access（列表不解密、详情解密）、custom_fields、pending_*、reinstalling_at、
// reinstall_failed / reinstall_failed_at、terminate_failed / terminate_failed_at、suspension、overdue_since、hourly_spent、
// traffic_over_*、expiry_notified_on、迁移来源 source / source_id / source_status / first_payment。
var customerHiddenInstanceExtraKeys = []string{
	"upstream_token", "raw", "suspend_reason", "suspend_type", "module", "endpoint_id", "last_renew",
	"terminate_error", "reinstall_failed_reason",
	"reinstall_mark_failed", "reinstall_mark_failed_at", "reinstall_mark_failed_what", "reinstall_mark_failed_reason",
	"overdue_causes", "legacy_suspend", "overdue_retain_from", upstreamFirstNoticedKey,
}

// hideAdminFields 客户端实例出口（GetServiceInstance / ListServiceInstance；开放接口 /api/open/v1/instances 复用同一组 handler）
// 去掉管理员信息：清空 remark（读的是 service_instances.admin_notes：管理端编辑弹窗的「备注」、管理员暂停时填的原因），
// 并从 extra 里去掉 customerHiddenInstanceExtraKeys。只改出口，不动库。
// 管理端出口（AdminGetServiceInstance / AdminListServiceInstance）不调它，照旧返回。
func hideAdminFields(infos ...*service_instance.ServiceInstanceInfo) {
	for _, i := range infos {
		if i == nil {
			continue
		}
		i.Remark = ""
		if i.Extra != nil {
			for _, k := range customerHiddenInstanceExtraKeys {
				delete(i.Extra.Fields, k)
			}
			filterCustomerAccess(i.Extra.Fields["access"])
		}
	}
}

// filterCustomerAccess 客户端出口的 extra.access 只留 plugin.IsCustomerAccessKey 认的键（顶层；留下的键值原样）。
func filterCustomerAccess(v *structpb.Value) {
	access := v.GetStructValue()
	if access == nil {
		return
	}
	for k := range access.Fields {
		if !plugin.IsCustomerAccessKey(k) {
			delete(access.Fields, k)
		}
	}
}

// instanceToProtoWithSecrets 同 instanceToProto，额外把 extra.access 里的
// 初始密码解密回明文。只给用户端实例详情用。
func instanceToProtoWithSecrets(e *entity.ServiceInstance) *service_instance.ServiceInstanceInfo {
	info := instanceToProto(e)
	if info == nil {
		return nil
	}
	info.Extra = anyToStruct(revealedExtra(e.Extra))
	return info
}

// instancesToProto 批量转换
func instancesToProto(es []entity.ServiceInstance) []*service_instance.ServiceInstanceInfo {
	out := make([]*service_instance.ServiceInstanceInfo, len(es))
	for i := range es {
		out[i] = instanceToProto(&es[i])
	}
	return out
}

// enrichInstanceIdentities 补齐管理端服务实例列表的租户名与归属用户。
//
// service_instances 只存 tenant_id，运维在实例列表上看到的是 "#638"，
// 出故障时联系不到人。归属用户经 tenants.user_id 反查（表里没有 user_id 列）。
// 整页只多一次查询，见 repo.EnrichTenantIdentity。
func enrichInstanceIdentities(ctx context.Context, infos []*service_instance.ServiceInstanceInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *service_instance.ServiceInstanceInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *service_instance.ServiceInstanceInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}

// enrichInstanceProducts 批量补商品名。用户端"我的实例"与管理端列表都只存 product_id，
// 不补的话列表里 product_name 恒为空，用户只能看到"商品名-订单号"拼出来的实例名。
func enrichInstanceProducts(ctx context.Context, infos []*service_instance.ServiceInstanceInfo) {
	ids := make([]int64, 0, len(infos))
	seen := map[int64]struct{}{}
	for _, i := range infos {
		if i == nil || i.ProductId <= 0 || i.ProductName != "" {
			continue
		}
		if _, dup := seen[i.ProductId]; dup {
			continue
		}
		seen[i.ProductId] = struct{}{}
		ids = append(ids, i.ProductId)
	}
	if len(ids) == 0 {
		return
	}
	// 含已删除的商品：商品删了实例还在，商品名照样显示，不显示「-」
	products := repo.NewProductRepo().FindByIDsIncludingDeleted(ctx, ids)
	for _, i := range infos {
		if i == nil {
			continue
		}
		if p := products[i.ProductId]; p != nil {
			i.ProductName = p.Name
		}
	}
}
