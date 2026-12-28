package spec_service

// 规格页「保存选项」：没带状态的沿用原来的状态，带了就按带的存（0 和 2 都是停用），新加的默认启用。
// 停用的选项（数据迁移来的老系统隐藏项、运营自己停的）不能因为保存一次又变成在售。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestBatchSaveSpecOption_Status(t *testing.T) {
	if !initEnv(t) {
		return
	}
	defer globals.Close()
	ctx := context.Background()
	suffix := uniqueSuffix()
	productID, cleanup := seedProduct(t, ctx, suffix)
	defer cleanup()
	r := repo.NewSpecRepo()
	if !r.CreateSpecTemplate(ctx, &entity.SpecTemplate{ProductId: productID, Name: "线路", Code: "line_" + suffix, InputType: "select", Status: 1}) {
		t.Fatal("seed template failed")
	}
	tplID := findTemplateByCode(ctx, productID, "line_"+suffix).Id

	// 库里：BGP 在售，老电信是迁移来的隐藏项（0），联通是运营停用的（2）
	seed := func() map[string]int64 {
		t.Helper()
		if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id = $1`, tplID); err != nil {
			t.Fatal(err)
		}
		ids := map[string]int64{}
		for i, o := range []struct {
			v  string
			st int
		}{{"bgp", 1}, {"ct", 0}, {"cu", 2}} {
			var id int64
			if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status)
				VALUES ($1, $2, $2, 1, $3, $4) RETURNING id`, tplID, o.v, i, o.st).Scan(&id); err != nil {
				t.Fatal(err)
			}
			ids[o.v] = id
		}
		return ids
	}
	got := func() string {
		out := ""
		for _, o := range r.ListSpecOption(ctx, &repo.ListSpecOptionReq{TemplateId: tplID}).List {
			out += fmt.Sprintf("%s=%d ", o.Value, o.Status)
		}
		return out
	}
	type opt struct {
		v  string
		st int32 // -1 = 不带
		id int64
	}
	save := func(opts ...opt) {
		t.Helper()
		req := &spec.BatchSaveSpecOptionReq{TemplateId: tplID}
		for i, o := range opts {
			sort := int32(i)
			in := &spec.SpecOptionInput{Label: o.v, Value: o.v, SortOrder: &sort}
			if o.st >= 0 {
				st := o.st
				in.Status = &st
			}
			if o.id > 0 {
				id := o.id
				in.Id = &id
			}
			req.Options = append(req.Options, in)
		}
		if _, rc := Get().BatchSaveSpecOption(ctx, app.NewContext(1), req); rc != code.SpecSuccess {
			t.Fatalf("保存：code=%d", rc)
		}
	}
	check := func(what, want string) {
		t.Helper()
		if g := got(); g != want {
			t.Errorf("%s：应 %q，得到 %q", what, want, g)
		}
	}

	seed()
	save(opt{v: "bgp", st: -1}, opt{v: "ct", st: -1}, opt{v: "cu", st: -1}, opt{v: "cm", st: -1})
	check("都不带状态", "bgp=1 ct=0 cu=2 cm=1 ")
	save(opt{v: "bgp", st: -1}, opt{v: "ct", st: -1}, opt{v: "cu", st: -1}, opt{v: "cm", st: -1})
	check("再保存一次", "bgp=1 ct=0 cu=2 cm=1 ")

	seed()
	save(opt{v: "bgp", st: 1}, opt{v: "ct", st: 0}, opt{v: "cu", st: 2})
	check("把读到的状态原样带回", "bgp=1 ct=0 cu=2 ")

	seed()
	save(opt{v: "bgp", st: 0}, opt{v: "ct", st: 1}, opt{v: "cu", st: 1})
	check("改状态照带的存", "bgp=0 ct=1 cu=1 ")

	ids := seed()
	save(opt{v: "bgp", st: -1, id: ids["bgp"]}, opt{v: "ct-new", st: -1, id: ids["ct"]})
	check("带了 id 的改取值也认得出是哪一项", "bgp=1 ct-new=0 ")
}

// 请求里 status 是 0 和没有 status，绑定后分得开。
func TestBatchSaveSpecOption_BindStatus(t *testing.T) {
	body := `{"options":[{"label":"a","value":"a","status":0},{"label":"b","value":"b"}]}`
	c := ut.CreateUtRequestContext("PUT", "/x", &ut.Body{Body: strings.NewReader(body), Len: len(body)}, ut.Header{Key: "Content-Type", Value: "application/json"})
	var req spec.BatchSaveSpecOptionReq
	if err := c.Bind(&req); err != nil {
		t.Fatal(err)
	}
	if len(req.Options) != 2 || req.Options[0].Status == nil || *req.Options[0].Status != 0 || req.Options[1].Status != nil {
		t.Errorf("status 0 和没传应分得开：%+v", req.Options)
	}
}
