package plugin

import "context"

// 本文件是 provisioner 面向**管理端**的第四批可选能力：
//
//   - InstanceDescriber     拉取远端主机信息（IP/账号/系统/电源态），对应竞品的「拉取信息」
//   - ProvisionPoller       异步开通的进度查询（Provision 返回 provisioning 后由任务运行器轮询）
//   - CustomActionProvider  插件声明标准动词之外的自定义动作，前端按声明动态渲染
//   - PanelLinker           原厂面板直达地址（详情页「管理」按钮）
//
// 与前三批一样全部可选，未实现的渠道由调用方返回"不支持"。
// 设计目标：后续再接任何虚拟化系统，只需实现这里的接口，管理端页面零改动。

// 电源态（InstanceInfo.PowerStatus）取值。
// 与 ResourceStatus.Status 的 running/stopped 是同一件事的两个视角，
// 这里额外区分 rescue（救援中）与 operating（渠道任务执行中），前端按它决定按钮可用性。
const (
	PowerOn        = "on"
	PowerOff       = "off"
	PowerPaused    = "paused"
	PowerRescue    = "rescue"
	PowerOperating = "operating"
	PowerUnknown   = "unknown"
)

// InstanceInfo 远端主机的一份快照。
//
// Access 用 access.go 的规范键；渠道专属信息（PVE 的 node/vmid、魔方云的 taskid、
// DCIM 的 IPMI 地址…）放 Raw，平台原样保存、原样展示，不解释。
type InstanceInfo struct {
	PowerStatus string         `json:"power_status"`
	Access      map[string]any `json:"access,omitempty"`
	CPU         int            `json:"cpu,omitempty"`
	MemoryMB    int            `json:"memory_mb,omitempty"`
	DiskGB      int            `json:"disk_gb,omitempty"`
	OSName      string         `json:"os_name,omitempty"`
	Node        string         `json:"node,omitempty"`
	Raw         map[string]any `json:"raw,omitempty"`
	// UpstreamExpiry 转售类插件顺带读到的上游到期时间（没读到 / 不是转售为 nil，见 UpstreamExpiry）。
	// 平台记下来给后台实例列表的「上游到期」列用；不序列化、不给客户看。
	UpstreamExpiry *UpstreamExpiry `json:"-"`
	// SpecLimits 渠道报的实例配额（只认 SpecLimitKeys 里的键，如老财务配置项里的快照 / 备份数量）。
	// 平台在写主机信息时合进实例规格 specs（快照 / 备份限额就从那里读）；nil = 渠道没报，不动 specs。
	SpecLimits map[string]int `json:"-"`
}

// SpecLimitKeys 渠道可以经 InstanceInfo.SpecLimits 写进实例规格的配额键（其余忽略）。
// 流量额度 traffic_quota_gb 刻意不在里面：它一写就会触发本地的流量超额管控（告警 / 限速 / 停机）。
var SpecLimitKeys = map[string]bool{"snapshot_limit": true, "backup_limit": true}

// InstanceDescriber 拉取远端主机信息。
//
// 与 QueryStatus 的区别：那个只回状态和利用率（给用户端"远端状态"和对账用），
// 这个回主机的**身份信息**——IP、账号、系统、所在节点——是管理端「拉取信息」
// 按钮与开通后补齐 IP 的数据源。PVE 开通时 cloud-init 还没分到 IP，靠它补。
type InstanceDescriber interface {
	Describe(ctx context.Context, ref ResourceRef) (*InstanceInfo, error)
}

// ProvisionPoller 异步开通的进度查询。
//
// Provision 返回 Status=="provisioning" 且插件实现了本接口时，任务运行器按固定
// 间隔调用它直到 done 或超时；done 时的 info（可为 nil）用来补齐主机表。
// 没实现本接口的插件，"provisioning" 视同已完成（由后续 sync 兜底补信息）。
type ProvisionPoller interface {
	ProvisionProgress(ctx context.Context, ref ResourceRef) (done bool, info *InstanceInfo, err error)
}

// ActionScope 自定义动作对谁可见。
const (
	ActionScopeAdmin = "admin"
	ActionScopeUser  = "user"
	ActionScopeBoth  = "both"
)

// ActionSpec 一个插件自定义动作的声明。
//
// 这是竞品「每个模块自带一套操作区前端」的声明式替代：插件只描述动作长什么样，
// 参数表单由前端用现成的 ConfigField 渲染器生成，与商品参数、客户参数同一套组件。
type ActionSpec struct {
	Key     string        `json:"key"`               // 动作键，路径安全（字母数字下划线连字符）
	Label   string        `json:"label"`             // 按钮文字
	Group   string        `json:"group,omitempty"`   // 分组（同组按钮挨在一起）
	Danger  bool          `json:"danger,omitempty"`  // 危险动作，前端红色 + 二次确认
	Confirm string        `json:"confirm,omitempty"` // 二次确认文案，空=不确认
	Params  []ConfigField `json:"params,omitempty"`  // 参数表单，空=直接执行
	Scope   string        `json:"scope,omitempty"`   // admin / user / both，空=admin
	Enabled bool          `json:"enabled"`           // 当前实例状态下是否可用
	Hint    string        `json:"hint,omitempty"`    // 不可用时的提示
}

// ActionResult 自定义动作的执行结果。
//
// Message 直接展示给操作者；Data 是可选的结构化返回（如生成的临时密码、
// 一个可打开的 URL），Secret 为 true 时前端只展示一次、不缓存。
type ActionResult struct {
	Message string         `json:"message,omitempty"`
	Data    map[string]any `json:"data,omitempty"`
	Secret  bool           `json:"secret,omitempty"`
	OpenURL string         `json:"open_url,omitempty"` // 非空时前端新窗口打开
}

// CustomActionProvider 插件自定义动作。
//
// 标准动词（电源/重装/快照…）走各自的接口，这里只放渠道特有的东西：
// 魔方云的安全组/流量包、DCIM 的 IPMI 重置/一键 KVM、宝塔的打开面板。
// 三个以上插件都实现了同一个自定义动作时，应把它提升为标准接口。
type CustomActionProvider interface {
	// Actions 列出该实例当前可见的动作（含不可用的，用 Enabled/Hint 标明）。
	Actions(ctx context.Context, ref ResourceRef) ([]ActionSpec, error)
	// RunAction 执行动作；params 的键集与对应 ActionSpec.Params 一致。
	RunAction(ctx context.Context, ref ResourceRef, key string, params map[string]any) (*ActionResult, error)
}

// PanelLinker 原厂面板直达地址（详情页云主机 ID 旁的「管理」按钮）。
// 返回空串表示该实例没有可直达的页面。
type PanelLinker interface {
	PanelURL(ctx context.Context, ref ResourceRef) (string, error)
}
