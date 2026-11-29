package repo

import "Printf/backend_template/biz/model/entity"

type DemoFindListReq struct {
	Page  int32
	Limit int32
}

type DemoFindListResp struct {
	List  []entity.Demo
	Count int64
}
