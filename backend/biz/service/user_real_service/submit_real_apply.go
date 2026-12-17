package user_real_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/user_real"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *UserRealService) SubmitRealApply(ctx context.Context, c *app.RequestContext, req *user_real.SubmitRealApplyReq) (*user_real.CommonResp, int) {
	var resp user_real.CommonResp

	// 归属只认令牌，req.UserId 仅用于核对（详见 resolveOwnerUserID）。
	// 之前直接拿请求体的 user_id 落库，等于让任何登录客户往别人名下写真实姓名和证件号
	userID, result := resolveOwnerUserID(ctx, c, req.UserId, "SubmitRealApply")
	if result != code.Success {
		return &resp, result
	}

	// 检查是否已有实名记录
	existing := s.realRepo.FindByUserID(ctx, userID)
	if existing != nil && existing.RStatus {
		resp.Code = 400
		resp.Msg = "已完成实名认证，无需重复提交"
		return &resp, code.RealAlreadyCertified
	}

	// 加密身份证号后存储
	if globals.RealKycCipher == nil {
		resp.Code = 500
		resp.Msg = "加密服务未初始化"
		return &resp, code.RealKycNotInitialized
	}
	encryptedKyc, err := globals.RealKycCipher.Encrypt([]byte(req.RKyc))
	if err != nil {
		resp.Code = 500
		resp.Msg = "加密失败"
		return &resp, code.RealKycEncryptFailed
	}

	if existing != nil {
		// 已有记录，更新
		existing.RName = req.RName
		existing.RKyc = encryptedKyc
		existing.RStatus = false
		if !s.realRepo.Update(ctx, existing) {
			resp.Code = 500
			resp.Msg = "提交失败"
			return &resp, code.RealSubmitFailed
		}
	} else {
		// 新建记录
		realEntity := &entity.Real{
			RUserId: userID,
			RName:   req.RName,
			RKyc:    encryptedKyc,
			RTimes:  0,
			RStatus: false,
		}
		if !s.realRepo.Create(ctx, realEntity) {
			resp.Code = 500
			resp.Msg = "提交失败"
			return &resp, code.RealSubmitFailed
		}
	}

	resp.Code = 0
	resp.Msg = "提交成功"
	return &resp, code.Success
}
