package admin_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/hertz/admin_menu"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminService) GetAdminInfo(ctx context.Context, c *app.RequestContext) (*admin.AdminInfoResp, int) {
	adminID, ok := middleware.GetAdminIDFromContext(ctx, c)
	if !ok {
		return nil, code.Unauthorized
	}

	adminEntity := s.adminRepo.FindByID(ctx, adminID)
	if adminEntity == nil {
		return nil, code.AdminNotFound
	}

	// todo: 根据情况考虑是否支持多角色
	var role entity.Role
	roleID := int64(adminEntity.RoleId)
	if roleID > 0 {
		if roleResult := s.roleRepo.FindByID(ctx, roleID); roleResult != nil {
			role = *roleResult
		}
	}

	var orgName string
	orgID := int64(adminEntity.OrganizationId)
	if orgID > 0 {
		if org := s.orgRepo.FindByID(ctx, orgID); org != nil {
			orgName = org.Name
		}
	}

	lockedUntilTime := adminEntity.LockedUntil.ToTime()
	accountNonLocked := lockedUntilTime.IsZero() || lockedUntilTime.Before(time.Now())

	sex := string(adminEntity.Sex)

	return &admin.AdminInfoResp{
		UserId:                adminEntity.Id,
		Username:              adminEntity.Username,
		Nickname:              string(adminEntity.Nickname),
		Avatar:                string(adminEntity.Avatar),
		Email:                 string(adminEntity.Email),
		EmailVerified:         int32(adminEntity.EmailVerified),
		Phone:                 string(adminEntity.Phone),
		Sex:                   sex,
		SexName:               getSexName(sex),
		Birthday:              string(adminEntity.Birthday),
		IdCard:                string(adminEntity.IdCard),
		Introduction:          string(adminEntity.Introduction),
		OrganizationId:        int64(adminEntity.OrganizationId),
		OrganizationName:      orgName,
		TenantId:              adminEntity.TenantId,
		Status:                int32(adminEntity.Status),
		Deleted:               adminEntity.Deleted,
		Enabled:               adminEntity.Status == 1,
		AccountNonExpired:     true,
		AccountNonLocked:      accountNonLocked,
		CredentialsNonExpired: true,
		CreateTime:            adminEntity.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
		UpdateTime:            adminEntity.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
		Roles:                 convertToRoleInfos([]entity.Role{role}),
		Authorities:           utils.ArrCopyPtr[admin_menu.MenuInfo](role.Menu),
		TotpEnabled:           adminEntity.TotpEnabled,
	}, code.Success
}

func getSexName(sex string) string {
	switch sex {
	case "1":
		return "男"
	case "2":
		return "女"
	default:
		return "未知"
	}
}

func boolToInt32(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func convertToRoleInfos(roles []entity.Role) []*admin_role.RoleInfo {
	result := make([]*admin_role.RoleInfo, 0, len(roles))
	for _, role := range roles {
		result = append(result, &admin_role.RoleInfo{
			RoleId:     role.Id,
			RoleCode:   role.Code,
			RoleName:   role.Name,
			Comments:   string(role.Comments),
			TenantId:   role.TenantId,
			CreateTime: role.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
			UpdateTime: role.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
		})
	}
	return result
}
