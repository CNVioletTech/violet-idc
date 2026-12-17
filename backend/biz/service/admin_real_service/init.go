// Package admin_real_service 用户级「个人实名」的管理端审核（real 表，单数）。
//
// ⚠️ 保留但**已无界面入口**：2026-07 两套实名合并成一套后，管理端
// 「客户管理 → 用户实名审核」菜单已从 eleadmin 的 ADMIN_MENUS 移除，
// 现行实名审批一律走「租户实名审批」(/customer/real-name → realname_service)。
//
// 代码、路由与 real 表数据按老板要求原封保留，用于日后查历史提交记录。
// 完整背景与"为什么不能删"见 biz/service/user_real_service/init.go 的包注释。
package admin_real_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *AdminRealService
	once sync.Once
)

type AdminRealService struct {
	realRepo repo.RealRepo
	userRepo repo.UserRepo
}

func Get() *AdminRealService {
	once.Do(func() {
		svc = &AdminRealService{
			realRepo: repo.NewRealRepo(),
			userRepo: repo.NewUserRepo(),
		}
	})
	return svc
}
