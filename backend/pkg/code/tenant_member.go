package code

// TenantMember 租户子账号错误码 68100-68199
const (
	TenantMemberForbidden    = 68101 // 子账号权限不足
	TenantMemberRoleInvalid  = 68102 // 非法角色
	TenantMemberExists       = 68103 // 该用户已属于某个租户
	TenantMemberNotFound     = 68104 // 成员不存在
	TenantMemberNotManager   = 68105 // 仅所有者/管理员可管理成员
	TenantMemberSelfForbid   = 68106 // 不能对自己执行该操作
	TenantMemberUserConflict = 68107 // 用户名已存在
)
