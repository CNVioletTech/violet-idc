package admin_real_service

import (
	"Printf/backend_template/biz/model/hertz/admin_real"
	"Printf/backend_template/biz/service/realname_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"
	"fmt"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetUserKyc 管理端读取用户级「个人实名」资料。
//
// r_kyc 是加密存的证件信息，这里会解密成明文下发——和租户级调证通道
// （realname_service.AdminFullCert）是同一类操作，所以走同一套规矩：
// **先写审计日志、写不进去就不给明文**。理由见 realname_service/full_cert.go
// 的文件头（对外能自证依法调取、对内能把泄露指认到具体账号）。
// 那边成立的理由在这边一字不差地成立：解密出来的同样是居民身份证信息。
func (s *AdminRealService) GetUserKyc(ctx context.Context, c *app.RequestContext, req *admin_real.GetUserKycReq) (*admin_real.UserKycInfo, int) {
	// 入参是 user_id，须按 r_user_id 查；FindByID 是按主键 r_id 查
	result := s.realRepo.FindByUserID(ctx, req.UserId)
	if result == nil {
		hlog.CtxWarnf(ctx, "Real not found, user_id=%v", req.UserId)
		return nil, code.NotFound
	}

	info := utils.Copy[admin_real.UserKycInfo](result)
	info.UserId = result.RUserId
	// r_kyc 存的是密文，直接拷贝会输出乱码；有密钥时解密为明文，无密钥时不下发
	info.RKyc = ""
	if globals.RealKycCipher == nil || len(result.RKyc) == 0 {
		return info, code.Success
	}

	// 到这里才是"要出明文"的路径，审计从这里开始。
	// 没有明文可出的分支（无密钥/无数据）不写日志：那不是一次调取。
	ac := realname_service.AuditContext{
		AdminId:   utils.CurrentAdminID(c),
		AdminName: currentAdminName(c),
		Ip:        c.ClientIP(),
		Url:       string(c.Request.URI().Path()),
		Method:    string(c.Method()),
		UserAgent: string(c.UserAgent()),
	}
	if ac.AdminId <= 0 {
		// 路由挂了 AdminJWTAuth 正常取得到；取不到说明中间件配错了，
		// 放行等于放出一次无法归属到人的调取
		hlog.CtxErrorf(ctx, "admin_real: KYC 明文读取没有操作员身份，拒绝, user_id=%v", req.UserId)
		return nil, code.ForbiddenAccess
	}
	if _, err := realname_service.WriteCertViewAudit(ctx, ac,
		"admin_real_service.GetUserKyc",
		fmt.Sprintf("查看用户实名证件明文（用户 %d / 实名记录 %d）", result.RUserId, result.RId),
		fmt.Sprintf(`{"user_id":%d,"real_id":%d}`, result.RUserId, result.RId), 0); err != nil {
		hlog.CtxErrorf(ctx, "admin_real: 审计日志写入失败，拒绝返回 KYC 明文, user_id=%v admin_id=%d: %v",
			req.UserId, ac.AdminId, err)
		return nil, code.DBCreateFailed
	}

	plain, err := globals.RealKycCipher.Decrypt(result.RKyc)
	if err != nil {
		hlog.CtxErrorf(ctx, "decrypt kyc failed, user_id=%v err=%v", req.UserId, err)
		return info, code.Success
	}
	info.RKyc = string(plain)
	hlog.CtxWarnf(ctx, "admin_real: 管理员 %d(%s) 查看了用户 %d 的实名证件明文",
		ac.AdminId, ac.AdminName, result.RUserId)
	return info, code.Success
}

// currentAdminName 取当前管理员用户名，用于审计留痕。
// 与 biz/handler/realname 同款的"按方法集识别身份对象"写法：
// service 不该 import biz/middleware（会把中间件包拖进依赖图且容易成环）。
func currentAdminName(c *app.RequestContext) string {
	if c == nil {
		return ""
	}
	v, ok := c.Get("admin_id")
	if !ok || v == nil {
		return ""
	}
	if n, ok := v.(interface{ GetAdminName() string }); ok {
		return n.GetAdminName()
	}
	return ""
}
