package coupon_policy

import (
	"strings"

	"Printf/backend_template/biz/model/entity"
)

// 券模板 extra 里的两个键（管理端建/改模板时随 extra 一起提交，见 docs/domain-api.md「优惠券适用范围」）：
//
//	ext_scopes: ["domain"]   券也适用于这些非商品业务（不勾 = 不适用，域名行默认不享受优惠券）
//	ext_only:   true         券**只**用于 ext_scopes 里的业务，商品行不参与
const (
	ExtraKeyExtScopes = "ext_scopes"
	ExtraKeyExtOnly   = "ext_only"
)

// ExtScopes 读模板勾选的非商品业务。ext_only 只在至少勾了一个业务时才生效，
// 否则一张「只用于(空)」的券等于废券，按没勾处理。
func ExtScopes(tpl *entity.CouponTemplate) (scopes map[string]bool, only bool) {
	scopes = map[string]bool{}
	if tpl == nil {
		return scopes, false
	}
	m := tpl.ExtraMap()
	switch v := m[ExtraKeyExtScopes].(type) {
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				scopes[strings.TrimSpace(s)] = true
			}
		}
	case []string:
		for _, s := range v {
			if strings.TrimSpace(s) != "" {
				scopes[strings.TrimSpace(s)] = true
			}
		}
	case string:
		for _, s := range strings.Split(v, ",") {
			if strings.TrimSpace(s) != "" {
				scopes[strings.TrimSpace(s)] = true
			}
		}
	}
	if len(scopes) > 0 {
		switch v := m[ExtraKeyExtOnly].(type) {
		case bool:
			only = v
		case string:
			only = v == "1" || strings.EqualFold(v, "true")
		case float64:
			only = v != 0
		}
	}
	return scopes, only
}
