// Package realname 租户实名认证 HTTP 入口：
// 用户端「发起在线核验 / 回跳后刷新 / 查状态」+ 管理端「待审列表 / 通过 / 驳回」。
//
// 手写路由，见 internal/app/common_routes.go 注册——那里每条路由都显式挂了中间件。
// 不走 hz 生成的路由是有意的：hz 生成的 middleware 桩是 `// your code...` + `return nil`，
// 也就是**默认放行**，本项目已经因此让两组路由裸奔过。
//
// 业务逻辑在 biz/service/realname_service，这里只做 参数解析 → service → utils.Ok/Error。
package realname

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/realname_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// tenantOf 从上下文取 tenant_id（由 middleware.TenantResolver 注入）。
func tenantOf(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

// errToCode 把 service 层的哨兵错误映射成业务码；未知错误落到 fallback。
func errToCode(err error, fallback int) int {
	switch {
	case errors.Is(err, realname_service.ErrNoPlugin):
		return code.TenantRealNamePluginDisabled
	case errors.Is(err, realname_service.ErrInvalidCert):
		return code.TenantRealNameInvalidCert
	case errors.Is(err, realname_service.ErrNoPending):
		return code.TenantRealNameNoPending
	case errors.Is(err, realname_service.ErrNotInReview):
		return code.TenantRealNameNotInReview
	case errors.Is(err, realname_service.ErrInsufficientBalance):
		// 余额不足以付在线核验服务费。这条必须单独出码：兜底的
		// TenantRealNameCertifyFailed（"发起失败，请稍后重试"）会把用户引到
		// 无意义的重试上，而实际要做的是先充值
		return code.TenantRealNameInsufficientBalance
	case errors.Is(err, realname_service.ErrUnknownProvider):
		return code.TenantRealNameUnknownProvider
	case errors.Is(err, realname_service.ErrCipherUnavailable):
		return code.TenantRealNameCipherUnavailable
	case errors.Is(err, realname_service.ErrAlreadyVerified):
		// 已实名还去发起，兜底码会显示"发起失败，请稍后重试"，把用户引到
		// 一条重试多少次都没有意义的路上——他要做的是什么都不做
		return code.TenantRealNameAlreadyDone
	case errors.Is(err, realname_service.ErrCertifyInProgress):
		// 连点两下按钮撞上串行锁。不是失败，是"上一次还在处理"
		return code.TenantRealNameInReview
	case errors.Is(err, realname_service.ErrVerificationNotFound):
		return code.TenantRealNameVerificationNotFound
	case errors.Is(err, realname_service.ErrFullCertUnavailable):
		return code.TenantRealNameFullCertUnavailable
	}
	return fallback
}

// ==================== 用户端 ====================

// Start POST /api/v1/tenant/real-name/certify
// body: {cert_name, cert_no, provider?, return_url?} → {certify_url, verification_id, reused}
//
// provider 指定用哪个实名渠道插件；不传则用当前启用的默认那家。
// 可选值来自 GET /status 的 providers[].name。
func Start(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.TenantUserIdentityMissing)
		return
	}
	var b struct {
		CertName  string `json:"cert_name"`
		CertNo    string `json:"cert_no"`
		Provider  string `json:"provider"`
		ReturnURL string `json:"return_url"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	res, err := realname_service.Start(ctx, tid, b.Provider, b.CertName, b.CertNo, b.ReturnURL)
	if err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameCertifyFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, res)
}

// Refresh POST /api/v1/tenant/real-name/refresh
// 用户从渠道回跳后调一次：主动查渠道结果并回写状态。
func Refresh(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.TenantUserIdentityMissing)
		return
	}
	v, err := realname_service.Refresh(ctx, tid)
	if err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameQueryFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, v)
}

// Status GET /api/v1/tenant/real-name/status
// 只读本地状态，不打渠道接口。
func Status(ctx context.Context, c *app.RequestContext) {
	// tenant_id 为 0 时也返回：前端要靠 plugin_available 决定展示哪个入口
	v, err := realname_service.Status(ctx, tenantOf(c))
	if err != nil {
		utils.Error(ctx, c, code.TenantNotFound)
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, v)
}

// ==================== 管理端 ====================

// AdminPending GET /api/v1/admin/real-name/pending?keyword=&page=&limit=
func AdminPending(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(string(c.Query("page")))
	limit, _ := strconv.Atoi(string(c.Query("limit")))
	list, total, err := realname_service.ListPending(ctx, string(c.Query("keyword")), page, limit)
	if err != nil {
		utils.Error(ctx, c, code.TenantNotFound)
		return
	}
	utils.SuccessPage(ctx, c, code.TenantSuccess, total, list)
}

// AdminApprove POST /api/v1/admin/real-name/:id/approve  body: {remark?}
// :id 是 tenant_id。
func AdminApprove(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Remark string `json:"remark"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	if err := realname_service.Approve(ctx, tid, utils.CurrentAdminID(c), b.Remark); err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameAuditFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantRealNameAudited, nil)
}

// AdminReject POST /api/v1/admin/real-name/:id/reject  body: {reason}
// reason 必填——驳回不给理由，用户不知道改什么，等于还是被卡死。
func AdminReject(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Reason string `json:"reason"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if strings.TrimSpace(b.Reason) == "" {
		utils.Error(ctx, c, code.TenantRealNameRejectReason)
		return
	}
	if err := realname_service.Reject(ctx, tid, utils.CurrentAdminID(c), b.Reason); err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameAuditFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantRealNameAudited, nil)
}

// AdminTenantVerifications GET /api/v1/admin/real-name/tenants/:id/verifications
// :id 是 tenant_id。返回该租户全部核验流水（**只含掩码**），用于定位要调证的核验单。
// 不含敏感明文，普通管理员权限即可。
func AdminTenantVerifications(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	list, err := realname_service.AdminListVerifications(ctx, tid)
	if err != nil {
		utils.Error(ctx, c, code.TenantNotFound)
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, list)
}

// AdminFullCert GET /api/v1/admin/real-name/verifications/:id/full-cert
//
// 返回完整证件号明文，并写一条审计日志。:id 是 real_name_verifications.id。
//
// 权限：本路由的 authority 是 `admin:real-name:verifications::full-cert:get`
// （由 middleware.PathToAuthority 从路由模板推导，见 admin_authority.go），
// 与实名审批的 pending/approve/reject 是**互相独立的权限点**——
// 能审批实名 ≠ 能看客户的身份证号。授权靠给角色挂上对应的菜单权限行，
// 见 tools/seed 里的 apiPermissions。
//
// 这里不做二次鉴权：AdminJWTAuth 的 Authorizator 已经按 authority 拦过一道
// （见 admin_jwt_auth.go authorizeAdmin），在 handler 里再判一次只会出现
// 两套判定分叉。**但前提是这条路由必须挂 AdminJWTAuth**，
// 绝不能依赖 hz 生成的中间件桩（那个是 `return nil`，默认放行）。
func AdminFullCert(ctx context.Context, c *app.RequestContext) {
	vid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	view, err := realname_service.AdminFullCert(ctx, vid, realname_service.AuditContext{
		AdminId:   utils.CurrentAdminID(c),
		AdminName: currentAdminName(c),
		Ip:        c.ClientIP(),
		Url:       string(c.Request.URI().Path()),
		Method:    string(c.Method()),
		UserAgent: string(c.UserAgent()),
	})
	if err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameFullCertFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, view)
}

// currentAdminName 取当前管理员用户名，用于审计日志留痕。
//
// 不 import biz/middleware（handler → middleware 会把中间件包拖进每个 handler 的
// 依赖图，且 middleware 已经 import 了 utils，容易成环），改用与
// utils.CurrentAdminID 同款的"按方法集识别身份对象"写法。
func currentAdminName(c *app.RequestContext) string {
	v, ok := c.Get("admin_id")
	if !ok || v == nil {
		return ""
	}
	if n, ok := v.(interface{ GetAdminName() string }); ok {
		return n.GetAdminName()
	}
	return ""
}

// AdminPendingFull GET /api/v1/admin/real-name/pending/:tenant_id/full
//
// 返回待审租户人工提交材料里的**全量**证件号（把 <key>_enc 解密还原回 <key>），
// 并写一条审计日志——写不进去就不返回明文，顺序见 realname_service.AdminPendingFull。
//
// 权限：authority 为 `admin:real-name:pending::full:get`（middleware.PathToAuthority
// 从路由模板推导），与待审列表 `admin:real-name:pending:get` 是**两个独立权限点**：
// 审批实名要看得见材料，但看不看得见完整身份证号是另一回事，得单独授。
// 与 AdminFullCert 一样不在 handler 里做二次鉴权，AdminJWTAuth 的 Authorizator 已拦。
func AdminPendingFull(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("tenant_id"), 10, 64)
	view, err := realname_service.AdminPendingFull(ctx, tid, realname_service.AuditContext{
		AdminId:   utils.CurrentAdminID(c),
		AdminName: currentAdminName(c),
		Ip:        c.ClientIP(),
		Url:       string(c.Request.URI().Path()),
		Method:    string(c.Method()),
		UserAgent: string(c.UserAgent()),
	})
	if err != nil {
		utils.Error(ctx, c, errToCode(err, code.TenantRealNameFullCertFailed))
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, view)
}
