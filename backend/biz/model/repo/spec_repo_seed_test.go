package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
)

// TestSpecRepoSeed 写入 1 个 product → 2 个 spec_template (cpu / memory) → 每个模板 4 个 spec_option，
// 验证仓储读写一致性，最后清理。需要 DB 可达。
func TestSpecRepoSeed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db pool unavailable")
	}

	ctx := context.Background()
	pool := globals.DB.Pool
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	// ---- 准备最小依赖：category + crt + product ----
	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status) VALUES ($1,$2,0,1) RETURNING id`,
		"seed-cat", "seed_cat_"+suffix,
	).Scan(&catID); err != nil {
		t.Skipf("skip: insert category failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)

	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1,$2,$3,0,1) RETURNING id`,
		"seed_crt_"+suffix, "seed-crt", "self",
	).Scan(&crtID); err != nil {
		t.Skipf("skip: insert crt failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)

	var prodID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, status)
		 VALUES ($1,$2,$3,$4,'["monthly"]'::jsonb,'0',1) RETURNING id`,
		catID, crtID, "seed-product", "seed_prod_"+suffix,
	).Scan(&prodID); err != nil {
		t.Skipf("skip: insert product failed: %v", err)
	}
	defer pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, prodID)

	r := NewSpecRepo()

	// ---- 写入 2 个规格模板 ----
	templates := []*entity.SpecTemplate{
		{
			ProductId: prodID,
			Name:      "CPU",
			Code:      "cpu_" + suffix,
			InputType: "select",
			Required:  true,
			SortOrder: 1,
			Status:    1,
		},
		{
			ProductId: prodID,
			Name:      "Memory",
			Code:      "memory_" + suffix,
			InputType: "select",
			Required:  true,
			SortOrder: 2,
			Status:    1,
		},
	}
	for _, tpl := range templates {
		if !r.CreateSpecTemplate(ctx, tpl) {
			t.Fatalf("CreateSpecTemplate failed for code=%s", tpl.Code)
		}
		if tpl.Id == 0 {
			t.Fatalf("CreateSpecTemplate did not populate Id for code=%s", tpl.Code)
		}
	}
	defer pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id=$1`, prodID)
	defer pool.Exec(ctx,
		`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id=$1)`, prodID)

	// 校验列表
	listResp := r.ListSpecTemplate(ctx, &ListSpecTemplateReq{ProductId: prodID})
	if listResp == nil || listResp.Count != 2 {
		t.Fatalf("expected 2 templates, got count=%d", listResp.Count)
	}

	// ---- 每个模板写入 4 个选项 ----
	cpuOptions := []*entity.SpecOption{
		{Label: "1 核", Value: "1", PriceFactor: "1.0", SortOrder: 1, Status: 1},
		{Label: "2 核", Value: "2", PriceFactor: "1.0", SortOrder: 2, Status: 1},
		{Label: "4 核", Value: "4", PriceFactor: "1.0", SortOrder: 3, Status: 1},
		{Label: "8 核", Value: "8", PriceFactor: "1.0", SortOrder: 4, Status: 1},
	}
	memOptions := []*entity.SpecOption{
		{Label: "2 GB", Value: "2", PriceFactor: "1.0", SortOrder: 1, Status: 1},
		{Label: "4 GB", Value: "4", PriceFactor: "1.0", SortOrder: 2, Status: 1},
		{Label: "8 GB", Value: "8", PriceFactor: "1.0", SortOrder: 3, Status: 1},
		{Label: "16 GB", Value: "16", PriceFactor: "1.0", SortOrder: 4, Status: 1},
	}

	if !r.BatchSaveSpecOption(ctx, templates[0].Id, cpuOptions) {
		t.Fatalf("BatchSaveSpecOption(cpu) failed")
	}
	if !r.BatchSaveSpecOption(ctx, templates[1].Id, memOptions) {
		t.Fatalf("BatchSaveSpecOption(memory) failed")
	}

	// ---- 校验每个模板下都恰好 4 个选项 ----
	for _, tpl := range templates {
		resp := r.ListSpecOption(ctx, &ListSpecOptionReq{TemplateId: tpl.Id})
		if resp == nil {
			t.Fatalf("ListSpecOption nil for template_id=%d", tpl.Id)
		}
		if resp.Count != 4 || len(resp.List) != 4 {
			t.Fatalf("template_id=%d expected 4 options, got count=%d list=%d",
				tpl.Id, resp.Count, len(resp.List))
		}
	}

	// ---- 验证 BatchSave 替换语义：用 2 项替换 cpu 模板 ----
	replacement := []*entity.SpecOption{
		{Label: "16 核", Value: "16", PriceFactor: "1.0", SortOrder: 1, Status: 1},
		{Label: "32 核", Value: "32", PriceFactor: "1.0", SortOrder: 2, Status: 1},
	}
	if !r.BatchSaveSpecOption(ctx, templates[0].Id, replacement) {
		t.Fatalf("BatchSaveSpecOption replace failed")
	}
	resp := r.ListSpecOption(ctx, &ListSpecOptionReq{TemplateId: templates[0].Id})
	if resp.Count != 2 {
		t.Fatalf("after replace expected 2 options, got %d", resp.Count)
	}
}
