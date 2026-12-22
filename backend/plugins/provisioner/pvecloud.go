package provisioner

// PVE Cloud（自家 pve-cloud 平台）provisioner。
//
// 对接对象：pve-cloud master 后端 `{base_url}/api/v1/...`，契约以其 handler/dto/domain 源码为准
// （docs/integration-api.md、docs/api-routes.md 只作参考）。
//
// 鉴权：长期 API Key，请求头 `X-API-Key: pvk_...`（admin 角色的 key 跨租户、可代客）。
// 响应：HTTP 状态码表示成败；JSON 信封 {code, message, data[, pagination]}，code 0 成功。
// 写请求带 `Idempotency-Key`（只在开通时用：同 key 同请求重放上次响应、不同请求 422）。
//
// external_id = pve-cloud 实例 id（UUID 字符串），入口处校验只含 [A-Za-z0-9-]。
//
// 动词映射：
//
//	Provision    POST /api/v1/instances（异步，返回 {instanceId, taskId}）→ Status=provisioning，
//	             ProvisionPoller 查 GET /api/v1/tasks/{taskId}
//	Suspend      POST /api/v1/integration/instances/{id}/suspend（断网→停机→billingState=suspended）
//	Unsuspend    POST /api/v1/integration/instances/{id}/unsuspend
//	Terminate    POST /api/v1/integration/instances/{id}/terminate {retentionDays}（保留期后真删；404/已终止视为成功）
//	ChangePlan   PUT  /api/v1/instances/{id} {cpu, memory(MB), disk(GB), bandwidth(Mbps)}
//	QueryStatus  GET  /api/v1/instances/{id}（计费三列 suspendedAt/terminatedAt 优先于 VM status）
//
// 其它能力见 pvecloud_vmextras.go / pvecloud_describe.go / pvecloud_customer.go / pvecloud_actions.go。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const pvecloudName = "pvecloud"

type pvecloudPlugin struct {
	// cfgOverride 接入点绑定配置（WithConfig 注入）；空则用全局插件配置
	cfgOverride map[string]string
}

func init() { plugin.Register(&pvecloudPlugin{}) }

// ProvisionRetrySafe 实现 plugin.RetrySafety（2.6.3.1 R2h）：开通先按实例编号在归属用户名下查同名实例（查不了直接报错），
// 命中就接着用、密码拿回或重设（R3-2，见 resumeExisting）；创建带 Idempotency-Key=smart-provision-<实例编号>，
// 同一个 key 上游只建一台。
func (*pvecloudPlugin) ProvisionRetrySafe() bool { return true }

// ChangePlanRetrySafe 实现 plugin.RetrySafety：变配 PUT /instances/{id}，CPU、内存、磁盘、带宽都是绝对值，再做一遍结果一样。
func (*pvecloudPlugin) ChangePlanRetrySafe() bool { return true }

// WithConfig 实现 plugin.Configurable：返回绑定接入点配置的独立副本。
func (*pvecloudPlugin) WithConfig(cfg map[string]string) plugin.Plugin {
	return &pvecloudPlugin{cfgOverride: cfg}
}

func (*pvecloudPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        pvecloudName,
		Type:        plugin.TypeProvisioner,
		Title:       "PVE Cloud",
		Version:     "1.0.0",
		Description: "对接自家 PVE Cloud 平台：支付成功后创建云主机，支持暂停/恢复/终止/变配/电源/重装/快照/备份/控制台/SSO 面板直达",
		ConfigSchema: []plugin.ConfigField{
			{Key: "base_url", Label: "接口地址", Type: plugin.FieldText, Required: true, Help: "PVE Cloud master 地址，如 https://pve.example.com（不含 /api/v1）"},
			{Key: "api_key", Label: "API Key", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "PVE Cloud 后台「API 密钥」创建的 pvk_ 开头长期密钥（admin 角色）"},
			{Key: "per_customer", Label: "按客户归属开通", Type: plugin.FieldSwitch, Default: "true",
				Help: "开启后每个本站租户在 PVE Cloud 对应一个用户（externalSource=smart，externalId=租户 ID），实例开在其名下，客户可从实例页免密进入 PVE Cloud 面板；关闭则统一开在下面指定的固定用户名下"},
			{Key: "default_user_id", Label: "固定归属用户 ID", Type: plugin.FieldText, Help: "关闭「按客户归属开通」时必填：PVE Cloud 里的用户 ID（UUID），所有实例都开在该用户名下"},
			{Key: "panel_url", Label: "客户面板地址", Type: plugin.FieldText, Help: "PVE Cloud 面板对外地址，留空用接口地址；免密登录会在其后拼 /sso?ticket="},
			{Key: "webhook_secret", Label: "事件回调密钥", Type: plugin.FieldPassword, Secret: true,
				Help: "PVE Cloud 后台「事件回调」里创建订阅（地址填 https://本站域名/pvecloud/webhook）时返回的 secret；留空不接收回调"},
			{Key: "rescue_image_id", Label: "救援镜像 ID", Type: plugin.FieldText, Help: "PVE Cloud 镜像库里用作救援系统的镜像 ID；留空则「救援」按钮报未配置"},
			{Key: "insecure_tls", Label: "忽略证书校验", Type: plugin.FieldSwitch, Default: "false", Help: "接口地址用自签证书时打开（HTTP 与控制台 WebSocket 都跳过校验）"},
			{Key: "spec_cpu_key", Label: "CPU 规格字段名", Type: plugin.FieldText, Default: "cpu", Help: "本地商品规格里表示 CPU 核数的键"},
			{Key: "spec_mem_key", Label: "内存规格字段名", Type: plugin.FieldText, Default: "memory_gb", Help: "本地规格里表示内存(GB)的键，转 MB 传给 PVE Cloud"},
			{Key: "spec_disk_key", Label: "系统盘规格字段名", Type: plugin.FieldText, Default: "system_disk", Help: "本地规格里表示系统盘(GB)的键"},
			{Key: "spec_bw_key", Label: "带宽规格字段名", Type: plugin.FieldText, Default: "bw", Help: "本地规格里表示带宽(Mbps)的键"},
		},
		// 商品级：区域 → 节点（级联）→ 网络 / IP 池 / 端口模式 / 保留期。
		// 镜像不在这里选：用「同步镜像」把 GET /images?type=template 入库，客户购买页选系统，
		// 客户选的 os 随 specs["os"] 提升进 Extra["os"]（vm_extras2.go provisionRequestOf）。
		ProductParamSchema: []plugin.ConfigField{
			{Key: "region", Label: "区域", Type: plugin.FieldSelect, Remote: true, Placement: plugin.PlacementZone, Help: "PVE Cloud 区域（regions）；只用于筛选节点"},
			{Key: "node", Label: "节点", Type: plugin.FieldSelect, Remote: true, DependsOn: []string{"region"}, Placement: plugin.PlacementZone, Help: "留空由 PVE Cloud 按负载自动调度"},
			{Key: "instance_type", Label: "实例类型", Type: plugin.FieldSelect, Default: "kvm", Options: []plugin.Option{{Value: "kvm", Label: "KVM 虚拟机"}, {Value: "lxc", Label: "LXC 容器"}}},
			{Key: "network_type", Label: "网络类型", Type: plugin.FieldSelect, Default: "vpc", Options: []plugin.Option{{Value: "vpc", Label: "VPC 私网 + NAT"}, {Value: "classic", Label: "经典网络（公网 IP 直通）"}}},
			{Key: "ip_pool", Label: "公网 IP 池", Type: plugin.FieldSelect, Remote: true, Placement: plugin.PlacementRoute, Help: "留空由 PVE Cloud 从任意可用池分配"},
			{Key: "remote_port_mode", Label: "远程端口模式", Type: plugin.FieldSelect, Default: "vm", Options: []plugin.Option{{Value: "vm", Label: "VM 内修改端口"}, {Value: "nat", Label: "NAT 端口映射（仅 VPC）"}}},
			{Key: "retention_days", Label: "终止后保留天数", Type: plugin.FieldNumber, Default: "7", Help: "退订后实例在 PVE Cloud 保留多少天可恢复，0=到期即清理"},
			{Key: "hostname_prefix", Label: "主机名前缀", Type: plugin.FieldText, Help: "主机名 = 前缀 + 实例编号（客户下单时填了主机名则用客户的）"},
		},
		CustomerParamSchema: []plugin.ConfigField{
			{Key: "hostname", Label: "主机名", Type: plugin.FieldText, Help: "留空按实例编号自动生成"},
			{Key: "password", Label: "系统密码", Type: plugin.FieldPassword, Help: "留空自动生成，开通后在实例详情查看"},
		},
	}
}

func (p *pvecloudPlugin) cfg() map[string]string {
	if p.cfgOverride != nil {
		return p.cfgOverride
	}
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(pvecloudName)
}

func (p *pvecloudPlugin) baseURL() (string, error) {
	base := strings.TrimRight(strings.TrimSpace(p.cfg()["base_url"]), "/")
	if base == "" {
		return "", errors.New("pvecloud: base_url 未配置")
	}
	return base, nil
}

func (p *pvecloudPlugin) insecureTLS() bool { return cfgBool(p.cfg()["insecure_tls"]) }

func cfgBool(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// pvExtIDRe external_id / 上游各种 id 只允许 URL 安全字符——它们会被拼进 API 路径。
var pvExtIDRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func pvecloudCheckID(id string) error {
	if !pvExtIDRe.MatchString(id) {
		return fmt.Errorf("pvecloud: 非法的资源标识 %q", id)
	}
	return nil
}

// ---- HTTP ----

// envelope pve-cloud 统一响应信封。
type pvEnvelope struct {
	Code       int           `json:"code"`
	Message    string        `json:"message"`
	Data       sonicRaw      `json:"data"` // 原样保留（类型定义在 proxmox.go）
	Pagination *pvPagination `json:"pagination"`
	raw        []byte        // 原始 body
}

type pvPagination struct {
	Page     int   `json:"page"`
	PageSize int   `json:"pageSize"`
	Total    int64 `json:"total"`
}

// do 发起请求：method/path 相对 base_url（path 以 /api/v1/... 起）。返回原始 body 与状态码。
func (p *pvecloudPlugin) do(ctx context.Context, method, path string, body any, idemKey string) ([]byte, int, error) {
	base, err := p.baseURL()
	if err != nil {
		return nil, 0, err
	}
	key := strings.TrimSpace(p.cfg()["api_key"])
	if key == "" {
		return nil, 0, errors.New("pvecloud: api_key 未配置")
	}
	var rdr io.Reader
	if body != nil {
		raw, _ := sonic.Marshal(body)
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/"+strings.TrimLeft(path, "/"), rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-API-Key", key)
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	// 传输层在拨号阶段拦内网地址；跳过证书校验是用户显式开启的
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: httpx.NoRedirect, Transport: netguard.PluginTransport()}
	if p.insecureTLS() {
		client.Transport = netguard.PluginTransportInsecure()
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("pvecloud %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := httpx.ReadLimited(resp.Body, httpx.DefaultMaxRespBytes)
	return data, resp.StatusCode, nil
}

// call 发请求并拆信封：非 2xx 或 code!=0 报错（错误里带上游原话，截 200 字）。
func (p *pvecloudPlugin) call(ctx context.Context, method, path string, body any, idemKey string) (*pvEnvelope, error) {
	data, status, err := p.do(ctx, method, path, body, idemKey)
	if err != nil {
		return nil, err
	}
	env := &pvEnvelope{raw: data}
	if len(data) > 0 {
		_ = sonic.Unmarshal(data, env)
	}
	if status < 200 || status >= 300 {
		return env, &pvError{Status: status, Code: env.Code, Message: env.Message, Body: truncate(data), Label: method + " " + pathLabel(path)}
	}
	if env.Code != 0 && len(data) > 0 && bytes.Contains(data, []byte(`"code"`)) {
		return env, &pvError{Status: status, Code: env.Code, Message: env.Message, Body: truncate(data), Label: method + " " + pathLabel(path)}
	}
	return env, nil
}

// pvError 上游返回的失败；错误文案约定与 mofang 一致：`pvecloud xxx failed: http %d %s`。
type pvError struct {
	Status  int
	Code    int
	Message string
	Body    string
	Label   string
}

func (e *pvError) Error() string {
	return fmt.Sprintf("pvecloud %s failed: http %d %s", e.Label, e.Status, e.Body)
}

// pvErrStatus 取错误里的 HTTP 状态码；不是上游错误返回 0。
func pvErrStatus(err error) int {
	var pe *pvError
	if errors.As(err, &pe) {
		return pe.Status
	}
	return 0
}

func pvErrMessage(err error) string {
	var pe *pvError
	if errors.As(err, &pe) {
		return pe.Message
	}
	return ""
}

// pathLabel 去掉 query，错误信息里只留路径。
func pathLabel(path string) string {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		return path[:i]
	}
	return path
}

// get 拆信封后把 data 解到 out。
func (p *pvecloudPlugin) get(ctx context.Context, path string, out any) error {
	env, err := p.call(ctx, http.MethodGet, path, nil, "")
	if err != nil {
		return err
	}
	if out != nil && len(env.Data) > 0 {
		if err := sonic.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("pvecloud %s: 响应解析失败: %s", pathLabel(path), truncate(env.raw))
		}
	}
	return nil
}

// post 简单写请求（不关心响应内容）。
func (p *pvecloudPlugin) post(ctx context.Context, path string, body any) error {
	_, err := p.call(ctx, http.MethodPost, path, body, "")
	return err
}

// postInto 写请求并把 data 解到 out。
func (p *pvecloudPlugin) postInto(ctx context.Context, method, path string, body any, idemKey string, out any) error {
	env, err := p.call(ctx, method, path, body, idemKey)
	if err != nil {
		return err
	}
	if out != nil && len(env.Data) > 0 {
		if err := sonic.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("pvecloud %s: 响应解析失败: %s", pathLabel(path), truncate(env.raw))
		}
	}
	return nil
}

// ---- 上游对象 ----

// pvInstance GET /instances/{id} 的实例对象（domain.Instance + InstanceDetail 补充字段）。
type pvInstance struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Status         string   `json:"status"`
	CPU            int      `json:"cpu"`
	Memory         int64    `json:"memory"` // MB
	Disk           int64    `json:"disk"`   // GB
	PrivateIP      string   `json:"privateIp"`
	PublicIP       string   `json:"publicIp"`
	Node           string   `json:"node"`
	NodeName       string   `json:"nodeName"`
	OSTemplate     string   `json:"osTemplate"`
	VpcID          string   `json:"vpcId"`
	Bandwidth      int      `json:"bandwidth"`
	TenantID       string   `json:"tenantId"`
	PveVMID        int      `json:"pveVmId"`
	Password       string   `json:"password"`
	NetworkType    string   `json:"networkType"`
	RemotePort     int      `json:"remotePort"`
	RemotePortMode string   `json:"remotePortMode"`
	NatRemotePort  int      `json:"natRemotePort"`
	RescueMode     bool     `json:"rescueMode"`
	SuspendedAt    *string  `json:"suspendedAt"`
	TerminatedAt   *string  `json:"terminatedAt"`
	PurgeAfter     *string  `json:"purgeAfter"`
	PublicIPs      []string `json:"publicIps"`
	OwnerName      string   `json:"ownerName"`
}

// billingState 与 pve-cloud domain.Instance.BillingState 同一口径：终止优先于欠费停机。
func (i *pvInstance) billingState() string {
	switch {
	case i.TerminatedAt != nil && *i.TerminatedAt != "":
		return "terminated"
	case i.SuspendedAt != nil && *i.SuspendedAt != "":
		return "suspended"
	}
	return "active"
}

// pvTask GET /tasks/{id}。
type pvTask struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Status   string `json:"status"` // pending/running/success/failed/cancelled
	Progress int    `json:"progress"`
	Message  string `json:"message"`
	Error    string `json:"error"`
}

// pvImage GET /images。
type pvImage struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"` // iso / template / lxc
	OSType   string `json:"osType"`
	OSFamily string `json:"osFamily"`
	Version  string `json:"version"`
}

func (img *pvImage) isWindows() bool {
	s := strings.ToLower(img.OSType + " " + img.OSFamily + " " + img.Name)
	return strings.Contains(s, "win")
}

// instance GET /api/v1/instances/{id}。
func (p *pvecloudPlugin) instance(ctx context.Context, extID string) (*pvInstance, error) {
	if err := pvecloudCheckID(extID); err != nil {
		return nil, err
	}
	var inst pvInstance
	if err := p.get(ctx, "/api/v1/instances/"+extID, &inst); err != nil {
		return nil, err
	}
	if inst.ID == "" {
		inst.ID = extID
	}
	return &inst, nil
}

// listImages GET /api/v1/images?type=...（type 空=全部）。
func (p *pvecloudPlugin) listImages(ctx context.Context, typ string) ([]pvImage, error) {
	q := url.Values{"pageSize": {"500"}, "page": {"1"}}
	if typ != "" {
		q.Set("type", typ)
	}
	var out []pvImage
	if err := p.get(ctx, "/api/v1/images?"+q.Encode(), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// imageByID 按 id 找镜像；找不到返回 nil（不报错）。
func (p *pvecloudPlugin) imageByID(ctx context.Context, id string) *pvImage {
	if id == "" {
		return nil
	}
	imgs, err := p.listImages(ctx, "")
	if err != nil {
		hlog.CtxWarnf(ctx, "pvecloud images: %v", err)
		return nil
	}
	for i := range imgs {
		if imgs[i].ID == id {
			return &imgs[i]
		}
	}
	return nil
}

// ---- 六动词 ----

// Provision POST /api/v1/instances。
//
// 幂等：先按 name=InstanceNo 在归属用户名下查（GET /users/{uid}/instances），命中接着用（resumeExisting）；
// 再带 Idempotency-Key=smart-provision-<InstanceNo> 创建。创建返回 422（同 key 不同请求，比如上次
// 成功了但本地没记下来、这次密码不同）时再查一遍名字兜底。
func (p *pvecloudPlugin) Provision(ctx context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	cfg := p.cfg()
	pp := req.Extra
	cpuKey := orDefault(cfg["spec_cpu_key"], "cpu")
	memKey := orDefault(cfg["spec_mem_key"], "memory_gb")
	cpu := specInt(req.Specs, cpuKey)
	if cpu <= 0 {
		cpu = extraInt(pp, cpuKey)
	}
	memGB := specInt(req.Specs, memKey)
	if memGB <= 0 {
		memGB = extraInt(pp, memKey)
	}
	if cpu <= 0 || memGB <= 0 {
		return nil, fmt.Errorf("pvecloud provision: 规格缺 %s/%s (cpu=%d mem=%d)", cpuKey, memKey, cpu, memGB)
	}
	osID := strings.TrimSpace(anyToStr(pp["os"]))
	if osID == "" {
		osID = strings.TrimSpace(anyToStr(req.Specs["os"]))
	}
	if osID == "" {
		return nil, errors.New("pvecloud provision: 未指定操作系统镜像(os)，请先在商品上「同步镜像」并让客户选择系统")
	}
	if err := pvecloudCheckID(osID); err != nil {
		return nil, err
	}

	// 归属用户：按客户 / 固定用户
	uid, err := p.ownerUserID(ctx, req.TenantID)
	if err != nil {
		return nil, err
	}

	// 幂等：已存在同名实例（上一次建出来了、结果没写回）接着用，不再创建；密码按 resumeExisting 拿回或重设
	if inst, err := p.findByName(ctx, uid, req.InstanceNo); err != nil {
		return nil, err
	} else if inst != nil {
		return p.resumeExisting(ctx, inst, req)
	}

	password := strings.TrimSpace(anyToStr(req.Specs["password"]))
	if password == "" {
		password = pvecloudPassword()
	}
	hostname := strings.TrimSpace(anyToStr(req.Specs["hostname"]))
	if hostname == "" {
		hostname = strings.TrimSpace(anyToStr(pp["hostname_prefix"])) + req.InstanceNo
	}
	instType := strings.ToLower(orDefault(anyToStr(pp["instance_type"]), "kvm"))
	if instType != "kvm" && instType != "lxc" {
		instType = "kvm"
	}
	networkType := strings.ToLower(orDefault(anyToStr(req.Specs["network_type"]), orDefault(anyToStr(pp["network_type"]), "vpc")))
	if networkType != "classic" {
		networkType = "vpc"
	}
	retention := 7
	if v, ok := pp["retention_days"]; ok && anyToStr(v) != "" {
		retention = extraInt(pp, "retention_days")
	}

	body := map[string]any{
		"name":           req.InstanceNo,
		"hostname":       hostname,
		"type":           instType,
		"cpu":            cpu,
		"memory":         memGB * 1024, // GB → MB
		"osTemplate":     osID,
		"password":       password,
		"userId":         uid,
		"networkType":    networkType,
		"remotePortMode": orDefault(strings.ToLower(anyToStr(pp["remote_port_mode"])), "vm"),
	}
	if v := specInt(req.Specs, orDefault(cfg["spec_disk_key"], "system_disk")); v > 0 {
		body["disk"] = v
	} else if v := extraInt(pp, "system_disk"); v > 0 {
		body["disk"] = v
	}
	if v := specInt(req.Specs, orDefault(cfg["spec_bw_key"], "bw")); v > 0 {
		body["bandwidth"] = v
	} else if v := extraInt(pp, "bw"); v > 0 {
		body["bandwidth"] = v
	}
	if v := specInt(req.Specs, "data_disk"); v > 0 {
		body["dataDisks"] = []int64{int64(v)}
	}
	if n := specInt(req.Specs, "ip_num"); n > 0 {
		body["ipMode"] = "count"
		body["ipCount"] = n
	}
	if pool := extraInt(pp, "ip_pool"); pool > 0 {
		body["ipPoolId"] = pool
		if _, ok := body["ipMode"]; !ok {
			body["ipMode"] = "count"
			body["ipCount"] = 1
		}
	}
	if node := strings.TrimSpace(anyToStr(pp["node"])); node != "" {
		if err := pvecloudCheckID(node); err != nil {
			return nil, err
		}
		body["node"] = node
	}

	var cr struct {
		InstanceID string `json:"instanceId"`
		TaskID     string `json:"taskId"`
	}
	err = p.postInto(ctx, http.MethodPost, "/api/v1/instances", body, "smart-provision-"+req.InstanceNo, &cr)
	if err != nil {
		if pvErrStatus(err) == http.StatusUnprocessableEntity {
			// 同 Idempotency-Key 不同请求：上次多半已经建出来了，按名字再找一次
			if inst, ferr := p.findByName(ctx, uid, req.InstanceNo); ferr == nil && inst != nil {
				return p.resumeExisting(ctx, inst, req)
			}
		}
		return nil, err
	}
	if cr.InstanceID == "" {
		return nil, errors.New("pvecloud create: 响应里没有 instanceId")
	}
	user, port := "root", 22
	var osName string
	if img := p.imageByID(ctx, osID); img != nil {
		osName = img.Name
		if img.isWindows() {
			user, port = "Administrator", 3389
		}
	}
	access := map[string]any{
		plugin.AccessUsername: user,
		plugin.AccessPassword: password,
		plugin.AccessPort:     port,
		plugin.AccessHostname: hostname,
		"taskid":              cr.TaskID,
		"retention_days":      retention,
		"instance_type":       instType,
		"network_type":        networkType,
		"os":                  osID,
	}
	if osName != "" {
		access[plugin.AccessOSName] = osName
	}
	return &plugin.ProvisionResult{ExternalID: cr.InstanceID, AccessInfo: access, Status: "provisioning"}, nil
}

// resumeExisting 开通重试找到了上一次建出来的同名实例（2.6.3.1 R3-2）：接着用，并保证客户拿到的密码就是机器上的。
//
// 以前直接返回能拿到的接入信息：上一次随机生成的密码只在那一次的内存里，上游列表又不一定回密码，客户拿到的是
// 没有密码的机器。现在按这个顺序：
//   - 客户下单时自己填了密码：上一次就是用它建的，原样返回；
//   - 上游详情回了这台的密码：用上游的；
//   - 都没有：重设一次密码（POST reset-password），返回新密码，状态改成「开通中」、任务号换成改密任务，
//     平台等改密任务做完才算开通完成（失败照常报错重试）；
//   - 还在创建中（改不了密）：报错，等下次重试。
func (p *pvecloudPlugin) resumeExisting(ctx context.Context, inst *pvInstance, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	if full, err := p.instance(ctx, inst.ID); err == nil && full != nil {
		inst = full // 详情比列表全（列表不一定带密码）
	}
	res := p.resultFromExisting(ctx, inst, req)
	if pw := strings.TrimSpace(anyToStr(req.Specs["password"])); pw != "" {
		res.AccessInfo[plugin.AccessPassword] = pw
		return res, nil
	}
	if pw := strings.TrimSpace(anyToStr(res.AccessInfo[plugin.AccessPassword])); pw != "" && strings.Trim(pw, "*") != "" {
		return res, nil
	}
	delete(res.AccessInfo, plugin.AccessPassword)
	if st := strings.ToLower(strings.TrimSpace(inst.Status)); st == "creating" || st == "" {
		return nil, fmt.Errorf("pvecloud provision: 上一次建的实例 %s 还在创建中，初始密码没拿回来，等创建完再重设密码（下次重试）", inst.ID)
	}
	if err := pvecloudCheckID(inst.ID); err != nil {
		return nil, err
	}
	password := pvecloudPassword()
	var r struct {
		TaskID string `json:"taskId"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/instances/"+inst.ID+"/reset-password", map[string]any{"password": password}, "", &r); err != nil {
		return nil, fmt.Errorf("pvecloud provision: 上一次建的实例 %s 的初始密码没拿回来，重设密码失败: %w", inst.ID, err)
	}
	res.AccessInfo[plugin.AccessPassword] = password
	res.Status = "provisioning"
	delete(res.AccessInfo, "taskid")
	if r.TaskID != "" {
		res.AccessInfo["taskid"] = r.TaskID
	}
	return res, nil
}

// resultFromExisting 幂等命中已有实例：回它的 id 与能拿到的接入信息。
func (p *pvecloudPlugin) resultFromExisting(ctx context.Context, inst *pvInstance, req plugin.ProvisionRequest) *plugin.ProvisionResult {
	access := map[string]any{}
	if info, err := p.describeInstance(ctx, inst); err == nil && info != nil {
		for k, v := range info.Access {
			access[k] = v
		}
	}
	if v, ok := req.Extra["retention_days"]; ok && anyToStr(v) != "" {
		access["retention_days"] = extraInt(req.Extra, "retention_days")
	}
	status := "provisioning"
	if inst.Status != "creating" && inst.Status != "" {
		status = "active"
	}
	return &plugin.ProvisionResult{ExternalID: inst.ID, AccessInfo: access, Status: status}
}

// findByName 在归属用户名下按名字找实例（GET /users/{uid}/instances 无分页、只回本租户）；
// 该接口不可用时退回分页遍历 GET /instances。已删除/删除中的不算。
func (p *pvecloudPlugin) findByName(ctx context.Context, uid, name string) (*pvInstance, error) {
	if name == "" {
		return nil, nil
	}
	match := func(items []pvInstance) *pvInstance {
		for i := range items {
			it := &items[i]
			if it.Name == name && it.Status != "deleted" && it.Status != "deleting" {
				return it
			}
		}
		return nil
	}
	if uid != "" {
		var items []pvInstance
		if err := p.get(ctx, "/api/v1/users/"+uid+"/instances", &items); err == nil {
			return match(items), nil
		} else {
			hlog.CtxWarnf(ctx, "pvecloud users/%s/instances: %v（退回全量列表）", uid, err)
		}
	}
	for page := 1; page <= 50; page++ {
		env, err := p.call(ctx, http.MethodGet, fmt.Sprintf("/api/v1/instances?page=%d&pageSize=100", page), nil, "")
		if err != nil {
			return nil, fmt.Errorf("pvecloud: 查重失败: %w", err)
		}
		var items []pvInstance
		_ = sonic.Unmarshal(env.Data, &items)
		if it := match(items); it != nil {
			return it, nil
		}
		if len(items) < 100 || env.Pagination == nil || int64(page*100) >= env.Pagination.Total {
			break
		}
	}
	return nil, nil
}

func (p *pvecloudPlugin) Suspend(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	return p.post(ctx, "/api/v1/integration/instances/"+ref.ExternalID+"/suspend", nil)
}

func (p *pvecloudPlugin) Unsuspend(ctx context.Context, ref plugin.ResourceRef) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	return p.post(ctx, "/api/v1/integration/instances/"+ref.ExternalID+"/unsuspend", nil)
}

// Terminate 进入保留期（retentionDays 取开通时记在主机行 raw 里的商品参数）。
// 幂等：404（已被清理）视为成功；上游自身对重复 terminate 返回同一结果。
func (p *pvecloudPlugin) Terminate(ctx context.Context, ref plugin.ResourceRef, reason string) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	var body map[string]any
	if days, ok := p.hostRawInt(ctx, ref.InstanceID, "retention_days"); ok {
		body = map[string]any{"retentionDays": days}
	}
	err := p.post(ctx, "/api/v1/integration/instances/"+ref.ExternalID+"/terminate", body)
	if err == nil {
		return nil
	}
	if st := pvErrStatus(err); st == http.StatusNotFound {
		return nil
	} else if st == http.StatusBadRequest {
		msg := strings.ToLower(pvErrMessage(err))
		if strings.Contains(msg, "not found") || strings.Contains(msg, "不存在") || strings.Contains(msg, "已终止") || strings.Contains(msg, "terminated") {
			return nil
		}
	}
	return err
}

// ChangePlan PUT /api/v1/instances/{id}：只发变化的键。
func (p *pvecloudPlugin) ChangePlan(ctx context.Context, ref plugin.ResourceRef, newSpecs map[string]any) error {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return err
	}
	cfg := p.cfg()
	body := map[string]any{}
	if cpu := specInt(newSpecs, orDefault(cfg["spec_cpu_key"], "cpu")); cpu > 0 {
		body["cpu"] = cpu
	}
	if memGB := specInt(newSpecs, orDefault(cfg["spec_mem_key"], "memory_gb")); memGB > 0 {
		body["memory"] = memGB * 1024
	}
	if disk := specInt(newSpecs, orDefault(cfg["spec_disk_key"], "system_disk")); disk > 0 {
		body["disk"] = disk
	}
	if bw := specInt(newSpecs, orDefault(cfg["spec_bw_key"], "bw")); bw > 0 {
		body["bandwidth"] = bw
	}
	if len(body) == 0 {
		return nil
	}
	_, err := p.call(ctx, http.MethodPut, "/api/v1/instances/"+ref.ExternalID, body, "")
	return err
}

// QueryStatus GET /instances/{id}；计费三列优先，其次 VM 状态。实时利用率走 GET /instances/{id}/status（失败忽略）。
func (p *pvecloudPlugin) QueryStatus(ctx context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	inst, err := p.instance(ctx, ref.ExternalID)
	if err != nil {
		if pvErrStatus(err) == http.StatusNotFound {
			return &plugin.ResourceStatus{Status: "terminated"}, nil
		}
		return nil, err
	}
	metrics := map[string]any{"billing_state": inst.billingState(), "vm_status": inst.Status}
	if rt := p.realtime(ctx, inst.ID); rt != nil {
		for k, v := range rt {
			metrics[k] = v
		}
	}
	return &plugin.ResourceStatus{Status: pvecloudStatus(inst), Metrics: metrics}, nil
}

// realtime GET /instances/{id}/status → PVE status/current 原样（cpu/mem/maxmem/netin/netout…）。
func (p *pvecloudPlugin) realtime(ctx context.Context, extID string) map[string]any {
	var obj map[string]any
	if err := p.get(ctx, "/api/v1/instances/"+extID+"/status", &obj); err != nil || len(obj) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, k := range []string{"cpu", "mem", "maxmem", "netin", "netout", "diskread", "diskwrite", "uptime", "qmpstatus"} {
		if v, ok := obj[k]; ok {
			out[k] = v
		}
	}
	if c := anyToFloat(obj["cpu"]); c > 0 {
		out["cpu_usage"] = c * 100 // PVE 给的是 0-1 占比
	}
	if mm := anyToFloat(obj["maxmem"]); mm > 0 {
		out["memory_usage"] = anyToFloat(obj["mem"]) / mm * 100
		out["memory_total"] = int64(mm / 1024 / 1024)
	}
	return out
}

// pvecloudStatus 上游状态 → 平台口径。
func pvecloudStatus(inst *pvInstance) string {
	switch inst.billingState() {
	case "terminated":
		return "terminated"
	case "suspended":
		return "suspended"
	}
	switch strings.ToLower(strings.TrimSpace(inst.Status)) {
	case "running":
		return "running"
	case "stopped":
		return "stopped"
	case "suspended", "paused":
		return "running" // VM 层暂停（qmp paused），计费视角仍是在用
	case "creating", "deleting":
		return "operating"
	case "deleted":
		return "terminated"
	case "error":
		return "error"
	case "":
		return "unknown"
	}
	return strings.ToLower(strings.TrimSpace(inst.Status))
}

// ---- 商品编辑页动态下拉 ----

// Options 实现 plugin.OptionSource：region / node（按 region 过滤）/ ip_pool。
// 错误不回显上游 body（会一路到浏览器）。
func (p *pvecloudPlugin) Options(ctx context.Context, field string, params map[string]string) ([]plugin.Option, error) {
	switch field {
	case "region":
		var items []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		}
		if err := p.getForOptions(ctx, "/api/v1/regions?page=1&pageSize=500", &items); err != nil {
			return nil, err
		}
		out := make([]plugin.Option, 0, len(items))
		for _, it := range items {
			out = append(out, plugin.Option{Value: strconv.FormatInt(it.ID, 10), Label: it.Name})
		}
		return out, nil
	case "node":
		var items []struct {
			ID         string `json:"id"`
			Name       string `json:"name"`
			RegionID   int64  `json:"regionId"`
			RegionName string `json:"regionName"`
			Status     string `json:"status"`
		}
		if err := p.getForOptions(ctx, "/api/v1/nodes?page=1&pageSize=500", &items); err != nil {
			return nil, err
		}
		region := strings.TrimSpace(params["region"])
		out := make([]plugin.Option, 0, len(items))
		for _, it := range items {
			if region != "" && region != "0" && strconv.FormatInt(it.RegionID, 10) != region {
				continue
			}
			label := it.Name
			if it.RegionName != "" {
				label = it.RegionName + " / " + label
			}
			if it.Status != "" && it.Status != "online" {
				label += "（" + it.Status + "）"
			}
			out = append(out, plugin.Option{Value: it.ID, Label: label})
		}
		return out, nil
	case "ip_pool":
		var items []struct {
			ID        int64  `json:"id"`
			Name      string `json:"name"`
			CIDR      string `json:"cidr"`
			Available int    `json:"available"`
		}
		if err := p.getForOptions(ctx, "/api/v1/ip-pools?type=public&page=1&pageSize=500", &items); err != nil {
			return nil, err
		}
		out := make([]plugin.Option, 0, len(items))
		for _, it := range items {
			label := it.Name
			if it.CIDR != "" {
				label += " " + it.CIDR
			}
			label += fmt.Sprintf("（可用 %d）", it.Available)
			out = append(out, plugin.Option{Value: strconv.FormatInt(it.ID, 10), Label: label})
		}
		return out, nil
	}
	return nil, fmt.Errorf("pvecloud: 不支持的选项字段 %q", field)
}

// getForOptions 下拉框专用：上游错误只进日志，回给前端"哪个接口、什么状态码"。
func (p *pvecloudPlugin) getForOptions(ctx context.Context, path string, out any) error {
	if err := p.get(ctx, path, out); err != nil {
		if st := pvErrStatus(err); st > 0 {
			hlog.CtxWarnf(ctx, "pvecloud %s: %v", pathLabel(path), err)
			return fmt.Errorf("pvecloud %s: 上游返回 http %d", pathLabel(path), st)
		}
		return err
	}
	return nil
}

// ---- 批量指标 ----

// BatchMetrics 实现 plugin.MetricsSource：分页拉全部实例，再按 50 台一批取 live-stats。
func (p *pvecloudPlugin) BatchMetrics(ctx context.Context) ([]plugin.InstanceMetrics, error) {
	var all []pvInstance
	for page := 1; page <= 100; page++ {
		env, err := p.call(ctx, http.MethodGet, fmt.Sprintf("/api/v1/instances?page=%d&pageSize=100", page), nil, "")
		if err != nil {
			return nil, err
		}
		var items []pvInstance
		_ = sonic.Unmarshal(env.Data, &items)
		all = append(all, items...)
		if len(items) < 100 || env.Pagination == nil || int64(page*100) >= env.Pagination.Total {
			break
		}
	}
	now := time.Now()
	type live struct {
		CPUUsage float64 `json:"cpuUsage"`
		MemUsage int64   `json:"memUsage"`
		MaxMem   int64   `json:"maxMem"`
		NetIn    int64   `json:"netIn"`
		NetOut   int64   `json:"netOut"`
	}
	stats := map[string]live{}
	for i := 0; i < len(all); i += 50 {
		end := i + 50
		if end > len(all) {
			end = len(all)
		}
		ids := make([]string, 0, end-i)
		for _, it := range all[i:end] {
			if it.ID != "" {
				ids = append(ids, it.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		var batch map[string]live
		if err := p.get(ctx, "/api/v1/instances/live-stats?ids="+url.QueryEscape(strings.Join(ids, ",")), &batch); err != nil {
			hlog.CtxWarnf(ctx, "pvecloud live-stats: %v", err)
			continue
		}
		for k, v := range batch {
			stats[k] = v
		}
	}
	out := make([]plugin.InstanceMetrics, 0, len(all))
	for _, it := range all {
		if it.ID == "" {
			continue
		}
		m := plugin.InstanceMetrics{
			ExternalID:  it.ID,
			MemTotalMB:  it.Memory,
			DiskGB:      it.Disk,
			Status:      pvecloudStatus(&it),
			CollectedAt: now,
		}
		if s, ok := stats[it.ID]; ok {
			m.CPUUsage = s.CPUUsage * 100 // PVE 0-1 占比
			if s.MaxMem > 0 {
				m.MemTotalMB = s.MaxMem / 1024 / 1024
				m.MemUsedMB = s.MemUsage / 1024 / 1024
				m.MemUsage = float64(s.MemUsage) / float64(s.MaxMem) * 100
			}
			m.BandwidthIn = float64(s.NetIn) * 8 / 1e6 // B/s → Mbps
			m.BandwidthOut = float64(s.NetOut) * 8 / 1e6
		}
		out = append(out, m)
	}
	return out, nil
}

// ---- 主机行 raw（taskid / retention_days 这类非规范键落在这里）----

// hostRaw 读本地主机行的 raw；没有数据库（单测）或没有行时返回 nil。
func (p *pvecloudPlugin) hostRaw(ctx context.Context, instanceID int64) map[string]any {
	if instanceID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var raw []byte
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(raw::text, '{}') FROM service_instance_hosts WHERE service_instance_id = $1`, instanceID).Scan(&raw); err != nil {
		return nil
	}
	var m map[string]any
	_ = sonic.Unmarshal(raw, &m)
	return m
}

func (p *pvecloudPlugin) hostRawString(ctx context.Context, instanceID int64, key string) string {
	return strings.TrimSpace(anyToStr(p.hostRaw(ctx, instanceID)[key]))
}

func (p *pvecloudPlugin) hostRawInt(ctx context.Context, instanceID int64, key string) (int, bool) {
	m := p.hostRaw(ctx, instanceID)
	v, ok := m[key]
	if !ok || anyToStr(v) == "" {
		return 0, false
	}
	return extraInt(m, key), true
}

// pvecloudPassword 16 位随机初始密码：大小写 + 数字 + 少量符号（Windows 复杂度也满足）。
func pvecloudPassword() string { return mofangPassword() }
