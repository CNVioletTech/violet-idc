package realname_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
)

// PendingItem 管理端待审列表的一行。
type PendingItem struct {
	TenantId     int64  `json:"tenant_id"`
	TenantName   string `json:"tenant_name"`
	TenantType   int16  `json:"tenant_type"` // 1个人 2企业
	ContactPhone string `json:"contact_phone,omitempty"`
	ContactEmail string `json:"contact_email,omitempty"`
	CompanyName  string `json:"company_name,omitempty"`
	// RealNameInfo 用户提交的实名材料（JSON 原文，前端自行渲染）。
	RealNameInfo string `json:"real_name_info,omitempty"`
	// Extra 用户提交的扩展字段（联系人/法人/营业执照/地址等，JSON 原文）。
	Extra string `json:"extra,omitempty"`
	// SubmittedAt 租户记录最后一次变更时间，近似等于提交时间。
	SubmittedAt string `json:"submitted_at,omitempty"`
	// Latest 最近一条核验流水（走过插件才有；纯人工提交时为空）。
	Latest *Verification `json:"latest,omitempty"`
}

// ListPending 待审租户列表：real_name_status = 2（审核中）。
// keyword 命中租户名 / 企业名 / 联系电话。
func ListPending(ctx context.Context, keyword string, page, limit int) ([]PendingItem, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	kw := strings.TrimSpace(keyword)
	like := "%" + kw + "%"

	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM tenants
		 WHERE deleted_at IS NULL AND real_name_status = $1
		   AND ($2 = '' OR name ILIKE $3 OR COALESCE(company_name,'') ILIKE $3
		        OR COALESCE(contact_phone,'') ILIKE $3)`,
		TenantRealNameReview, kw, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	list := []PendingItem{}
	if total == 0 {
		return list, 0, nil
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, name, type, COALESCE(contact_phone,''), COALESCE(contact_email,''),
		       COALESCE(company_name,''), COALESCE(real_name_info::text,''), COALESCE(extra::text,''),
		       updated_at
		  FROM tenants
		 WHERE deleted_at IS NULL AND real_name_status = $1
		   AND ($2 = '' OR name ILIKE $3 OR COALESCE(company_name,'') ILIKE $3
		        OR COALESCE(contact_phone,'') ILIKE $3)
		 ORDER BY updated_at DESC, id DESC
		 LIMIT $4 OFFSET $5`,
		TenantRealNameReview, kw, like, limit, (page-1)*limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var it PendingItem
		var submittedAt time.Time
		if err := rows.Scan(&it.TenantId, &it.TenantName, &it.TenantType,
			&it.ContactPhone, &it.ContactEmail, &it.CompanyName,
			&it.RealNameInfo, &it.Extra, &submittedAt); err != nil {
			return nil, 0, err
		}
		it.SubmittedAt = fmtTime(&submittedAt)
		// 证件号一律掩码后再出库：待审列表会直接渲染到管理端页面，
		// 全量号只应通过带 realname:view_full 权限、且写审计日志的接口取。
		it.RealNameInfo = MaskInfoJSON(it.RealNameInfo)
		it.Extra = MaskInfoJSON(it.Extra)
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	// 逐行补最近一条核验流水（待审页每页最多 200 行，N+1 可接受且写法最直白）
	for i := range list {
		if v, err := latestVerification(ctx, list[i].TenantId); err == nil {
			list[i].Latest = v
		}
	}
	return list, total, nil
}

// Approve 人工审批通过。adminID 为操作人（utils.CurrentAdminID）。
func Approve(ctx context.Context, tenantID, adminID int64, remark string) error {
	return review(ctx, tenantID, adminID, entity.RealNameVerifyStatusPassed, TenantRealNameVerified, remark)
}

// Reject 人工驳回。reason 必填，会回给用户看。
func Reject(ctx context.Context, tenantID, adminID int64, reason string) error {
	return review(ctx, tenantID, adminID, entity.RealNameVerifyStatusRejected, TenantRealNameFailed, reason)
}

// review 通过/驳回共用：校验当前确在审核中 → 落一条人工流水 → 推进租户状态。
//
// 两条写在同一个事务里：状态和留痕不能只成一半，否则又回到"状态和证据对不上"的老问题。
func review(ctx context.Context, tenantID, adminID int64, verifyStatus, tenantStatus int16, reason string) error {
	if tenantID <= 0 {
		return ErrNotInReview
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 行锁住再判状态，挡住两个管理员同时点「通过」和「驳回」
	var cur int16
	if err := tx.QueryRow(ctx,
		`SELECT real_name_status FROM tenants WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`,
		tenantID).Scan(&cur); err != nil {
		if err == pgx.ErrNoRows {
			return ErrNotInReview
		}
		return err
	}
	if cur != TenantRealNameReview {
		return ErrNotInReview
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO real_name_verifications
		    (tenant_id, source, provider, status, reason, reviewed_by, finished_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())`,
		tenantID, entity.RealNameVerifySourceManual, manualProvider,
		verifyStatus, strings.TrimSpace(reason), adminID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE tenants SET real_name_status = $2, updated_at = NOW()
		  WHERE id = $1 AND deleted_at IS NULL`, tenantID, tenantStatus); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	// 提交之后再通知：事务里发出去、最后没提交成，客户会收到一条与状态不符的邮件
	notify_service.NotifyRealNameReviewed(ctx, tenantID, tenantStatus == TenantRealNameVerified, reason)
	return nil
}
