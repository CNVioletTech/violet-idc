package crm

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AuditModuleImpersonate operation_records.module，操作日志页按它筛「谁替客户登录过」。
const AuditModuleImpersonate = "impersonate"

// Impersonate POST /api/v1/admin/tenants/:id/impersonate
//
// 「以该客户登录」：给当前管理员签一张该租户所有者的用户端会话（HttpOnly Cookie +
// 响应体 token），客服排障不必再找客户要密码或重置密码。
//
// 安全边界：
//   - 独立权限点 admin:tenants::impersonate:post，能看客户 ≠ 能替客户登录。
//   - 先写审计（operation_records，module=impersonate，tenant_id=目标租户）再签发，
//     写不进去就不签——与调证同一条原则：不能有"做了但没记上"的窗口。
//   - 同时在 login_records 落一条 subject=user、login_type=impersonate 的成功记录，
//     客户自己的登录记录页能看到这次会话不是他本人开的。
//   - 账号禁用/锁定/租户注销一律拒绝：替客户绕过封禁没有任何正当场景。
//   - 令牌 TTL 与正常登录相同。
func Impersonate(ctx context.Context, c *app.RequestContext) {
	tid := tenantIDParam(ctx, c)
	if tid == 0 {
		return
	}
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		// 挂了 AdminJWTAuth 不可能到这里；到了说明路由挂错了中间件，绝不放行
		utils.Unauthorized(ctx, c)
		return
	}
	var userID int64
	var tenantStatus int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT user_id, status FROM tenants WHERE id = $1 AND deleted_at IS NULL`, tid).Scan(&userID, &tenantStatus); err != nil {
		utils.Error(ctx, c, code.CrmTenantNotFound)
		return
	}
	if tenantStatus == 4 {
		utils.Error(ctx, c, code.CrmImpersonateForbidden)
		return
	}
	user := repo.NewUserRepo().FindByID(ctx, userID)
	if user == nil {
		utils.Error(ctx, c, code.CrmTenantNotFound)
		return
	}
	// users.status: 1正常 2未激活 3禁用 4锁定 5待验证；locked_until 未到期 = 临时锁
	if user.Status == 3 || user.Status == 4 {
		utils.Error(ctx, c, code.CrmImpersonateForbidden)
		return
	}
	if lu := time.Time(user.LockedUntil); !lu.IsZero() && lu.After(time.Now()) {
		utils.Error(ctx, c, code.CrmImpersonateForbidden)
		return
	}

	adminName := currentAdminName(c)
	auditID, err := writeImpersonateAudit(ctx, c, adminID, adminName, tid, userID, user.Username)
	if err != nil {
		hlog.CtxErrorf(ctx, "impersonate: 审计写入失败，拒绝签发 admin=%d tenant=%d: %v", adminID, tid, err)
		utils.Error(ctx, c, code.CrmAuditWriteFailed)
		return
	}
	token, expire, err := middleware.GenerateToken(user)
	if err != nil || token == "" {
		hlog.CtxErrorf(ctx, "impersonate: 签发用户令牌失败 admin=%d user=%d: %v", adminID, userID, err)
		utils.Error(ctx, c, code.CrmImpersonateFailed)
		return
	}
	middleware.SetUserAuthCookie(c, token, expire)
	login_audit_service.Record(ctx, c, login_audit_service.Event{
		Username:    user.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypeImpersonate,
		Result:      login_audit_service.ResultSuccess,
		TenantId:    tid,
		Comments:    fmt.Sprintf("管理员 %s(id=%d) 以该客户身份登录", adminName, adminID),
	})
	hlog.CtxWarnf(ctx, "impersonate: 管理员 %d(%s) 以租户 %d / 用户 %d(%s) 身份登录, audit_log_id=%d",
		adminID, adminName, tid, userID, user.Username, auditID)
	utils.Ok(ctx, c, code.CrmSuccess, map[string]any{
		"token":        token,
		"expire":       expire.Format(time.RFC3339),
		"user_id":      userID,
		"username":     user.Username,
		"audit_log_id": auditID,
	})
}

func writeImpersonateAudit(ctx context.Context, c *app.RequestContext, adminID int64, adminName string, tid, userID int64, username string) (int64, error) {
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO operation_records
		    (user_id, module, description, url, request_method, method,
		     params, comments, browser, ip, status, tenant_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, $11, NOW(), NOW())
		RETURNING id`,
		adminID, AuditModuleImpersonate,
		trunc(fmt.Sprintf("以客户身份登录（租户 %d / 用户 %s）", tid, username), 255),
		trunc(string(c.Request.URI().Path()), 512), trunc(string(c.Method()), 16),
		"crm.Impersonate",
		fmt.Sprintf(`{"tenant_id":%d,"user_id":%d}`, tid, userID),
		fmt.Sprintf("操作员 %s(id=%d)；用途：客服排障 / 代客操作，须留痕", adminName, adminID),
		trunc(string(c.UserAgent()), 64), trunc(c.ClientIP(), 64), tid).Scan(&id)
	return id, err
}
