package code

// Delivery 交付模块（接入点 / 地域与可用区 / 镜像 / 开通任务）错误码 72900-72999
const (
	DeliveryInvalidRequest = 72900 // 请求参数不对

	// 接入点 72910-72919
	EndpointNotFound            = 72910 // 接入点不存在
	EndpointProbeUnsupported    = 72911 // 该类型接入点不支持探测
	EndpointPluginInvalid       = 72912 // 插件不存在或不是开通插件
	EndpointLocationUnsupported = 72913 // 该类型接入点不支持拉取上游位置
	EndpointUpstreamFailed      = 72914 // 上游调用失败（原因接在文案后）
	EndpointImagesUnsupported   = 72915 // 该类型接入点不支持导入镜像
	EndpointSecretReentry       = 72916 // 改了接入点的非密钥配置，测试连接 / 保存都要重新填写密钥

	// 地域与可用区 72920-72939
	ZoneRealNameRequired  = 72920 // 所选可用区要求先完成实名认证
	ZoneNotFound          = 72921 // 可用区不存在
	RegionNotFound        = 72922 // 地域不存在
	ZoneNameRequired      = 72923 // 请填写名称
	ZoneCodeExists        = 72924 // 编码已被使用
	ZoneSaveFailed        = 72925 // 保存失败
	RegionHasZones        = 72926 // 地域下还有可用区
	ZoneInUse             = 72927 // 可用区还有在用实例或资源池
	ZoneStorefrontInvalid = 72928 // 前台状态只能是显示、售罄、隐藏
	ZonePolicyInvalid     = 72929 // 合规项只能是跟随全局、开、关
	ZoneEndpointInvalid   = 72930 // 绑定的接入点不存在
	ZoneUpstreamInvalid   = 72931 // 上游位置不完整
	ZoneYearsInvalid      = 72932 // 最长购买年限要在 0 到 10 之间
	SiteRealNameRequired  = 72933 // 本站要求先完成实名认证才能下单（全站开关，订单没选可用区）
	// 商品「实名要求」（商业版，见 zone_policy/product.go）：商品设了「必须实名」而客户还没通过
	ProductRealNameRequired = 72934
	// 商品实名要求只能是 inherit / on / off
	ProductRealNamePolicyInvalid = 72935

	// 镜像 72940-72959
	OsImageNotFound         = 72940 // 镜像不存在
	OsImageCategoryNotFound = 72941 // 系统类别不存在
	OsImageCategoryExists   = 72942 // 系统类别重名
	OsImageSaveFailed       = 72943 // 保存失败
	OsImageZoneInvalid      = 72944 // 开放的可用区不存在
	OsImageNoZoneBound      = 72945 // 没有可用区绑定这个接入点
	OsImageDiskInvalid      = 72946 // 默认系统盘要在 1 到 10240 GB 之间

	// 开通任务 72960-72979
	ProvisionTaskNotFound     = 72960 // 任务不存在
	ProvisionTaskNotRetryable = 72961 // 只有失败的任务能手动重试
	ProvisionTaskNotClosable  = 72962 // 只有待人工的任务能关闭
	ProvisionTaskReasonNeeded = 72963 // 请填写关闭原因
	ProvisionTaskSaveFailed   = 72964 // 保存失败
)
