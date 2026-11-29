// 手写实体（无 proto 源）：服务实例的主机运行态。
//
// 与 service_instances 一对一。计费主表只管「买了什么、何时到期、怎么计费」，
// 这张表管「机器长什么样」：渠道/接入点/外部 ID、IP、登录账号、系统、电源态、
// 开通进度。没有机器的商品（证书、进货转售）没有这一行。
//
// 密码只存密文（password_enc，与 access_secret 同一把 RealKycCipher），
// 解密只走管理端 GET /credentials（独立权限点 + 每次落操作日志）与用户端实例详情。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 开通进度（provision_status）取值。与计费 status 独立。
const (
	ProvisionStatusNone            = "none"             // 无远端资源（manual / 未启用渠道）
	ProvisionStatusQueued          = "queued"           // 已排队待开通
	ProvisionStatusProvisioning    = "provisioning"     // 渠道开通中
	ProvisionStatusActive          = "active"           // 远端就绪
	ProvisionStatusFailed          = "failed"           // 开通失败（可重试 / 手工激活）
	ProvisionStatusTerminating     = "terminating"      // 终止中
	ProvisionStatusTerminateFailed = "terminate_failed" // 终止失败待重试
)

// ServiceInstanceHost entity
type ServiceInstanceHost struct {
	// 服务实例 ID（主键，与 service_instances 一对一）
	ServiceInstanceId int64 `db:"service_instance_id" json:"service_instance_id" orm:"service_instance_id,pk"`
	// 渠道插件名（mofang / proxmox / …；manual=手工开通）
	Provisioner string `db:"provisioner" json:"provisioner" orm:"provisioner"`
	// 接入点 ID（实例级黏性），0=插件全局配置
	EndpointId int64 `db:"endpoint_id" json:"endpoint_id" orm:"endpoint_id"`
	// 渠道侧资源 ID
	ExternalId string `db:"external_id" json:"external_id" orm:"external_id"`
	// 主 IP
	MainIp string `db:"main_ip" json:"main_ip" orm:"main_ip"`
	// 其他 IPv4（jsonb 数组）
	ExtraIps types.ANY `db:"extra_ips" json:"extra_ips,omitempty" orm:"extra_ips"`
	// IPv6（jsonb 数组）
	Ipv6 types.ANY `db:"ipv6" json:"ipv6,omitempty" orm:"ipv6"`
	// 主机名
	Hostname string `db:"hostname" json:"hostname" orm:"hostname"`
	// 系统登录账号
	Username string `db:"username" json:"username" orm:"username"`
	// 密码密文（base64），空=未保存
	PasswordEnc string `db:"password_enc" json:"-" orm:"password_enc"`
	// 远程端口
	Port int `db:"port" json:"port" orm:"port"`
	// 系统名
	OsName string `db:"os_name" json:"os_name" orm:"os_name"`
	// 系统图标键
	OsIcon string `db:"os_icon" json:"os_icon" orm:"os_icon"`
	// 电源态（on/off/paused/rescue/operating/unknown）
	PowerStatus string `db:"power_status" json:"power_status" orm:"power_status"`
	// 开通进度
	ProvisionStatus string `db:"provision_status" json:"provision_status" orm:"provision_status"`
	// 最近一次开通/终止失败原因
	ProvisionError string `db:"provision_error" json:"provision_error" orm:"provision_error"`
	// 原厂面板地址
	PanelUrl string `db:"panel_url" json:"panel_url" orm:"panel_url"`
	// 最近同步时间
	LastSyncedAt types.ZeroNullJsonTime `db:"last_synced_at" json:"last_synced_at,omitempty" orm:"last_synced_at"`
	// 渠道专属信息（原样保存）
	Raw types.ANY `db:"raw" json:"raw,omitempty" orm:"raw"`
	// 创建时间
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	// 更新时间
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ServiceInstanceHost
func (*ServiceInstanceHost) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "service_instance_hosts",
		Schema:  "public",
		Comment: "服务实例主机运行态",
		Columns: []migrate.ColumnMeta{
			{Name: "service_instance_id", Type: "bigint", Comment: "服务实例ID", NotNull: true, IsPK: true},
			{Name: "provisioner", Type: "varchar(64)", Comment: "渠道插件名", NotNull: true, Default: "''"},
			{Name: "endpoint_id", Type: "bigint", Comment: "接入点ID", NotNull: true, Default: "0"},
			{Name: "external_id", Type: "varchar(255)", Comment: "渠道侧资源ID", NotNull: true, Default: "''"},
			{Name: "main_ip", Type: "varchar(64)", Comment: "主IP", NotNull: true, Default: "''"},
			{Name: "extra_ips", Type: "jsonb", Comment: "其他IPv4", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "ipv6", Type: "jsonb", Comment: "IPv6", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "hostname", Type: "varchar(255)", Comment: "主机名", NotNull: true, Default: "''"},
			{Name: "username", Type: "varchar(128)", Comment: "登录账号", NotNull: true, Default: "''"},
			{Name: "password_enc", Type: "text", Comment: "密码密文", NotNull: true, Default: "''"},
			{Name: "port", Type: "integer", Comment: "远程端口", NotNull: true, Default: "0"},
			{Name: "os_name", Type: "varchar(128)", Comment: "系统名", NotNull: true, Default: "''"},
			{Name: "os_icon", Type: "varchar(32)", Comment: "系统图标", NotNull: true, Default: "''"},
			{Name: "power_status", Type: "varchar(16)", Comment: "电源态", NotNull: true, Default: "'unknown'"},
			{Name: "provision_status", Type: "varchar(24)", Comment: "开通进度", NotNull: true, Default: "'none'"},
			{Name: "provision_error", Type: "text", Comment: "失败原因", NotNull: true, Default: "''"},
			{Name: "panel_url", Type: "text", Comment: "面板地址", NotNull: true, Default: "''"},
			{Name: "last_synced_at", Type: "timestamptz", Comment: "最近同步时间", NotNull: false},
			{Name: "raw", Type: "jsonb", Comment: "渠道专属信息", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_si_hosts_main_ip", Columns: []string{"main_ip"}, Method: "btree"},
			{Name: "idx_si_hosts_external_id", Columns: []string{"external_id"}, Method: "btree"},
			{Name: "idx_si_hosts_provision_status", Columns: []string{"provision_status"}, Method: "btree"},
			{Name: "idx_si_hosts_endpoint", Columns: []string{"endpoint_id"}, Method: "btree"},
		},
	}
}
