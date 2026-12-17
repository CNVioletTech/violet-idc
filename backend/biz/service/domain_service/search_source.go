package domain_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/search_service"
)

// 顶栏全局搜索的「域名」一类（type=domain，排在实例之后、订单之前）。
// 跟着域名模块走（和模块在同一个包里登记）。
func init() {
	search_service.RegisterUserSource(search_service.UserSource{
		Type: "domain", Label: "域名", Order: 25, Search: searchSource,
	})
}

var domainStatusLabels = map[string]string{
	entity.DomainStatusPending: "注册中", entity.DomainStatusTransferring: "转入中", entity.DomainStatusActive: "正常",
	entity.DomainStatusExpired: "已过期", entity.DomainStatusRedemption: "赎回期", entity.DomainStatusDeleted: "已删除",
}

func searchSource(ctx context.Context, q search_service.UserQuery) ([]search_service.Hit, error) {
	list := SearchTenantDomains(ctx, q.TenantID, q.Keyword, q.Limit)
	out := make([]search_service.Hit, 0, len(list))
	for _, d := range list {
		title := d.UnicodeName
		if title == "" {
			title = d.Name
		}
		sub := domainStatusLabels[d.Status]
		if t := time.Time(d.ExpiresAt); !t.IsZero() {
			sub += " · 到期 " + t.Local().Format("2006-01-02")
		}
		out = append(out, search_service.Hit{
			Id: d.Id, Title: title, Subtitle: sub,
			Extra: map[string]any{"domain_id": d.Id, "name": d.Name, "unicode_name": d.UnicodeName, "status": d.Status},
		})
	}
	return out, nil
}
