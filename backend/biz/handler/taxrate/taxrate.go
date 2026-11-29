// Package taxrate 管理端税率设置接口（列表/新建/更新/删除）。
// 手写路由，见 internal/app/common_routes.go 注册。启用中的第一条为当前生效税率，
// 出账引擎按其计算 invoices.tax_amount（价内拆税或价外加税）。
package taxrate

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

type taxRateBody struct {
	Name        *string `json:"name"`
	Rate        *string `json:"rate"`
	IsInclusive *bool   `json:"is_inclusive"`
	Status      *int32  `json:"status"`
	Remark      *string `json:"remark"`
}

// ListTaxRates GET /v1/admin/tax-rates
func ListTaxRates(ctx context.Context, c *app.RequestContext) {
	res := repo.NewTaxRateRepo().FindList(ctx, &repo.TaxRateFindListReq{Page: 1, Limit: 100})
	list := []entity.TaxRate{}
	if res != nil {
		list = res.List
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}

// CreateTaxRate POST /v1/admin/tax-rates
func CreateTaxRate(ctx context.Context, c *app.RequestContext) {
	var b taxRateBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Name == nil || *b.Name == "" || b.Rate == nil {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	ent := &entity.TaxRate{
		Name:        *b.Name,
		Rate:        *b.Rate,
		IsInclusive: true,
		Status:      2,
	}
	if b.IsInclusive != nil {
		ent.IsInclusive = *b.IsInclusive
	}
	if b.Status != nil && *b.Status > 0 {
		ent.Status = int16(*b.Status)
	}
	if b.Remark != nil {
		ent.Remark = *b.Remark
	}
	if !repo.NewTaxRateRepo().Create(ctx, ent) {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// UpdateTaxRate PUT /v1/admin/tax-rates/:id
func UpdateTaxRate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r := repo.NewTaxRateRepo()
	ent := r.FindByID(ctx, id)
	if ent == nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var b taxRateBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Name != nil && *b.Name != "" {
		ent.Name = *b.Name
	}
	if b.Rate != nil && *b.Rate != "" {
		ent.Rate = *b.Rate
	}
	if b.IsInclusive != nil {
		ent.IsInclusive = *b.IsInclusive
	}
	if b.Status != nil && *b.Status > 0 {
		ent.Status = int16(*b.Status)
	}
	if b.Remark != nil {
		ent.Remark = *b.Remark
	}
	if !r.Update(ctx, ent) {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DeleteTaxRate DELETE /v1/admin/tax-rates/:id
func DeleteTaxRate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	r := repo.NewTaxRateRepo()
	if r.FindByID(ctx, id) == nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if !r.Delete(ctx, id) {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
