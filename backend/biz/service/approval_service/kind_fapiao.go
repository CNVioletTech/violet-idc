package approval_service

// 开票申请跟着电子发票（商业版）：fapiao_service 只在商业版构建里，这一类也只在商业版登记。

import (
	"context"

	"Printf/backend_template/biz/model/hertz/fapiao"
	"Printf/backend_template/biz/service/fapiao_service"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app"
)

func init() {
	register(&Kind{
		Type: TypeFapiao, Title: "开票", Capability: edition.FinanceApprovalFapiao,
		ViewAuthority:    "admin:fapiao-requests:get",
		ApproveAuthority: "admin:fapiao-requests::issue:post",
		RejectAuthority:  "admin:fapiao-requests::reject:post",
		FinalFields:      []string{"file_url", "express_company", "express_no"},
		listSQL: `SELECT 'fapiao'::text AS biz_type, f.id AS biz_id, f.request_no::text AS biz_no, f.tenant_id,
		        f.amount::numeric::text AS amount, f.status::int AS raw_status,
		        CASE f.status WHEN 1 THEN 'pending' WHEN 2 THEN 'approved' WHEN 3 THEN 'rejected' ELSE 'closed' END AS status,
		        f.created_at, (CASE f.fapiao_type WHEN 1 THEN '电子普票' WHEN 2 THEN '纸质普票' WHEN 3 THEN '增值税专票' ELSE '发票' END
		         || CASE WHEN COALESCE(f.invoice_no, '') <> '' THEN ' · 账单 ' || f.invoice_no ELSE '' END)::text AS summary
		   FROM fapiao_requests f`,
		detail: func(ctx context.Context, id int64) (map[string]any, error) {
			return readDetail(ctx, `
				SELECT jsonb_build_object(
				  'request_no', f.request_no, 'invoice_id', f.invoice_id, 'invoice_no', COALESCE(f.invoice_no, ''),
				  'fapiao_type', f.fapiao_type, 'amount', f.amount::numeric::text,
				  'title_snapshot', COALESCE(f.title_snapshot, '{}'::jsonb), 'status', f.status,
				  'reject_reason', COALESCE(f.reject_reason, ''), 'file_url', COALESCE(f.file_url, ''),
				  'express_company', COALESCE(f.express_company, ''), 'express_no', COALESCE(f.express_no, ''),
				  'remark', COALESCE(f.remark, ''), 'issued_at', `+sqlTime("f.issued_at")+`,
				  'created_at', `+sqlTime("f.created_at")+`)::text
				FROM fapiao_requests f WHERE f.id = $1`, id)
		},
		// 与原接口同一个入口：电子票要文件地址、纸质票要快递信息，校验在原逻辑里
		execApprove: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			req := &fapiao.AdminIssueFapiaoReq{Id: id}
			if in.FileUrl != "" {
				v := in.FileUrl
				req.FileUrl = &v
			}
			if in.ExpressCompany != "" {
				v := in.ExpressCompany
				req.ExpressCompany = &v
			}
			if in.ExpressNo != "" {
				v := in.ExpressNo
				req.ExpressNo = &v
			}
			// 这一步的意见只进审批记录，不写进开票申请的备注（客户端能看到）
			_, ret := fapiao_service.Get().AdminIssueFapiao(ctx, c, req)
			return failUnless(ret)
		},
		execReject: func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail {
			_, ret := fapiao_service.Get().AdminRejectFapiao(ctx, c, &fapiao.AdminRejectFapiaoReq{Id: id, Reason: clip(in.Comment, 255)})
			return failUnless(ret)
		},
	})
}
