package postgres

import "testing"

// ClampPage 必须把 OFFSET 钳在 MaxPageOffset 之内。
// 只钳 page/limit 各自上限的话，100000 × 500 = 5000 万行 OFFSET 照样能发出去，
// 而 PostgreSQL 的 OFFSET 是先扫再丢——单条请求就能打满数据库。
func TestClampPageBoundsOffset(t *testing.T) {
	cases := []struct {
		name        string
		page, limit int32
	}{
		{"最大页 × 最大页长", 100000, 500},
		{"最大页 × 小页长", 100000, 20},
		{"越界页码", 1 << 30, 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, l := ClampPage(tc.page, tc.limit)
			if off := (int64(p) - 1) * int64(l); off > int64(MaxPageOffset) {
				t.Fatalf("offset=%d 超过上限 %d (page=%d limit=%d)", off, MaxPageOffset, p, l)
			}
			if p < 1 || l < 1 {
				t.Fatalf("钳制后出现非法值: page=%d limit=%d", p, l)
			}
		})
	}
}

// 正常翻页不能被这条新规则动到——它每天服务的是绝大多数请求。
func TestClampPageLeavesNormalPagesAlone(t *testing.T) {
	for _, tc := range []struct{ page, limit int32 }{{1, 20}, {5, 100}, {400, 500}, {2000, 100}} {
		p, l := ClampPage(tc.page, tc.limit)
		if p != tc.page || l != tc.limit {
			t.Errorf("ClampPage(%d, %d) = (%d, %d)，正常翻页被改动了", tc.page, tc.limit, p, l)
		}
	}
}
