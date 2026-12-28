package spec_service

// 规格选项是「整份替换」：页面没取到数据时交上来的是空列表，原来的选项不能就这么被清空。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestBatchSaveSpecOption_EmptyNeedsConfirm(t *testing.T) {
	if !initEnv(t) {
		return
	}
	defer globals.Close()
	ctx := context.Background()
	s := Get()
	suffix := uniqueSuffix()
	productID, cleanup := seedProduct(t, ctx, suffix)
	defer cleanup()
	if !repo.NewSpecRepo().CreateSpecTemplate(ctx, &entity.SpecTemplate{ProductId: productID, Name: "线路", Code: "ln_" + suffix, InputType: "select", Status: 1}) {
		t.Fatal("建规格失败")
	}
	tplID := findTemplateByCode(ctx, productID, "ln_"+suffix).Id
	withBody := func(body string) *app.RequestContext {
		c := app.NewContext(1)
		c.Request.SetBody([]byte(body))
		return c
	}

	// 原来就没有选项，交空的：放行
	if _, rc := s.BatchSaveSpecOption(ctx, withBody(`{"options":[]}`), &spec.BatchSaveSpecOptionReq{TemplateId: tplID}); rc != code.SpecSuccess {
		t.Fatalf("原来就没有选项时交空的应当放行，得到 %d", rc)
	}
	two := []*spec.SpecOptionInput{{Label: "BGP", Value: "bgp"}, {Label: "移动", Value: "cm"}}
	if _, rc := s.BatchSaveSpecOption(ctx, withBody(`{}`), &spec.BatchSaveSpecOptionReq{TemplateId: tplID, Options: two}); rc != code.SpecSuccess {
		t.Fatalf("对照：正常保存两项失败 %d", rc)
	}
	// 有两项，交空的、没带确认：拦下
	_, rc := s.BatchSaveSpecOption(ctx, withBody(`{"options":[]}`), &spec.BatchSaveSpecOptionReq{TemplateId: tplID})
	if rc != code.ReplaceToEmptyNeedsConfirm || countOptions(ctx, tplID) != 2 {
		t.Fatalf("没带确认就交空列表应当拦下：返回 %d，库里剩 %d 项（原来 2 项）", rc, countOptions(ctx, tplID))
	}
	// 带了确认：清空
	_, rc = s.BatchSaveSpecOption(ctx, withBody(`{"options":[],"confirm_empty":true}`), &spec.BatchSaveSpecOptionReq{TemplateId: tplID})
	if rc != code.SpecSuccess || countOptions(ctx, tplID) != 0 {
		t.Fatalf("带了确认应当清空：返回 %d，剩 %d 项", rc, countOptions(ctx, tplID))
	}
}
