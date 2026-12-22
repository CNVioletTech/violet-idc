package product_service

// product-3（2.6.3.1）：批量导入选「导入后上架」时，要手填价格的商品（上游有付费镜像之类，导入后这项没有计价项）
// 不能照样上架——上架就是按 0 元或低一档在卖。这类商品落成下架，结果里逐个写明「要先填价格才能上架」；其它照常上架。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/model/repo"
)

func TestBatchImport_ListedButNeedsManualPriceStaysOffline(t *testing.T) {
	e, ctx := setupBatchTest(t)

	// u1 价格齐全；u3 上游有付费镜像（渠道标「要手填」）
	req := &BatchImportReq{Plugin: e.plug, Items: []BatchItemReq{{ID: e.id("u1")}, {ID: e.id("u3")}},
		Markup: map[string]any{"type": "percent", "value": "0"}, Status: 1}
	pv, err := StartBatchPreview(ctx, req, 1)
	if err != nil {
		t.Fatal(err)
	}
	pv = waitBatchJob(t, pv.ID)
	if pv.Status != "done" || pv.Settings.Status != 1 {
		t.Fatalf("预览：%+v", pv)
	}
	pu1, pu3 := jobItem(pv, e.id("u1")), jobItem(pv, e.id("u3"))
	if pu1 == nil || pu1.Action != "create" || pu1.NeedsManualPrice || pu1.HeldOffline {
		t.Fatalf("u1 预览：%+v", pu1)
	}
	if pu3 == nil || pu3.Action != "create" || !pu3.NeedsManualPrice {
		t.Fatalf("前提：u3 预览应标要手填价格：%+v", pu3)
	}
	if !pu3.HeldOffline || !hasWarning(pu3.Warnings, "需先在计价页填价格") {
		t.Errorf("u3 预览就该说清导入时会先按下架建：%+v", pu3)
	}

	im, err := StartBatchImport(ctx, pv.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	im = waitBatchJob(t, im.ID)
	if im.Status != "done" {
		t.Fatalf("导入：%+v", im)
	}
	u1, u3 := jobItem(im, e.id("u1")), jobItem(im, e.id("u3"))
	if u1 == nil || u1.Action != "created" || u3 == nil || u3.Action != "created" {
		t.Fatalf("两个都该建好：u1=%+v u3=%+v", u1, u3)
	}
	status := func(id int64) int16 {
		p := repo.NewProductRepo().FindByID(ctx, id)
		if p == nil {
			t.Fatalf("商品 %d 没建出来", id)
		}
		return p.Status
	}
	if st := status(u1.ProductID); st != 1 {
		t.Errorf("价格齐全的 u1 照常上架，得到 status=%d", st)
	}
	if st := status(u3.ProductID); st != 2 {
		t.Errorf("要手填价格的 u3 应按下架建（status=2），得到 status=%d", st)
	}
	if !u3.HeldOffline || !hasWarning(u3.Warnings, "需先在计价页填价格") || !hasWarning(u3.Warnings, "镜像") {
		t.Errorf("u3 结果里要写明要先填价格才能上架（点名是哪一项）：%+v", u3)
	}
	if u1.HeldOffline {
		t.Errorf("u1 不该标先下架：%+v", u1)
	}
	if im.Summary["held_offline"] != 1 {
		t.Errorf("汇总里要有先按下架建的个数：%+v", im.Summary)
	}
}

func hasWarning(ws []string, sub string) bool {
	for _, w := range ws {
		if strings.Contains(w, sub) {
			return true
		}
	}
	return false
}
