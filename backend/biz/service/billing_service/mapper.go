package billing_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/billing"
	"Printf/backend_template/biz/model/repo"
)

// invoiceTypeEnum 把 invoices.invoice_type 的字符串映射成 proto 的 int32
// （proto 注释：1周期账单 2按量账单 3调整账单）。
//
// 实体列注释写的是 subscription/usage/one_time，出账引擎实际写入的是 'periodic'，
// 两套词都在库里存在，所以两套都收录。
var invoiceTypeEnum = map[string]int32{
	"periodic":     1,
	"subscription": 1,
	"usage":        2,
	"one_time":     3,
	"adjustment":   3,
}

// fillInvoiceInfo 回填泛型拷贝拿不到的账单字段。
//
//   - invoice_type：视图里是字符串、proto 是 int32 枚举，名字也不同，
//     实测库里 invoice_type='periodic' 而接口返回 0；
//   - items[].quantity：视图字段名是 UsageQuantity，proto 是 Quantity，
//     名字对不上被静默丢弃，实测库里 usage_quantity=59.5 而接口返回空串，
//     账单明细的「数量」列恒为空，用户核对不了用量。
//
// currency 只要视图里带上同名字段就能自动拷过去，不需要在这里再赋一次。
func fillInvoiceInfo(info *billing.InvoiceInfo, view *repo.InvoiceView) {
	if info == nil || view == nil {
		return
	}
	info.InvoiceType = invoiceTypeEnum[view.InvoiceTypeName]
	for i, item := range info.Items {
		if item == nil || i >= len(view.Items) || view.Items[i] == nil {
			continue
		}
		if item.Quantity == "" {
			item.Quantity = view.Items[i].UsageQuantity
		}
	}
}

func fillInvoiceInfos(infos []*billing.InvoiceInfo, views []repo.InvoiceView) {
	if len(infos) != len(views) {
		return
	}
	for i, info := range infos {
		fillInvoiceInfo(info, &views[i])
	}
}

// enrichInvoiceIdentities 补齐管理端账单列表的租户名与归属用户。
//
// invoices 只有 tenant_id，账单列表里恒为 "#638"；
// 催缴时要联系谁、这单属于哪家公司都得另开页面查。
// 归属用户经 tenants.user_id 反查（invoices 没有 user_id 列）。
// 整页只多一次查询，见 repo.EnrichTenantIdentity。
func enrichInvoiceIdentities(ctx context.Context, infos []*billing.InvoiceInfo) {
	repo.EnrichTenantIdentity(ctx, infos,
		func(i *billing.InvoiceInfo) int64 {
			if i == nil {
				return 0
			}
			return i.TenantId
		},
		func(i *billing.InvoiceInfo, id repo.TenantIdentity) {
			i.TenantName = id.TenantName
			i.UserId = id.UserId
			i.Username = id.Username
		})
}
