package admin_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminService
	once sync.Once
)

// login_records 的写入已统一收归 login_audit_service（管理端与客户端共用），
// 这里不再单独持有 LoginRecordRepo
type AdminService struct {
	adminRepo repo.AdminRepo
	userRepo  repo.UserRepo
	roleRepo  repo.RoleRepo
	menuRepo  repo.MenuRepo
	orgRepo   repo.OrganizationRepo
}

func Get() *AdminService {
	once.Do(func() {
		svc = &AdminService{
			adminRepo: repo.NewAdminRepo(),
			userRepo:  repo.NewUserRepo(),
			roleRepo:  repo.NewRoleRepo(),
			menuRepo:  repo.NewMenuRepo(),
			orgRepo:   repo.NewOrganizationRepo(),
		}
	})
	return svc
}
