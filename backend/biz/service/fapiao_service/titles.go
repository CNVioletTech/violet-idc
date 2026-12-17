package fapiao_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/fapiao"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// identity 取当前用户与租户（tenant_resolver 已注入并惰性建租户）。
func identity(ctx context.Context, c *app.RequestContext) (userID, tenantID int64, ok bool) {
	userID, uok := middleware.GetUserIDFromClaims(ctx, c)
	if !uok || userID <= 0 {
		return 0, 0, false
	}
	if v, exists := c.Get("tenant_id"); exists {
		if t, isInt := v.(int64); isInt {
			tenantID = t
		}
	}
	if tenantID <= 0 {
		return 0, 0, false
	}
	return userID, tenantID, true
}

func toTitleInfo(t *entity.InvoiceTitle) *fapiao.InvoiceTitleInfo {
	return &fapiao.InvoiceTitleInfo{
		Id:          t.Id,
		TitleType:   int32(t.TitleType),
		Title:       t.Title,
		TaxNo:       t.TaxNo,
		BankName:    t.BankName,
		BankAccount: t.BankAccount,
		Address:     t.Address,
		Phone:       t.Phone,
		Email:       t.Email,
		IsDefault:   t.IsDefault,
	}
}

// ListInvoiceTitle 我的抬头
func (s *FapiaoService) ListInvoiceTitle(ctx context.Context, c *app.RequestContext, req *fapiao.ListInvoiceTitleReq) (*fapiao.ListInvoiceTitleResp, int) {
	var resp fapiao.ListInvoiceTitleResp
	resp.List = []*fapiao.InvoiceTitleInfo{}

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	res := s.titleRepo.FindList(ctx, &repo.InvoiceTitleFindListReq{Page: 1, Limit: 100, TenantId: &tenantID})
	if res == nil {
		return &resp, code.FapiaoSuccess
	}
	for i := range res.List {
		resp.List = append(resp.List, toTitleInfo(&res.List[i]))
	}
	return &resp, code.FapiaoSuccess
}

// CreateInvoiceTitle 新建抬头（企业抬头必须有税号；设默认时清掉其它默认）
func (s *FapiaoService) CreateInvoiceTitle(ctx context.Context, c *app.RequestContext, req *fapiao.CreateInvoiceTitleReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	if req.TitleType == 2 && req.GetTaxNo() == "" {
		return &resp, code.FapiaoTitleTaxNoRequired
	}

	ent := &entity.InvoiceTitle{
		TenantId:    tenantID,
		TitleType:   int16(req.TitleType),
		Title:       req.GetTitle(),
		TaxNo:       req.GetTaxNo(),
		BankName:    req.GetBankName(),
		BankAccount: req.GetBankAccount(),
		Address:     req.GetAddress(),
		Phone:       req.GetPhone(),
		Email:       req.GetEmail(),
		IsDefault:   req.GetIsDefault(),
	}
	if ent.IsDefault {
		s.clearDefault(ctx, tenantID)
	}
	if !s.titleRepo.Create(ctx, ent) {
		return &resp, code.FapiaoTitleCreateFailed
	}
	return &resp, code.FapiaoSuccess
}

// UpdateInvoiceTitle 更新抬头
func (s *FapiaoService) UpdateInvoiceTitle(ctx context.Context, c *app.RequestContext, req *fapiao.UpdateInvoiceTitleReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	ent := s.titleRepo.FindByID(ctx, req.Id)
	if ent == nil || ent.TenantId != tenantID {
		return &resp, code.FapiaoTitleNotFound
	}
	if req.TitleType != nil && *req.TitleType >= 1 && *req.TitleType <= 2 {
		ent.TitleType = int16(*req.TitleType)
	}
	if req.Title != nil && *req.Title != "" {
		ent.Title = *req.Title
	}
	if req.TaxNo != nil {
		ent.TaxNo = *req.TaxNo
	}
	if req.BankName != nil {
		ent.BankName = *req.BankName
	}
	if req.BankAccount != nil {
		ent.BankAccount = *req.BankAccount
	}
	if req.Address != nil {
		ent.Address = *req.Address
	}
	if req.Phone != nil {
		ent.Phone = *req.Phone
	}
	if req.Email != nil {
		ent.Email = *req.Email
	}
	if ent.TitleType == 2 && ent.TaxNo == "" {
		return &resp, code.FapiaoTitleTaxNoRequired
	}
	if req.IsDefault != nil && *req.IsDefault && !ent.IsDefault {
		s.clearDefault(ctx, tenantID)
		ent.IsDefault = true
	}
	if !s.titleRepo.Update(ctx, ent) {
		return &resp, code.FapiaoTitleUpdateFailed
	}
	return &resp, code.FapiaoSuccess
}

// DeleteInvoiceTitle 删除抬头
func (s *FapiaoService) DeleteInvoiceTitle(ctx context.Context, c *app.RequestContext, req *fapiao.DeleteInvoiceTitleReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	ent := s.titleRepo.FindByID(ctx, req.Id)
	if ent == nil || ent.TenantId != tenantID {
		return &resp, code.FapiaoTitleNotFound
	}
	if !s.titleRepo.Delete(ctx, req.Id) {
		return &resp, code.FapiaoTitleDeleteFailed
	}
	return &resp, code.FapiaoSuccess
}

// clearDefault 清除租户现有默认抬头标记。
func (s *FapiaoService) clearDefault(ctx context.Context, tenantID int64) {
	if globals.DB != nil && globals.DB.Pool != nil {
		_, _ = globals.DB.Pool.Exec(ctx,
			`UPDATE invoice_titles SET is_default = false WHERE tenant_id = $1 AND is_default`, tenantID)
	}
}
