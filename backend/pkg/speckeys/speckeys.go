// Package speckeys 规格里服务端自己用的内部键（以 _ 开头：_route_id 线路、_domain_id 可用区、_addons 增值服务明细……）。
//
// 这些键只在库里的快照（order_items.specs_snapshot、service_instances.specs、cart_items.specs）里用，
// 客户传进来的同名键在白名单校验时就被剔除（service_instance_service.ValidatePurchaseSpecs）。
// 出口分两种，库里的快照都不动：
//   - **接口返回**（订单、实例、购物车、开通结果页；客户端、管理端、开放接口共用这些出口）用 Response：
//     去掉内部键，但**保留 _addons**——它是已发布的开发者文档里写明的字段（买了哪些增值服务、单价），
//     订单和实例接口里没有别的字段能替代。线路、可用区另有单独的字段（route_id / domain_id）。
//   - **发给开通插件 / 上游**的开通、变配请求用 Public：内部键全部去掉。
package speckeys

import "strings"

// IsInternal 是不是服务端内部键。
func IsInternal(key string) bool { return strings.HasPrefix(key, "_") }

// Public 去掉内部键的副本（只去最外层，值原样）。nil / 空进来返回 nil / 原样的空 map；没有内部键时也返回副本，
// 调用方可以放心改。
func Public(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if !IsInternal(k) {
			out[k] = v
		}
	}
	return out
}

// KeyAddons 增值服务明细。接口返回里保留（见包注释）。
const KeyAddons = "_addons"

// Response 接口返回用的副本：去掉内部键，保留 _addons。nil 进 nil 出。
func Response(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if !IsInternal(k) || k == KeyAddons {
			out[k] = v
		}
	}
	return out
}

// ResponseAny 同 Response，入参是 jsonb 取出来的 any（不是 map 的原样返回）。
func ResponseAny(v any) any {
	if m, ok := v.(map[string]any); ok {
		return Response(m)
	}
	return v
}

// PublicAny 同 Public，入参是 jsonb 取出来的 any（不是 map 的原样返回）。
func PublicAny(v any) any {
	if m, ok := v.(map[string]any); ok {
		return Public(m)
	}
	return v
}
