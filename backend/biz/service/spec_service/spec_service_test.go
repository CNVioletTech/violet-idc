package spec_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/spec"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// ---- 测试辅助 ----

// initEnv 初始化全局依赖；不可达时跳过测试。
func initEnv(t *testing.T) bool {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
		return false
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: database pool unavailable")
		return false
	}
	return true
}

// uniqueSuffix 用时间戳生成唯一 code，避免与残留数据冲突。
func uniqueSuffix() string {
	return fmt.Sprintf("%d", time.Now().UnixNano())
}

// seedProduct 直接在 DB 中插入一条测试用 product；返回其 ID 与清理函数。
// 因为 spec_templates.product_id 有外键约束。
func seedProduct(t *testing.T, ctx context.Context, suffix string) (int64, func()) {
	t.Helper()
	pool := globals.DB.Pool

	// 最小可用前置依赖：product_categories + cloud_resource_types
	catCode := "spec_test_cat_" + suffix
	crtCode := "spec_test_crt_" + suffix
	prodCode := "spec_test_prod_" + suffix

	var catID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO product_categories (name, code, sort_order, status) VALUES ($1,$2,0,1) RETURNING id`,
		"spec-test-cat", catCode,
	).Scan(&catID); err != nil {
		t.Skipf("skip: insert product_category failed: %v", err)
		return 0, func() {}
	}

	var crtID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, sort_order, status) VALUES ($1,$2,$3,0,1) RETURNING id`,
		crtCode, "spec-test-crt", "self",
	).Scan(&crtID); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
		t.Skipf("skip: insert cloud_resource_type failed: %v", err)
		return 0, func() {}
	}

	var prodID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee, status)
		 VALUES ($1,$2,$3,$4,'["monthly"]'::jsonb,'0',1) RETURNING id`,
		catID, crtID, "spec-test-product", prodCode,
	).Scan(&prodID); err != nil {
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
		t.Skipf("skip: insert product failed: %v", err)
		return 0, func() {}
	}

	cleanup := func() {
		// 顺序：先 spec_options (FK→spec_templates)、spec_templates (FK→products)、products、crt、cat
		_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id=$1)`, prodID)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id=$1`, prodID)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id=$1`, prodID)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, crtID)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id=$1`, catID)
	}
	return prodID, cleanup
}

// findTemplateByCode 通过 product_id+code 在 DB 中查找最新模板。
func findTemplateByCode(ctx context.Context, productID int64, codeStr string) *entity.SpecTemplate {
	sb := pgq.Select("*").From("spec_templates").
		Where(pgq.Expr("product_id = ? AND code = ?", productID, codeStr)).
		Where(pgq.Expr("deleted_at IS NULL")).
		OrderBy("id DESC").
		Limit(1)
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil
	}
	row, err := pgx.CollectOneRow(rows, pgx.RowToStructByNameLax[entity.SpecTemplate])
	if err != nil {
		return nil
	}
	return &row
}

// countOptions 统计某模板下的选项数量。
func countOptions(ctx context.Context, templateID int64) int64 {
	var n int64
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM spec_options WHERE template_id = $1`, templateID,
	).Scan(&n)
	return n
}

// ---- 模板 CRUD 端到端 ----

func TestSpecService_TemplateCRUD(t *testing.T) {
	if !initEnv(t) {
		return
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	suffix := uniqueSuffix()
	productID, cleanup := seedProduct(t, ctx, suffix)
	defer cleanup()

	// 1) Create
	createReq := &spec.CreateSpecTemplateReq{
		ProductId: productID,
		Name:      "CPU",
		Code:      "cpu_" + suffix,
		InputType: "select",
	}
	required := int32(1)
	createReq.Required = &required
	unit := "核"
	createReq.Unit = &unit
	if _, c1 := s.CreateSpecTemplate(ctx, c, createReq); c1 != code.SpecSuccess {
		t.Fatalf("CreateSpecTemplate code=%d, want %d", c1, code.SpecSuccess)
	}

	// 校验 DB 中存在该模板
	created := findTemplateByCode(ctx, productID, "cpu_"+suffix)
	if created == nil {
		t.Fatalf("created spec_template not found in DB")
	}
	if created.Name != "CPU" || created.InputType != "select" {
		t.Fatalf("unexpected created template: %+v", created)
	}

	// 2) List by product
	listResp, c2 := s.ListSpecTemplate(ctx, c, &spec.ListSpecTemplateReq{ProductId: productID})
	if c2 != code.SpecSuccess {
		t.Fatalf("ListSpecTemplate code=%d", c2)
	}
	if listResp.Count < 1 {
		t.Fatalf("ListSpecTemplate count=%d, want >=1", listResp.Count)
	}

	// 3) Update
	newName := "CPU v2"
	updReq := &spec.UpdateSpecTemplateReq{Id: created.Id}
	updReq.Name = &newName
	if _, c3 := s.UpdateSpecTemplate(ctx, c, updReq); c3 != code.SpecSuccess {
		t.Fatalf("UpdateSpecTemplate code=%d", c3)
	}
	updated := findTemplateByCode(ctx, productID, "cpu_"+suffix)
	if updated == nil || updated.Name != "CPU v2" {
		t.Fatalf("template not updated: %+v", updated)
	}

	// 4) Update on missing id -> NotFound
	_, c4 := s.UpdateSpecTemplate(ctx, c, &spec.UpdateSpecTemplateReq{Id: 99999999999})
	if c4 != code.SpecTemplateNotFound {
		t.Fatalf("UpdateSpecTemplate(missing) code=%d, want %d", c4, code.SpecTemplateNotFound)
	}

	// 5) Delete
	if _, c5 := s.DeleteSpecTemplate(ctx, c, &spec.DeleteSpecTemplateReq{Id: created.Id}); c5 != code.SpecSuccess {
		t.Fatalf("DeleteSpecTemplate code=%d", c5)
	}
	if findTemplateByCode(ctx, productID, "cpu_"+suffix) != nil {
		t.Fatalf("template should be soft-deleted")
	}

	// 6) Delete missing -> NotFound
	_, c6 := s.DeleteSpecTemplate(ctx, c, &spec.DeleteSpecTemplateReq{Id: created.Id})
	if c6 != code.SpecTemplateNotFound {
		t.Fatalf("DeleteSpecTemplate(missing) code=%d, want %d", c6, code.SpecTemplateNotFound)
	}
}

// ---- 选项 BatchSave / List / Delete 端到端 ----

func TestSpecService_OptionLifecycle(t *testing.T) {
	if !initEnv(t) {
		return
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	suffix := uniqueSuffix()
	productID, cleanup := seedProduct(t, ctx, suffix)
	defer cleanup()

	// 直接通过仓储建立模板，以专注测试选项逻辑
	r := repo.NewSpecRepo()
	tpl := &entity.SpecTemplate{
		ProductId: productID,
		Name:      "memory",
		Code:      "mem_" + suffix,
		InputType: "select",
		Required:  true,
		Status:    1,
	}
	if !r.CreateSpecTemplate(ctx, tpl) {
		t.Fatalf("seed template failed")
	}
	created := findTemplateByCode(ctx, productID, "mem_"+suffix)
	if created == nil {
		t.Fatalf("seeded template not found")
	}
	templateID := created.Id

	// 1) BatchSave with 3 options
	priceFactor := "1.0"
	options := []*spec.SpecOptionInput{
		{Label: "2GB", Value: "2", PriceFactor: &priceFactor},
		{Label: "4GB", Value: "4", PriceFactor: &priceFactor},
		{Label: "8GB", Value: "8", PriceFactor: &priceFactor},
	}
	if _, c1 := s.BatchSaveSpecOption(ctx, c, &spec.BatchSaveSpecOptionReq{
		TemplateId: templateID,
		Options:    options,
	}); c1 != code.SpecSuccess {
		t.Fatalf("BatchSaveSpecOption code=%d", c1)
	}
	if got := countOptions(ctx, templateID); got != 3 {
		t.Fatalf("after batch-save count=%d, want 3", got)
	}

	// 2) List
	listResp, c2 := s.ListSpecOption(ctx, c, &spec.ListSpecOptionReq{TemplateId: templateID})
	if c2 != code.SpecSuccess {
		t.Fatalf("ListSpecOption code=%d", c2)
	}
	if listResp.Count != 3 || len(listResp.List) != 3 {
		t.Fatalf("ListSpecOption count=%d list=%d, want 3/3", listResp.Count, len(listResp.List))
	}

	// 3) BatchSave 替换为 2 项 — 验证 DELETE+INSERT 语义
	newOptions := []*spec.SpecOptionInput{
		{Label: "16GB", Value: "16"},
		{Label: "32GB", Value: "32"},
	}
	if _, c3 := s.BatchSaveSpecOption(ctx, c, &spec.BatchSaveSpecOptionReq{
		TemplateId: templateID,
		Options:    newOptions,
	}); c3 != code.SpecSuccess {
		t.Fatalf("BatchSaveSpecOption replace code=%d", c3)
	}
	if got := countOptions(ctx, templateID); got != 2 {
		t.Fatalf("after replace count=%d, want 2", got)
	}

	// 4) 单项删除：先取一项 ID
	listResp2, _ := s.ListSpecOption(ctx, c, &spec.ListSpecOptionReq{TemplateId: templateID})
	if len(listResp2.List) == 0 {
		t.Fatalf("no options to delete")
	}
	targetID := listResp2.List[0].Id
	if _, c4 := s.DeleteSpecOption(ctx, c, &spec.DeleteSpecOptionReq{Id: targetID}); c4 != code.SpecSuccess {
		t.Fatalf("DeleteSpecOption code=%d", c4)
	}
	if got := countOptions(ctx, templateID); got != 1 {
		t.Fatalf("after delete count=%d, want 1", got)
	}

	// 5) DeleteSpecOption(missing) -> NotFound
	_, c5 := s.DeleteSpecOption(ctx, c, &spec.DeleteSpecOptionReq{Id: 99999999999})
	if c5 != code.SpecOptionNotFound {
		t.Fatalf("DeleteSpecOption(missing) code=%d, want %d", c5, code.SpecOptionNotFound)
	}

	// 6) BatchSave on missing template -> SpecTemplateNotFound
	_, c6 := s.BatchSaveSpecOption(ctx, c, &spec.BatchSaveSpecOptionReq{
		TemplateId: 99999999999,
		Options:    nil,
	})
	if c6 != code.SpecTemplateNotFound {
		t.Fatalf("BatchSaveSpecOption(missing tpl) code=%d, want %d", c6, code.SpecTemplateNotFound)
	}

	// 7) BatchSave 空列表清空全部选项：原来有选项，要带确认标记才清（不带的情况见 replace_guard_test.go）
	c.Request.SetBody([]byte(`{"options":[],"confirm_empty":true}`))
	if _, c7 := s.BatchSaveSpecOption(ctx, c, &spec.BatchSaveSpecOptionReq{
		TemplateId: templateID,
		Options:    []*spec.SpecOptionInput{},
	}); c7 != code.SpecSuccess {
		t.Fatalf("BatchSaveSpecOption(empty) code=%d", c7)
	}
	if got := countOptions(ctx, templateID); got != 0 {
		t.Fatalf("after empty batch count=%d, want 0", got)
	}
}

// ---- 入参校验 ----

func TestSpecService_InvalidInputs(t *testing.T) {
	if !initEnv(t) {
		return
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// CreateSpecTemplate: 空必填
	_, c1 := s.CreateSpecTemplate(ctx, c, &spec.CreateSpecTemplateReq{})
	if c1 != code.SpecTemplateInvalidInput {
		t.Fatalf("Create empty req code=%d, want %d", c1, code.SpecTemplateInvalidInput)
	}

	// UpdateSpecTemplate: id<=0
	_, c2 := s.UpdateSpecTemplate(ctx, c, &spec.UpdateSpecTemplateReq{Id: 0})
	if c2 != code.SpecTemplateInvalidInput {
		t.Fatalf("Update id=0 code=%d, want %d", c2, code.SpecTemplateInvalidInput)
	}

	// DeleteSpecTemplate: id<=0
	_, c3 := s.DeleteSpecTemplate(ctx, c, &spec.DeleteSpecTemplateReq{Id: 0})
	if c3 != code.SpecTemplateInvalidInput {
		t.Fatalf("Delete id=0 code=%d, want %d", c3, code.SpecTemplateInvalidInput)
	}

	// BatchSaveSpecOption: template_id<=0
	_, c4 := s.BatchSaveSpecOption(ctx, c, &spec.BatchSaveSpecOptionReq{TemplateId: 0})
	if c4 != code.SpecOptionInvalidInput {
		t.Fatalf("BatchSave tpl=0 code=%d, want %d", c4, code.SpecOptionInvalidInput)
	}

	// DeleteSpecOption: id<=0
	_, c5 := s.DeleteSpecOption(ctx, c, &spec.DeleteSpecOptionReq{Id: 0})
	if c5 != code.SpecOptionInvalidInput {
		t.Fatalf("DeleteOption id=0 code=%d, want %d", c5, code.SpecOptionInvalidInput)
	}
}
