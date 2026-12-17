package product_service

import (
	"Printf/backend_template/biz/model/entity"

	"google.golang.org/protobuf/types/known/structpb"
)

// productExtraInfo 管理端出参里的 extra：目前只放「跟随上游」的状态
// （模式/加价规则/上次同步时间），上游价格快照不外露——列表一页几十个商品，
// 每个带几十条档位价没有意义。
func productExtraInfo(p *entity.Product) *structpb.Struct {
	fs := FollowStateOf(p)
	if fs == nil {
		return nil
	}
	st, err := structpb.NewStruct(map[string]any{followExtraKey: fs})
	if err != nil {
		return nil
	}
	return st
}
