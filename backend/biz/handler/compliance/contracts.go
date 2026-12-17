package compliance

// 电子合同（商业版）：支付成功自动生成，租户在线签署。社区版构建里整个文件不编译，路由也不注册。

import (
	"context"
	"fmt"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/contract_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
)

// listWhere 通用分页查询（tenant 条件可选）。
func listContracts(ctx context.Context, c *app.RequestContext, tenantID int64) {
	page, limit := pageArgs(c)
	sb := pgq.Select("*").From("contracts")
	countSb := pgq.Select("COUNT(*)").From("contracts")
	if tenantID > 0 {
		sb = sb.Where(pgq.Expr("tenant_id = ?", tenantID))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", tenantID))
	}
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
	list, _ := postgres.Select[entity.Contract](ctx, globals.DB.Pool, sb)
	if list == nil {
		list = []entity.Contract{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// ==================== 合同 · 租户端 ====================

// MyContracts GET /v1/contracts
func MyContracts(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	listContracts(ctx, c, tid)
}

// MyContractDetail GET /v1/contracts/:id
func MyContractDetail(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	sb := pgq.Select("*").From("contracts").
		Where(pgq.Expr("id = ?", id)).Where(pgq.Expr("tenant_id = ?", tid))
	row, ok := postgres.Get[entity.Contract](globals.DB.Pool, ctx, sb)
	if !ok {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}

// SignContract POST /v1/contracts/:id/sign
func SignContract(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	ret := contract_service.Sign(ctx, tid, id, c.ClientIP(), string(c.UserAgent()))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminContracts GET /v1/admin/contracts
func AdminContracts(ctx context.Context, c *app.RequestContext) {
	tid := int64(0)
	if v := c.Query("tenant_id"); v != "" {
		// 吞掉 ParseInt 的错误就等于把 tenant_id=abc 解释成 tenant_id=0，
		// 而 0 在 listContracts 里的语义是"不按租户过滤" —— 一个打错的
		// 筛选条件会把全平台的合同列出来。宁可 400。
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil || parsed <= 0 {
			utils.BadRequest(ctx, c, fmt.Errorf("tenant_id 必须是正整数"))
			return
		}
		tid = parsed
	}
	listContracts(ctx, c, tid)
}
