package data_transfer_service

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/excel"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// 数据传输的端到端回归：建模板 → 导出 → 导入预览 → 导入确认，全程打真库。
//
// 单测在这条链路上帮不上忙 —— 之前把整个功能弄挂的两个 bug 都只在真库上现形：
//  1. 仓储层的表名写成了 data_template（真表是 data_templates），
//     任何模板都建不出来也查不出来；
//  2. columns 是 jsonb 列，扫进 types.ANY 之后是 []any/map[string]any，
//     三处调用点却用 fmt.Sprintf("%v", …) 当 JSON 解，于是导出/导入
//     对所有模板一律 InvalidRequest。
//
// 两个 bug 都能让所有单测继续全绿。这条测试就是那道保险。

const roundtripTable = "orders"

var roundtripColumns = []excel.ColumnDef{
	{Header: "订单号", Field: "order_no", Width: 24},
	{Header: "类型", Field: "type", Width: 12},
	{Header: "总额", Field: "total_amount", Width: 12},
}

func setupTransferEnv(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
}

// seedTenant 建一个用完即删的租户（orders.tenant_id 是 NOT NULL 外键）。
func seedTenant(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	stamp := time.Now().UnixNano()
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("dt_rt_user_%d", stamp)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, status) VALUES ($1, $2, 1) RETURNING id`,
		userID, fmt.Sprintf("dt_rt_%d", stamp)).Scan(&id); err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM orders WHERE tenant_id = $1", id)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM tenants WHERE id = $1", id)
		_, _ = globals.DB.Pool.Exec(bg, "DELETE FROM users WHERE id = $1", userID)
	})
	return id
}

// seedTemplate 经**服务层**建模板并取回 id：直接写库就测不到仓储层的表名。
func seedTemplate(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	cols := make([]map[string]any, 0, len(roundtripColumns))
	for _, c := range roundtripColumns {
		cols = append(cols, map[string]any{"header": c.Header, "field": c.Field, "width": c.Width})
	}
	colsJSON, err := sonic.MarshalString(cols)
	if err != nil {
		t.Fatalf("marshal columns: %v", err)
	}

	// 名字要短：模板名会被当成 Excel 工作表名，而 xlsx 的表名上限是 31 字符，
	// 超了 excelize 直接报错、导出返回 SystemError。
	name := fmt.Sprintf("dtrt_%d", time.Now().UnixNano()%1e12)
	if _, rc := Get().CreateTemplate(ctx, app.NewContext(0), &data_transfer.CreateTemplateReq{
		Name:      name,
		TableName: roundtripTable,
		Type:      "both",
		Columns:   colsJSON,
	}); rc != code.Success {
		t.Fatalf("CreateTemplate 失败 code=%d（表名写错时这里就会挂）", rc)
	}

	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id FROM data_templates WHERE name = $1`, name).Scan(&id); err != nil {
		t.Fatalf("模板没落进 data_templates: %v", err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), "DELETE FROM data_templates WHERE id = $1", id)
	})
	return id
}

func seedOrder(t *testing.T, ctx context.Context, tenantID int64, orderNo string, amount string) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount)
		 VALUES ($1, $2, 'new', 0, $3::numeric, $3::numeric)`,
		tenantID, orderNo, amount); err != nil {
		t.Fatalf("seed order: %v", err)
	}
}

// TestDataTransfer_Roundtrip_Orders 建模板 → 导出 → 导入预览 → 导入确认。
func TestDataTransfer_Roundtrip_Orders(t *testing.T) {
	setupTransferEnv(t)
	ctx := context.Background()
	tenantID := seedTenant(t, ctx)
	tplID := seedTemplate(t, ctx)

	stamp := time.Now().UnixNano()
	exportedNo := fmt.Sprintf("DTRT-EXP-%d", stamp)
	seedOrder(t, ctx, tenantID, exportedNo, "123.45")

	// —— 导出 ——
	// ExportData 直接把文件写进响应体，返回码 0 表示"文件已发出"。
	// orders 没有 deleted_at 列，这一趟顺带把 tableHasColumn 的软删探测走了一遍。
	c := app.NewContext(0)
	limit := int32(500)
	if _, rc := Get().ExportData(ctx, c, &data_transfer.ExportDataReq{
		TemplateId: tplID,
		Limit:      &limit,
	}); rc != 0 {
		t.Fatalf("ExportData 失败 code=%d（columns 反序列化坏掉时就是这个码）", rc)
	}
	xlsx := c.Response.Body()
	if len(xlsx) < 4 || string(xlsx[:2]) != "PK" {
		t.Fatalf("导出内容不是 xlsx，长度=%d", len(xlsx))
	}
	rows, err := excel.ParseExcel(bytes.NewReader(xlsx), "")
	if err != nil {
		t.Fatalf("导出的 xlsx 解析失败: %v", err)
	}
	if len(rows) < 2 {
		t.Fatalf("导出只有表头，没有数据行: %v", rows)
	}
	wantHeaders := []string{"订单号", "类型", "总额"}
	for i, h := range wantHeaders {
		if i >= len(rows[0]) || rows[0][i] != h {
			t.Fatalf("表头不符，want %v got %v", wantHeaders, rows[0])
		}
	}

	// —— 导入预览 ——
	// 自己拼一份 xlsx 走 multipart 上传，行内容可控，断言才能是确定的。
	importedNo := fmt.Sprintf("DTRT-IMP-%d", stamp)
	importRows := []map[string]any{
		{"order_no": importedNo + "-1", "type": "new", "total_amount": "10.00"},
		{"order_no": importedNo + "-2", "type": "renew", "total_amount": "20.00"},
	}
	f, err := excel.ExportMaps(importRows, roundtripColumns, "Sheet1")
	if err != nil {
		t.Fatalf("build import xlsx: %v", err)
	}
	var upload bytes.Buffer
	if err := excel.WriteToWriter(f, &upload); err != nil {
		t.Fatalf("write import xlsx: %v", err)
	}

	pc := app.NewContext(0)
	setMultipartFile(t, pc, "import.xlsx", upload.Bytes())
	preview, rc := Get().ImportPreview(ctx, pc, &data_transfer.ImportPreviewReq{TemplateId: tplID})
	if rc != code.Success {
		t.Fatalf("ImportPreview 失败 code=%d", rc)
	}
	if preview.Total != 2 {
		t.Fatalf("预览行数 want 2 got %d", preview.Total)
	}
	if preview.ErrorCount != 0 {
		t.Fatalf("预览报错 %d 行: %+v", preview.ErrorCount, preview.Rows)
	}
	if got := preview.Rows[0].Data["order_no"]; got != importedNo+"-1" {
		t.Fatalf("预览列映射错，order_no = %q", got)
	}

	// —— 导入确认 ——
	// 每行都塞上 id / tenant_id / user_id，验证它们被服务端忽略：
	// 这几列一旦让文件说了算，一次导入就能覆盖任意主键、把数据挂到任意租户名下。
	payload := make([]map[string]string, 0, 2)
	for _, r := range importRows {
		payload = append(payload, map[string]string{
			"order_no":     r["order_no"].(string),
			"type":         r["type"].(string),
			"total_amount": r["total_amount"].(string),
			"id":           "999999999",
			"tenant_id":    "999999999",
			"user_id":      "999999999",
		})
	}
	dataJSON, err := sonic.MarshalString(payload)
	if err != nil {
		t.Fatalf("marshal rows: %v", err)
	}

	cc := app.NewContext(0)
	cc.Request.Header.SetMethod("POST")
	cc.Request.Header.SetContentTypeBytes([]byte("application/json"))
	cc.Request.SetBody([]byte(fmt.Sprintf(`{"tenant_id":%d}`, tenantID)))
	confirm, rc := Get().ImportConfirm(ctx, cc, &data_transfer.ImportConfirmReq{
		TemplateId: tplID,
		Data:       dataJSON,
	})
	if rc != code.Success {
		t.Fatalf("ImportConfirm 失败 code=%d", rc)
	}
	if confirm.SuccessCount != 2 || confirm.FailCount != 0 {
		t.Fatalf("导入结果 want 2/0 got %d/%d errors=%v",
			confirm.SuccessCount, confirm.FailCount, confirm.Errors)
	}

	// 落库校验：租户由服务端注入，id 由序列生成，文件里那个 999999999 一律无效。
	var gotTenant, gotID int64
	var gotAmount string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT tenant_id, id, total_amount::text FROM orders WHERE order_no = $1`,
		importedNo+"-1").Scan(&gotTenant, &gotID, &gotAmount); err != nil {
		t.Fatalf("导入的行没落库: %v", err)
	}
	if gotTenant != tenantID {
		t.Errorf("tenant_id 应由服务端注入为 %d，实际 %d", tenantID, gotTenant)
	}
	if gotID == 999999999 {
		t.Error("id 被导入文件指定了，必须交给序列生成")
	}
	if gotAmount != "10.00" {
		t.Errorf("total_amount = %q, want 10.00", gotAmount)
	}
}

// TestDataTransfer_ImportConfirmRejectsUnknownTenant 目标表带 tenant_id 时，
// 必须显式指定一个真实存在的租户，否则整批拒绝 —— 不能造一堆谁也看不到的孤儿数据。
func TestDataTransfer_ImportConfirmRejectsUnknownTenant(t *testing.T) {
	setupTransferEnv(t)
	ctx := context.Background()
	tplID := seedTemplate(t, ctx)

	data := `[{"order_no":"DTRT-NOTENANT","type":"new","total_amount":"1.00"}]`
	for name, body := range map[string]string{
		"未指定 tenant_id": `{}`,
		"租户不存在":         `{"tenant_id":999999999}`,
	} {
		cc := app.NewContext(0)
		cc.Request.Header.SetMethod("POST")
		cc.Request.Header.SetContentTypeBytes([]byte("application/json"))
		cc.Request.SetBody([]byte(body))
		if _, rc := Get().ImportConfirm(ctx, cc, &data_transfer.ImportConfirmReq{
			TemplateId: tplID, Data: data,
		}); rc != code.InvalidRequest {
			t.Errorf("%s：want InvalidRequest(%d) got %d", name, code.InvalidRequest, rc)
		}
	}
}

// setMultipartFile 往请求上下文里塞一个 multipart 文件字段。
func setMultipartFile(t *testing.T, c *app.RequestContext, filename string, content []byte) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	c.Request.Header.SetMethod("POST")
	c.Request.Header.SetContentTypeBytes([]byte(w.FormDataContentType()))
	c.Request.SetBody(body.Bytes())
}
