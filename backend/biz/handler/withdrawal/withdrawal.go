// Package withdrawal 管理端提现单接口（列表 / 放款 / 驳回）。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 补齐 docs/finance-ledger.md §5 记载的结构性缺口：此前用户提现只有「申请（冻结余额）」
// 一步，没有任何放款确认 / 驳回退回的代码路径，钱卡死在 frozen_amount 里，
// 而 transaction_records 已记「平台出款」——财务对账认为钱已付出，实际一分未出。
//
// 资金口径见 biz/model/repo/withdrawal_repo.go 顶部注释。
package withdrawal

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// AdminListWithdrawal GET /v1/admin/withdrawals?status=&tenant_id=&page=&limit=
func AdminListWithdrawal(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	req := &repo.ListWithdrawalReq{Page: int32(page), Limit: int32(limit)} //nolint:gosec
	if v := c.Query("status"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			s := int16(n) //nolint:gosec
			req.Status = &s
		}
	}
	if v := c.Query("tenant_id"); v != "" {
		if t, err := strconv.ParseInt(v, 10, 64); err == nil && t > 0 {
			req.TenantId = &t
		}
	}
	if v := c.Query("start_time"); v != "" {
		req.StartTime = &v
	}
	if v := c.Query("end_time"); v != "" {
		req.EndTime = &v
	}
	res := repo.ListWithdrawal(ctx, req)
	utils.SuccessPage(ctx, c, code.Success, res.Count, res.List)
}

// approveBody 放款请求体：payout_ref 为银行/渠道回执号，便于对账追溯
type approveBody struct {
	PayoutRef string `json:"payout_ref"`
	Note      string `json:"note"`
}

// AdminApproveWithdrawal POST /v1/admin/withdrawals/:id/approve
// 确认已实际打款：解冻 frozen_amount（余额在申请时已扣，不再变动）。
func AdminApproveWithdrawal(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.WithdrawNotFound)
		return
	}
	var b approveBody
	if len(c.Request.Body()) > 0 {
		if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	ret := repo.AdminApproveWithdrawal(ctx, id, utils.CurrentAdminID(c), b.PayoutRef, b.Note)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.WithdrawSuccess, nil)
}

// rejectBody 驳回请求体
type rejectBody struct {
	Note string `json:"note"`
}

// AdminRejectWithdrawal POST /v1/admin/withdrawals/:id/reject
// 驳回：解冻并把钱原路退回余额，写 AT(credit) + 冲销 TR（净额归零）。
func AdminRejectWithdrawal(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.WithdrawNotFound)
		return
	}
	var b rejectBody
	if len(c.Request.Body()) > 0 {
		if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	ret := repo.AdminRejectWithdrawal(ctx, id, utils.CurrentAdminID(c), b.Note)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
