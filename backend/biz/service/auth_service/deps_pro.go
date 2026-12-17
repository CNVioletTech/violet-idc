package auth_service

// 注册时的商业版联动：风控（注册前置检查、设备/IP 关联）、渠道码与推广关系绑定。
// 社区版构建里换成 deps_community.go 的空实现：不查风控、不绑渠道和推广人。

import (
	"context"

	"Printf/backend_template/biz/service/channel_service"
	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/biz/service/risk_service"
)

var (
	riskCheckRegister  = risk_service.CheckRegister
	riskBindRegistered = risk_service.BindRegisteredUser
)

// bindRegisterRef 注册链接 ?ref= 带的码：先认渠道码，不是渠道码才当推广码绑推广人。
// 先到先得只算一个来源——带渠道码注册的用户不再建推广关系（channel_service.BindOnRegister）。
func bindRegisterRef(ctx context.Context, userID int64, ref string) {
	if channel_service.BindOnRegister(ctx, userID, ref) {
		return
	}
	referral_service.Bind(ctx, userID, ref)
}
