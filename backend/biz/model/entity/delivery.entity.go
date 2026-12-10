// 手写实体（无 proto 源）：交付模块（接入点通讯状态 / 可用区设置 / 镜像 / 开通任务处理记录）。
//
// 全部是**新表**，不改任何已有表的列：
//   - 接入点的通讯状态单独一张表，而不是加在 provisioner_endpoints 上：那张表的 updated_at
//     是插件实例缓存的失效键（globals.ProvisionerPluginForEndpoint），每 5 分钟探测一次就去
//     碰它，会让触发器刷新 updated_at、缓存跟着整批失效。
//   - 可用区仍是 resource_domains 里 type=zone 的那一行，只把「去哪开通」「这里的规矩」放在
//     zone_settings（1:1，主键就是 resource_domains.id）。第三步的线路挂在可用区下，另建表。
//   - 镜像目录 os_images 与商品「同步该节点镜像」用的 cloud_images 互不相干：那张表按节点
//     整批替换，混在一起会被同步按钮清掉；客户端读镜像这一步也还是读 cloud_images。
//
// 回滚：这几张表没有被任何旧代码引用，换回旧版本二进制即可；要清掉数据见 docs/delivery_rollback.sql。
package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"
)

// 接入点通讯状态（provisioner_endpoint_health.status）。
const (
	EndpointHealthUnknown     = "unknown"     // 还没探测过
	EndpointHealthOK          = "ok"          // 正常
	EndpointHealthError       = "error"       // 失败（凭据错、上游报错…）
	EndpointHealthTimeout     = "timeout"     // 超时 / 连不上
	EndpointHealthUnsupported = "unsupported" // 该类型接入点不支持探测
)

// ProvisionerEndpointHealth 接入点通讯状态（1:1 provisioner_endpoints）。
type ProvisionerEndpointHealth struct {
	EndpointId          int64                  `db:"endpoint_id" json:"endpoint_id" orm:"endpoint_id,pk"`
	Status              string                 `db:"status" json:"status" orm:"status"`
	LatencyMs           int                    `db:"latency_ms" json:"latency_ms" orm:"latency_ms"`
	LastError           string                 `db:"last_error" json:"last_error" orm:"last_error"`
	ConsecutiveFailures int                    `db:"consecutive_failures" json:"consecutive_failures" orm:"consecutive_failures"`
	LastProbeAt         types.ZeroNullJsonTime `db:"last_probe_at" json:"last_probe_at,omitempty" orm:"last_probe_at"`
	LastSuccessAt       types.ZeroNullJsonTime `db:"last_success_at" json:"last_success_at,omitempty" orm:"last_success_at"`
	LastSource          string                 `db:"last_source" json:"last_source" orm:"last_source"`
	CreatedAt           types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt           types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProvisionerEndpointHealth
func (*ProvisionerEndpointHealth) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "provisioner_endpoint_health",
		Schema:  "public",
		Comment: "接入点通讯状态",
		Columns: []migrate.ColumnMeta{
			{Name: "endpoint_id", Type: "bigint", Comment: "接入点ID", NotNull: true, IsPK: true},
			{Name: "status", Type: "varchar(16)", Comment: "unknown/ok/error/timeout/unsupported", NotNull: true, Default: "'unknown'"},
			{Name: "latency_ms", Type: "integer", Comment: "最近一次耗时(毫秒)", NotNull: true, Default: "0"},
			{Name: "last_error", Type: "varchar(1000)", Comment: "最近一次错误", NotNull: true, Default: "''"},
			{Name: "consecutive_failures", Type: "integer", Comment: "连续失败次数", NotNull: true, Default: "0"},
			{Name: "last_probe_at", Type: "timestamptz", Comment: "最近一次探测时间", NotNull: false},
			{Name: "last_success_at", Type: "timestamptz", Comment: "最近一次成功时间", NotNull: false},
			{Name: "last_source", Type: "varchar(16)", Comment: "manual/schedule", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}

// 可用区前台状态（zone_settings.storefront_status）。
const (
	ZoneStorefrontVisible = "visible"  // 显示
	ZoneStorefrontSoldOut = "sold_out" // 售罄
	ZoneStorefrontHidden  = "hidden"   // 隐藏
)

// 合规覆盖取值（zone_settings.*_policy）。
const (
	ZonePolicyInherit = "inherit" // 跟随全局
	ZonePolicyOn      = "on"
	ZonePolicyOff     = "off"
)

// ZoneSetting 可用区设置（1:1 resource_domains，主键 zone_id = resource_domains.id）。
//
// 这一步里「去哪开通」（接入点 + 上游位置）只录入和展示，开通仍按商品的开通参数走。
type ZoneSetting struct {
	ZoneId     int64 `db:"zone_id" json:"zone_id" orm:"zone_id,pk"`
	EndpointId int64 `db:"endpoint_id" json:"endpoint_id" orm:"endpoint_id"`
	// UpstreamParams 上游位置：插件参数键 → 值，键名与该插件商品开通参数里标了
	// Placement=zone 的字段一致（魔方云 {"region":"1","node":"10"}、PVE {"node":"pve1"}）。
	// 第三步按键把它合并进开通参数；这一步只录入和展示。
	UpstreamParams map[string]string `db:"upstream_params" json:"upstream_params" orm:"upstream_params"`
	// UpstreamLabels 同样的键 → 选的时候看到的名称（快照，上游改名不影响这里）
	UpstreamLabels    map[string]string `db:"upstream_labels" json:"upstream_labels" orm:"upstream_labels"`
	Address           string            `db:"address" json:"address" orm:"address"`
	StorefrontStatus  string            `db:"storefront_status" json:"storefront_status" orm:"storefront_status"`
	MaxPurchaseYears  int               `db:"max_purchase_years" json:"max_purchase_years" orm:"max_purchase_years"`
	RealnamePolicy    string            `db:"realname_policy" json:"realname_policy" orm:"realname_policy"`
	IcpPolicy         string            `db:"icp_policy" json:"icp_policy" orm:"icp_policy"`
	IpWhitelistPolicy string            `db:"ip_whitelist_policy" json:"ip_whitelist_policy" orm:"ip_whitelist_policy"`
	CreatedAt         types.JsonTime    `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt         types.JsonTime    `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ZoneSetting
func (*ZoneSetting) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "zone_settings",
		Schema:  "public",
		Comment: "可用区设置",
		Columns: []migrate.ColumnMeta{
			{Name: "zone_id", Type: "bigint", Comment: "可用区ID(resource_domains.id)", NotNull: true, IsPK: true},
			{Name: "endpoint_id", Type: "bigint", Comment: "绑定接入点ID，0=未绑定", NotNull: true, Default: "0"},
			{Name: "upstream_params", Type: "jsonb", Comment: "上游位置：插件参数键→值", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "upstream_labels", Type: "jsonb", Comment: "上游位置：插件参数键→名称快照", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "address", Type: "varchar(255)", Comment: "机房地址", NotNull: true, Default: "''"},
			{Name: "storefront_status", Type: "varchar(16)", Comment: "前台状态 visible/sold_out/hidden", NotNull: true, Default: "'visible'"},
			{Name: "max_purchase_years", Type: "integer", Comment: "最长购买年限，0=不限", NotNull: true, Default: "0"},
			{Name: "realname_policy", Type: "varchar(8)", Comment: "强制实名 inherit/on/off", NotNull: true, Default: "'inherit'"},
			{Name: "icp_policy", Type: "varchar(8)", Comment: "需要备案 inherit/on/off", NotNull: true, Default: "'inherit'"},
			{Name: "ip_whitelist_policy", Type: "varchar(8)", Comment: "IP 白名单 inherit/on/off", NotNull: true, Default: "'inherit'"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_zone_settings_endpoint", Columns: []string{"endpoint_id"}, Method: "btree"},
		},
	}
}

// OsImageCategory 镜像的系统类别（Debian / Windows / Rocky…）。
type OsImageCategory struct {
	Id        int64          `db:"id" json:"id" orm:"id,auto,pk"`
	Name      string         `db:"name" json:"name" orm:"name"`
	OsType    string         `db:"os_type" json:"os_type" orm:"os_type"`
	Icon      string         `db:"icon" json:"icon" orm:"icon"`
	Sort      int            `db:"sort" json:"sort" orm:"sort"`
	Visible   bool           `db:"visible" json:"visible" orm:"visible"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for OsImageCategory
func (*OsImageCategory) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "os_image_categories",
		Schema:  "public",
		Comment: "镜像系统类别",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "name", Type: "varchar(64)", Comment: "类别名", NotNull: true},
			{Name: "os_type", Type: "varchar(16)", Comment: "linux/windows", NotNull: true, Default: "'linux'"},
			{Name: "icon", Type: "varchar(32)", Comment: "图标键(debian/ubuntu/windows…)", NotNull: true, Default: "''"},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "visible", Type: "boolean", Comment: "是否显示", NotNull: true, Default: "true"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_os_image_categories_name", Columns: []string{"name"}, Unique: true, Method: "btree"},
		},
	}
}

// OsImage 镜像版本（按接入点导入，或以后手工添加）。
type OsImage struct {
	Id              int64                  `db:"id" json:"id" orm:"id,auto,pk"`
	EndpointId      int64                  `db:"endpoint_id" json:"endpoint_id" orm:"endpoint_id"`
	PluginName      string                 `db:"plugin_name" json:"plugin_name" orm:"plugin_name"`
	UpstreamId      string                 `db:"upstream_id" json:"upstream_id" orm:"upstream_id"`
	UpstreamName    string                 `db:"upstream_name" json:"upstream_name" orm:"upstream_name"`
	UpstreamGroup   string                 `db:"upstream_group" json:"upstream_group" orm:"upstream_group"`
	Name            string                 `db:"name" json:"name" orm:"name"`
	CategoryId      int64                  `db:"category_id" json:"category_id" orm:"category_id"`
	OsType          string                 `db:"os_type" json:"os_type" orm:"os_type"`
	DefaultUsername string                 `db:"default_username" json:"default_username" orm:"default_username"`
	DefaultPort     int                    `db:"default_port" json:"default_port" orm:"default_port"`
	SystemDiskGb    int                    `db:"system_disk_gb" json:"system_disk_gb" orm:"system_disk_gb"`
	Sort            int                    `db:"sort" json:"sort" orm:"sort"`
	Visible         bool                   `db:"visible" json:"visible" orm:"visible"`
	ImportedAt      types.ZeroNullJsonTime `db:"imported_at" json:"imported_at,omitempty" orm:"imported_at"`
	CreatedAt       types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt       types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for OsImage
func (*OsImage) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "os_images",
		Schema:  "public",
		Comment: "镜像版本",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", IsPK: true, IsAuto: true},
			{Name: "endpoint_id", Type: "bigint", Comment: "来源接入点ID，0=手工", NotNull: true, Default: "0"},
			{Name: "plugin_name", Type: "varchar(64)", Comment: "来源插件", NotNull: true, Default: "''"},
			{Name: "upstream_id", Type: "varchar(128)", Comment: "上游镜像ID", NotNull: true, Default: "''"},
			{Name: "upstream_name", Type: "varchar(255)", Comment: "上游镜像名称快照", NotNull: true, Default: "''"},
			{Name: "upstream_group", Type: "varchar(128)", Comment: "上游分组名", NotNull: true, Default: "''"},
			{Name: "name", Type: "varchar(255)", Comment: "显示名", NotNull: true},
			{Name: "category_id", Type: "bigint", Comment: "系统类别ID", NotNull: true, Default: "0"},
			{Name: "os_type", Type: "varchar(16)", Comment: "linux/windows", NotNull: true, Default: "'linux'"},
			{Name: "default_username", Type: "varchar(64)", Comment: "默认登录账号", NotNull: true, Default: "''"},
			{Name: "default_port", Type: "integer", Comment: "默认登录端口", NotNull: true, Default: "0"},
			{Name: "system_disk_gb", Type: "integer", Comment: "默认系统盘(GB)", NotNull: true, Default: "0"},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "visible", Type: "boolean", Comment: "是否显示", NotNull: true, Default: "true"},
			{Name: "imported_at", Type: "timestamptz", Comment: "导入时间", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_os_images_upstream", Columns: []string{"endpoint_id", "upstream_id"}, Unique: true, Method: "btree", Where: "upstream_id <> ''"},
			{Name: "idx_os_images_category", Columns: []string{"category_id"}, Method: "btree"},
		},
	}
}

// OsImageZone 镜像对可用区的开放关系。
type OsImageZone struct {
	ImageId   int64          `db:"image_id" json:"image_id" orm:"image_id,pk"`
	ZoneId    int64          `db:"zone_id" json:"zone_id" orm:"zone_id,pk"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
}

// TableMeta returns the table metadata for OsImageZone
func (*OsImageZone) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "os_image_zones",
		Schema:  "public",
		Comment: "镜像开放的可用区",
		Columns: []migrate.ColumnMeta{
			{Name: "image_id", Type: "bigint", Comment: "镜像ID", NotNull: true, IsPK: true},
			{Name: "zone_id", Type: "bigint", Comment: "可用区ID", NotNull: true, IsPK: true},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_os_image_zones_zone", Columns: []string{"zone_id"}, Method: "btree"},
		},
	}
}

// ProvisionTaskReview 开通任务的人工处理记录（备注、关闭）。任务本身的状态仍在 provision_tasks，
// 「待人工」是按那张表推算的（重试用尽且没有关闭），这里只记人的动作，不碰执行路径。
type ProvisionTaskReview struct {
	TaskId      int64                  `db:"task_id" json:"task_id" orm:"task_id,pk"`
	Note        string                 `db:"note" json:"note" orm:"note"`
	NoteBy      int64                  `db:"note_by" json:"note_by" orm:"note_by"`
	NoteAt      types.ZeroNullJsonTime `db:"note_at" json:"note_at,omitempty" orm:"note_at"`
	ClosedAt    types.ZeroNullJsonTime `db:"closed_at" json:"closed_at,omitempty" orm:"closed_at"`
	ClosedBy    int64                  `db:"closed_by" json:"closed_by" orm:"closed_by"`
	CloseReason string                 `db:"close_reason" json:"close_reason" orm:"close_reason"`
	CreatedAt   types.JsonTime         `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt   types.JsonTime         `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

// TableMeta returns the table metadata for ProvisionTaskReview
func (*ProvisionTaskReview) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name:    "provision_task_reviews",
		Schema:  "public",
		Comment: "开通任务人工处理记录",
		Columns: []migrate.ColumnMeta{
			{Name: "task_id", Type: "bigint", Comment: "任务ID(provision_tasks.id)", NotNull: true, IsPK: true},
			{Name: "note", Type: "text", Comment: "备注", NotNull: true, Default: "''"},
			{Name: "note_by", Type: "bigint", Comment: "备注人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "note_at", Type: "timestamptz", Comment: "备注时间", NotNull: false},
			{Name: "closed_at", Type: "timestamptz", Comment: "关闭时间，空=未关闭", NotNull: false},
			{Name: "closed_by", Type: "bigint", Comment: "关闭人(管理员ID)", NotNull: true, Default: "0"},
			{Name: "close_reason", Type: "varchar(500)", Comment: "关闭原因", NotNull: true, Default: "''"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
	}
}
