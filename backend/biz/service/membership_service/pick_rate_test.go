package membership_service

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) *decimal.Decimal { v := decimal.RequireFromString(s); return &v }

func TestPickRate(t *testing.T) {
	def := decimal.RequireFromString("0.9")
	cases := []struct {
		name         string
		product, cat *decimal.Decimal
		want         string
	}{
		{"都没配用等级默认", nil, nil, "0.9"},
		{"只配了分类", nil, d("0.8"), "0.8"},
		{"商品专属优先于分类", d("0.7"), d("0.8"), "0.7"},
		{"商品设为 1 表示不参与折扣，哪怕分类和默认都有折扣", d("1"), d("0.8"), "1"},
	}
	for _, c := range cases {
		if got := pickRate(def, c.product, c.cat); !got.Equal(decimal.RequireFromString(c.want)) {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}
