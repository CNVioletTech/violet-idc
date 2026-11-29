package tenant_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/tenant"
)

// fillTenantInfo 回填 utils.Copy 拷不过去的租户字段。
//
// entity 的 Type 与 proto 的 TenantType 名字对不上，泛型拷贝静默丢弃：
// 实测库里 type=1（个人）而接口返回 tenant_type=0，管理端租户列表和
// 用户端账户页的「类型」列对每一行都是空的。
//
// contact_name / address / business_license / legal_person 在 tenants 表里
// 没有独立列，写入方（submit_real_name、admin_update_tenant）把它们塞进
// extra JSONB，但读取方一直没有取回来 —— 实名弹窗里「联系人」是必填项，
// 用户填完提交、刷新后账户页显示成 "-"，看上去像没保存成功。
// 这里从 extra 兜底取回，列里有值时以列为准。
// code 是真的既没有列也没有 extra 来源，仍然不编造。
func fillTenantInfo(info *tenant.TenantInfo, row *entity.Tenant) {
	if info == nil || row == nil {
		return
	}
	info.TenantType = int32(row.Type)

	// info.Extra 由 utils.Copy 从 row.Extra 拷过来，已是解析好的 Struct，
	// 不必再解一遍 JSON
	if info.ContactName == "" {
		info.ContactName = extraString(info, "contact_name")
	}
	if info.Address == "" {
		info.Address = extraString(info, "address")
	}
	if info.BusinessLicense == "" {
		info.BusinessLicense = extraString(info, "business_license")
	}
	if info.LegalPerson == "" {
		info.LegalPerson = extraString(info, "legal_person")
	}
}

// extraString 从 extra JSONB 里取一个字符串字段，取不到返回空串。
func extraString(info *tenant.TenantInfo, key string) string {
	if info.Extra == nil {
		return ""
	}
	v, ok := info.Extra.GetFields()[key]
	if !ok || v == nil {
		return ""
	}
	return v.GetStringValue()
}

func fillTenantInfos(infos []*tenant.TenantInfo, rows []entity.Tenant) {
	if len(infos) != len(rows) {
		return
	}
	for i, info := range infos {
		fillTenantInfo(info, &rows[i])
	}
}
