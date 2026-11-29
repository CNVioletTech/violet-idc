package data_transfer_service

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/bytedance/sonic"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestIsValidFieldName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected bool
	}{
		{"valid simple", "name", true},
		{"valid with underscore", "table_name", true},
		{"valid with digits", "field1", true},
		{"empty", "", false},
		{"with space", "field name", false},
		{"with semicolon", "field;DROP", false},
		{"with dash", "field-name", false},
		{"with dot", "field.name", false},
		{"with special", "field'", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isValidFieldName(tt.input)
			if result != tt.expected {
				t.Errorf("isValidFieldName(%q) = %v, want %v", tt.input, result, tt.expected)
			}
		})
	}
}

func TestApplyJSONFilters(t *testing.T) {
	// 模板声明过的列——过滤字段必须落在这个集合里
	allowed := map[string]bool{"status": true, "age": true, "deleted_at": true}

	// 合法过滤
	sb := pgq.Select("*").From("test_table")
	result, ok := applyJSONFilters(sb, `[{"field":"status","op":"=","value":"active"},{"field":"age","op":">","value":18}]`, allowed)
	if !ok {
		t.Fatal("valid filters should be accepted")
	}
	if _, args, err := result.SQL(); err != nil {
		t.Fatalf("SQL() failed: %v", err)
	} else if len(args) != 2 {
		t.Errorf("expected 2 args, got %d", len(args))
	}

	// IS NULL 不带参数
	result, ok = applyJSONFilters(sb, `[{"field":"deleted_at","op":"IS NULL","value":null}]`, allowed)
	if !ok {
		t.Fatal("IS NULL should be accepted")
	}
	if _, args, _ := result.SQL(); len(args) != 0 {
		t.Errorf("expected 0 args for IS NULL, got %d", len(args))
	}

	// 以下都必须**整体拒绝**，而不是悄悄跳过那一条：
	// 少一个过滤条件意味着导出范围变大，用户会拿到不该拿的数据。
	for name, filters := range map[string]string{
		"invalid json":  "invalid json",
		"unsafe op":     `[{"field":"status","op":"DROP TABLE","value":"x"}]`,
		"injected name": `[{"field":"status; DROP TABLE users","op":"=","value":"x"}]`,
		"not in tpl":    `[{"field":"price","op":"=","value":"1"}]`,
		"sensitive col": `[{"field":"password_hash","op":"=","value":"x"}]`,
	} {
		if _, ok := applyJSONFilters(sb, filters, allowed); ok {
			t.Errorf("%s: should be rejected", name)
		}
	}
}

func TestColumnDefParsing(t *testing.T) {
	columnsJSON := `[
		{"header":"姓名","field":"name","width":15},
		{"header":"年龄","field":"age","width":10,"import_field":"user_age"},
		{"header":"邮箱","field":"email","width":25}
	]`

	type columnDef struct {
		Header      string  `json:"header"`
		Field       string  `json:"field"`
		Width       float64 `json:"width"`
		ImportField string  `json:"import_field,omitempty"`
	}

	var columns []columnDef
	err := sonic.UnmarshalString(columnsJSON, &columns)
	if err != nil {
		t.Fatalf("UnmarshalString failed: %v", err)
	}

	if len(columns) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(columns))
	}

	if columns[0].Header != "姓名" || columns[0].Field != "name" {
		t.Errorf("unexpected column 0: %+v", columns[0])
	}

	if columns[1].ImportField != "user_age" {
		t.Errorf("expected import_field 'user_age', got '%s'", columns[1].ImportField)
	}

	if columns[2].Width != 25 {
		t.Errorf("expected width 25, got %f", columns[2].Width)
	}
}

// TestNormalizeCell 导出单元格的值必须是"人能读"的。
//
// 回归的是这个事故：rows.Values() 对 numeric 列返回 pgtype.Numeric，
// 而 excel.ExportMaps 用 fmt.Sprintf("%v") 拍平——导出的对账单里金额
// 全是 "{+12345 -2 false 0 true}" 这种结构体内部表示，整张表作废。
func TestNormalizeCell(t *testing.T) {
	num := func(unscaled int64, exp int32) pgtype.Numeric {
		return pgtype.Numeric{Int: big.NewInt(unscaled), Exp: exp, Valid: true}
	}

	cases := []struct {
		name string
		in   any
		want any
	}{
		{"numeric 两位小数", num(123456, -2), "1234.56"},
		{"numeric 负数", num(-5000, -2), "-50.00"},
		{"numeric 整数", num(42, 0), "42"},
		{"numeric NULL", pgtype.Numeric{}, ""},
		{"numeric 指针", &[]pgtype.Numeric{num(100, -1)}[0], "10.0"},
		{"numeric 空指针", (*pgtype.Numeric)(nil), ""},
		{"nil", nil, ""},
		{"[]byte", []byte("hello"), "hello"},
		{"string 原样", "abc", "abc"},
		{"int 原样", int64(7), int64(7)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeCell(tt.in); got != tt.want {
				t.Errorf("normalizeCell(%v) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}

	// time.Time 单独看：要的是 RFC3339，不是 Go 的默认打印格式
	ts := time.Date(2026, 8, 23, 10, 30, 0, 0, time.UTC)
	if got := normalizeCell(ts); got != "2026-08-23T10:30:00Z" {
		t.Errorf("normalizeCell(time) = %v", got)
	}

	// 关键回归点：转换后经 fmt.Sprintf("%v")（excel.ExportMaps 的做法）
	// 不能再出现结构体大括号
	if s := fmt.Sprintf("%v", normalizeCell(num(999999, -3))); strings.ContainsAny(s, "{}") {
		t.Errorf("numeric 仍然是结构体表示: %s", s)
	}
}
