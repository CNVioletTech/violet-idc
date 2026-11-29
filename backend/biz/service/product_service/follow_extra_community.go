package product_service

import (
	"Printf/backend_template/biz/model/entity"

	"google.golang.org/protobuf/types/known/structpb"
)

// productExtraInfo 社区版没有上游对接（跟随上游定价），管理端出参不带 extra。商业版见 follow_extra_pro.go。
func productExtraInfo(*entity.Product) *structpb.Struct { return nil }
