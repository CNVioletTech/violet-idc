package excel

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/xuri/excelize/v2"
)

type testItem struct {
	Name  string
	Age   int
	Email string
}

func TestExport(t *testing.T) {
	data := []testItem{
		{Name: "Alice", Age: 30, Email: "alice@example.com"},
		{Name: "Bob", Age: 25, Email: "bob@example.com"},
	}
	columns := []ColumnDef{
		{Header: "姓名", Field: "Name", Width: 15},
		{Header: "年龄", Field: "Age", Width: 10},
		{Header: "邮箱", Field: "Email", Width: 25},
	}

	f, err := Export(data, columns, "测试")
	if err != nil {
		t.Fatalf("Export failed: %v", err)
	}

	// Verify headers
	val, err := f.GetCellValue("测试", "A1")
	if err != nil {
		t.Fatalf("GetCellValue failed: %v", err)
	}
	if val != "姓名" {
		t.Errorf("expected header '姓名', got '%s'", val)
	}

	// Verify data
	val, err = f.GetCellValue("测试", "A2")
	if err != nil {
		t.Fatalf("GetCellValue failed: %v", err)
	}
	if val != "Alice" {
		t.Errorf("expected 'Alice', got '%s'", val)
	}

	val, err = f.GetCellValue("测试", "B3")
	if err != nil {
		t.Fatalf("GetCellValue failed: %v", err)
	}
	if val != "25" {
		t.Errorf("expected '25', got '%s'", val)
	}
}

func TestExportMaps(t *testing.T) {
	data := []map[string]any{
		{"name": "Alice", "age": 30, "email": "alice@example.com"},
		{"name": "Bob", "age": 25, "email": "bob@example.com"},
		{"name": "Charlie", "age": 35, "email": nil},
	}
	columns := []ColumnDef{
		{Header: "姓名", Field: "name", Width: 15},
		{Header: "年龄", Field: "age", Width: 10},
		{Header: "邮箱", Field: "email", Width: 25},
	}

	f, err := ExportMaps(data, columns, "导出测试")
	if err != nil {
		t.Fatalf("ExportMaps failed: %v", err)
	}

	// Verify headers
	val, _ := f.GetCellValue("导出测试", "A1")
	if val != "姓名" {
		t.Errorf("expected header '姓名', got '%s'", val)
	}

	// Verify data row 1
	val, _ = f.GetCellValue("导出测试", "A2")
	if val != "Alice" {
		t.Errorf("expected 'Alice', got '%s'", val)
	}

	val, _ = f.GetCellValue("导出测试", "B2")
	if val != "30" {
		t.Errorf("expected '30', got '%s'", val)
	}

	// Verify nil value is empty
	val, _ = f.GetCellValue("导出测试", "C4")
	if val != "" {
		t.Errorf("expected empty for nil value, got '%s'", val)
	}

	// Verify row count
	rows, err := f.GetRows("导出测试")
	if err != nil {
		t.Fatalf("GetRows failed: %v", err)
	}
	if len(rows) != 4 { // 1 header + 3 data rows
		t.Errorf("expected 4 rows, got %d", len(rows))
	}
}

func TestExportMaps_EmptyData(t *testing.T) {
	data := []map[string]any{}
	columns := []ColumnDef{
		{Header: "姓名", Field: "name"},
	}

	f, err := ExportMaps(data, columns, "")
	if err != nil {
		t.Fatalf("ExportMaps failed: %v", err)
	}

	rows, _ := f.GetRows("Sheet1")
	if len(rows) != 1 { // only header
		t.Errorf("expected 1 row (header only), got %d", len(rows))
	}
}

func TestParseExcel(t *testing.T) {
	// Create a test Excel file
	f := excelize.NewFile()
	f.SetCellValue("Sheet1", "A1", "name")
	f.SetCellValue("Sheet1", "B1", "age")
	f.SetCellValue("Sheet1", "A2", "Alice")
	f.SetCellValue("Sheet1", "B2", "30")
	f.SetCellValue("Sheet1", "A3", "Bob")
	f.SetCellValue("Sheet1", "B3", "25")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer failed: %v", err)
	}

	rows, err := ParseExcel(bytes.NewReader(buf.Bytes()), "")
	if err != nil {
		t.Fatalf("ParseExcel failed: %v", err)
	}

	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}

	// Check header
	if rows[0][0] != "name" || rows[0][1] != "age" {
		t.Errorf("unexpected header: %v", rows[0])
	}

	// Check data
	if rows[1][0] != "Alice" || rows[1][1] != "30" {
		t.Errorf("unexpected row 1: %v", rows[1])
	}
}

func TestImport(t *testing.T) {
	// Create a test Excel file
	f := excelize.NewFile()
	f.SetCellValue("Sheet1", "A1", "Name")
	f.SetCellValue("Sheet1", "B1", "Age")
	f.SetCellValue("Sheet1", "A2", "Alice")
	f.SetCellValue("Sheet1", "B2", "30")
	f.SetCellValue("Sheet1", "A3", "Bob")
	f.SetCellValue("Sheet1", "B3", "25")

	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer failed: %v", err)
	}

	mapping := map[int]string{
		1: "Name",
		2: "Age",
	}

	type Person struct {
		Name string
		Age  int64
	}

	result, err := Import[Person](bytes.NewReader(buf.Bytes()), mapping, "")
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}

	if len(result.Data) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(result.Data))
	}

	if result.Data[0].Name != "Alice" || result.Data[0].Age != 30 {
		t.Errorf("unexpected row 0: %+v", result.Data[0])
	}
	if result.Data[1].Name != "Bob" || result.Data[1].Age != 25 {
		t.Errorf("unexpected row 1: %+v", result.Data[1])
	}
	if len(result.Errors) != 0 {
		t.Errorf("unexpected errors: %v", result.Errors)
	}
}

// TestEscapeFormulaKeepsNumbers 负数/带正号的数字不能被加引号。
//
// 防公式注入的做法是给 = + - @ 开头的单元格加一个前导单引号强制按文本。
// 问题是财务数据里满地都是 "-1250.00" 这种负数：加了引号之后单元格变成文本，
// 求和、排序、透视全部失效——一张对账单导出来没法算账。纯数字放行。
func TestEscapeFormulaKeepsNumbers(t *testing.T) {
	keep := []string{"-1250.00", "-1", "+3", "-0.5", "+1.25e3", "-000123"}
	for _, s := range keep {
		if got := escapeFormula(s); got != s {
			t.Errorf("escapeFormula(%q) = %v，数字不该被转义", s, got)
		}
	}

	// 真正的公式/危险前缀仍然要转义
	danger := []string{"=1+1", "=HYPERLINK(\"http://evil\",\"x\")", "+1+1", "-1-cmd", "@SUM(A1)", "\t=1", "\r=1"}
	for _, s := range danger {
		got, ok := escapeFormula(s).(string)
		if !ok || got != "'"+s {
			t.Errorf("escapeFormula(%q) = %v，应加前导单引号", s, got)
		}
	}

	// 非字符串与空串原样返回
	if got := escapeFormula(42); got != 42 {
		t.Errorf("escapeFormula(42) = %v", got)
	}
	if got := escapeFormula(""); got != "" {
		t.Errorf("escapeFormula(\"\") = %v", got)
	}
}

// TestExportMapsWritesNumbersAsNumbers 金额/数量列必须是**数值**单元格。
//
// 全部拍成文本的后果不是显示难看，而是算错：文本列求和是 0，排序按字典序
// （"9" 排在 "10" 后面），数据透视不认这些列。财务拿到的是一张
// "看起来对、算起来全错"的表，而且不会有任何报错。
func TestExportMapsWritesNumbersAsNumbers(t *testing.T) {
	data := []map[string]any{{
		"amount":  "1234.56", // 来自 numeric 列的十进制串
		"qty":     12,
		"neg":     "-1250.00",
		"zero":    "0",
		"orderno": "0012345",             // 前导零：编号，不能变成数字
		"bigid":   "1234567890123456789", // 19 位：超出 float64 精度
		"sci":     "1e5",                 // ParseFloat 认，但它是文本
		"name":    "Alice",
		"formula": "=1+1",
	}}
	columns := []ColumnDef{
		{Header: "金额", Field: "amount"},
		{Header: "数量", Field: "qty"},
		{Header: "负数", Field: "neg"},
		{Header: "零", Field: "zero"},
		{Header: "编号", Field: "orderno"},
		{Header: "大ID", Field: "bigid"},
		{Header: "科学计数", Field: "sci"},
		{Header: "姓名", Field: "name"},
		{Header: "公式", Field: "formula"},
	}
	f, err := ExportMaps(data, columns, "Sheet1")
	if err != nil {
		t.Fatalf("ExportMaps: %v", err)
	}

	// 数值单元格在 xlsx 里不带 t 属性，excelize 读回来是 CellTypeUnset；
	// 文本会被放进共享字符串表（CellTypeSharedString）。两者的区分就在这里。
	for cell, want := range map[string]string{"A2": "1234.56", "B2": "12", "C2": "-1250", "D2": "0"} {
		typ, err := f.GetCellType("Sheet1", cell)
		if err != nil {
			t.Fatalf("GetCellType(%s): %v", cell, err)
		}
		if typ != excelize.CellTypeUnset {
			t.Errorf("%s 应为数值单元格（无 t 属性），实际类型 %v", cell, typ)
		}
		if got, _ := f.GetCellValue("Sheet1", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}

	// 这些必须留成文本，转数字会毁掉数据本身
	for cell, want := range map[string]string{
		"E2": "0012345",             // 前导零会消失
		"F2": "1234567890123456789", // 超出 float64 精度，会被四舍五入
		"G2": "1e5",                 // 科学计数法形态的文本
		"H2": "Alice",
	} {
		// 共享字符串表与内联字符串两种编码都算"文本"：ExportMaps 走的是
		// StreamWriter（见 StreamExportMaps 的内存说明），它把字符串写成 inlineStr
		// 而不是往共享字符串表里塞。这里要断的是"没被写成数字"，两种都满足。
		if typ, _ := f.GetCellType("Sheet1", cell); typ != excelize.CellTypeSharedString &&
			typ != excelize.CellTypeInlineString {
			t.Errorf("%s 应为文本单元格，实际类型 %v", cell, typ)
		}
		if got, _ := f.GetCellValue("Sheet1", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}

	// 公式注入防护不能因为这次改动失效：前导单引号仍要加上，
	// 且单元格不能是公式类型。
	if got, _ := f.GetCellValue("Sheet1", "I2"); got != "'=1+1" {
		t.Errorf("I2 = %q，公式应被加前导单引号强制按文本存", got)
	}
	if typ, _ := f.GetCellType("Sheet1", "I2"); typ == excelize.CellTypeFormula {
		t.Error("I2 被当成公式了，公式注入防护失效")
	}
}

// 流式导出必须真的把每一行写出去，且内容与非流式路径一致。
// 只测"不报错"是不够的：忘了 Flush 的话导出的是一张只有表头的空表，
// 而 SetRow 一次都不失败。
func TestStreamExportMapsWritesAllRows(t *testing.T) {
	const rows = 1000
	columns := []ColumnDef{
		{Header: "编号", Field: "id", Width: 12},
		{Header: "名称", Field: "name"},
		{Header: "金额", Field: "amount"},
	}
	f, err := StreamExportMaps(func(emit func(map[string]any) error) error {
		for i := 0; i < rows; i++ {
			if err := emit(map[string]any{
				"id":     int64(i),
				"name":   "user-" + strconv.Itoa(i),
				"amount": "12.50",
			}); err != nil {
				return err
			}
		}
		return nil
	}, columns, "导出")
	if err != nil {
		t.Fatalf("StreamExportMaps: %v", err)
	}
	defer f.Close()

	got, err := f.GetRows("导出")
	if err != nil {
		t.Fatalf("GetRows: %v", err)
	}
	if len(got) != rows+1 {
		t.Fatalf("行数 = %d, want %d（表头 + %d 行）", len(got), rows+1, rows)
	}
	if got[0][0] != "编号" {
		t.Errorf("表头 = %q", got[0][0])
	}
	if got[1][1] != "user-0" || got[rows][1] != "user-"+strconv.Itoa(rows-1) {
		t.Errorf("首尾行错位: 首 %q 尾 %q", got[1][1], got[rows][1])
	}
	// 数值语义不能因为换了写入器而丢：金额列仍是数值单元格。
	if typ, _ := f.GetCellType("导出", "C2"); typ != excelize.CellTypeUnset {
		t.Errorf("C2 应为数值单元格，实际类型 %v", typ)
	}
}

// 行缓冲是复用的，缺列必须清零；不清的话上一行的值会渗进这一行的空单元格，
// 导出的报表里会出现"凭空复制上一行"的脏数据。
func TestStreamExportMapsClearsMissingCells(t *testing.T) {
	columns := []ColumnDef{{Header: "A", Field: "a"}, {Header: "B", Field: "b"}}
	f, err := StreamExportMaps(func(emit func(map[string]any) error) error {
		if err := emit(map[string]any{"a": "1", "b": "有值"}); err != nil {
			return err
		}
		return emit(map[string]any{"a": "2"}) // b 缺席
	}, columns, "Sheet1")
	if err != nil {
		t.Fatalf("StreamExportMaps: %v", err)
	}
	defer f.Close()
	if got, _ := f.GetCellValue("Sheet1", "B3"); got != "" {
		t.Errorf("B3 = %q，上一行的值渗过来了", got)
	}
}

// 5 万行是 data_transfer 导出的硬上限（maxExportRows）。
// 跑 `go test -run XXX -bench StreamExportMaps50k -benchmem ./pkg/excel/`
// 看 B/op：流式写入下它不随行数线性增长。
func BenchmarkStreamExportMaps50k(b *testing.B) {
	columns := make([]ColumnDef, 0, 20)
	for i := 0; i < 20; i++ {
		columns = append(columns, ColumnDef{Header: "列" + strconv.Itoa(i), Field: "c" + strconv.Itoa(i)})
	}
	row := make(map[string]any, len(columns))
	for i := range columns {
		row[columns[i].Field] = "值-" + strconv.Itoa(i)
	}
	b.ReportAllocs()
	for n := 0; n < b.N; n++ {
		f, err := StreamExportMaps(func(emit func(map[string]any) error) error {
			for i := 0; i < 50000; i++ {
				if err := emit(row); err != nil {
					return err
				}
			}
			return nil
		}, columns, "Sheet1")
		if err != nil {
			b.Fatal(err)
		}
		_ = f.Close()
	}
}
