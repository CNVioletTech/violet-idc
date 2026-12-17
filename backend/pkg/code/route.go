package code

// Route 线路（后台改造第三步一期：线路 / 商品可售范围 / 下单记线路）错误码 73100-73199
const (
	RouteInvalidRequest = 73100 // 请求参数不对（原因接在文案后）

	// 线路管理 73101-73119
	RouteNotFound              = 73101 // 线路不存在
	RouteNameRequired          = 73102 // 请填写线路名称
	RouteCodeExists            = 73103 // 线路编码已被使用
	RouteZoneInvalid           = 73104 // 所属可用区不存在（要选可用区，不能选地域）
	RouteSaveFailed            = 73105 // 保存失败
	RouteBusinessLineInvalid   = 73106 // 适用业务线里有不存在的业务线
	RouteVisibilityInvalid     = 73107 // 可见范围只能是不限、仅会员、仅代理商
	RouteVisibilityUnsupported = 73108 // 这个可见范围不可用（2.6.3.0 起全部可用，留着码值不复用）
	RouteRetainDaysInvalid     = 73109 // 保留天数要在 1 到 365 天之间
	RouteUpstreamInvalid       = 73110 // 上游参数不对（原因接在文案后）
	RouteInUse                 = 73111 // 线路还有未终止的实例或被商品勾选，不能删除
	RouteStatusInvalid         = 73112 // 状态只能是启用、停用
	RouteZoneChangeConflict    = 73113 // 换了可用区后，勾选这条线路的商品不再满足开通位置限制（原因接在文案后）

	// 商品可售范围 73120-73129
	RouteProductNotFound   = 73120 // 商品不存在
	RouteScopeInvalid      = 73121 // 勾选的线路不满足这一期的开通位置限制（原因接在文案后）
	RouteScopeBusinessLine = 73122 // 线路不适用于这个商品的业务线（原因接在文案后）

	// 下单 / 购物车 73130-73139
	RouteRequired        = 73130 // 请选择线路
	RouteNotForProduct   = 73131 // 所选线路不在这个商品的可售范围内
	RouteUnavailable     = 73132 // 所选线路已停用
	RouteNewDisabled     = 73133 // 所选线路已停止新购
	RouteNotVisible      = 73134 // 所选线路不对你开放
	RouteZoneUnavailable = 73135 // 所选线路所在的可用区暂不能购买
	RouteDomainMismatch  = 73136 // 所选可用区和线路不一致
	RouteScopeBroken     = 73137 // 商品的可售范围和开通位置对不上，暂时不能下单

	// 续费 / 升级 73140-73149
	RouteRenewDisabled       = 73140 // 实例所在线路已停止续费
	RouteUpgradeDisabled     = 73141 // 实例所在线路已停止升级
	RouteKeyChangeNotAllowed = 73142 // 线路决定的配置不能在升级里修改

	// 迁移小工具 73150-73159（商业版）
	RouteToolNoLineSpec  = 73150 // 这个商品没有能生成线路的上游线路规格
	RouteToolStale       = 73151 // 预览之后数据变了，请重新预览
	RouteToolNothingToDo = 73152 // 没有要写入的内容
)
