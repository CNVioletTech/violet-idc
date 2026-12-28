package product_service

import (
	"context"

	"Printf/backend_template/pkg/plugin"
)

// mergeProvisionParams 编辑商品时把交上来的开通参数和库里的合起来。
//
//   - 字段表里有的键（插件声明的商品参数、接入点）：以交上来的为准，没带就是清空——页面清掉一项就是不带它；
//   - 字段表里没有的键（新建向导写的固定配置 cpu / memory_gb…、数据迁移带来的键）：页面看不见也不会交，
//     没带就保留原值；带了新值就改，明着传空才清掉。
//
// 换资源类型时旧渠道字段表里的键不带过去；固定配置各渠道通用，照样留着。
func mergeProvisionParams(old any, sent map[string]string, known map[string]bool) map[string]any {
	saved, _ := old.(map[string]any)
	savedText := anyToStringMap(old)
	out := mapToAny(sent)
	for k, v := range saved {
		if known[k] {
			continue
		}
		got, ok := sent[k]
		switch {
		case !ok, got != "" && got == savedText[k]: // 没带，或者把读到的原样带了回来：留原值（连类型一起）
			out[k] = v
		case got == "":
			delete(out, k)
		}
	}
	return out
}

// provisionParamKeys 这几个资源类型的开通参数字段表里都有哪些键，加上单独渲染的接入点。
func (s *ProductService) provisionParamKeys(ctx context.Context, resourceTypeIDs ...int64) map[string]bool {
	keys := map[string]bool{"endpoint_id": true}
	for _, id := range resourceTypeIDs {
		rt := s.productRepo.GetCloudResourceTypeByID(ctx, id)
		if rt == nil {
			continue
		}
		p, ok := plugin.Get(rt.ProvisionerType)
		if !ok {
			continue
		}
		for _, f := range p.Manifest().ProductParamSchema {
			keys[f.Key] = true
		}
	}
	return keys
}
