// 本文件手写，不由 protoc-gen-entity 生成（生成器只写 *.entity.go）。

package entity

import (
	"strings"

	"github.com/bytedance/sonic"
)

// coupon_templates 表没有 code / currency / description / max_discount_amount 这四列，
// 但 HTTP 接口(AdminCreateCouponTemplateReq)声明了它们，运营填了却凭空消失。
//
// 为什么用 extra(jsonb) 承载而不是加真列：
//   - 加列要改 idl/entity/coupon_template.proto 并重跑 protoc-gen-entity + 迁移，
//     而代码生成链在开发机上跑不起来（generate.sh 依赖 bash4 的 mapfile）。
//     手改生成物会让 .proto 与 .entity.go 长期不一致，下次谁跑通生成就把改动冲掉。
//   - 这四个字段都不做 WHERE / ORDER BY / 唯一约束，没有索引诉求，jsonb 完全够用。
//
// 哪天需要"按 code 唯一"或"按 currency 分账"时再提升为真列，届时 extra 里的历史值
// 可以一条 UPDATE ... SET code = extra->>'code' 迁移过去。
const (
	couponExtraKeyCode              = "code"
	couponExtraKeyCurrency          = "currency"
	couponExtraKeyDescription       = "description"
	couponExtraKeyMaxDiscountAmount = "max_discount_amount"
)

// CouponTemplateExtra 是 extra 里被业务读取的那几个保留键。
// 其余键属于调用方自定义，读写时原样保留。
type CouponTemplateExtra struct {
	Code              string
	Currency          string
	Description       string
	MaxDiscountAmount string
}

// CouponTemplateExtraPatch 部分更新：nil 表示不动该键，空串表示删除该键。
// 与 HTTP 层的 optional 字段一一对应，避免"没传"被当成"清空"。
type CouponTemplateExtraPatch struct {
	Code              *string
	Currency          *string
	Description       *string
	MaxDiscountAmount *string
}

// ExtraMap 把 extra 列解成 map。
//
// 容忍多种运行时形态：pgx 扫 jsonb 到 any 字段可能给出 map，而业务代码里
// 也有直接塞 JSON 字符串的写法（见 tenant_service.submit_real_name）。
// 解不出来就返回空 map —— extra 是附属信息，不该让一行脏数据拖垮整个列表接口。
func (t *CouponTemplate) ExtraMap() map[string]any {
	if t == nil || t.Extra == nil {
		return map[string]any{}
	}
	switch v := t.Extra.(type) {
	case map[string]any:
		return v
	case string:
		return decodeCouponExtra([]byte(v))
	case []byte:
		return decodeCouponExtra(v)
	default:
		// 其它形态（如 json.RawMessage 之外的自定义类型）先转一圈 JSON 再解
		buf, err := sonic.Marshal(v)
		if err != nil {
			return map[string]any{}
		}
		return decodeCouponExtra(buf)
	}
}

func decodeCouponExtra(buf []byte) map[string]any {
	if len(buf) == 0 {
		return map[string]any{}
	}
	m := map[string]any{}
	if err := sonic.Unmarshal(buf, &m); err != nil {
		return map[string]any{}
	}
	return m
}

// ExtraFields 取出保留键。非字符串的值一律按"没填"处理，
// 不做 fmt.Sprint 兜底：max_discount_amount 会参与金额计算，宁可当作没设上限也不能猜。
func (t *CouponTemplate) ExtraFields() CouponTemplateExtra {
	m := t.ExtraMap()
	str := func(key string) string {
		if s, ok := m[key].(string); ok {
			return strings.TrimSpace(s)
		}
		return ""
	}
	return CouponTemplateExtra{
		Code:              str(couponExtraKeyCode),
		Currency:          str(couponExtraKeyCurrency),
		Description:       str(couponExtraKeyDescription),
		MaxDiscountAmount: str(couponExtraKeyMaxDiscountAmount),
	}
}

// PatchExtra 写回保留键，其余键原样保留。全部键都空时把 extra 置回 NULL，
// 避免表里堆一列 "{}"。
func (t *CouponTemplate) PatchExtra(p CouponTemplateExtraPatch) {
	if t == nil {
		return
	}
	m := t.ExtraMap()
	set := func(key string, val *string) {
		if val == nil {
			return
		}
		if v := strings.TrimSpace(*val); v != "" {
			m[key] = v
		} else {
			delete(m, key)
		}
	}
	set(couponExtraKeyCode, p.Code)
	set(couponExtraKeyCurrency, p.Currency)
	set(couponExtraKeyDescription, p.Description)
	set(couponExtraKeyMaxDiscountAmount, p.MaxDiscountAmount)

	if len(m) == 0 {
		t.Extra = nil
		return
	}
	// 存成 JSON 字符串而不是 map：pgx 对 any 形参要靠 OID 推断编码方式，
	// 字符串是本仓已验证过的写法（见 tenant_service.submit_real_name）。
	buf, err := sonic.Marshal(m)
	if err != nil {
		return // 序列化失败就保持原值，不能把已有的 extra 冲成空
	}
	t.Extra = string(buf)
}
