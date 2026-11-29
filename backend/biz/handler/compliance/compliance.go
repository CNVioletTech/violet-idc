// Package compliance 合规域接口：电子合同（商业版，contracts.go）+ 备案申请。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 子账号：合同签署/备案提交属非财务写操作，finance/readonly 被角色守卫拦下。
package compliance

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
)

func tenantOf(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

func pageArgs(c *app.RequestContext) (page, limit int) {
	page, _ = strconv.Atoi(c.Query("page"))
	limit, _ = strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return
}

// ==================== 备案 ====================

var filingEditable = map[int16]bool{0: true, 4: true} // 草稿/驳回可改可提交

type filingBody struct {
	Domain       string `json:"domain"`
	OrgType      int16  `json:"org_type"`
	OrgName      string `json:"org_name"`
	ContactName  string `json:"contact_name"`
	ContactPhone string `json:"contact_phone"`
}

func (b *filingBody) normalize() bool {
	b.Domain = strings.TrimSpace(b.Domain)
	b.OrgName = strings.TrimSpace(b.OrgName)
	if b.OrgType != 2 {
		b.OrgType = 1
	}
	return b.Domain != "" && b.OrgName != ""
}

// MyFilings GET /v1/icp-filings
func MyFilings(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	page, limit := pageArgs(c)
	sb := pgq.Select("*").From("icp_filings").Where(pgq.Expr("tenant_id = ?", tid))
	countSb := pgq.Select("COUNT(*)").From("icp_filings").Where(pgq.Expr("tenant_id = ?", tid))
	var total int64
	if sqlStr, args, err := countSb.SQL(); err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit)) //nolint:gosec
	list, _ := postgres.Select[entity.IcpFiling](ctx, globals.DB.Pool, sb)
	if list == nil {
		list = []entity.IcpFiling{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// CreateFiling POST /v1/icp-filings（建为草稿）
func CreateFiling(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var b filingBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !b.normalize() {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO icp_filings (tenant_id, domain, org_type, org_name, contact_name, contact_phone, status)
		VALUES ($1, $2, $3, $4, $5, $6, 0)`,
		tid, b.Domain, b.OrgType, b.OrgName, b.ContactName, b.ContactPhone); err != nil {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// UpdateFiling PUT /v1/icp-filings/:id（草稿/驳回状态可改）
func UpdateFiling(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var b filingBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !b.normalize() {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE icp_filings
		SET domain=$3, org_type=$4, org_name=$5, contact_name=$6, contact_phone=$7, updated_at=NOW()
		WHERE id=$1 AND tenant_id=$2 AND status IN (0, 4)`,
		id, tid, b.Domain, b.OrgType, b.OrgName, b.ContactName, b.ContactPhone)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// SubmitFiling POST /v1/icp-filings/:id/submit（草稿/驳回 → 已提交）
func SubmitFiling(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE icp_filings SET status = 1, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND status IN (0, 4)`, id, tid)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminFilings GET /v1/admin/icp-filings?status=
func AdminFilings(ctx context.Context, c *app.RequestContext) {
	page, limit := pageArgs(c)
	sb := pgq.Select("*").From("icp_filings")
	countSb := pgq.Select("COUNT(*)").From("icp_filings")
	if v := c.Query("status"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			sb = sb.Where(pgq.Expr("status = ?", n))
			countSb = countSb.Where(pgq.Expr("status = ?", n))
		}
	}
	var total int64
	if sqlStr, args, err := countSb.SQL(); err == nil {
		_ = globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total)
	}
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit)) //nolint:gosec
	list, _ := postgres.Select[entity.IcpFiling](ctx, globals.DB.Pool, sb)
	if list == nil {
		list = []entity.IcpFiling{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminReviewFiling POST /v1/admin/icp-filings/:id/review
// body: {"status": 2|3|4, "filing_no": "...", "remark": "..."}
func AdminReviewFiling(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var b struct {
		Status   int16  `json:"status"`
		FilingNo string `json:"filing_no"`
		Remark   string `json:"remark"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 只允许流转到 审核中/已备案/驳回
	if b.Status != 2 && b.Status != 3 && b.Status != 4 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE icp_filings
		SET status = $2, filing_no = NULLIF($3, ''), remark = NULLIF($4, ''), updated_at = NOW()
		WHERE id = $1 AND status IN (1, 2)`, id, b.Status, strings.TrimSpace(b.FilingNo), strings.TrimSpace(b.Remark))
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
