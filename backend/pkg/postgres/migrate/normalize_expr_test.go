package migrate

import "testing"

// 部分索引 WHERE status = 'pending'：实体写法与 pg_get_expr 回读写法必须归一成同一个串，
// 否则每次启动都会 DROP + CREATE 这条索引（第二次迁移出现 DROP INDEX）。
func TestNormalizeExpression_PartialIndexTextCast(t *testing.T) {
	cases := []struct{ entity, db string }{
		{"status = 'pending'", "((status)::text = 'pending'::text)"},
		{"status IN (1, 2)", "(status = ANY (ARRAY[1, 2]))"},
	}
	for _, c := range cases {
		if a, b := normalizeExpression(c.entity), normalizeExpression(c.db); a != b {
			t.Fatalf("normalize mismatch: entity %q → %q, db %q → %q", c.entity, a, c.db, b)
		}
	}
}
