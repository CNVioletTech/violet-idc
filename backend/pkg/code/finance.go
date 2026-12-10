package code

// Finance 财务这一批（审批中心 / 对账）错误码 73000-73099
//
// 审批中心「通过」到最后一步时执行的是原来那段逻辑，失败时回的是原逻辑自己的错误码
// （例如退款审批失败 60841、提现冻结额不足 60642、开票缺快递信息…），不在这里重新定义。
const (
	ApprovalInvalidRequest    = 73000 // 请求参数不对
	ApprovalTypeUnknown       = 73001 // 审批类型不存在（或本版本没有这一类）
	ApprovalNotFound          = 73002 // 单据不存在
	ApprovalNotPending        = 73003 // 单据已经处理过了
	ApprovalRoleDenied        = 73004 // 你的角色不能审这一步
	ApprovalSameApprover      = 73005 // 同一个人不能审同一张单据的两步
	ApprovalPriorSteps        = 73006 // 已启用多步审核，请先在审批中心完成前面的步骤（原接口）
	ApprovalRejectUnsupported = 73007 // 这一类暂不支持驳回
	ApprovalReasonRequired    = 73008 // 请填写驳回原因
	ApprovalSaveFailed        = 73009 // 保存失败
	ApprovalFlowStepsInvalid  = 73010 // 审核步骤要在 1 到 3 步之间
	ApprovalFlowRoleInvalid   = 73011 // 所选角色不存在
	ApprovalFlowNameTooLong   = 73012 // 步骤名称不能超过 32 个字
	ApprovalFlowUnavailable   = 73013 // 本版本没有多步审核配置
	ApprovalBusy              = 73014 // 这张单据正在处理中（有人正在执行最后一步），请稍后刷新
	ApprovalStepChanged       = 73015 // 这张单据刚被别人审过，现在的步骤和你看到的不一样（data 带现在的真实步骤）
	ApprovalFlowSuperOnly     = 73016 // 只有超级管理员能修改审批流程

	// 对账 73050-73069
	ReconcileRunNotFound  = 73050 // 对账记录不存在
	ReconcileStartFailed  = 73051 // 发起对账失败
	ReconcileCheckInvalid = 73052 // 检查项不存在（1 到 5）
)
