package service_instance_service

// 主机运行态（service_instance_hosts）的存取。
//
// 这张表是实例详情「产品/主机」区块与列表 IP 搜索的数据源，也是生命周期动词
// 路由（resolveProvisioner）的第一优先来源。存量实例没有这一行时，
// 读取路径自动回退到 extra.{provisioner,endpoint_id,external_id,access}
// （见 hostOrLegacy），写入路径在开通/重装/同步时把它建出来。

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// HostView 主机信息的对外形态（不含密码明文/密文，只告诉前端有没有）。
type HostView struct {
	ServiceInstanceId int64          `json:"service_instance_id"`
	Provisioner       string         `json:"provisioner"`
	ProvisionerTitle  string         `json:"provisioner_title,omitempty"`
	EndpointId        int64          `json:"endpoint_id"`
	EndpointTitle     string         `json:"endpoint_title,omitempty"`
	ExternalId        string         `json:"external_id"`
	MainIp            string         `json:"main_ip"`
	ExtraIps          []string       `json:"extra_ips"`
	Ipv6              []string       `json:"ipv6"`
	Hostname          string         `json:"hostname"`
	Username          string         `json:"username"`
	HasPassword       bool           `json:"has_password"`
	Port              int            `json:"port"`
	OsName            string         `json:"os_name"`
	OsIcon            string         `json:"os_icon"`
	PowerStatus       string         `json:"power_status"`
	ProvisionStatus   string         `json:"provision_status"`
	ProvisionError    string         `json:"provision_error"`
	PanelUrl          string         `json:"panel_url"`
	LastSyncedAt      string         `json:"last_synced_at"`
	Raw               map[string]any `json:"raw"`
	Legacy            bool           `json:"legacy"` // true=由 extra 合成，尚无 host 行
}

// GetHost 读主机行；没有返回 nil。
func GetHost(ctx context.Context, siID int64) *entity.ServiceInstanceHost {
	if globals.DB == nil || globals.DB.Pool == nil || siID <= 0 {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM service_instance_hosts WHERE service_instance_id = $1`, siID)
	if err != nil {
		hlog.CtxWarnf(ctx, "host: query si=%d: %v", siID, err)
		return nil
	}
	h, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.ServiceInstanceHost])
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			hlog.CtxWarnf(ctx, "host: scan si=%d: %v", siID, err)
		}
		return nil
	}
	return &h
}

// hostOrLegacy 读主机行；没有时由 extra 合成一份只读视图（不落库）。
// 返回的第二个值表示是否为合成的。
func hostOrLegacy(ctx context.Context, si *entity.ServiceInstance) (*entity.ServiceInstanceHost, bool) {
	if si == nil {
		return nil, false
	}
	if h := GetHost(ctx, si.Id); h != nil {
		return h, false
	}
	h := &entity.ServiceInstanceHost{ServiceInstanceId: si.Id, PowerStatus: plugin.PowerUnknown,
		ProvisionStatus: entity.ProvisionStatusNone}
	m, _ := any(si.Extra).(map[string]any)
	if m == nil {
		// 存量实例没开通过远端：status 已是运行中就当 none，否则按 queued 展示
		return h, true
	}
	h.Provisioner, _ = m["provisioner"].(string)
	h.EndpointId = anyToInt64(m["endpoint_id"])
	h.ExternalId, _ = m["external_id"].(string)
	if h.ExternalId == "" && !strings.HasPrefix(string(si.Identifier), "INS") {
		h.ExternalId = string(si.Identifier)
	}
	if access, ok := m["access"].(map[string]any); ok {
		access = plugin.NormalizeAccess(access)
		h.MainIp = plugin.AccessString(access, plugin.AccessMainIP)
		h.Hostname = plugin.AccessString(access, plugin.AccessHostname)
		h.Username = plugin.AccessString(access, plugin.AccessUsername)
		h.Port = plugin.AccessInt(access, plugin.AccessPort)
		h.OsName = plugin.AccessString(access, plugin.AccessOSName)
		h.PanelUrl = plugin.AccessString(access, plugin.AccessPanelURL)
		if enc, _ := access[plugin.AccessPassword+"_enc"].(string); enc != "" {
			h.PasswordEnc = enc
		}
		h.ExtraIps = plugin.AccessStrings(access, plugin.AccessIPs)
		h.Ipv6 = plugin.AccessStrings(access, plugin.AccessIPv6)
		raw := map[string]any{}
		for k, v := range access {
			if isCanonicalOrEnc(k) {
				continue
			}
			raw[k] = v
		}
		h.Raw = raw
	}
	if h.ExternalId != "" {
		h.ProvisionStatus = entity.ProvisionStatusActive
	}
	if flag, _ := m["terminate_failed"].(bool); flag {
		h.ProvisionStatus = entity.ProvisionStatusTerminateFailed
		h.ProvisionError, _ = m["terminate_error"].(string)
	}
	return h, true
}

func isCanonicalOrEnc(k string) bool {
	switch k {
	case plugin.AccessMainIP, plugin.AccessIPs, plugin.AccessIPv6, plugin.AccessHostname, plugin.AccessUsername,
		plugin.AccessPassword, plugin.AccessPort, plugin.AccessOSName, plugin.AccessOSIcon, plugin.AccessPanelURL,
		plugin.AccessPassword + "_enc":
		return true
	}
	return false
}

// HostViewOf 组装对外视图，并补渠道/接入点的展示名。
func HostViewOf(ctx context.Context, si *entity.ServiceInstance) *HostView {
	h, legacy := hostOrLegacy(ctx, si)
	if h == nil {
		return nil
	}
	v := &HostView{
		ServiceInstanceId: h.ServiceInstanceId,
		Provisioner:       h.Provisioner,
		EndpointId:        h.EndpointId,
		ExternalId:        h.ExternalId,
		MainIp:            h.MainIp,
		ExtraIps:          anyToStrings(h.ExtraIps),
		Ipv6:              anyToStrings(h.Ipv6),
		Hostname:          h.Hostname,
		Username:          h.Username,
		HasPassword:       h.PasswordEnc != "",
		Port:              h.Port,
		OsName:            h.OsName,
		OsIcon:            h.OsIcon,
		PowerStatus:       h.PowerStatus,
		ProvisionStatus:   h.ProvisionStatus,
		ProvisionError:    h.ProvisionError,
		PanelUrl:          h.PanelUrl,
		LastSyncedAt:      formatTime(time.Time(h.LastSyncedAt)),
		Raw:               anyToMap(h.Raw),
		Legacy:            legacy,
	}
	if v.ExtraIps == nil {
		v.ExtraIps = []string{}
	}
	if v.Ipv6 == nil {
		v.Ipv6 = []string{}
	}
	if v.Raw == nil {
		v.Raw = map[string]any{}
	}
	if v.Provisioner == "" && si != nil {
		// 还没开通过：按商品当前配置展示将要走哪个渠道
		if name, _, endpointID := productProvisioner(ctx, si.ProductId); name != "" {
			v.Provisioner = name
			v.EndpointId = endpointID
		}
	}
	if v.Provisioner != "" {
		if p, ok := plugin.Get(v.Provisioner); ok {
			v.ProvisionerTitle = p.Manifest().Title
		}
	}
	if v.EndpointId > 0 && globals.DB != nil && globals.DB.Pool != nil {
		var title string
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT title FROM provisioner_endpoints WHERE id = $1`, v.EndpointId).Scan(&title)
		v.EndpointTitle = title
	}
	return v
}

// customerHostRawKeys 主机行 raw 里给客户看的键：渠道回报的规格（经典版控制台实例详情显示 raw.specs）、CPU / 内存 / 硬盘。
var customerHostRawKeys = []string{"specs", "cpu", "memory_mb", "disk_gb"}

// HostViewFor 按调用方身份给主机视图：管理端（WithAdminOps）全给；客户（GET /api/v1/service-instances/:id/host）看不到
// 上游原始数据和平台内部配置（#100 第 5 项）——
//   - raw 只留 customerHostRawKeys。raw 里其余的是渠道 / 上游原样回的数据（老财务的 host_data、V10 的主机详情、魔方云的节点……），
//     有上游价格、上游内部编号、上游备注，不该给客户；
//   - 开通用的接入点编号和名字（endpoint_id / endpoint_title）、渠道显示名（provisioner_title）清空；
//   - 开通失败时渠道的原话（provision_error，可能带上游地址）清空，开通状态 provision_status 照旧。
//
// IP、主机名、登录用户名、端口、系统、电源、面板地址、上游资源 ID、渠道插件名（开放接口实例 extra 里本来就有）照旧。
func HostViewFor(ctx context.Context, si *entity.ServiceInstance) *HostView {
	v := HostViewOf(ctx, si)
	if v == nil || IsAdminOps(ctx) {
		return v
	}
	// 面板地址：插件「原厂面板直达」算出来的是管理端地址（Proxmox = PVE 管理后台），拉取信息时会写进主机行，
	// 客户进不去还暴露服务商内部地址，不给客户；上游开通时给的、管理员手工填的照旧（2.6.1 #110 A9）。
	if v.PanelUrl != "" && isAdminPanelURL(ctx, si, v) {
		v.PanelUrl = ""
	}
	raw := map[string]any{}
	for _, k := range customerHostRawKeys {
		if val, ok := v.Raw[k]; ok {
			raw[k] = val
		}
	}
	v.Raw = raw
	v.EndpointId, v.EndpointTitle, v.ProvisionerTitle, v.ProvisionError = 0, "", "", ""
	return v
}

// isAdminPanelURL 主机行的 panel_url 是不是插件 PanelLinker（管理端「原厂面板直达」）给的那个地址。
//
// 只有实现了 PanelLinker 的插件才可能写出这种地址（目前只有 Proxmox，纯按配置拼，不发请求）。
// 插件实例取不到（插件停用、接入点删了）时没法比，按「是」处理——宁可客户少一个按钮，也不把管理后台地址给出去。
func isAdminPanelURL(ctx context.Context, si *entity.ServiceInstance, v *HostView) bool {
	if v == nil || v.Provisioner == "" {
		return false
	}
	base, ok := plugin.Get(v.Provisioner)
	if !ok {
		return false
	}
	if _, linker := base.(plugin.PanelLinker); !linker {
		return false
	}
	pp, enabled := globals.ProvisionerPluginForEndpoint(ctx, v.Provisioner, v.EndpointId)
	if !enabled {
		return true
	}
	pl, ok := pp.(plugin.PanelLinker)
	if !ok {
		return true
	}
	ref := plugin.ResourceRef{ExternalID: v.ExternalId}
	if si != nil {
		ref.InstanceID, ref.InstanceNo = si.Id, InstanceNoOf(si)
	}
	u, err := pl.PanelURL(ctx, ref)
	if err != nil {
		return true
	}
	return u != "" && strings.TrimSpace(u) == strings.TrimSpace(v.PanelUrl)
}

// productProvisioner 商品 → 资源类型 → provisioner_type 与商品选的接入点。
func productProvisioner(ctx context.Context, productID int64) (name string, provParams map[string]any, endpointID int64) {
	product := repo.NewProductRepo().FindByIDIncludingDeleted(ctx, productID) // 含已删除：实例的渠道不因商品被删而丢
	if product == nil {
		return "", nil, 0
	}
	if m, ok := any(product.ProvisionParams).(map[string]any); ok {
		provParams = m
		endpointID = anyToInt64(m["endpoint_id"])
	}
	if product.ResourceTypeId <= 0 {
		return "", provParams, endpointID
	}
	rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, product.ResourceTypeId)
	if rt == nil {
		return "", provParams, endpointID
	}
	return rt.ProvisionerType, provParams, endpointID
}

// hostPatch 一次对主机行的部分更新；nil 字段 = 不改。
type hostPatch struct {
	Provisioner     *string
	EndpointId      *int64
	ExternalId      *string
	MainIp          *string
	ExtraIps        []string
	Ipv6            []string
	Hostname        *string
	Username        *string
	Password        *string // 明文；空串=清除
	Port            *int
	OsName          *string
	OsIcon          *string
	PowerStatus     *string
	ProvisionStatus *string
	ProvisionError  *string
	PanelUrl        *string
	Raw             map[string]any // 与已有 raw 合并
	TouchSynced     bool
}

// upsertHost 建行或按 patch 部分更新。
func upsertHost(ctx context.Context, siID int64, p hostPatch) error {
	if globals.DB == nil || globals.DB.Pool == nil || siID <= 0 {
		return errors.New("db not ready")
	}
	// 先保证行存在（并发下 ON CONFLICT DO NOTHING 幂等）
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO service_instance_hosts (service_instance_id) VALUES ($1) ON CONFLICT (service_instance_id) DO NOTHING`, siID); err != nil {
		return err
	}
	sets := []string{"updated_at = NOW()"}
	args := []any{siID}
	add := func(col string, v any) {
		args = append(args, v)
		sets = append(sets, col+" = $"+itoa(len(args)))
	}
	if p.Provisioner != nil {
		add("provisioner", *p.Provisioner)
	}
	if p.EndpointId != nil {
		add("endpoint_id", *p.EndpointId)
	}
	if p.ExternalId != nil {
		add("external_id", *p.ExternalId)
	}
	if p.MainIp != nil {
		add("main_ip", strings.TrimSpace(*p.MainIp))
	}
	if p.ExtraIps != nil {
		b, _ := sonic.Marshal(p.ExtraIps)
		add("extra_ips", string(b))
	}
	if p.Ipv6 != nil {
		b, _ := sonic.Marshal(p.Ipv6)
		add("ipv6", string(b))
	}
	if p.Hostname != nil {
		add("hostname", strings.TrimSpace(*p.Hostname))
	}
	if p.Username != nil {
		add("username", strings.TrimSpace(*p.Username))
	}
	if p.Password != nil {
		if *p.Password == "" {
			add("password_enc", "")
		} else if enc := encryptSecret(ctx, *p.Password); enc != "" {
			add("password_enc", enc)
		}
	}
	if p.Port != nil {
		add("port", *p.Port)
	}
	if p.OsName != nil {
		add("os_name", *p.OsName)
	}
	if p.OsIcon != nil {
		add("os_icon", *p.OsIcon)
	}
	if p.PowerStatus != nil {
		add("power_status", *p.PowerStatus)
	}
	if p.ProvisionStatus != nil {
		add("provision_status", *p.ProvisionStatus)
	}
	if p.ProvisionError != nil {
		add("provision_error", truncateErr(*p.ProvisionError))
	}
	if p.PanelUrl != nil {
		add("panel_url", *p.PanelUrl)
	}
	if p.Raw != nil {
		b, _ := sonic.Marshal(p.Raw)
		args = append(args, string(b))
		sets = append(sets, "raw = COALESCE(raw,'{}'::jsonb) || $"+itoa(len(args))+"::jsonb")
	}
	if p.TouchSynced {
		sets = append(sets, "last_synced_at = NOW()")
	}
	_, err := globals.DB.Pool.Exec(ctx,
		`UPDATE service_instance_hosts SET `+strings.Join(sets, ", ")+` WHERE service_instance_id = $1`, args...)
	return err
}

// hostPatchFromAccess 把规范化 access 转成 patch（只带有值的键）。
// 密码：明文进 Password（由 upsertHost 加密）；已经是 _enc 密文的原样落 password_enc。
func hostPatchFromAccess(access map[string]any) hostPatch {
	access = plugin.NormalizeAccess(access)
	p := hostPatch{}
	if s := plugin.AccessString(access, plugin.AccessMainIP); s != "" {
		p.MainIp = &s
	}
	if v := plugin.AccessStrings(access, plugin.AccessIPs); len(v) > 0 {
		p.ExtraIps = v
	}
	if v := plugin.AccessStrings(access, plugin.AccessIPv6); len(v) > 0 {
		p.Ipv6 = v
	}
	if s := plugin.AccessString(access, plugin.AccessHostname); s != "" {
		p.Hostname = &s
	}
	if s := plugin.AccessString(access, plugin.AccessUsername); s != "" {
		p.Username = &s
	}
	if s, ok := access[plugin.AccessPassword].(string); ok && s != "" {
		p.Password = &s
	}
	if n := plugin.AccessInt(access, plugin.AccessPort); n > 0 {
		p.Port = &n
	}
	if s := plugin.AccessString(access, plugin.AccessOSName); s != "" {
		p.OsName = &s
		if icon := plugin.AccessString(access, plugin.AccessOSIcon); icon != "" {
			p.OsIcon = &icon
		} else if guess := guessOSIcon(s); guess != "" {
			p.OsIcon = &guess
		}
	} else if icon := plugin.AccessString(access, plugin.AccessOSIcon); icon != "" {
		p.OsIcon = &icon
	}
	if s := plugin.AccessString(access, plugin.AccessPanelURL); s != "" {
		p.PanelUrl = &s
	}
	raw := map[string]any{}
	for k, v := range access {
		if isCanonicalOrEnc(k) {
			continue
		}
		if isPasswordKey(k) {
			// 非规范键里的凭据（vnc_pass 之类）：加密后存 raw.<k>_enc，同 access_secret 口径
			if s, ok := v.(string); ok && s != "" {
				if enc := encryptSecret(context.Background(), s); enc != "" {
					raw[k+"_enc"] = enc
				}
			}
			continue
		}
		raw[k] = v
	}
	if len(raw) > 0 {
		p.Raw = raw
	}
	return p
}

// writeHostFromProvision 开通/重装成功后落主机行：渠道三元组 + access。
func writeHostFromProvision(ctx context.Context, si *entity.ServiceInstance, provisioner string, endpointID int64, res *plugin.ProvisionResult, provisionStatus string) {
	if si == nil || res == nil {
		return
	}
	p := hostPatchFromAccess(res.AccessInfo)
	p.Provisioner = &provisioner
	p.EndpointId = &endpointID
	ext := res.ExternalID
	p.ExternalId = &ext
	p.ProvisionStatus = &provisionStatus
	empty := ""
	p.ProvisionError = &empty
	if err := upsertHost(ctx, si.Id, p); err != nil {
		hlog.CtxWarnf(ctx, "host: write after provision si=%d: %v", si.Id, err)
	}
}

// applyInfoToHost 把 Describe/Poll 回的主机信息写进主机行。
func applyInfoToHost(ctx context.Context, siID int64, info *plugin.InstanceInfo) {
	if info == nil {
		return
	}
	p := hostPatchFromAccess(info.Access)
	if info.PowerStatus != "" {
		ps := info.PowerStatus
		p.PowerStatus = &ps
	}
	if info.OSName != "" && p.OsName == nil {
		os := info.OSName
		p.OsName = &os
		if guess := guessOSIcon(os); guess != "" {
			p.OsIcon = &guess
		}
	}
	if len(info.Raw) > 0 {
		if p.Raw == nil {
			p.Raw = map[string]any{}
		}
		for k, v := range info.Raw {
			p.Raw[k] = v
		}
	}
	if info.Node != "" {
		if p.Raw == nil {
			p.Raw = map[string]any{}
		}
		p.Raw["node"] = info.Node
	}
	if info.CPU > 0 || info.MemoryMB > 0 || info.DiskGB > 0 {
		if p.Raw == nil {
			p.Raw = map[string]any{}
		}
		if info.CPU > 0 {
			p.Raw["cpu"] = info.CPU
		}
		if info.MemoryMB > 0 {
			p.Raw["memory_mb"] = info.MemoryMB
		}
		if info.DiskGB > 0 {
			p.Raw["disk_gb"] = info.DiskGB
		}
	}
	p.TouchSynced = true
	if err := upsertHost(ctx, siID, p); err != nil {
		hlog.CtxWarnf(ctx, "host: apply info si=%d: %v", siID, err)
	}
	applySpecLimits(ctx, siID, info.SpecLimits)
}

// applySpecLimits 把渠道报的配额（快照 / 备份数量，见 plugin.SpecLimitKeys）合进实例规格 specs（2.6.1 #110 B1）。
//
// 只写白名单里的键，值没变就不写（不刷 updated_at）。快照 / 备份限额（specLimit）、客户端规格补全都从 specs 读。
// 渠道报的就是上游真实配额，所以以它为准，覆盖运营在 specs 里手填的同名键。
func applySpecLimits(ctx context.Context, siID int64, limits map[string]int) {
	if siID <= 0 || len(limits) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	patch := map[string]any{}
	for k, v := range limits {
		if plugin.SpecLimitKeys[k] && v >= 0 {
			patch[k] = v
		}
	}
	if len(patch) == 0 {
		return
	}
	raw, err := sonic.Marshal(patch)
	if err != nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		   SET specs = COALESCE(specs, '{}'::jsonb) || $2::jsonb, updated_at = NOW()
		 WHERE id = $1 AND deleted_at IS NULL AND NOT (COALESCE(specs, '{}'::jsonb) @> $2::jsonb)`, siID, string(raw)); err != nil {
		hlog.CtxWarnf(ctx, "host: apply spec limits si=%d: %v", siID, err)
	}
}

// SetHostProvision 更新主机行的开通进度与错误（billing_engine 的终止对账等外部调用用）。
func SetHostProvision(ctx context.Context, siID int64, status, errMsg string) {
	setHostProvision(ctx, siID, status, errMsg)
}

// setHostProvision 更新开通进度与错误。
func setHostProvision(ctx context.Context, siID int64, status, errMsg string) {
	p := hostPatch{ProvisionStatus: &status, ProvisionError: &errMsg}
	if err := upsertHost(ctx, siID, p); err != nil {
		hlog.CtxWarnf(ctx, "host: set provision status si=%d: %v", siID, err)
	}
}

// hostPassword 解密主机密码；解不开/未配置返回空串。
func hostPassword(h *entity.ServiceInstanceHost) string {
	if h == nil || h.PasswordEnc == "" || globals.RealKycCipher == nil {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(h.PasswordEnc)
	if err != nil {
		return ""
	}
	plain, err := globals.RealKycCipher.Decrypt(raw)
	if err != nil {
		return ""
	}
	return string(plain)
}

// encryptSecret 与 access_secret 同一口径加密；加密器未配置返回空串（调用方不落库）。
func encryptSecret(ctx context.Context, s string) string {
	if s == "" {
		return ""
	}
	if globals.RealKycCipher == nil {
		hlog.CtxWarnf(ctx, "host: 加密器未配置(APP_SECURITY_REAL_KYC_*)，密码不落库")
		return ""
	}
	enc, err := globals.RealKycCipher.Encrypt([]byte(s))
	if err != nil {
		hlog.CtxErrorf(ctx, "host: 密码加密失败: %v", err)
		return ""
	}
	return base64.StdEncoding.EncodeToString(enc)
}

// guessOSIcon 从系统名猜图标键（前端按键选图）。
func guessOSIcon(name string) string {
	n := strings.ToLower(name)
	for _, k := range []string{"debian", "ubuntu", "centos", "rocky", "alma", "fedora", "arch", "alpine", "opensuse", "freebsd", "windows"} {
		if strings.Contains(n, k) {
			return k
		}
	}
	if strings.Contains(n, "win") {
		return "windows"
	}
	if n != "" {
		return "linux"
	}
	return ""
}

func truncateErr(s string) string {
	const max = 2000
	if len(s) > max {
		return s[:max]
	}
	return s
}

func anyToStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, it := range t {
			if s, ok := it.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func anyToMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
