package mail_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/search_service"
	"Printf/backend_template/pkg/productline"
)

// LineStatus 企业邮箱产品线当前是否可用（GET /api/v1/product-lines 里 key=mail 那一行的 detail）。
type LineStatus struct {
	// Available 能不能卖：有能接新单的服务商、有在售有价的版本（访客页头、购物车的「购买邮箱」看它）
	Available bool `json:"available"`
	// Entry 客户中心的入口在不在：能卖，或者服务商开着、只是授权停了（已开通的邮箱照常续费、加用户，主人 Q84）
	Entry  bool   `json:"entry"`
	Reason string `json:"reason,omitempty"`
	// EditionCount 在售版本数
	EditionCount int `json:"edition_count"`
	// Features 已启用服务商的能力并集（某个邮箱具体支持什么看邮箱详情里的 features）
	Features Features `json:"features"`
	// MinUsers 在售版本里最少的起购用户数
	MinUsers int `json:"min_users"`
	// TestMode 当前只有测试用服务商（mail_mock）：前端可以显示「测试环境」提示
	TestMode bool `json:"test_mode"`
	// Notice 下单页的购买须知（开通后不退款等）
	Notice PurchaseNotice `json:"notice"`
}

// lineAvailable 计算产品线状态：启用了邮箱服务商插件、且有在售有价的版本才能卖；
// 服务商开着、只是授权停了，不能卖但入口留着（主人 Q84）。
func lineAvailable(ctx context.Context) LineStatus {
	st := lineSellable(ctx)
	if !st.Available && anySuspendedProvider() {
		st.Entry = true
		st.Reason = "邮箱服务商插件授权不可用：暂停新开通，已开通的邮箱照常续费、加用户和管理"
	}
	return st
}

// lineSellable 能不能卖（能卖一定有入口）。
func lineSellable(ctx context.Context) LineStatus {
	s := LoadSettings(ctx)
	st := LineStatus{Notice: purchaseNotice(s)}
	provs := usableProviders(ctx)
	if len(provs) == 0 {
		st.Reason = "没有已启用的邮箱服务商插件"
		return st
	}
	allTest := true
	for _, p := range provs {
		p := p
		if !p.Info.TestOnly {
			allTest = false
		}
		f := featuresOf(ctx, &p)
		st.Features.UpgradeEdition = st.Features.UpgradeEdition || f.UpgradeEdition
		st.Features.ChangeDomain = st.Features.ChangeDomain || f.ChangeDomain
	}
	st.TestMode = allTest
	for _, e := range PublicEditions(ctx).List {
		st.EditionCount++
		if st.MinUsers == 0 || e.MinUsers < st.MinUsers {
			st.MinUsers = e.MinUsers
		}
	}
	if st.EditionCount == 0 {
		st.Reason = "还没有在售的邮箱版本"
		return st
	}
	st.Available = true
	st.Entry = true
	return st
}

// Availability 企业邮箱产品线是否可用。
func Availability(ctx context.Context) LineStatus { return lineAvailable(ctx) }

func init() {
	productline.Register(productline.Line{
		Key: "mail", Title: "企业邮箱", Sort: 110,
		Status: func(ctx context.Context) productline.Status {
			st := lineAvailable(ctx)
			return productline.Status{Available: st.Available, Entry: st.Entry, Reason: st.Reason, Detail: st}
		},
		Count:      func(ctx context.Context, tenantID int64) int64 { return countMailboxes(ctx, tenantID) },
		AdminCount: func(ctx context.Context) int64 { return countMailboxes(ctx, 0) },
	})
	// 顶栏全局搜索的「企业邮箱」一类（排在域名之后）
	search_service.RegisterUserSource(search_service.UserSource{
		Type: "mail", Label: "企业邮箱", Order: 26, Search: searchSource,
	})
}

var statusLabels = map[string]string{
	entity.MailStatusPendingDomain: "待绑定域名", entity.MailStatusOpening: "开通中", entity.MailStatusActive: "正常",
	entity.MailStatusExpired: "已过期", entity.MailStatusFailed: "开通失败", entity.MailStatusClosed: "已关闭",
}

// StatusLabel 邮箱状态的中文名。
func StatusLabel(s string) string { return nonEmpty(statusLabels[s], s) }

func searchSource(ctx context.Context, q search_service.UserQuery) ([]search_service.Hit, error) {
	limit := q.Limit
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	list, _ := ListMailboxes(ctx, MailboxFilter{TenantID: q.TenantID, Keyword: q.Keyword, Limit: limit})
	out := make([]search_service.Hit, 0, len(list))
	for _, m := range list {
		title := nonEmpty(m.UnicodeDomain, m.Domain)
		if title == "" {
			title = "企业邮箱（未绑定域名）"
		}
		sub := m.EditionTitle + " · " + itoa(m.Users) + " 用户 · " + StatusLabel(m.Status)
		if t := time.Time(m.ExpiresAt); !t.IsZero() {
			sub += " · 到期 " + t.Local().Format("2006-01-02")
		}
		out = append(out, search_service.Hit{Id: m.Id, Title: title, Subtitle: sub,
			Extra: map[string]any{"mailbox_id": m.Id, "domain": m.Domain, "status": m.Status}})
	}
	return out, nil
}
