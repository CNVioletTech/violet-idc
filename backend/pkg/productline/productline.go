// Package productline 系统自带的固定产品线（域名、企业邮箱…）登记表。
//
// 这些产品线不是商品目录里的商品（资源类型那种产品线见 biz/service/productline_service），
// 是否可用取决于有没有启用对应的上游插件（注册商、邮箱服务商）。业务包在 init() 里 Register，
// 前端打 GET /api/v1/product-lines 一次拿全（资源类型线 + 固定线），决定菜单、入口、
// 购买页显不显示。业务包被 build tag 剔除时，这里就不会有它那一行。
//
// 接入示例（企业邮箱）：
//
//	productline.Register(productline.Line{
//		Key: "mail", Title: "企业邮箱", Sort: 110,
//		Status: func(ctx context.Context) productline.Status { ... },          // 必填：现在能不能用
//		Count:  func(ctx context.Context, tenantID int64) int64 { ... },        // 可选：某客户有几个（邮箱域 / 账号数）
//		AdminCount: func(ctx context.Context) int64 { ... },                    // 可选：全平台有几个
//	})
//
// 名称、图标、排序、是否显示，管理员可以在后台「产品线」里改（存 product_line_settings），
// 这里给的是默认值。
package productline

import (
	"context"
	"sort"
	"sync"
)

// Status 一条产品线的状态。
type Status struct {
	// Available 能不能卖（新购入口：访客页头、购物车里的「注册域名 / 购买邮箱」）
	Available bool `json:"available"`
	// Entry 客户中心的入口在不在（菜单、「我的域名 / 邮箱」页面）：能卖时一定在；不能卖但已有的还能管时
	// 也在——收费的注册商 / 邮箱服务商授权停了，只暂停新单，已有域名、邮箱照常续费、改解析（主人 Q84）。
	// 老前端只认 available，照旧把整条线藏掉。
	Entry  bool   `json:"entry"`
	Reason string `json:"reason,omitempty"` // 不可用的原因（给管理员看的，前端可不显示）
	Detail any    `json:"detail,omitempty"` // 业务自己的细节（如域名：在售后缀数、能力开关）
}

// Line 一条产品线。
type Line struct {
	Key    string
	Title  string // 默认名称
	Sort   int    // 默认排序
	Status func(ctx context.Context) Status
	// 以下可选
	Icon       string                                          // 默认内置图标 key（如 icons-product-mail）；空 = 按 Kind 取默认
	Kind       string                                          // 面板种类；空 = 与 Key 相同（domain / mail）
	Count      func(ctx context.Context, tenantID int64) int64 // 某客户在这条线下有几个
	AdminCount func(ctx context.Context) int64                 // 全平台有几个
}

// View 只看可用性的一行（GET /api/v1/domain/availability 这类接口用）。
type View struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Status
}

var (
	mu    sync.RWMutex
	lines = map[string]Line{}
)

// Register 登记一条产品线（同 key 覆盖）。
func Register(l Line) {
	if l.Key == "" || l.Status == nil {
		return
	}
	mu.Lock()
	lines[l.Key] = l
	mu.Unlock()
}

// Lines 全部已登记的产品线（按 Sort、Key 排序）。
func Lines() []Line {
	mu.RLock()
	all := make([]Line, 0, len(lines))
	for _, l := range lines {
		all = append(all, l)
	}
	mu.RUnlock()
	sort.Slice(all, func(i, j int) bool {
		if all[i].Sort != all[j].Sort {
			return all[i].Sort < all[j].Sort
		}
		return all[i].Key < all[j].Key
	})
	return all
}

// Get 取一条已登记的产品线。
func Get(key string) (Line, bool) {
	mu.RLock()
	defer mu.RUnlock()
	l, ok := lines[key]
	return l, ok
}

// List 全部产品线的当前状态（按 Sort、Key 排序）。
func List(ctx context.Context) []View {
	all := Lines()
	out := make([]View, 0, len(all))
	for _, l := range all {
		out = append(out, View{Key: l.Key, Title: l.Title, Status: l.Status(ctx)})
	}
	return out
}
