package service_instance_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/service_instance"
)

// InstanceClientExtras 客户端实例详情 / 列表在 proto 字段之外平铺带出的字段（2.6.1 #110）。
//
// 不改 proto（同 sync_pending、product_line 的做法）：handler 把它和 ServiceInstanceInfo 一起嵌进回包，
// JSON 里原字段一个不少，只多这几个键。
type InstanceClientExtras struct {
	// CustomerNote 客户自己写的备注（A2），没写过是空串
	CustomerNote string `json:"customer_note"`
	// RegionCountryCode 地域国旗用的 ISO 3166-1 两位大写字母（A11，来自地域「国家」），认不出 / 没归地域是空串
	RegionCountryCode string `json:"region_country_code"`
}

// ClientExtrasOf 整页批量取（固定条数的查询，与行数无关）。
func ClientExtrasOf(ctx context.Context, list []*service_instance.ServiceInstanceInfo) map[int64]InstanceClientExtras {
	out := map[int64]InstanceClientExtras{}
	ids := make([]int64, 0, len(list))
	regionIDs := []int64{}
	seen := map[int64]bool{}
	for _, it := range list {
		if it != nil && it.Id > 0 {
			ids = append(ids, it.Id)
			if it.RegionId > 0 && !seen[it.RegionId] {
				seen[it.RegionId] = true
				regionIDs = append(regionIDs, it.RegionId)
			}
		}
	}
	if len(ids) == 0 {
		return out
	}
	notes := CustomerNotesOf(ctx, ids)
	countries := regionCountryCodes(ctx, regionIDs)
	for _, it := range list {
		if it == nil {
			continue
		}
		out[it.Id] = InstanceClientExtras{CustomerNote: notes[it.Id], RegionCountryCode: countries[it.RegionId]}
	}
	return out
}

// ClientExtraOf 单个实例（详情页）。
func ClientExtraOf(ctx context.Context, info *service_instance.ServiceInstanceInfo) InstanceClientExtras {
	if info == nil {
		return InstanceClientExtras{}
	}
	return ClientExtrasOf(ctx, []*service_instance.ServiceInstanceInfo{info})[info.Id]
}
