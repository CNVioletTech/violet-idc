package code

// CRM 客户关系（租户详情聚合 / 跟进记录 / 客户分组 / 模拟登录）错误码 71200-71299
const (
	CrmSuccess              = 71200 // 操作成功
	CrmTenantNotFound       = 71201 // 租户不存在
	CrmNoteContentRequired  = 71202 // 跟进内容不能为空
	CrmNoteNotFound         = 71203 // 跟进记录不存在
	CrmGroupNameRequired    = 71204 // 分组名称不能为空
	CrmGroupDuplicate       = 71205 // 分组名称已存在
	CrmGroupNotFound        = 71206 // 分组不存在
	CrmGroupInUse           = 71207 // 分组下仍有客户，不能删除
	CrmImpersonateForbidden = 71208 // 该账号当前不可登录（已禁用/锁定/注销）
	CrmImpersonateFailed    = 71209 // 签发登录凭证失败
	CrmAuditWriteFailed     = 71210 // 审计日志写入失败，操作已取消
	CrmSalesAdminNotFound   = 71211 // 销售归属的管理员不存在
)
