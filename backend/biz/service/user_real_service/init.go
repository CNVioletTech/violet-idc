// Package user_real_service 用户级「个人实名」（real 表，单数）。
//
// ┏━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┓
// ┃ 【看到这个包没人调用时，请不要删。】                                        ┃
// ┃                                                                            ┃
// ┃ 2026-07 老板拍板：系统里两套实名合并成一套，统一走**租户级**                 ┃
// ┃ （tenants.real_name_status + real_name_verifications + 渠道插件，           ┃
// ┃   见 biz/service/realname_service）。                                       ┃
// ┃                                                                            ┃
// ┃ 合并的做法是**只摘界面入口**：                                              ┃
// ┃   - 用户端「个人实名」卡片与弹窗（market/account/index.vue）已移除          ┃
// ┃   - 管理端「用户实名审核」菜单（/customer/reals）已移除                     ┃
// ┃                                                                            ┃
// ┃ 而 real 表、表里的数据、本包与 admin_real_service 的代码、以及三条           ┃
// ┃ /api/v1/user/real/* 路由**原封保留**，明确要求不迁移、不删数据。            ┃
// ┃ 理由：这些是用户当年真实提交过的实名材料（含 r_kyc 证件号密文），           ┃
// ┃ 是历史提交记录，以后可能要查（含配合调证）。删表/删码就再也查不到了。       ┃
// ┃                                                                            ┃
// ┃ 所以「grep 不到调用方」是**预期状态**，不是死代码。                          ┃
// ┗━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━┛
//
// 新的实名需求一律去 realname_service，不要往这里加功能。
package user_real_service

import (
	"context"
	"sync"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var (
	svc  *UserRealService
	once sync.Once
)

type UserRealService struct {
	realRepo repo.RealRepo
}

func Get() *UserRealService {
	once.Do(func() {
		svc = &UserRealService{
			realRepo: repo.NewRealRepo(),
		}
	})
	return svc
}

// resolveOwnerUserID 给出本次请求真正该操作的实名记录归属人。
//
// real 表存的是真实姓名与证件密文，这三个用户端接口的归属只认令牌：
// 请求体/查询串里的 user_id 字段仍然保留（移除要改 proto 并重新生成），但一律不作数。
// 之前 GetMyRealStatus 直接拿它去查库，任何登录客户遍历一遍就能把全库实名收割干净。
//
// reqUserID 与登录身份不一致时选择拒绝（403）而不是静默忽略，原因有三：
//  1. apply/default 是写接口。静默改写归属会变成"以为在替 B 提交，实际盖掉了自己的证件信息"，
//     实名数据写错人不可逆，必须让调用方当场知道自己发错了。
//  2. 传别人的 user_id 就是一次越权尝试。403 + 这行日志是唯一能在事后被发现的痕迹，
//     忽略等于把攻击流量洗成正常请求。
//  3. 三个接口统一一种语义，读写不分家，以后加接口的人不会选错。
//
// reqUserID == 0（不传）视为"未指定"而非不一致：GetMyRealStatus 本来就是查自己的，
// 前端也确实没传这个参数，强制要求客户端回传自己的 ID 正是这个洞的成因。
//
// 取不到登录身份一律拒绝，绝不退化成"用请求体的值"或"当作 0" —— 那等于把洞原样留着。
// 路由挂在用户 JWT 组下，正常情况下无令牌在中间件就被拦成 HTTP 401，
// 这里的 Unauthorized 是中间件被摘掉时的兜底。
func resolveOwnerUserID(ctx context.Context, c *app.RequestContext, reqUserID int64, api string) (int64, int) {
	userID, ok := middleware.GetUserIDFromContext(ctx, c)
	if !ok || userID <= 0 {
		hlog.CtxWarnf(ctx, "%s: 取不到登录身份，拒绝", api)
		return 0, code.Unauthorized
	}
	if reqUserID != 0 && reqUserID != userID {
		hlog.CtxWarnf(ctx, "%s: 请求里的 user_id=%d 与登录身份 %d 不一致，拒绝", api, reqUserID, userID)
		return 0, code.ForbiddenAccess
	}
	return userID, code.Success
}
