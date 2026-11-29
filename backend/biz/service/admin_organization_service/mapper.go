package admin_organization_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin_organization"
)

const organizationTimeLayout = "2006-01-02 15:04:05"

// toOrganizationInfo 把实体映射成接口返回结构。
//
// 不能用 utils.Copy：与写入侧是同一个根因 —— 实体是 Id/Name/Code/FullName，
// DTO 是 OrganizationId/OrganizationName/OrganizationCode/OrganizationFullName，
// 按字段名配对全部对不上，泛型拷贝的结果是每一行所有字段都是零值
// （实测组织树渲染出来是一串空白节点）。兄弟接口 admin_role_service/list_role.go
// 早就是手写映射，这里对齐它。
func toOrganizationInfo(o *entity.Organization) *admin_organization.OrganizationInfo {
	if o == nil {
		return nil
	}
	info := &admin_organization.OrganizationInfo{
		OrganizationId:       o.Id,
		ParentId:             o.ParentId,
		OrganizationName:     o.Name,
		OrganizationFullName: string(o.FullName),
		OrganizationCode:     o.Code,
		OrganizationType:     string(o.OrganizationType),
		SortNumber:           int32(o.SortNumber),
		Comments:             string(o.Comments),
		Deleted:              o.Deleted,
		TenantId:             o.TenantId,
		CreateTime:           o.CreatedAt.ToTime().Format(organizationTimeLayout),
		UpdateTime:           o.UpdatedAt.ToTime().Format(organizationTimeLayout),
	}
	// leaderId 在 DTO 里是 optional：没有负责人时保持不下发，而不是下发一个 0
	if id := int64(o.LeaderId); id != 0 {
		info.LeaderId = &id
	}
	return info
}
