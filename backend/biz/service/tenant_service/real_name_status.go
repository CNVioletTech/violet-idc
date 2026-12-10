package tenant_service

// 后台手工设置租户实名状态（2.6.0.0，需求表 #12 第 1 条，两个版本都有）。
//
// 以前能改实名状态的只有两条路：实名审批（只能处理「审核中」的，商业版）和通用的
// PUT /admin/tenants/:id 带 real_name_status（不校验、不留痕，谁有「租户-更新」谁就能改）。
// 现在收成一条专门的路：
//   - 专门的接口 + 专门的权限点（admin:tenants::real-name-status:post），能改客户资料 ≠ 能改实名状态；
//   - 只能设成「已实名」或「未实名」，**必须填原因**；
//   - 改状态、写变更记录（tenant_real_name_logs）、写操作日志（operation_records，module=realname，
//     tenant_id = 该租户，所以租户详情「客户日志」和系统管理「操作日志」里都看得到）在同一个事务里，
//     不会出现「状态改了、记录没写上」。
// 老的通用接口不再允许直接改（见 admin_update_tenant.go）。
//
// 设置成功后给客户发一条通知（2.6.0.0 跟进 #10，事件 realname.status_set「实名状态变更（后台设置）」）：
// 只说新状态是已实名还是未实名、有疑问联系客服，**不带原因**——原因是记进变更记录和操作日志的内部备注，
// 管理员填的时候是写给后台看的。通知文案在后台「通知模板」里能改，「发送设置」里能关邮件 / 短信。
//
// 不写实名核验流水（real_name_verifications 是核验渠道 / 人工审批的证据链，手工设置不是一次核验）。
// 客户正在走在线核验渠道时，渠道之后回来的结果照旧会写回状态。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 租户实名状态（tenants.real_name_status）。与 realname_service / zone_policy 里的取值同一套。
const (
	realNameUnverified int16 = 0 // 未实名
	realNameVerified   int16 = 1 // 已实名
	realNameReview     int16 = 2 // 审核中
	realNameFailed     int16 = 3 // 认证失败
)

// RealNameReasonMaxRunes 手工设置实名状态时原因的最大字数。
const RealNameReasonMaxRunes = 200

// RealNameAuditModule 操作日志的 module 取值：与实名调证同一个，按 module='realname' 一次筛全。
const RealNameAuditModule = "realname"

// RealNameStatusLabel 实名状态的中文名（操作日志描述用）。
func RealNameStatusLabel(s int16) string {
	switch s {
	case realNameUnverified:
		return "未实名"
	case realNameVerified:
		return "已实名"
	case realNameReview:
		return "审核中"
	case realNameFailed:
		return "认证失败"
	}
	return fmt.Sprintf("未知状态(%d)", s)
}

// RealNameActor 操作人，由 handler 从请求上下文里取好传进来。
type RealNameActor struct {
	AdminId   int64
	AdminName string
	Ip        string
	Url       string
	Method    string
	UserAgent string
}

// SetRealNameStatusResult 设置成功的结果。
type SetRealNameStatusResult struct {
	TenantId   int64 `json:"tenant_id"`
	FromStatus int16 `json:"from_status"`
	ToStatus   int16 `json:"to_status"`
	LogId      int64 `json:"log_id"`
}

// CheckRealNameStatusInput 校验目标状态与原因，返回去掉首尾空白的原因；不通过返回对应业务码。
func CheckRealNameStatusInput(status int32, reason string) (string, int) {
	if status != int32(realNameUnverified) && status != int32(realNameVerified) {
		return "", code.TenantRealNameStatusInvalid
	}
	r := strings.TrimSpace(reason)
	if r == "" {
		return "", code.TenantRealNameReasonRequired
	}
	if utf8.RuneCountInString(r) > RealNameReasonMaxRunes {
		return "", code.TenantRealNameReasonTooLong
	}
	return r, code.TenantSuccess
}

// errRealNameUnchanged 事务内发现状态没变（不是故障）。
var errRealNameUnchanged = errors.New("tenant: real name status unchanged")

// SetRealNameStatus 后台手工把租户实名状态设成已实名（1）或未实名（0）。
func SetRealNameStatus(ctx context.Context, tenantID int64, status int32, reason string, actor RealNameActor) (*SetRealNameStatusResult, int) {
	r, ret := CheckRealNameStatusInput(status, reason)
	if ret != code.TenantSuccess {
		return nil, ret
	}
	if tenantID <= 0 {
		return nil, code.TenantNotFound
	}
	if actor.AdminId <= 0 {
		// 挂了 AdminJWTAuth 一定取得到；取不到说明路由挂错了中间件，记不下「是谁」的改动不放行
		hlog.CtxErrorf(ctx, "SetRealNameStatus: 没有操作员身份，拒绝 tenant=%d", tenantID)
		return nil, code.TenantRealNameStatusSetFailed
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, code.TenantRealNameStatusSetFailed
	}
	to := int16(status)
	res := &SetRealNameStatusResult{TenantId: tenantID, ToStatus: to}

	err := pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
		// 行锁住再判：两个管理员同时设、或者和实名审批的通过 / 驳回撞上，后到的看到的是前一个的结果
		if err := tx.QueryRow(ctx,
			`SELECT real_name_status FROM tenants WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
			tenantID).Scan(&res.FromStatus); err != nil {
			return err
		}
		if res.FromStatus == to {
			return errRealNameUnchanged
		}
		if _, err := tx.Exec(ctx,
			`UPDATE tenants SET real_name_status = $2, updated_at = NOW() WHERE id = $1 AND deleted_at IS NULL`,
			tenantID, to); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO tenant_real_name_logs (tenant_id, from_status, to_status, reason, admin_id, admin_name, source, ip, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW()) RETURNING id`,
			tenantID, res.FromStatus, to, r, actor.AdminId, truncRunes(actor.AdminName, 64),
			entity.TenantRealNameLogSourceAdminSet, truncRunes(actor.Ip, 64)).Scan(&res.LogId); err != nil {
			return err
		}
		params, _ := sonic.MarshalString(map[string]any{
			"tenant_id": tenantID, "from_status": res.FromStatus, "to_status": to, "reason": r, "log_id": res.LogId,
		})
		desc := fmt.Sprintf("设置实名状态：%s → %s；原因：%s", RealNameStatusLabel(res.FromStatus), RealNameStatusLabel(to), r)
		_, err := tx.Exec(ctx, `
			INSERT INTO operation_records
			    (user_id, module, description, url, request_method, method,
			     params, comments, browser, ip, status, tenant_id, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, $11, NOW(), NOW())`,
			actor.AdminId, RealNameAuditModule, truncRunes(desc, 255),
			truncRunes(actor.Url, 512), truncRunes(actor.Method, 16), "tenant_service.SetRealNameStatus",
			params, fmt.Sprintf("操作员 %s(id=%d)", actor.AdminName, actor.AdminId),
			truncRunes(actor.UserAgent, 64), truncRunes(actor.Ip, 64), tenantID)
		return err
	})
	switch {
	case err == nil:
	case errors.Is(err, pgx.ErrNoRows):
		return nil, code.TenantNotFound
	case errors.Is(err, errRealNameUnchanged):
		return nil, code.TenantRealNameStatusUnchanged
	default:
		hlog.CtxErrorf(ctx, "SetRealNameStatus: tenant=%d to=%d admin=%d: %v", tenantID, to, actor.AdminId, err)
		return nil, code.TenantRealNameStatusSetFailed
	}
	hlog.CtxInfof(ctx, "SetRealNameStatus: 管理员 %d(%s) 把租户 %d 的实名状态从 %d 改成 %d，log=%d",
		actor.AdminId, actor.AdminName, tenantID, res.FromStatus, to, res.LogId)
	// 提交之后再通知（和实名审批一样：事务里发出去、最后没提交成，客户会收到一条与状态不符的通知）。
	// 发送失败只记在通知日志里，不影响这次设置的结果。
	notify_service.NotifyRealNameStatusSet(ctx, tenantID, to)
	return res, code.TenantSuccess
}

// RealNameLogView 一条实名状态变更记录（接口出参）。
type RealNameLogView struct {
	Id         int64  `json:"id"`
	TenantId   int64  `json:"tenant_id"`
	FromStatus int16  `json:"from_status"`
	ToStatus   int16  `json:"to_status"`
	Reason     string `json:"reason"`
	AdminId    int64  `json:"admin_id"`
	AdminName  string `json:"admin_name"`
	Source     string `json:"source"`
	Ip         string `json:"ip"`
	CreatedAt  string `json:"created_at"`
}

// RealNameLogsMaxLimit 变更记录每页最多条数。
const RealNameLogsMaxLimit = 100

// ListRealNameLogs 某个租户的实名状态变更记录，按 id 倒序。
func ListRealNameLogs(ctx context.Context, tenantID int64, page, limit int) ([]RealNameLogView, int64, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > RealNameLogsMaxLimit {
		limit = RealNameLogsMaxLimit
	}
	list := []RealNameLogView{}
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return list, 0, code.TenantNotFound
	}
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1 AND deleted_at IS NULL)`, tenantID).Scan(&exists); err != nil || !exists {
		return list, 0, code.TenantNotFound
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tenant_real_name_logs WHERE tenant_id = $1`, tenantID).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "ListRealNameLogs: count tenant=%d: %v", tenantID, err)
		return list, 0, code.TenantNotFound
	}
	if total == 0 {
		return list, 0, code.TenantSuccess
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, from_status, to_status, reason, admin_id, admin_name, source, ip,
		       to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
		  FROM tenant_real_name_logs WHERE tenant_id = $1
		 ORDER BY id DESC LIMIT $2 OFFSET $3`, tenantID, limit, (page-1)*limit)
	if err != nil {
		hlog.CtxErrorf(ctx, "ListRealNameLogs: tenant=%d: %v", tenantID, err)
		return list, 0, code.TenantNotFound
	}
	defer rows.Close()
	for rows.Next() {
		// 时间在库里按会话时区格式化（与客户日志 crm.ActivityLogs 同一口径），不按进程时区
		var v RealNameLogView
		if err := rows.Scan(&v.Id, &v.TenantId, &v.FromStatus, &v.ToStatus, &v.Reason,
			&v.AdminId, &v.AdminName, &v.Source, &v.Ip, &v.CreatedAt); err != nil {
			hlog.CtxErrorf(ctx, "ListRealNameLogs: scan tenant=%d: %v", tenantID, err)
			return []RealNameLogView{}, 0, code.TenantNotFound
		}
		list = append(list, v)
	}
	return list, total, code.TenantSuccess
}

// truncRunes 按 rune 截断（列宽按字符算），避免超长把写入打挂。
func truncRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
