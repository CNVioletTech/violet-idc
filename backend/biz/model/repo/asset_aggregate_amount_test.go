package repo

import (
	"strconv"
	"testing"

	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// 本文件覆盖 asset_aggregate_repo.go 里两个金额工具函数。
//
// 它们是 asset_accounts.balance / frozen_amount / total_recharged / total_consumed
// 以及 asset_transactions 金额列的唯一写入路径，全部是 numeric(16,4)。
// 之前这里是全项目唯一绕过 pkg/money 的地方（strconv.ParseFloat + %.4f）。

// TestAddAssetAmount 钉住加减、空值、精度与错误传播。
func TestAddAssetAmount(t *testing.T) {
	cases := []struct {
		name    string
		a, b    string
		want    string
		wantErr bool
	}{
		// 基本加减。b 为负即扣款——调用方（Adjust）就是靠这个做负数扣款的。
		{"普通加法", "100.0000", "50.0000", "150.0000", false},
		{"负数即扣款", "100.0000", "-30.0000", "70.0000", false},
		{"扣成负数不在这里拦", "10.0000", "-30.0000", "-20.0000", false},
		{"加到零", "-30.0000", "30.0000", "0.0000", false},

		// 空串按 0 处理：账户刚建时 total_recharged 可能是空字符串扫进来的。
		{"左侧空串按零", "", "50.0000", "50.0000", false},
		{"右侧空串按零", "100.0000", "", "100.0000", false},
		{"两侧空串", "", "", "0.0000", false},

		// 输出恒为 4 位小数。用 Format4 而不是 money.Format 的 2 位，
		// 否则按量计费产生的分位以下金额会被直接抹掉。
		{"补齐到四位", "1", "2", "3.0000", false},
		{"分位以下必须留住", "0.0000", "0.0001", "0.0001", false},
		{"厘位累加不被抹掉", "0.0001", "0.0002", "0.0003", false},
		{"整数输入", "100", "0.5", "100.5000", false},

		// 超过 4 位小数：StringFixed 四舍五入（half away from zero）。
		{"第五位进位", "0.00005", "0", "0.0001", false},
		{"第五位舍去", "0.00004", "0", "0.0000", false},
		{"负数第五位远离零进位", "-0.00005", "0", "-0.0001", false},

		// 列上限 numeric(16,4) = 12 位整数 + 4 位小数
		{"列上限附近", "999999999999.9998", "0.0001", "999999999999.9999", false},

		// 脏数据必须报错，不能静默当成 0。
		// 老实现 ParseFloat 出错返回 0 且忽略 error，"算不出来"会被当成"零"。
		{"非法左值", "abc", "1.0000", "", true},
		{"非法右值", "1.0000", "abc", "", true},
		{"纯空白", " ", "1.0000", "", true},
		{"带货币符号", "¥100", "1.0000", "", true},
		{"带千分位逗号", "1,000.00", "1.0000", "", true},
		{"科学计数法被接受", "1e2", "0", "100.0000", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := addAssetAmount(tc.a, tc.b)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("addAssetAmount(%q, %q) = %q, want error", tc.a, tc.b, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("addAssetAmount(%q, %q) unexpected error: %v", tc.a, tc.b, err)
			}
			if got != tc.want {
				t.Fatalf("addAssetAmount(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// TestAddAssetAmount_Float64Divergence 钉住 decimal 相对 float64 的差异。
//
// 需要说清楚适用范围，避免这个用例被误读成"改之前一直在丢钱"：
// 在 numeric(16,4) 的合法取值里穷举对比，只有**整数部分满 12 位**（≥1000 亿）
// 时 float64 才开始分叉——200 万组随机样本里 12 位有 16.6% 不一致，
// 11 位及以下是 0/200 万。人民币余额到不了这个量级。
//
// 真正会撞上的是累计列：total_recharged / total_consumed 只增不减，
// 大平台常年累加是可能进 12 位的，而它们和 balance 共用这一个函数。
func TestAddAssetAmount_Float64Divergence(t *testing.T) {
	const (
		a    = "578685949990.3775"
		b    = "983.9987"
		want = "578685950974.3762" // 精确值
	)

	got, err := addAssetAmount(a, b)
	if err != nil {
		t.Fatalf("addAssetAmount unexpected error: %v", err)
	}
	if got != want {
		t.Fatalf("addAssetAmount(%q, %q) = %q, want %q", a, b, got, want)
	}

	// 同一组输入交给老实现（float64）会少算 0.0001，以此确认这个用例
	// 真的守着一处差异，而不是一条恒真断言。
	av, _ := strconv.ParseFloat(a, 64)
	bv, _ := strconv.ParseFloat(b, 64)
	viaFloat := strconv.FormatFloat(av+bv, 'f', 4, 64)
	if viaFloat == want {
		t.Fatalf("float64 在此输入上没有分叉（得到 %q），本用例已失去意义，请换一组输入", viaFloat)
	}
	t.Logf("float64 得到 %q，decimal 得到 %q（差 %s）", viaFloat, got,
		decimal.RequireFromString(want).Sub(decimal.RequireFromString(viaFloat)).String())
}

// TestAddAssetAmountDec_StringAndDecimalAgree 钉住"入库字符串"与"用于判符号的 decimal"
// 必须一致。
//
// 调账的负余额检查用的是返回的 decimal，写进 DB 的是返回的字符串。两者一旦分叉，
// 就会出现「字符串是 0.0000、判定却为负」——一笔实际扣到零的调账被误判成透支拒掉；
// 反向分叉则是负余额被放行入库。所以 decimal 必须是 Round(4) 之后的值，
// 不能是未舍入的原始和。
func TestAddAssetAmountDec_StringAndDecimalAgree(t *testing.T) {
	cases := []struct {
		name       string
		a, b       string
		wantStr    string
		wantNeg    bool
		wantIsZero bool
	}{
		{"扣到恰好零", "100.0000", "-100.0000", "0.0000", false, true},
		{"扣超一个最小单位", "100.0000", "-100.0001", "-0.0001", true, false},
		{"负得不足半个最小单位_舍入到零", "0.0000", "-0.00001", "0.0000", false, true},
		{"负得刚好半个最小单位_远离零进位", "0.0000", "-0.00005", "-0.0001", true, false},
		{"正得不足半个最小单位_舍入到零", "0.0000", "0.00001", "0.0000", false, true},
		{"普通正余额", "100.0000", "1.0000", "101.0000", false, false},
		{"普通负余额", "0.0000", "-1.0000", "-1.0000", true, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotStr, gotDec, err := addAssetAmountDec(tc.a, tc.b)
			if err != nil {
				t.Fatalf("addAssetAmountDec(%q, %q) unexpected error: %v", tc.a, tc.b, err)
			}
			if gotStr != tc.wantStr {
				t.Errorf("字符串 = %q, want %q", gotStr, tc.wantStr)
			}
			if gotDec.IsNegative() != tc.wantNeg {
				t.Errorf("decimal %s .IsNegative() = %v, want %v", gotDec, gotDec.IsNegative(), tc.wantNeg)
			}
			if gotDec.IsZero() != tc.wantIsZero {
				t.Errorf("decimal %s .IsZero() = %v, want %v", gotDec, gotDec.IsZero(), tc.wantIsZero)
			}
			// 核心不变量：decimal 重新格式化必须等于返回的字符串。
			if money.Format4(gotDec) != gotStr {
				t.Errorf("decimal 与字符串分叉: Format4(%s) = %q, 字符串 = %q",
					gotDec, money.Format4(gotDec), gotStr)
			}
			// 与 addAssetAmount 的输出必须一致（后者就是它的薄封装）。
			plain, err := addAssetAmount(tc.a, tc.b)
			if err != nil || plain != gotStr {
				t.Errorf("addAssetAmount = %q (err=%v), addAssetAmountDec = %q", plain, err, gotStr)
			}
		})
	}
}

// TestParseAssetAmount 钉住金额解析。
//
// 调用方写作 `if err != nil || !amt.IsPositive()`，所以两件事都要保证：
// 出错时返回 error（而不是静默 0），成功时符号判断准确。
func TestParseAssetAmount(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantErr  bool
		wantPos  bool
		wantZero bool
		wantNeg  bool
	}{
		{name: "正数", in: "100.0000", wantPos: true},
		{name: "负数", in: "-100.0000", wantNeg: true},
		{name: "零", in: "0", wantZero: true},
		{name: "四位零", in: "0.0000", wantZero: true},
		{name: "最小正值", in: "0.0001", wantPos: true},
		{name: "最小负值", in: "-0.0001", wantNeg: true},
		{name: "带前后空白", in: "  12.3400  ", wantPos: true},

		// 空串单独判：ParseStrict 对空串本身也会报错，但这里显式前置
		// 检查是为了给出可读的 "amount is empty" 而不是 decimal 的原始错误。
		{name: "空串报错", in: "", wantErr: true},
		{name: "纯空白报错", in: "   ", wantErr: true},
		{name: "非数字报错", in: "abc", wantErr: true},
		{name: "带单位报错", in: "100元", wantErr: true},
		{name: "千分位报错", in: "1,000", wantErr: true},
		{name: "多个小数点报错", in: "1.2.3", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseAssetAmount(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("parseAssetAmount(%q) = %s, want error", tc.in, got)
				}
				// 出错时必须返回零值，调用方即便漏判 err 也不会拿到脏数据。
				if !got.IsZero() {
					t.Fatalf("parseAssetAmount(%q) 出错时返回了 %s，应为 0", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAssetAmount(%q) unexpected error: %v", tc.in, err)
			}
			if got.IsPositive() != tc.wantPos {
				t.Errorf("parseAssetAmount(%q).IsPositive() = %v, want %v", tc.in, got.IsPositive(), tc.wantPos)
			}
			if got.IsZero() != tc.wantZero {
				t.Errorf("parseAssetAmount(%q).IsZero() = %v, want %v", tc.in, got.IsZero(), tc.wantZero)
			}
			if got.IsNegative() != tc.wantNeg {
				t.Errorf("parseAssetAmount(%q).IsNegative() = %v, want %v", tc.in, got.IsNegative(), tc.wantNeg)
			}
		})
	}
}

// TestParseAssetAmount_RejectsInsteadOfZero 单独钉住 F5 的根因。
//
// 老代码是 `balAfterF, _ := strconv.ParseFloat(balanceAfter, 64)`——解析失败时
// balAfterF 为 0，恰好通过 `< 0` 检查并放行 UPDATE，把"算不出来"当成了"余额为零"。
// 现在解析失败必须以 error 的形式暴露出来，由调用方拒绝整笔调账。
func TestParseAssetAmount_RejectsInsteadOfZero(t *testing.T) {
	for _, bad := range []string{"", "   ", "abc", "NaN", "Inf", "1.2.3", "--1"} {
		t.Run(bad, func(t *testing.T) {
			v, err := parseAssetAmount(bad)
			if err == nil {
				t.Fatalf("parseAssetAmount(%q) 未报错，返回 %s；"+
					"脏数据会被当成 0 通过负余额检查", bad, v)
			}
		})
	}
}

// TestAddAssetAmount_ErrorPropagates 确认脏数据在加法里也不会退化成 0。
//
// Recharge / Adjust 都会把账户当前余额（从 DB 扫出来的字符串）交给
// addAssetAmount。若余额列出现无法解析的值，必须整笔失败回滚，
// 而不是按 0 算出一个"新余额"再写回去——那会直接抹掉真实余额。
func TestAddAssetAmount_ErrorPropagates(t *testing.T) {
	for _, badBalance := range []string{"abc", "1.2.3", "¥100", "1,000.00"} {
		t.Run(badBalance, func(t *testing.T) {
			got, err := addAssetAmount(badBalance, "100.0000")
			if err == nil {
				t.Fatalf("addAssetAmount(%q, \"100.0000\") = %q，未报错；"+
					"脏余额会被当成 0，加完写回即抹掉真实余额", badBalance, got)
			}
			if got != "" {
				t.Fatalf("addAssetAmount(%q, ...) 出错时返回了 %q，应为空串", badBalance, got)
			}
		})
	}
}
