package data_transfer_service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"context"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// 导入照实回：全部失败不算成功；有一部分写进去了仍回成功码、把成功失败行数和原因带上；
// 明细里的行号是 Excel 里的行号（#124 base-03）。
func TestImportConfirm_ReportsResult(t *testing.T) {
	setupTransferEnv(t)
	ctx := context.Background()
	tid, tpl := seedTenant(t, ctx), seedTemplate(t, ctx)
	ts := time.Now().UnixNano()
	no := func(i int) string { return fmt.Sprintf("IMPR-%d-%d", ts, i) }
	seedOrder(t, ctx, tid, no(1), "10.00")
	seedOrder(t, ctx, tid, no(2), "10.00")
	row := func(i int) map[string]string {
		return map[string]string{"order_no": no(i), "type": "new", "total_amount": "1.00"}
	}
	imp := func(numbers any, rows ...map[string]string) (*data_transfer.ImportConfirmResp, int, string) {
		t.Helper()
		data, _ := sonic.MarshalString(rows)
		body := map[string]any{"tenant_id": tid, "template_id": tpl, "data": data}
		if numbers != nil {
			body["row_numbers"] = numbers
		}
		raw, _ := sonic.Marshal(body)
		c := app.NewContext(0)
		c.Request.SetBody(raw)
		dctx := errdetail.With(ctx)
		resp, rc := Get().ImportConfirm(dctx, c, &data_transfer.ImportConfirmReq{TemplateId: tpl, Data: data})
		if resp == nil {
			t.Fatalf("没有返回内容 code=%d", rc)
		}
		return resp, rc, errdetail.Get(dctx)
	}
	count := func() (n int) {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id = $1`, tid).Scan(&n)
		return n
	}

	// 全部重复。预览时第 3 行标错被去掉了，剩下的是 Excel 里的第 2、4 行
	resp, rc, detail := imp([]int{2, 4}, row(1), row(2))
	if code.IsSuccess(rc) || resp.SuccessCount != 0 || resp.FailCount != 2 {
		t.Errorf("一行都没写进去却算成功：code=%d 成功 %d 失败 %d", rc, resp.SuccessCount, resp.FailCount)
	}
	if got := strings.Join(resp.Errors, "；"); got != "第 2 行: 数据重复；第 4 行: 数据重复" {
		t.Errorf("明细行号要对得上 Excel：%s", got)
	}
	if !strings.Contains(detail, "2 行") || !strings.Contains(detail, "数据重复") {
		t.Errorf("只看一句提示也要知道为什么：%q", detail)
	}
	if count() != 2 {
		t.Errorf("库里 %d 行，应该还是 2 行", count())
	}

	// 一部分成功：仍回成功码（已经写进去了，回失败会让人整份重来），行数和原因都要带上
	resp, rc, _ = imp([]int{2, 3, 7}, row(3), row(1), row(4))
	if rc != code.Success || resp.SuccessCount != 2 || resp.FailCount != 1 || strings.Join(resp.Errors, "") != "第 3 行: 数据重复" {
		t.Errorf("部分成功：code=%d 成功 %d 失败 %d %v", rc, resp.SuccessCount, resp.FailCount, resp.Errors)
	}
	// 对照：全部成功
	resp, rc, _ = imp(nil, row(5), row(6))
	if rc != code.Success || resp.SuccessCount != 2 || resp.FailCount != 0 || len(resp.Errors) != 0 {
		t.Errorf("对照，全部成功：code=%d 成功 %d 失败 %d %v", rc, resp.SuccessCount, resp.FailCount, resp.Errors)
	}
	// 没带行号，或者行号数目对不上：不能冒充 Excel 行号
	for _, bad := range []any{nil, []int{2}, "x", []int{0, -1}} {
		resp, _, _ = imp(bad, row(1), row(2))
		if len(resp.Errors) != 2 || !strings.HasPrefix(resp.Errors[0], "提交的第 1 行") {
			t.Errorf("row_numbers=%v：%v", bad, resp.Errors)
		}
	}
}
