package fapiao_service

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/fapiao"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// 开票申请状态
const (
	fpPending  = 1 // 待开票
	fpIssued   = 2 // 已开票
	fpRejected = 3 // 已驳回
	fpCanceled = 4 // 已作废
)

const timeLayout = "2006-01-02 15:04:05"

func genRequestNo() string {
	return "FP" + strings.ToUpper(strconv.FormatInt(time.Now().UnixNano(), 36))
}

func toRequestInfo(r *entity.FapiaoRequest) *fapiao.FapiaoRequestInfo {
	snap := ""
	if r.TitleSnapshot != nil {
		if raw, err := sonic.Marshal(r.TitleSnapshot); err == nil {
			snap = string(raw)
		}
	}
	issued := ""
	if t := time.Time(r.IssuedAt); !t.IsZero() {
		issued = t.Format(timeLayout)
	}
	return &fapiao.FapiaoRequestInfo{
		Id:             r.Id,
		RequestNo:      r.RequestNo,
		TenantId:       r.TenantId,
		InvoiceId:      r.InvoiceId,
		InvoiceNo:      r.InvoiceNo,
		FapiaoType:     int32(r.FapiaoType),
		Amount:         r.Amount,
		TitleSnapshot:  snap,
		Status:         int32(r.Status),
		RejectReason:   r.RejectReason,
		FileUrl:        r.FileUrl,
		ExpressCompany: r.ExpressCompany,
		ExpressNo:      r.ExpressNo,
		Remark:         r.Remark,
		IssuedAt:       issued,
		CreatedAt:      r.CreatedAt.ToTime().Format(timeLayout),
	}
}

// CreateFapiaoRequest 对已支付账单申请开票
func (s *FapiaoService) CreateFapiaoRequest(ctx context.Context, c *app.RequestContext, req *fapiao.CreateFapiaoRequestReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}

	// 账单校验：归属本租户 + 已支付
	inv := s.invoiceRepo.FindByID(ctx, req.InvoiceId)
	if inv == nil || inv.TenantId != tenantID {
		return &resp, code.FapiaoInvoiceNotFound
	}
	if inv.Status != 1 { // 1=paid
		return &resp, code.FapiaoInvoiceNotPaid
	}

	// 抬头校验：归属本租户
	title := s.titleRepo.FindByID(ctx, req.TitleId)
	if title == nil || title.TenantId != tenantID {
		return &resp, code.FapiaoTitleNotFound
	}

	// 一张账单只允许一个有效申请（待开票/已开票）。
	// 这次 COUNT 是给用户的友好提示，**不是**去重保证：先查后插两步不在同一事务，
	// 并发提交必然穿透。真正的去重靠库上的部分唯一索引
	// uk_fapiao_requests_invoice_active，冲突在下面按「已申请」返回。
	var dup int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM fapiao_requests WHERE invoice_id = $1 AND status IN (1,2)`,
		req.InvoiceId).Scan(&dup)
	if dup > 0 {
		return &resp, code.FapiaoAlreadyRequested
	}

	// 抬头快照
	snapshot := map[string]any{
		"title_type":   title.TitleType,
		"title":        title.Title,
		"tax_no":       title.TaxNo,
		"bank_name":    title.BankName,
		"bank_account": title.BankAccount,
		"address":      title.Address,
		"phone":        title.Phone,
		"email":        title.Email,
	}

	// 可开票金额 = 实收 − 已退 − 已开。
	//
	// 原来直接取 inv.PaidAmount：账单退过款照样能开出全额发票（虚开），
	// 而账单退款此前既不回冲 paid_amount、也不改账单状态，所以 status=1
	// 这道闸拦不住。
	amount, ok2 := invoiceInvoiceableAmount(ctx, inv)
	if !ok2 {
		return &resp, code.FapiaoInvoiceNotPaid
	}
	ent := &entity.FapiaoRequest{
		RequestNo:     genRequestNo(),
		TenantId:      tenantID,
		UserId:        userID,
		InvoiceId:     inv.Id,
		InvoiceNo:     inv.InvoiceNo,
		FapiaoType:    int16(req.FapiaoType),
		Amount:        amount,
		TitleSnapshot: snapshot,
		Status:        fpPending,
		Remark:        req.GetRemark(),
	}
	if err := s.requestRepo.CreateChecked(ctx, ent); err != nil {
		if repo.IsUniqueViolation(err) {
			// 并发下另一笔申请先落库（部分唯一索引拦下这一笔）
			return &resp, code.FapiaoAlreadyRequested
		}
		hlog.CtxErrorf(ctx, "fapiao: create request failed invoice=%d: %v", inv.Id, err)
		return &resp, code.FapiaoRequestCreateFailed
	}
	return &resp, code.FapiaoSuccess
}

// ListFapiaoRequest 我的开票申请
func (s *FapiaoService) ListFapiaoRequest(ctx context.Context, c *app.RequestContext, req *fapiao.ListFapiaoRequestReq) (*fapiao.ListFapiaoRequestResp, int) {
	var resp fapiao.ListFapiaoRequestResp
	resp.List = []*fapiao.FapiaoRequestInfo{}

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	res := s.requestRepo.FindList(ctx, &repo.FapiaoRequestFindListReq{
		Page: req.Page, Limit: req.Limit, TenantId: &tenantID, Status: req.Status,
	})
	if res == nil {
		return &resp, code.FapiaoSuccess
	}
	for i := range res.List {
		resp.List = append(resp.List, toRequestInfo(&res.List[i]))
	}
	resp.Count = res.Count
	return &resp, code.FapiaoSuccess
}

// CancelFapiaoRequest 撤销待开票申请
func (s *FapiaoService) CancelFapiaoRequest(ctx context.Context, c *app.RequestContext, req *fapiao.CancelFapiaoRequestReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	_, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.FapiaoUserIdentityMissing
	}
	ent := s.requestRepo.FindByID(ctx, req.Id)
	if ent == nil || ent.TenantId != tenantID {
		return &resp, code.FapiaoRequestNotFound
	}
	if ent.Status != fpPending {
		return &resp, code.FapiaoNotPending
	}
	ent.Status = fpCanceled
	if !s.requestRepo.Update(ctx, ent) {
		return &resp, code.FapiaoRequestCreateFailed
	}
	return &resp, code.FapiaoSuccess
}

// ==================== 管理端 ====================

// AdminListFapiaoRequest 开票申请列表（带租户名）
func (s *FapiaoService) AdminListFapiaoRequest(ctx context.Context, c *app.RequestContext, req *fapiao.AdminListFapiaoRequestReq) (*fapiao.ListFapiaoRequestResp, int) {
	var resp fapiao.ListFapiaoRequestResp
	resp.List = []*fapiao.FapiaoRequestInfo{}

	// 类型筛选下沉到 SQL：内存过滤只作用于当前页，会让 count（全表数）与 list（过滤后）对不上，
	// 导致分页总数虚高、翻页出现空页。仓储的 FindList 对 fapiao_type 已同时过滤 list 和 count。
	var fapiaoType *int32
	if req.FapiaoType != nil && *req.FapiaoType > 0 {
		fapiaoType = req.FapiaoType
	}
	res := s.requestRepo.FindList(ctx, &repo.FapiaoRequestFindListReq{
		Page: req.Page, Limit: req.Limit,
		Status: req.Status, TenantId: req.TenantId, RequestNo: req.RequestNo,
		FapiaoType: fapiaoType,
	})
	if res == nil {
		return &resp, code.FapiaoSuccess
	}
	for i := range res.List {
		resp.List = append(resp.List, toRequestInfo(&res.List[i]))
	}
	// 原来是按 tenant_id 缓存后逐个 FindByID：同一租户的多张申请只查一次，
	// 但管理端本就是跨租户列表，每行租户都不同时缓存命中率为 0，退化成 N+1。
	// 改成一次批量查（见 repo.EnrichTenantIdentity），与行数无关。
	repo.EnrichTenantIdentity(ctx, resp.List,
		func(i *fapiao.FapiaoRequestInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *fapiao.FapiaoRequestInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
		})
	resp.Count = res.Count
	return &resp, code.FapiaoSuccess
}

// AdminIssueFapiao 开票：电子须填文件地址；纸质须填快递信息
func (s *FapiaoService) AdminIssueFapiao(ctx context.Context, c *app.RequestContext, req *fapiao.AdminIssueFapiaoReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	ent := s.requestRepo.FindByID(ctx, req.Id)
	if ent == nil {
		return &resp, code.FapiaoRequestNotFound
	}
	if ent.Status != fpPending {
		return &resp, code.FapiaoNotPending
	}
	fileURL := strings.TrimSpace(req.GetFileUrl())
	if fileURL != "" && !validFileURL(fileURL) {
		return &resp, code.FapiaoFileURLInvalid
	}
	expressCo, expressNo := req.GetExpressCompany(), req.GetExpressNo()
	if ent.FapiaoType == 1 { // 电子普票
		if fileURL == "" {
			return &resp, code.FapiaoIssueInfoRequired
		}
	} else { // 纸质
		if expressCo == "" || expressNo == "" {
			return &resp, code.FapiaoIssueInfoRequired
		}
	}
	ent.FileUrl = fileURL
	ent.ExpressCompany = expressCo
	ent.ExpressNo = expressNo
	if r := req.GetRemark(); r != "" {
		ent.Remark = r
	}
	ent.Status = fpIssued
	ent.IssuedAt = types.ZeroNullJsonTime(time.Now())
	if !s.requestRepo.Update(ctx, ent) {
		return &resp, code.FapiaoIssueFailed
	}
	return &resp, code.FapiaoSuccess
}

// validFileURL 开票的文件地址：只接受 http / https、必须带主机名、最长 512（安全检查第 5 条，与付款凭证的校验同一写法，
// 见 payment_service.SubmitPaymentVoucher）。客户控制台会把它当链接打开，不校验的话能填 javascript: 之类的地址，
// 客户一点就在本站执行脚本。审批中心最后一步开票和原开票接口都走这里。
func validFileURL(raw string) bool {
	if len(raw) > 512 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// AdminRejectFapiao 驳回
func (s *FapiaoService) AdminRejectFapiao(ctx context.Context, c *app.RequestContext, req *fapiao.AdminRejectFapiaoReq) (*fapiao.CommonResp, int) {
	var resp fapiao.CommonResp

	ent := s.requestRepo.FindByID(ctx, req.Id)
	if ent == nil {
		return &resp, code.FapiaoRequestNotFound
	}
	if ent.Status != fpPending {
		return &resp, code.FapiaoNotPending
	}
	ent.Status = fpRejected
	ent.RejectReason = req.GetReason()
	if !s.requestRepo.Update(ctx, ent) {
		return &resp, code.FapiaoIssueFailed
	}
	return &resp, code.FapiaoSuccess
}

// invoiceInvoiceableAmount 计算一张账单还能开多少发票金额。
//
//	可开 = min(invoices.paid_amount, Σ成功支付 − Σ成功退款) − Σ已占用的开票申请
//
// 为什么要 min 两个口径：
//   - 新数据：退款审批会回冲 paid_amount（applyRefundSideEffects），两者相等；
//   - 历史数据：本次修复之前退掉的款没回冲过 paid_amount，那边还是全额，
//     只有支付/退款流水这一路能看出真实实收。取小的那个，两种数据都兜住。
//
// 已占用的申请只算 待开票(1)/已开票(2)——驳回和作废的要把额度放回来。
// 查询出错时返回 false（拒绝开票）而不是回落全额：开票是不可逆的对外凭证，
// 宁可让用户重试，也不能因为一次查询抖动就开出超额发票。
func invoiceInvoiceableAmount(ctx context.Context, inv *entity.Invoice) (string, bool) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return "", false
	}
	var netPaid, issued string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT (
		    COALESCE((SELECT SUM(p.amount) FROM payments p
		              WHERE p.related_type = 'invoice' AND p.related_id = $1 AND p.status = 1), 0)
		  - COALESCE((SELECT SUM(r.amount) FROM refunds r
		              JOIN payments p2 ON p2.id = r.payment_id
		              WHERE p2.related_type = 'invoice' AND p2.related_id = $1 AND r.status = 3), 0)
		)::text,
		COALESCE((SELECT SUM(f.amount) FROM fapiao_requests f
		          WHERE f.invoice_id = $1 AND f.status IN (1, 2)), 0)::text`,
		inv.Id).Scan(&netPaid, &issued); err != nil {
		hlog.CtxErrorf(ctx, "fapiao: 统计账单 %d 可开票金额失败: %v", inv.Id, err)
		return "", false
	}

	paid := money.Parse(inv.PaidAmount)
	net := money.Parse(netPaid)
	// 没有任何 payments 明细的历史账单（人工置已支付）：paid_amount 为 0 时
	// 回落 total_amount，保持既有行为。
	if !net.IsPositive() && !paid.IsPositive() {
		paid = money.Parse(inv.TotalAmount)
		net = paid
	} else if !net.IsPositive() {
		net = decimal.Zero
	}
	if net.LessThan(paid) {
		paid = net
	}
	avail := paid.Sub(money.Parse(issued))
	if !avail.IsPositive() {
		return "", false
	}
	return money.Format(avail), true
}
