package service_instance_service

import (
	"Printf/backend_template/pkg/live"
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"google.golang.org/protobuf/types/known/structpb"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/snowflake"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ProvisionFromOrder 消费 order.paid 事件：按订单类型开通/续费/变配服务实例。
// architecture.md §5.1：订单支付成功 → 资源开通 → 写 pricing_snapshot → 发 service.activated。
//
// 该函数被两条路径调用：
//   - MQ 订阅（internal/app 里 QueueSubscribe order.paid）
//   - MQ 关闭（Noop）时由 order_service 支付成功后同步内联调用
//
// 幂等性：new 订单以 order_items.service_instance_id 是否已回填判重；
// 重复消费同一订单不会创建第二个实例。
func ProvisionFromOrder(ctx context.Context, orderID int64) error {
	orderRepo := repo.NewOrderRepo()
	ord := orderRepo.FindByID(ctx, orderID)
	if ord == nil {
		return fmt.Errorf("provision: order %d not found", orderID)
	}
	if ord.Status != 1 { // 1=已支付
		return fmt.Errorf("provision: order %d not paid (status=%d)", orderID, ord.Status)
	}

	// 原子认领：MQ 订阅 / 内联兜底 / 对账补偿三条路径可能都想开通同一单，
	// 只有一条能把 orders.extra.provisioned_at 从空置到当前时间，其余幂等跳过。
	// 这是 renew/upgrade（非幂等）不被重复开通的关键闸门。
	claimed, err := claimOrderForProvision(ctx, orderID)
	if err != nil {
		return fmt.Errorf("provision: claim order %d failed: %w", orderID, err)
	}
	if !claimed {
		hlog.CtxInfof(ctx, "provision: order %d already provisioned/claimed, skip", orderID)
		return nil
	}

	defer markOrderApplied(ctx, orderID, true) // 没办成的也去掉：不能一直挡着这台机器别的单

	// 非商品行（域名等）的履约：业务包登记的履约器，各自幂等（见 ext_fulfill.go）
	extHandled, extErr := runExtFulfillers(ctx, ord)
	items := orderRepo.FindItemsByOrderId(ctx, ord.Id)
	if len(items) == 0 {
		if extHandled {
			if extErr != nil {
				releaseProvisionClaim(ctx, orderID) // 履约器落库失败，退回认领让对账重跑（履约器幂等）
			}
			return extErr
		}
		releaseProvisionClaim(ctx, orderID) // 无明细，退回认领让人工排查
		return fmt.Errorf("provision: order %d has no items", orderID)
	}
	if extErr != nil {
		hlog.CtxErrorf(ctx, "provision: order %d 非商品行履约失败: %v", orderID, extErr)
	}

	siRepo := repo.NewServiceInstanceRepo()
	var firstErr error
	allNew := true
	for i := range items {
		item := &items[i]
		if item.Type != "new" && item.Type != "" {
			allNew = false
		}
		var err error
		switch item.Type {
		case "new", "":
			err = provisionNew(ctx, siRepo, ord, item)
		case "renew":
			err = provisionRenew(ctx, siRepo, ord, item)
		case "upgrade":
			err = provisionUpgrade(ctx, siRepo, ord, item)
		case "downgrade":
			err = provisionDowngrade(ctx, siRepo, ord, item)
		default:
			hlog.CtxWarnf(ctx, "provision: order %d item %d unsupported type %q, skipped", ord.Id, item.Id, item.Type)
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "provision: order %d item %d failed: %v", ord.Id, item.Id, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}

	if firstErr == nil && extErr != nil {
		firstErr = extErr
	}
	if firstErr != nil {
		if allNew {
			// 纯新购单每个 item 自身幂等（service_instance_id 回填判重），
			// 可安全退回认领让对账任务重跑。
			releaseProvisionClaim(ctx, orderID)
		} else {
			// 含 renew/upgrade/downgrade：重跑会二次生效（延周期/改配），
			// 保持认领并告警，交人工处理，绝不自动重试造成资损。
			// 走 alert 而不是裸日志：这条路径不会被任何任务自动补偿，
			// 没有告警就等于静默失败（用户已付款、服务没变更）。
			alert.Moneyf(ctx, alert.ScenarioProvisionFailed,
				"order=%d 含非幂等明细(renew/upgrade)部分失败，已保持认领待人工处理: %v", orderID, firstErr)
		}
	}
	if firstErr == nil {
		// 电子合同：订单履约成功后生成待签合同（按 order_id 幂等，失败不阻塞）。商业版功能，见 commercial_pro.go
		generateContract(ctx, orderID)
	}
	return firstErr
}

// claimOrderForProvision 原子认领订单开通权：把 orders.extra.provisioned_at 从空置为当前
// 时间，仅当订单已支付且尚未被认领。返回 true 表示本次抢到、应继续开通；false 表示
// 已被其它路径认领/完成，应幂等跳过。
func claimOrderForProvision(ctx context.Context, orderID int64) (bool, error) {
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE orders
		 SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('provisioned_at', NOW()::text, 'provisioning', true),
		     updated_at = NOW()
		 WHERE id = $1 AND status = 1 AND (extra->>'provisioned_at') IS NULL`, orderID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// releaseProvisionClaim 退回认领标记（仅在可安全重试的失败场景调用），
// 让对账补偿任务后续重跑该单。
func releaseProvisionClaim(ctx context.Context, orderID int64) {
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE orders SET extra = extra - 'provisioned_at' - 'provisioning', updated_at = NOW() WHERE id = $1`, orderID); err != nil {
		hlog.CtxWarnf(ctx, "provision: release claim for order %d failed: %v", orderID, err)
	}
}

// markOrderApplied 这张单已经改到机器上了：去掉认领时打的「正在办」标记（orders.extra.provisioning）。
// 标记还在时，同一台机器的另一张续费单、升配单先不让付（changeItem.check）：光看有没有认领不够，认领了、机器还没改完的
// 那一小会儿，后付的那张比对的还是旧样子。
//
// 改完机器、去上游同步之前就调（上游慢，不用等它）；一张单有好几条明细的，那时候还不算完（all=false 时不动），等全部做完再去。
func markOrderApplied(ctx context.Context, orderID int64, all bool) {
	if _, err := globals.DB.Pool.Exec(context.WithoutCancel(ctx), `
		UPDATE orders SET extra = extra - 'provisioning', updated_at = NOW()
		 WHERE id = $1 AND extra ? 'provisioning'
		   AND ($2::boolean OR (SELECT COUNT(*) FROM order_items WHERE order_id = $1) = 1)`, orderID, all); err != nil {
		hlog.CtxWarnf(ctx, "provision: clear provisioning mark for order %d failed: %v", orderID, err)
	}
}

// provisionNew 新购：创建 service_instance + 回填 order_items.service_instance_id + 快照 + 事件
func provisionNew(ctx context.Context, siRepo repo.ServiceInstanceRepo, ord *entity.Order, item *entity.OrderItem) error {
	if int64(item.ServiceInstanceId) > 0 {
		// 已开通过（重复消费），幂等跳过
		hlog.CtxInfof(ctx, "provision: order %d item %d already provisioned (si=%d)", ord.Id, item.Id, int64(item.ServiceInstanceId))
		return nil
	}

	now := time.Now()
	si := &entity.ServiceInstance{
		TenantId:  ord.TenantId,
		ProductId: item.ProductId,
		Name:      fmt.Sprintf("%s-%s", item.ProductName, ord.OrderNo),
		// 实例编号：不透明、只含 ASCII。它会作为 instance_no 传给开通插件
		// （PVE 拿它当 VM 名、HTTP 驱动拿它判重），Name 里有商品名——中文、
		// 空格——第三方多半拒绝。渠道侧的 external_id 记在 extra 里，不再占用这一列。
		Identifier: zeronull.Text(NewInstanceNo()),
		Specs:      item.SpecsSnapshot,
		// 待开通：远端资源就绪（开通任务成功）才翻成运行中。之前这里直接写 Active，
		// 渠道开通失败时实例照样显示"运行中"，用户会在一台不存在的机器上点操作。
		Status:        repo.ServiceInstanceStatusPending,
		BillingType:   item.BillingType,
		BillingCycle:  item.BillingCycle,
		CurrentPrice:  money.Normalize(item.UnitPrice),
		PurchasedAt:   types.ZeroNullJsonTime(now),
		BillingStatus: "normal",
	}
	// 部署区域：下单时选的区域记在订单项快照的 _domain_id 里（orders 表没有这列，
	// 而开通是按 order_item 逐条进行的）。不接上这一步，实例的 domain_id 恒为空，
	// 前端资源域就永远显示「默认」——实测 63 台存量实例全是空的。
	if did := domainIDFromSpecs(item.SpecsSnapshot); did > 0 {
		si.DomainId = zeronull.Int8(did)
	}
	// one_time 不设周期；prepaid/postpaid 按 billing_cycle 推算周期边界
	if item.BillingType != "one_time" {
		periods := int32(item.Quantity)
		if periods <= 0 {
			periods = 1
		}
		end := addBillingCycle(now, string(item.BillingCycle), periods)
		si.CurrentCycleStart = types.ZeroNullJsonTime(now)
		si.CurrentCycleEnd = types.ZeroNullJsonTime(end)
		si.ExpiresAt = types.ZeroNullJsonTime(end)
		si.NextBillingAt = types.ZeroNullJsonTime(end)
	}

	// 下单时收集的自定义字段（下游魔方经 /zjmf 传来的 self_defined_field，或本站表单）
	// 随实例走：开通渠道要用（见 provisionRequestOf），管理员也要能看到填了什么。
	if cf := orderCustomFields(ord); len(cf) > 0 {
		si.Extra = types.ANY(map[string]any{"custom_fields": cf})
	}
	created := siRepo.CreateReturning(ctx, si)
	if created == nil {
		return fmt.Errorf("create service_instance failed for order %d item %d", ord.Id, item.Id)
	}

	// 线路（第三步一期）：订单项快照里的 _route_id 记到 service_instance_routes（不给 service_instances 加列，
	// 原因见 entity/route.entity.go）。失败不挡开通，只记日志——这台实例会按「没归线路」处理（开关不管它）。
	if rid := route_policy.RouteIDFromSpecs(item.SpecsSnapshot); rid > 0 {
		if err := route_policy.RecordInstanceRoute(ctx, created.Id, rid, domainIDFromSpecs(item.SpecsSnapshot),
			entity.InstanceRouteFromOrder); err != nil {
			hlog.CtxErrorf(ctx, "provision: 实例 %d 记线路 %d 失败（不挡开通）: %v", created.Id, rid, err)
		}
	}

	// 回填 order_items.service_instance_id（幂等判重依据）
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE order_items SET service_instance_id = $1 WHERE id = $2 AND service_instance_id IS NULL`,
		created.Id, item.Id); err != nil {
		hlog.CtxWarnf(ctx, "provision: backfill order_items.service_instance_id failed (non-fatal): %v", err)
	}

	// 购买产生第一份定价快照 (architecture.md §5.1)
	snapshotChange(ctx, created, "purchase", money.Normalize(item.UnitPrice), money.Normalize(item.Amount), nil)

	// 真实开通走任务（provision_task.go）：落一条 provision 任务并立即后台执行，
	// 成功后由任务把实例翻成运行中并发 service.activated；失败按退避重试、
	// 耗尽后停在待开通 + 告警，管理端可重试或手工激活。
	// 没有渠道（manual/未启用）且商品 auto_provision=true 时任务会直接激活，
	// 与老行为一致；auto_provision=false 的停在待开通等人工。
	if !hasRealProvisioner(ctx, created.ProductId) {
		// 没有远端渠道：不进队列。auto_provision（默认 true）当场激活，与老行为一致；
		// 关掉 auto_provision 的商品（裸金属/代采）停在待开通，由管理员「手工激活」填主机信息。
		if productAutoProvision(ctx, created.ProductId) {
			activateInstance(ctx, created, ord.Id, "purchase")
			setHostProvision(ctx, created.Id, entity.ProvisionStatusNone, "")
		} else {
			setHostProvision(ctx, created.Id, entity.ProvisionStatusNone, "无开通渠道，等待手工激活")
		}
		hlog.CtxInfof(ctx, "provision: order %d item %d created service_instance %d (no provisioner)", ord.Id, item.Id, created.Id)
		return nil
	}
	if _, err := EnqueueTask(ctx, created, entity.TaskVerbProvision, ord.Id, systemActor, nil, 0); err != nil {
		// 任务落不下去（库抖动）：不能让实例永远停在待开通。退回老路径同步开通一次，
		// 失败也保持 Pending 并告警，对账/管理端仍能看见它。
		hlog.CtxErrorf(ctx, "provision: enqueue task for instance %d failed, fallback to inline: %v", created.Id, err)
		provisionInline(ctx, created, ord.Id)
	}
	hlog.CtxInfof(ctx, "provision: order %d item %d created service_instance %d (pending provisioning)", ord.Id, item.Id, created.Id)
	return nil
}

// provisionInline 任务落库失败时的兜底：同步开通一次。成功即激活，失败保持待开通并告警。
func provisionInline(ctx context.Context, si *entity.ServiceInstance, orderID int64) {
	res, ptype, endpointID, skipped, err := provisionRemote(ctx, si, orderID, nil)
	switch {
	case err != nil:
		setHostProvision(ctx, si.Id, entity.ProvisionStatusFailed, err.Error())
		alert.Moneyf(ctx, alert.ScenarioProvisionFailed, "实例 %d (order=%d) 内联开通失败且任务未能入队，需人工处理: %v", si.Id, orderID, err)
	case skipped:
		if productAutoProvision(ctx, si.ProductId) {
			activateInstance(ctx, si, orderID, "purchase")
		}
	default:
		writeHostFromProvision(ctx, si, ptype, endpointID, res, entity.ProvisionStatusActive)
		RecordUpstreamExpiry(ctx, si.Id, res.UpstreamExpiry, entity.UpstreamExpiryFromProvision)
		activateInstance(ctx, si, orderID, "purchase")
		enqueueUpstreamTerm(ctx, si.Id, orderID)
	}
}

// provisionRenew 续费：延长周期 + 快照 + 事件
func provisionRenew(ctx context.Context, siRepo repo.ServiceInstanceRepo, ord *entity.Order, item *entity.OrderItem) error {
	siID := int64(item.ServiceInstanceId)
	if siID <= 0 {
		return fmt.Errorf("renew order %d item %d missing service_instance_id", ord.Id, item.Id)
	}
	periods := int32(item.Quantity)
	if periods <= 0 {
		periods = 1
	}
	// 续费前后的状态决定要不要解封远端：到期(status=3)的实例已被
	// billing_cycle_check 停机，只把 status 改回 1 而不通知远端，
	// 用户付了续费的钱机器还停着。按续费实际写进去的那一次判断（E3）：以前另读一次，
	// 读完、续费写库之前到期处理刚好把它置成已过期并停机的，这里当成没过期、不解封。
	out, err := siRepo.RenewServiceInstanceOutcome(ctx, siID, string(item.BillingCycle), periods)
	if err != nil {
		return fmt.Errorf("renew service_instance %d failed: %w", siID, err)
	}
	// 已经到期才续的，新周期从现在开始：约好的降配当场生效（没约的是空操作）。先应用再取实例，让快照/事件带上生效后的规格。
	// 提前续的，旧周期按原配置付过钱、还没用完：等原到期日过了再降（RenewServiceInstanceOutcome 已经记下）。
	var downgraded map[string]any
	if !out.Early {
		downgraded, _ = applyPendingLocal(ctx, siID)
	}
	markOrderApplied(ctx, ord.Id, false)
	syncPendingApplied(ctx, siID, downgraded)
	if existing := siRepo.FindByID(ctx, siID); existing != nil {
		// 上游同步一律走 SyncRemote：当场试一次，失败（含渠道用不了）落任务重试、告警
		if out.Resumed() {
			SyncRemote(ctx, existing, SyncRequest{Verb: VerbUnsuspend, Trigger: TriggerRenew, OrderID: ord.Id})
		}
		// 转售上游（实现了 plugin.Renewer 的渠道）要把上游那一份也续上，
		// 否则客户在这边续了费，上游到期照样停机；不需要续费同步的渠道直接算做完。
		// 约了降配又提前续的，上游先只盖过原到期日，剩下的等降配生效以后再续（held_renew.go）。
		SyncRemote(ctx, existing, SyncRequest{Verb: VerbRenew, Trigger: TriggerRenew, OrderID: ord.Id,
			BillingCycle: string(item.BillingCycle), Periods: int(periods), PrevExpires: out.PrevExpires})
		snapshotChange(ctx, existing, "renew", money.Normalize(item.UnitPrice), money.Normalize(item.Amount), nil)
		publishServiceEvent(ctx, existing, ord.Id, "renew")
	}
	return nil
}

// provisionUpgrade 升配：立即生效，更新 specs 与 current_price + 快照 + 事件
func provisionUpgrade(ctx context.Context, siRepo repo.ServiceInstanceRepo, ord *entity.Order, item *entity.OrderItem) error {
	siID := int64(item.ServiceInstanceId)
	if siID <= 0 {
		return fmt.Errorf("upgrade order %d item %d missing service_instance_id", ord.Id, item.Id)
	}
	return applyUpgrade(ctx, siRepo, siID, ord.Id, any(item.SpecsSnapshot), droppedOf(item), money.Normalize(item.UnitPrice), money.Normalize(item.Amount))
}

// droppedOf 变配以后不再生效、要从机器上去掉的规格（开单时记在明细里，见 createChangeOrder）。
func droppedOf(item *entity.OrderItem) (out []string) {
	m, _ := any(item.PricingSnapshot).(map[string]any)
	list, _ := m["dropped"].([]any)
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// applyUpgrade 升配生效：写新规格和新价、归档快照、让上游变配、发事件。付过差价的和差价为 0 的（没有订单，orderID 传 0）
// 都走这里——以前差价为 0 的只改了本地，上游收不到变配，客户看到的是新配置、机器还是旧的。
func applyUpgrade(ctx context.Context, siRepo repo.ServiceInstanceRepo, siID, orderID int64, specs any, dropped []string, newPrice, paid string) error {
	if !siRepo.UpgradeServiceInstance(ctx, siID, specs, newPrice, dropped...) {
		return fmt.Errorf("upgrade service_instance %d failed", siID)
	}
	if orderID > 0 {
		markOrderApplied(ctx, orderID, false)
	}
	if existing := siRepo.FindByID(ctx, siID); existing != nil {
		m, _ := specs.(map[string]any)
		snapSpecs, _ := structpb.NewStruct(m)
		snapshotChange(ctx, existing, "upgrade", newPrice, paid, snapSpecs)
		// 远端同步变配：用户已付升配差价，远端不变配等于收钱不给货——失败落任务重试 + 告警
		if len(m) > 0 {
			SyncRemote(ctx, existing, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerUpgrade, Specs: m, OrderID: orderID})
		}
		publishServiceEvent(ctx, existing, orderID, "upgrade")
	}
	return nil
}

// provisionDowngrade 降配：写入 pending_specs（下周期生效）+ 快照 + 事件
func provisionDowngrade(ctx context.Context, siRepo repo.ServiceInstanceRepo, ord *entity.Order, item *entity.OrderItem) error {
	siID := int64(item.ServiceInstanceId)
	if siID <= 0 {
		return fmt.Errorf("downgrade order %d item %d missing service_instance_id", ord.Id, item.Id)
	}
	if !siRepo.DowngradeServiceInstance(ctx, siID, item.SpecsSnapshot, money.Normalize(item.UnitPrice), droppedOf(item)...) {
		return fmt.Errorf("downgrade service_instance %d failed", siID)
	}
	if existing := siRepo.FindByID(ctx, siID); existing != nil {
		snapshotChange(ctx, existing, "downgrade", money.Normalize(item.UnitPrice), money.Normalize(item.Amount), nil)
		publishServiceEvent(ctx, existing, ord.Id, "downgrade")
	}
	return nil
}

// publishServiceEvent 发布 service.activated 事件（Noop MQ 下为空操作）
func publishServiceEvent(ctx context.Context, si *entity.ServiceInstance, orderID int64, changeType string) {
	live.Notify(live.ModuleInstances, si.TenantId, si.Id)
	envelope, err := mq.NewEventEnvelope(mq.SubjectServiceActivated, mq.SubjectServiceActivated, "service_instance_service", "", mq.ServiceEventPayload{
		ServiceInstanceId: si.Id,
		TenantId:          si.TenantId,
		ProductId:         si.ProductId,
		OrderId:           orderID,
		ChangeType:        changeType,
	})
	if err != nil {
		hlog.CtxWarnf(ctx, "build service.activated event failed: %v", err)
		return
	}
	if err := mq.PublishEnvelope(ctx, globals.MQClient, envelope); err != nil {
		hlog.CtxWarnf(ctx, "publish service.activated event failed: %v", err)
	}

	// 客户通知：开通/续费/变配完成。挂在这里与 webhook 同理——不依赖 MQ。
	notify_service.NotifyServiceChanged(ctx, si, orderNoOf(ctx, orderID), changeType)

	// 开放供货 API 的下游回调。挂在这里而不是 MQ 订阅端：MQ 可以是 Noop
	// （单机部署默认就没开），挂订阅端的话回调会在那些环境里静默失效。商业版功能，见 commercial_pro.go
	emitInstanceChanged(ctx, si, changeType, orderID)
}

// addBillingCycle 以 base 为起点叠加 periods 个计费周期。算法是 pkg/billingcycle.Add，和手动续费（repo.addCycle）、
// 续费预览、自动续费共用一个（#116 R11）：以前这里自己一张 switch，迁移来的按天付（daily）方案新购给一个月，
// 迁移写法 semiannually 也只给一个月。renewLocalFrom 往回推本地周期也走这里，和本地续费延期对得上。
func addBillingCycle(base time.Time, cycle string, periods int32) time.Time {
	return billingcycle.Add(base, cycle, int(periods))
}

// domainIDFromSpecs 从订单项的 specs 快照里取出下单时选定的资源域。
//
// 快照来自 jsonb，经过一次 JSON 往返后数字可能是 float64 也可能是 json.Number，
// 取决于反序列化路径，所以这里把几种情况都认一遍——只认其中一种的话，
// 换个调用路径就会静默取不到值，而「取不到」的表现恰好和「没选区域」一模一样，
// 极难发现。
func domainIDFromSpecs(specs any) int64 {
	m, ok := specs.(map[string]any)
	if !ok {
		return 0
	}
	switch v := m["_domain_id"].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return 0
		}
		return n
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0
		}
		return n
	}
	return 0
}

// NewInstanceNo 生成实例编号：INS + 雪花 ID（19 位以内十进制），全局唯一、可排序、
// 只含大写字母和数字，任何第三方当主机名/路径都不会拒。
func NewInstanceNo() string {
	return "INS" + strconv.FormatUint(snowflake.MustNextID(), 10)
}

// InstanceNoOf 传给开通插件的实例编号：优先 identifier（新实例是 INS 编号），
// 存量实例 identifier 是渠道侧 id 或为空，退回 Name（历史行为，别改坏老实例）。
func InstanceNoOf(si *entity.ServiceInstance) string {
	if id := string(si.Identifier); strings.HasPrefix(id, "INS") {
		return id
	}
	return si.Name
}

// orderCustomFields 取订单上记录的自定义字段。
//
// 统一放在 orders.extra.custom_fields；/zjmf 供货兼容层同时保留了一份原始的
// extra.zjmf.self_defined_field（按魔方的字段 id 索引），这里两处都认。
func orderCustomFields(ord *entity.Order) map[string]any {
	extra, ok := any(ord.Extra).(map[string]any)
	if !ok || len(extra) == 0 {
		return nil
	}
	if m, ok := extra["custom_fields"].(map[string]any); ok && len(m) > 0 {
		return m
	}
	if z, ok := extra["zjmf"].(map[string]any); ok {
		if m, ok := z["self_defined_field"].(map[string]any); ok && len(m) > 0 {
			return m
		}
	}
	return nil
}

// orderNoOf 通知文案里给客户看的订单号（查不到给空串，不阻断）。
func orderNoOf(ctx context.Context, orderID int64) string {
	if orderID <= 0 {
		return ""
	}
	if o := repo.NewOrderRepo().FindByID(ctx, orderID); o != nil {
		return o.OrderNo
	}
	return ""
}
