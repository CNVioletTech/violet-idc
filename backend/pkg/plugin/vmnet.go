package plugin

import (
	"context"
	"errors"
)

// 本文件是 provisioner 端用户自助能力的第三批：历史监控曲线、重装系统、
// 光驱（ISO）挂载、附加 IP 与 rDNS。与前两批（PowerOperator / SnapshotOperator …）
// 一样全部为可选接口，未实现的渠道由调用方返回"该渠道不支持此功能"。
//
// 拆成多个小接口而不是一个大接口是有意为之：PVE 能做 IP（cloud-init 写
// ipconfigN）但做不了 rDNS（反解在 IP 提供方那侧），合成一个接口会逼着
// 插件为做不到的动作写空实现，能力探测也就跟着失真了。

// MetricPoint 一个历史监控采样点。速率类字段单位 B/s，CPU 为 0-100 百分比。
type MetricPoint struct {
	Time      int64   `json:"time"` // Unix 秒
	CPU       float64 `json:"cpu"`
	MemUsed   int64   `json:"mem_used"`
	MemTotal  int64   `json:"mem_total"`
	DiskRead  float64 `json:"disk_read"`
	DiskWrite float64 `json:"disk_write"`
	NetIn     float64 `json:"net_in"`
	NetOut    float64 `json:"net_out"`
	// 以下是部分渠道才有的补充维度（没有的渠道保持零值，前端据此决定画不画）
	DiskReadIOPS  float64 `json:"disk_read_iops"`
	DiskWriteIOPS float64 `json:"disk_write_iops"`
	// 区间内的流量总量（字节），与 NetIn/NetOut（速率）不是一回事：
	// 魔方系渠道按小时/天给流量账单口径的数据，画柱状图用。
	HasTraffic  bool  `json:"has_traffic"`
	NetInBytes  int64 `json:"net_in_bytes"`
	NetOutBytes int64 `json:"net_out_bytes"`
}

// 历史监控的时间窗（与 PVE rrddata 的 timeframe 取值一致）。
const (
	TimeframeHour  = "hour"
	TimeframeDay   = "day"
	TimeframeWeek  = "week"
	TimeframeMonth = "month"
	TimeframeYear  = "year"
)

// MetricsHistorySource 历史监控曲线（RRD）。
// 与 MetricsSource 的区别：那个是"当前值"用于计费/列表，这个是画图用的时间序列。
type MetricsHistorySource interface {
	MetricsHistory(ctx context.Context, ref ResourceRef, timeframe string) ([]MetricPoint, error)
}

// OSImage 可用于重装的系统镜像。
type OSImage struct {
	ID   string `json:"id"`   // 渠道侧镜像标识（PVE=模板 vmid）
	Name string `json:"name"` // 展示名
	OS   string `json:"os"`   // 系统族，可空
}

// ErrReinstallNotStarted 重装前的检查没过，**还没有对原机器做任何事**。平台据此把实例恢复成运行中；
// 没包它的错误一律当成「可能已经动过机器」，实例挂着等人工核对。
// 插件返回时包一层写清原因：fmt.Errorf("%w：规格缺 CPU/内存", plugin.ErrReinstallNotStarted)。
var ErrReinstallNotStarted = errors.New("已取消重装，原机器没有任何改动")

// OSReinstaller 重装系统。
//
// 重装等于把系统盘整个换掉，**原有数据全部丢失**，调用方必须二次确认。
//
// imageID 单独传而不是塞进 req.Extra：各渠道装机镜像的参数名不一样
// （PVE 是 template、魔方云是 os），塞进 Extra 就得靠猜键名。
// req 复用 ProvisionRequest 是因为重装本质就是"按同一份规格重开一台"，
// 调用方把开通时那份请求原样传回来即可，插件不必再猜规格从哪来。
// 返回值与 Provision 一致，调用方据此回写外部资源标识与新的初始密码。
type OSReinstaller interface {
	ListOSImages(ctx context.Context) ([]OSImage, error)
	Reinstall(ctx context.Context, ref ResourceRef, imageID string, req ProvisionRequest) (*ProvisionResult, error)
}

// ErrReinstallUnsettled 重装可能已经在做，但还不知道结果：平台让实例继续停在「重装中」，
// 之后由对账任务问 ReinstallSettler。只有实现了 ReinstallSettler 的插件才能返回它。
var ErrReinstallUnsettled = errors.New("重装还没有结果")

// ReinstallSettler 可选：重装提交之后，再去问一次结果（转售渠道：上游自己也可能要十几分钟，中途还可能重启）。
//
// 装好了回结果；还没结果、或者这会儿问不到，回包着 ErrReinstallUnsettled 的错误；其它错误 = 失败。
type ReinstallSettler interface {
	ReinstallOutcome(ctx context.Context, ref ResourceRef) (*ProvisionResult, error)
}

// InstanceOSImageLister 可选：按实例所在节点/区域列出可重装镜像。
//
// OSReinstaller.ListOSImages 没有实例上下文，只能按插件/接入点级配置取镜像；
// 魔方云的镜像是按节点同步的，同一接入点下不同节点镜像不同，重装白名单必须按
// 实例所在节点取。实现了本接口的插件，平台在重装与镜像列表接口里优先调用它。
type InstanceOSImageLister interface {
	ListOSImagesFor(ctx context.Context, ref ResourceRef) ([]OSImage, error)
}

// ISOImage 一个可挂载的光盘镜像。
type ISOImage struct {
	ID        string `json:"id"`   // 渠道侧标识（PVE=volid，如 local:iso/debian.iso）
	Name      string `json:"name"` // 文件名
	SizeBytes int64  `json:"size_bytes"`
}

// ISOOperator 光驱挂载：装机、救援盘、驱动盘都靠它。
type ISOOperator interface {
	ListISOs(ctx context.Context) ([]ISOImage, error)
	// CurrentISO 返回当前挂载的镜像标识，未挂载返回空串
	CurrentISO(ctx context.Context, ref ResourceRef) (string, error)
	AttachISO(ctx context.Context, ref ResourceRef, isoID string) error
	DetachISO(ctx context.Context, ref ResourceRef) error
}

// IPAddress 实例的一个网络地址。
type IPAddress struct {
	IP      string `json:"ip"`
	Gateway string `json:"gateway"`
	Prefix  int    `json:"prefix"`  // 掩码位数，0=未知
	Primary bool   `json:"primary"` // 主 IP（不可解绑）
	RDNS    string `json:"rdns"`    // 反解域名，渠道不支持时为空
	MAC     string `json:"mac"`
}

// IPOperator 附加 IP 的绑定/解绑。主 IP 由开通流程分配，不走这里。
type IPOperator interface {
	ListIPs(ctx context.Context, ref ResourceRef) ([]IPAddress, error)
	AttachIP(ctx context.Context, ref ResourceRef, ip IPAddress) error
	DetachIP(ctx context.Context, ref ResourceRef, ip string) error
}

// RDNSOperator 反向解析设置。
//
// 单独成一个接口：反解记录在 IP 所属的网络提供方那侧，自建 PVE 通常没有权限改，
// 而上游转售/第三方面板往往有。能做 IP 不等于能做 rDNS。
type RDNSOperator interface {
	SetRDNS(ctx context.Context, ref ResourceRef, ip, name string) error
}
