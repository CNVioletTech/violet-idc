package user_real_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/user_real"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserRealService) CreateDefaultReal(ctx context.Context, c *app.RequestContext, req *user_real.CreateDefaultRealReq) (*user_real.CommonResp, int) {
	var resp user_real.CommonResp

	// 归属只认令牌，req.UserId 仅用于核对（详见 resolveOwnerUserID）。
	// 不这样做的话，任意登录用户都能拿别人的 user_id 建实名记录
	userID, result := resolveOwnerUserID(ctx, c, req.UserId, "CreateDefaultReal")
	if result != code.Success {
		return &resp, result
	}

	// real 表在 r_user_id 上只有普通索引，没有唯一约束：不先查一次，
	// 重复调用会给同一个用户堆出多行默认记录，而 FindByUserID 只会取到其中一条
	if existing := s.realRepo.FindByUserID(ctx, userID); existing != nil {
		return &resp, code.Success
	}

	// 不再走 utils.Copy(req)：请求体里唯一的字段就是不再信任的 user_id，
	// 拷过来只会让人以为归属是请求方说了算
	entityData := &entity.Real{
		RUserId: userID,
		// r_kyc / r_name 都是 NOT NULL：默认记录先占位空值，等用户走 /real/apply 再补齐
		RKyc: []byte{},
	}

	if !s.realRepo.Create(ctx, entityData) {
		hlog.CtxErrorf(ctx, "create Real failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
