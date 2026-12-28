// 实例进阶自助运维第三批（监控曲线/重装系统/ISO/附加 IP/rDNS）：
// 与 vm_extras.go 同样是薄封装——解析接入点绑定的 provisioner、能力探测、
// 限额校验，具体动作交给插件。
//
// 限额来自实例 specs（下单规格带入，运营可改）：
//
//	ip_limit 附加 IP 上限（默认 0，即默认不开放；显式设置后才允许绑 IP）
package service_instance_service

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/speckeys"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ---- 历史监控 ----

func VMMetricsHistory(ctx context.Context, si *entity.ServiceInstance, timeframe string) ([]plugin.MetricPoint, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	src, ok := pp.(plugin.MetricsHistorySource)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := src.MetricsHistory(ctx, ref, timeframe)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: metrics history si=%d: %v", si.Id, err)
		return nil, code.VMStatusFailed
	}
	return list, code.Success
}

// ---- 重装系统 ----

func ListVMOSImages(ctx context.Context, si *entity.ServiceInstance) ([]plugin.OSImage, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	if _, ok := pp.(plugin.OSReinstaller); !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := osImagesOf(ctx, pp, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list os images si=%d: %v", si.Id, err)
		return nil, code.VMStatusFailed
	}
	return list, code.Success
}

// osImagesOf 该实例可重装的镜像：实现了 InstanceOSImageLister 的按实例所在节点取，
// 否则退回插件/接入点级的 ListOSImages。重装白名单与镜像列表接口共用，口径一致。
func osImagesOf(ctx context.Context, pp plugin.ProvisionerPlugin, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	if l, ok := pp.(plugin.InstanceOSImageLister); ok {
		return l.ListOSImagesFor(ctx, ref)
	}
	if op, ok := pp.(plugin.OSReinstaller); ok {
		return op.ListOSImages(ctx)
	}
	return nil, errors.New("provisioner does not support reinstall")
}

// ReinstallVM 重装系统：**原有数据全部丢失**，调用方须已做二次确认。
//
// 重装按开通时那份规格重来一遍，所以这里重建 ProvisionRequest（商品开通参数 +
// 实例规格快照），只把镜像换成用户选的。成功后回写 extra：外部标识可能变
// （渠道重建资源），新的初始密码也在里面，一并返回给调用方一次性展示。
func ReinstallVM(ctx context.Context, si *entity.ServiceInstance, imageID string) (map[string]any, int) {
	job, ret := beginReinstall(ctx, si, imageID)
	if ret != code.Success {
		return nil, ret
	}
	return job.run(ctx)
}

// reinstallJob 一次已经受理的重装：镜像核对过、实例已经挂到「待开通」，还没去动渠道。
type reinstallJob struct {
	si      *entity.ServiceInstance
	op      plugin.OSReinstaller
	ref     plugin.ResourceRef
	imageID string
	images  []plugin.OSImage
}

// beginReinstall 重装的受理部分：查能力、核对镜像、抢占实例。返回成功之后**必须**接着 run，
// 否则实例会一直停在「待开通」，要等对账任务超时复位。
func beginReinstall(ctx context.Context, si *entity.ServiceInstance, imageID string) (*reinstallJob, int) {
	if imageID == "" {
		return nil, code.InvalidRequest
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	op, ok := pp.(plugin.OSReinstaller)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	// 转售渠道：上游那台不让重装（版本太旧、密钥权限不够、上游把它停了）就别受理。
	// 等受理了再失败，机器会锁在「重装失败」等人工，其实什么都没发生
	if src, ok := pp.(plugin.InstanceCapabilitySource); ok {
		if real, err := src.InstanceCapabilities(ctx, ref); err != nil || !real["reinstall"] {
			return nil, code.VMFeatureUnsupported
		}
	}

	// 镜像白名单：imageID 直接来自前端，会被插件拼进渠道 API 路径/参数
	// （PVE 是模板 vmid）。必须先用渠道自己的镜像列表做精确匹配，
	// 列举失败一律拒绝（fail-closed）。
	images, err := osImagesOf(ctx, pp, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list os images before reinstall si=%d: %v", si.Id, err)
		return nil, code.VMStatusFailed
	}
	if !imageAllowed(images, imageID) {
		hlog.CtxWarnf(ctx, "vmextras: reinstall rejected, image %q not in allow list si=%d", imageID, si.Id)
		return nil, code.VMImageNotAllowed
	}

	// 先把实例挂到「待开通」再动手。
	//
	// 重装 = 销毁 + 重建，中间那段时间机器是不存在的：不改状态的话，控制台上实例一直显示"运行中"，
	// 用户会在这段窗口里点开机/续费/变配，全打在一个已经没了的资源上。
	// 状态枚举里没有单独的"重装中"，Pending(待开通) 就是"渠道资源尚未就绪"
	// 这个语义本身，开通流程用的也是它。
	//
	// 只有「运行中」能进重装，而且这一步本身就是并发闸门：
	// 带 status = 1 条件的 UPDATE 是原子的 compare-and-set，两个并发重装请求
	// 只有一个能把行从 1 改到 0，另一个 RowsAffected=0 直接被挡回去。
	// 不加这个条件的话，两个请求会先后把 status 写成 0（都"成功"），
	// 然后各自去渠道销毁重建一次——第二次销毁的是第一次刚建好的机器。
	// 暂停/过期/退订中的实例（status 2/3/4）也在这里一并挡掉。
	//
	// 同时打上 reinstalling_at：进程在下面那段同步调用里被 kill / 容器被重启时，
	// 实例会永远停在 status=0，界面上是"待开通"、其实机器好好地跑着。
	// 这个时间戳是对账任务（ReconcileReinstall）唯一能识别这种残留的依据。
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE service_instances
		    SET status = $1,
		        extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
		                  'reinstalling_at', to_char(NOW(), 'YYYY-MM-DD HH24:MI:SS')),
		        updated_at = NOW()
		  WHERE id = $2 AND status = $3 AND deleted_at IS NULL`,
		repo.ServiceInstanceStatusPending, si.Id, repo.ServiceInstanceStatusActive)
	if err != nil {
		// 标不上就别开始：宁可这次重装不做，也不要在"显示运行中"的状态下销毁机器
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: mark reinstalling si=%d: %v", si.Id, err)
		return nil, code.VMStatusFailed
	}
	if tag.RowsAffected() == 0 {
		// 抢锁失败：另一个重装正在跑，或实例已被暂停/退订。
		// 原来这里没有判定，Exec 不报错就往下走 —— 等于并发重装完全不设防。
		hlog.CtxWarnf(ctx, "vmextras: reinstall rejected, instance not active si=%d", si.Id)
		return nil, code.VMNotRunnable
	}
	return &reinstallJob{si: si, op: op, ref: ref, imageID: imageID, images: images}, code.Success
}

func imageAllowed(images []plugin.OSImage, id string) bool {
	for _, img := range images {
		if img.ID == id {
			return true
		}
	}
	return false
}

// run 真正去渠道重装，并把结果写回实例（成功复位成运行中，失败留在待开通 + reinstall_failed）。
func (j *reinstallJob) run(ctx context.Context) (map[string]any, int) {
	si, imageID, images := j.si, j.imageID, j.images
	req := provisionRequestOf(ctx, si)
	res, err := j.op.Reinstall(ctx, j.ref, imageID, req)
	if errors.Is(err, plugin.ErrReinstallUnsettled) {
		// 可能还在装：继续停在「重装中」，对账任务会去问结果（settleReinstalls）
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: reinstall si=%d image=%s 还没有结果，留给对账任务跟进", si.Id, imageID)
		return nil, code.VMPowerFailed
	}
	if errors.Is(err, plugin.ErrReinstallNotStarted) {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: reinstall si=%d image=%s: %v", si.Id, imageID, err)
		markReinstallResult(ctx, si.Id,
			`UPDATE service_instances SET status = $3, extra = extra - 'reinstalling_at', updated_at = NOW()
			  WHERE id = $1 AND status = $2 AND deleted_at IS NULL`,
			"reinstall not started", repo.ServiceInstanceStatusPending, repo.ServiceInstanceStatusActive)
		return nil, code.VMPowerFailed
	}
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: reinstall si=%d image=%s: %v", si.Id, imageID, err)
		// 失败的形态有两种：渠道压根没动手（原机器还在），或者已经销毁但没建回来。
		// 插件的错误文案会区分，但状态位区分不了——所以**不把状态改回运行中**：
		// 后一种情况下写回 1 是在撒谎，界面显示"运行中"，用户会继续在一台
		// 不存在的机器上点开机/续费。保持 Pending + extra.reinstall_failed 标记，
		// 由对账任务（ReconcileReinstall）持续告警、人工核对后再定夺。
		//
		// status = 0 守卫：这条 UPDATE 与上面的 CAS 之间隔着一次外部调用，
		// 期间管理员可能已经把实例退订/暂停了，不能把它按回 Pending。
		markReinstallFailed(ctx, si.Id, err.Error())
		return nil, code.VMPowerFailed
	}
	hlog.CtxInfof(ctx, "vmextras: instance %d reinstalled with image %s, external_id=%s", si.Id, imageID, res.ExternalID)

	osName := ""
	for _, it := range images {
		if it.ID == imageID {
			osName = it.Name
			break
		}
	}
	return writeReinstalled(ctx, si, res, osName), code.Success
}

// writeReinstalled 重装成功后的回写，返回接入信息（含明文新密码，只在这里出现一次）。osName 可以为空。
func writeReinstalled(ctx context.Context, si *entity.ServiceInstance, res *plugin.ProvisionResult, osName string) map[string]any {
	// 回写：external_id 与接入信息（含新初始密码）。写失败不影响重装已成功的事实，
	// 但要吼一声——库里的外部标识会和渠道对不上。
	name, _, endpointID, _ := resolveProvisioner(ctx, si)
	res.AccessInfo = plugin.NormalizeAccess(res.AccessInfo)
	// 主机行：新的外部标识 / 初始密码 / 系统名一并更新
	writeHostFromProvision(ctx, si, name, endpointID, res, entity.ProvisionStatusActive)
	if osName != "" {
		icon := guessOSIcon(osName)
		_ = upsertHost(ctx, si.Id, hostPatch{OsName: &osName, OsIcon: &icon})
	}
	// 同 provisioner_apply：新的初始密码加密后才落库；
	// 明文只在本函数的返回值里出现一次，由 handler 一次性回给用户。
	extraRaw, _ := sonic.Marshal(map[string]any{
		"provisioner": name,
		"endpoint_id": endpointID,
		"external_id": res.ExternalID,
		"access":      protectAccessInfo(ctx, res.AccessInfo),
	})
	// extra 用 jsonb 合并而不是整列覆盖：extra 里还挂着别处写的键
	// （pending_specs、上一次的 reinstall_failed* 等），整列覆盖会连它们一起抹掉。
	// 这次成功了，顺手清掉重装中标记和上一次失败留下的痕迹，状态复位为运行中。
	//
	// 这条写不进去 = 机器已经重装好了、库里还停在"待开通"，用户点不了任何操作。
	// 所以它不能跟着请求 ctx 一起被取消（用户此刻很可能已经关掉页面），
	// 也不能一次失败就算了 —— 见 markReinstallResult 的重试。
	//
	// identifier 和开通回写同一个规矩：INS 编号不覆盖（新的渠道 id 在主机行和 extra.external_id 里），
	// 只有老实例（identifier 本来就是渠道 id）才跟着换。以前无条件覆盖，重装过的实例 INS 编号就没了，
	// 之后传给渠道的实例编号退回成实例名（#113）。
	markReinstallResult(ctx, si.Id,
		`UPDATE service_instances
		    SET identifier = CASE WHEN COALESCE(identifier, '') LIKE 'INS%' THEN identifier ELSE $2 END,
		        extra = (COALESCE(extra, '{}'::jsonb) || $4::jsonb)
		                - 'reinstalling_at' - 'reinstall_failed'
		                - 'reinstall_failed_at' - 'reinstall_failed_reason',
		        status = $5,
		        updated_at = NOW()
		  WHERE id = $1 AND status = $3 AND deleted_at IS NULL`,
		"reset status after reinstall", res.ExternalID,
		repo.ServiceInstanceStatusPending, string(extraRaw), repo.ServiceInstanceStatusActive)
	return res.AccessInfo
}

// markReinstallFailed 记下重装失败：状态留在「待开通」，打 reinstall_failed 等人工核对（对账任务会持续告警）。
func markReinstallFailed(ctx context.Context, siID int64, reason string) {
	markReinstallResult(ctx, siID,
		`UPDATE service_instances
		    SET extra = (COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
		                  'reinstall_failed', true,
		                  'reinstall_failed_at', to_char(NOW(), 'YYYY-MM-DD HH24:MI:SS'),
		                  'reinstall_failed_reason', $2::text))
		                - 'reinstalling_at',
		        updated_at = NOW()
		  WHERE id = $1 AND status = $3 AND deleted_at IS NULL`,
		"mark reinstall_failed", reason, repo.ServiceInstanceStatusPending)
}

// provisionRequestOf 按实例现状重建一份开通请求（商品开通参数 + 规格快照）。
// 与 applyProvisioner 里构造的那份保持一致，重装才不会开出一台规格不同的机器。
func provisionRequestOf(ctx context.Context, si *entity.ServiceInstance) plugin.ProvisionRequest {
	specs := map[string]any{}
	if m, ok := any(si.Specs).(map[string]any); ok {
		// 发给开通插件 / 上游的规格不带 _ 开头的内部键（_route_id / _domain_id / _addons…）：
		// 那是本站自己记账用的，HTTP 驱动、Smart 对 Smart 这类插件会把整份规格原样转出去
		specs = speckeys.Public(m)
	}
	provParams := map[string]any{}
	// 商品被删了实例照样在跑：转售的续费 / 变配 / 重装照样要上游商品 id 和规格对照，含已删除的商品
	if product := repo.NewProductRepo().FindByIDIncludingDeleted(ctx, si.ProductId); product != nil {
		if m, ok := any(product.ProvisionParams).(map[string]any); ok {
			for k, v := range m {
				provParams[k] = v
			}
		}
	}
	// 下单时填的自定义字段带给渠道：转售类插件会转发给上游，自研渠道可按需读取
	if extra, ok := any(si.Extra).(map[string]any); ok {
		if cf, ok := extra["custom_fields"].(map[string]any); ok && len(cf) > 0 {
			provParams["custom_fields"] = cf
		}
	}
	// 客户下单时选择的系统(os)随规格快照带入，覆盖/补充到开通参数
	// （镜像不写死在商品上，由客户在购买页从已同步镜像里选）
	if v, ok := specs["os"]; ok {
		if s, _ := v.(string); s != "" {
			provParams["os"] = s
		} else if v != nil {
			provParams["os"] = v
		}
	}
	// 跟随上游导入的商品：计价方案上记着这个本地周期对应的上游周期 id / 名，
	// 转售插件下单、续费要靠它把本地周期翻成上游周期（zjmf 的 duration_id）。
	// 没有这份信息时插件按时长自己去上游匹配。
	if id, name := upstreamCycleOf(ctx, si.ProductId, string(si.BillingCycle)); id != "" {
		provParams["upstream_cycle_id"] = id
		if name != "" {
			provParams["upstream_cycle_name"] = name
		}
	}
	return plugin.ProvisionRequest{
		TenantID:     si.TenantId,
		ProductID:    si.ProductId,
		InstanceNo:   InstanceNoOf(si),
		Specs:        specs,
		BillingCycle: string(si.BillingCycle),
		Extra:        provParams,
	}
}

// upstreamCycleOf 读商品在某本地周期下启用方案的 extra.upstream_cycle_id / upstream_cycle_name
// （writeFollowPricing 写的）。billing_cycle 为空的方案是隐式月付，与计价引擎同一口径。
func upstreamCycleOf(ctx context.Context, productID int64, cycle string) (id, name string) {
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return "", ""
	}
	cycle = strings.ToLower(strings.TrimSpace(cycle))
	if cycle == "" {
		cycle = "monthly"
	}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(extra->>'upstream_cycle_id',''), COALESCE(extra->>'upstream_cycle_name','')
		  FROM pricing_plans
		 WHERE product_id = $1 AND deleted_at IS NULL AND status = 1
		   AND LOWER(COALESCE(NULLIF(billing_cycle,''), 'monthly')) = $2
		   AND COALESCE(extra->>'upstream_cycle_id','') <> ''
		 ORDER BY priority DESC, id LIMIT 1`, productID, cycle).Scan(&id, &name)
	if err != nil {
		return "", ""
	}
	return id, name
}

// ---- ISO 光驱 ----

func ListVMISOs(ctx context.Context, si *entity.ServiceInstance) ([]plugin.ISOImage, string, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, "", ret
	}
	op, ok := pp.(plugin.ISOOperator)
	if !ok {
		return nil, "", code.VMFeatureUnsupported
	}
	list, err := op.ListISOs(ctx)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list isos si=%d: %v", si.Id, err)
		return nil, "", code.VMStatusFailed
	}
	current, err := op.CurrentISO(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: current iso si=%d: %v", si.Id, err)
	}
	return list, current, code.Success
}

func AttachVMISO(ctx context.Context, si *entity.ServiceInstance, isoID string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.ISOOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if isoID == "" {
		return code.InvalidRequest
	}
	// 只能挂清单里有的镜像：标识由前端传入，原样交给渠道会挂到别的卷上。清单读不出来按拒绝处理。
	list, err := op.ListISOs(ctx)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list isos for attach si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	if !slices.ContainsFunc(list, func(it plugin.ISOImage) bool { return it.ID == isoID }) {
		hlog.CtxWarnf(ctx, "vmextras: iso %q not in list, si=%d", isoID, si.Id)
		return code.VMImageNotAllowed
	}
	if err := op.AttachISO(ctx, ref, isoID); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: attach iso si=%d iso=%s: %v", si.Id, isoID, err)
		return code.VMPowerFailed
	}
	return code.Success
}

func DetachVMISO(ctx context.Context, si *entity.ServiceInstance) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.ISOOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if err := op.DetachISO(ctx, ref); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: detach iso si=%d: %v", si.Id, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// ---- 附加 IP / rDNS ----

func ListVMIPs(ctx context.Context, si *entity.ServiceInstance) ([]plugin.IPAddress, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	op, ok := pp.(plugin.IPOperator)
	if !ok {
		return nil, code.VMFeatureUnsupported
	}
	list, err := op.ListIPs(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list ips si=%d: %v", si.Id, err)
		return nil, code.VMStatusFailed
	}
	return list, code.Success
}

// AttachVMIP 绑定附加 IP。上限取实例 specs 的 ip_limit（默认 0 = 不开放），
// 主 IP 不计入配额——它是开通时就有的。
func AttachVMIP(ctx context.Context, si *entity.ServiceInstance, ip plugin.IPAddress) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.IPOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	// IP / 网关 / 掩码位数都会被插件拼进渠道 API（PVE 是 ipconfig 串），
	// 必须先做格式校验，否则可以注入任意配置片段。
	if ret := validateIPAddress(ip); ret != code.Success {
		return ret
	}
	limit := specLimit(si, "ip_limit", 0)
	if limit <= 0 {
		return code.VMFeatureUnsupported
	}
	// 归属校验：客户只能绑平台分配给这台实例的地址（主机信息里的附加 IP / IPv6，
	// 由管理端填写或开通时从上游带回）。不做这道的话，ip_limit > 0 的实例可以把
	// 任意地址写进自己的网络配置，抢占同网段里别的客户的 IP。
	// 管理端代操作不受限——分配本来就是管理员的职责。
	// fail-closed：没有主机记录等同于没有分配。
	if !IsAdminOps(ctx) {
		h := GetHost(ctx, si.Id)
		if h == nil || !ipAssigned(ip.IP, anyToStrings(h.ExtraIps), anyToStrings(h.Ipv6)) {
			hlog.CtxWarnf(ctx, "vmextras: attach ip si=%d ip=%s rejected: not assigned", si.Id, ip.IP)
			return code.VMIPNotAssigned
		}
	}
	// 配额校验 fail-closed：列举失败不能当作"还没绑过"直接放行。
	existing, err := op.ListIPs(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list ips for quota si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	extra := 0
	for _, e := range existing {
		if !e.Primary {
			extra++
		}
	}
	if extra >= limit {
		return code.VMIPLimit
	}
	if err := op.AttachIP(ctx, ref, ip); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: attach ip si=%d ip=%s: %v", si.Id, ip.IP, err)
		return code.VMPowerFailed
	}
	return code.Success
}

func DetachVMIP(ctx context.Context, si *entity.ServiceInstance, ip string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.IPOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if ip == "" {
		return code.InvalidRequest
	}
	// 主 IP 在这里就挡掉：交给插件报错的话，用户看到的是一句
	// 笼统的"操作执行失败"，不知道是自己点错了还是渠道挂了
	if net.ParseIP(ip) == nil {
		return code.VMInvalidIP
	}
	existing, err := op.ListIPs(ctx, ref)
	if err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxWarnf(ctx, "vmextras: list ips before detach si=%d: %v", si.Id, err)
		return code.VMStatusFailed
	}
	for _, e := range existing {
		if e.IP == ip && e.Primary {
			return code.VMPrimaryIPLocked
		}
	}
	if err := op.DetachIP(ctx, ref, ip); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: detach ip si=%d ip=%s: %v", si.Id, ip, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// validateIPAddress 校验附加 IP 的地址/网关/掩码位数。
// prefix 范围随地址族：IPv4 1-32，IPv6 1-128；0 表示未指定，交给渠道默认。
func validateIPAddress(ip plugin.IPAddress) int {
	parsed := net.ParseIP(ip.IP)
	if parsed == nil {
		return code.VMInvalidIP
	}
	if ip.Gateway != "" && net.ParseIP(ip.Gateway) == nil {
		return code.VMInvalidIP
	}
	if ip.Prefix != 0 {
		max := 128
		if parsed.To4() != nil {
			max = 32
		}
		if ip.Prefix < 1 || ip.Prefix > max {
			return code.VMInvalidIP
		}
	}
	return code.Success
}

// ipAssigned 判断 candidate 是否在分配清单里。按解析后的地址比较，
// 不受写法影响（IPv6 缩写、大小写、清单里带 /掩码位数）；清单里解析不了的项忽略。
func ipAssigned(candidate string, lists ...[]string) bool {
	want := net.ParseIP(strings.TrimSpace(candidate))
	if want == nil {
		return false
	}
	for _, list := range lists {
		for _, item := range list {
			item = strings.TrimSpace(item)
			if i := strings.IndexByte(item, '/'); i >= 0 {
				item = item[:i]
			}
			if got := net.ParseIP(item); got != nil && got.Equal(want) {
				return true
			}
		}
	}
	return false
}

// SetVMRDNS 设置反解。能做 IP 不等于能做 rDNS（自建 PVE 就改不了），
// 所以单独探测 RDNSOperator。
func SetVMRDNS(ctx context.Context, si *entity.ServiceInstance, ip, name string) int {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return ret
	}
	op, ok := pp.(plugin.RDNSOperator)
	if !ok {
		return code.VMFeatureUnsupported
	}
	if net.ParseIP(ip) == nil {
		return code.VMInvalidIP
	}
	if err := op.SetRDNS(ctx, ref, ip, name); err != nil {
		noteChannelErr(ctx, err)
		hlog.CtxErrorf(ctx, "vmextras: set rdns si=%d ip=%s: %v", si.Id, ip, err)
		return code.VMPowerFailed
	}
	return code.Success
}

// VMCapabilities 该实例的开通渠道支持哪些自助能力。
// 前端据此决定显示哪些页签——比"每个功能都点一次、失败了才知道不支持"友好得多。
func VMCapabilities(ctx context.Context, si *entity.ServiceInstance) map[string]bool {
	caps := map[string]bool{
		"power": false, "snapshot": false, "backup": false, "firewall": false,
		"console": false, "metrics_history": false, "reinstall": false,
		"iso": false, "ip": false, "rdns": false, "ssl": false,
		"power_hard": false, "reset_password": false, "set_password": false, "rescue": false,
		"backup_note": false, "traffic": false,
	}
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return caps
	}
	_, caps["power"] = pp.(plugin.PowerOperator)
	_, caps["snapshot"] = snapshotOperator(pp)
	_, caps["backup"] = backupOperator(pp)
	_, caps["firewall"] = pp.(plugin.FirewallOperator)
	_, caps["console"] = pp.(plugin.ConsoleProvider)
	if _, ok := pp.(plugin.WebConsoleProvider); ok {
		caps["console"] = true
	}
	_, caps["metrics_history"] = pp.(plugin.MetricsHistorySource)
	_, caps["reinstall"] = pp.(plugin.OSReinstaller)
	_, caps["iso"] = pp.(plugin.ISOOperator)
	_, caps["ip"] = pp.(plugin.IPOperator)
	_, caps["rdns"] = pp.(plugin.RDNSOperator)
	_, caps["ssl"] = pp.(plugin.SSLCertOperator)
	if hp, ok := pp.(plugin.HardPowerOperator); ok {
		caps["power_hard"] = hp.SupportsHardPower()
	}
	_, caps["reset_password"] = pp.(plugin.PasswordResetter)
	_, caps["set_password"] = pp.(plugin.PasswordSetter)
	_, caps["rescue"] = pp.(plugin.RescueOperator)
	_, caps["backup_note"] = pp.(plugin.BackupNoteCreator)
	caps["traffic"] = trafficCapable(ctx, si, pp)
	// 快照/备份/附加 IP 还受实例配额约束：配额为 0 等于没开放
	caps["snapshot"] = caps["snapshot"] && specLimit(si, "snapshot_limit", 3) > 0
	caps["backup"] = caps["backup"] && specLimit(si, "backup_limit", 3) > 0
	caps["backup_note"] = caps["backup_note"] && caps["backup"]
	caps["ip"] = caps["ip"] && specLimit(si, "ip_limit", 0) > 0
	// 转售渠道：再按上游那台机器的真实能力收一遍
	if src, ok := pp.(plugin.InstanceCapabilitySource); ok {
		real, err := src.InstanceCapabilities(ctx, ref)
		if err != nil {
			hlog.CtxWarnf(ctx, "vmextras: instance capabilities si=%d: %v", si.Id, err)
		}
		for k := range caps {
			caps[k] = caps[k] && real[k]
		}
	}
	return caps
}
