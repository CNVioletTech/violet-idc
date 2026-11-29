package demo_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/demo"
	"Printf/backend_template/biz/utils"
)

// SaveWrite 裸拷贝进 entity：Nickname 无列且未读 -> 该报；Bio 显式读了 -> 不该报
func SaveWrite(req *demo.SaveWriteReq) *entity.WriteTarget {
	e := utils.Copy[entity.WriteTarget](req)
	_ = req.Bio // 显式读取，Bio 安全
	return e
}

// UpdateWrite 走 CopyInto，目标类型靠 existing 变量推导，验证类型推导路径
func UpdateWrite(req *demo.SaveWriteReq) *entity.WriteTarget {
	existing := loadTarget()
	utils.CopyInto(existing, req)
	_ = req.GetBio() // req.GetBio() 也算显式读取
	return existing
}

func loadTarget() *entity.WriteTarget { return &entity.WriteTarget{} }

// SaveWriteViaHelper 把整个 req 交给同包 helper，helper 里读了字段 -> 递归跟进后不该报
func SaveWriteViaHelper(req *demo.SaveWriteReq) *entity.WriteTarget {
	e := utils.Copy[entity.WriteTarget](req)
	readAll(req)
	return e
}

func readAll(r *demo.SaveWriteReq) {
	_ = r.Nickname
	_ = r.Bio
}

// SaveWriteOpaque 把整个 req 交给追不进去的跨包函数 -> 保守跳过，一条都不该报
func SaveWriteOpaque(req *demo.SaveWriteReq) *entity.WriteTarget {
	e := utils.Copy[entity.WriteTarget](req)
	utils.Touch(req) // 跨包、非拷贝函数，无法判断里面读没读 -> opaque
	return e
}
