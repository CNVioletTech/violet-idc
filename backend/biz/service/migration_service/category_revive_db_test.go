package migration_service

// 需要真实数据库（APP_DATABASE_URL），连不上就跳过。
//
// 场景：第一次迁移建了分类，站长在后台把它删了（软删），之后重跑迁移又带来新商品。
// 以前新商品挂到已删除的分类上：商品「上架」了，官网、目录、后台分类列表哪儿都看不到它。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
)

func TestMain(m *testing.M) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

type catFx struct {
	t   *testing.T
	ctx context.Context
	sys migrate.System
	job int64
}

func newCatFx(t *testing.T) *catFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	fx := &catFx{t: t, ctx: context.Background(), sys: migrate.System(fmt.Sprintf("t%d", time.Now().UnixNano()%1e9))}
	t.Cleanup(fx.cleanup)
	return fx
}

func (fx *catFx) prefix() string { return "mig-" + string(fx.sys) + "-" }

func (fx *catFx) cleanup() {
	ctx, pool := fx.ctx, globals.DB.Pool
	pids := `SELECT id FROM products WHERE code LIKE $1 || '%'`
	for _, q := range []string{
		`DELETE FROM pricing_plans WHERE product_id IN (` + pids + `)`,
		`DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id IN (` + pids + `))`,
		`DELETE FROM spec_templates WHERE product_id IN (` + pids + `)`,
		`DELETE FROM products WHERE code LIKE $1 || '%'`,
		`DELETE FROM product_categories WHERE code LIKE $1 || '%'`,
	} {
		if _, err := pool.Exec(ctx, q, fx.prefix()); err != nil {
			fx.t.Errorf("清理失败 %s: %v", q, err)
		}
	}
	if _, err := pool.Exec(ctx, `DELETE FROM migration_links WHERE source_system = $1`, string(fx.sys)); err != nil {
		fx.t.Errorf("清理登记失败: %v", err)
	}
}

func (fx *catFx) run(cats []*migrate.Category, prods []*migrate.Product) *Report {
	fx.t.Helper()
	fx.job++
	opt := Options{ImportProducts: true, Currency: "CNY", SourceLabel: "测试来源", JobID: 900000000 + fx.job}
	rep, err := Run(fx.ctx, &migrate.Dataset{System: fx.sys, Categories: cats, Products: prods}, opt)
	if err != nil {
		fx.t.Fatalf("第 %d 次迁移失败: %v", fx.job, err)
	}
	for _, is := range rep.Issues {
		if is.Level == "error" {
			fx.t.Fatalf("第 %d 次迁移有错误: %+v", fx.job, is)
		}
	}
	return rep
}

func (fx *catFx) productCategory(srcID int64) (catID int64, deleted bool, parent int64) {
	fx.t.Helper()
	err := globals.DB.Pool.QueryRow(fx.ctx, `
		SELECT c.id, c.deleted_at IS NOT NULL, COALESCE(c.parent_id, 0)
		FROM migration_links l JOIN products p ON p.id = l.target_id
		JOIN product_categories c ON c.id = p.category_id
		WHERE l.source_system = $1 AND l.source_table = 'product' AND l.source_id = $2`, string(fx.sys), srcID).
		Scan(&catID, &deleted, &parent)
	if err != nil {
		fx.t.Fatalf("查商品 %d 的分类: %v", srcID, err)
	}
	return
}

func (fx *catFx) softDelete(id int64) {
	fx.t.Helper()
	if _, err := globals.DB.Pool.Exec(fx.ctx, `UPDATE product_categories SET deleted_at = NOW() WHERE id = $1`, id); err != nil {
		fx.t.Fatal(err)
	}
}

func (fx *catFx) countCategories() (alive, all int) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT COUNT(*) FILTER (WHERE deleted_at IS NULL), COUNT(*)
		FROM product_categories WHERE code LIKE $1 || '%'`, fx.prefix()).Scan(&alive, &all); err != nil {
		fx.t.Fatal(err)
	}
	return
}

func prod(src, cat int64, name string) *migrate.Product {
	return &migrate.Product{SrcID: src, CategorySrcID: cat, Name: name, PayType: "recurring",
		Prices: []migrate.Price{{Cycle: "monthly", Price: "100"}}}
}

func TestRerunAfterCategoryDeleted(t *testing.T) {
	fx := newCatFx(t)
	hosting := &migrate.Category{SrcID: 21, Name: "托管"}
	cats := []*migrate.Category{hosting}
	p1 := prod(100, 21, "托管 A")

	// 第一次：建分类、商品挂上去
	fx.run(cats, []*migrate.Product{p1})
	orig, del, _ := fx.productCategory(100)
	if del {
		t.Fatal("第一次迁移的分类不该是删除状态")
	}

	// 站长删掉分类后重跑，没有新商品：不重建（删掉的空分类不能每跑一次就冒出来），老商品不挪
	fx.softDelete(orig)
	rep := fx.run(cats, []*migrate.Product{p1})
	if alive, _ := fx.countCategories(); alive != 0 {
		t.Fatalf("没有新商品时不该重建分类，现在有 %d 个", alive)
	}
	if c := rep.Counts["categories"]; c == nil || c.Skipped != 1 || c.Created != 0 {
		t.Fatalf("分类计数不对: %+v", c)
	}
	if got, _, _ := fx.productCategory(100); got != orig {
		t.Fatal("已迁移的商品不该被挪动")
	}

	// 又带来新商品 + 一个新的子分组：分类按来源重建，新商品、新子分组都挂到重建的分类上
	child := &migrate.Category{SrcID: 23, Name: "托管 / 华东", ParentSrcID: 21}
	cats = append(cats, child)
	p2 := prod(101, 21, "托管 B")
	p3 := prod(102, 23, "托管 C")
	rep = fx.run(cats, []*migrate.Product{p1, p2, p3})
	got, del, _ := fx.productCategory(101)
	if del || got == orig {
		t.Fatalf("新商品挂到了已删除的分类上（分类 %d，删除=%v）", got, del)
	}
	var name, code string
	var jobID int64
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT c.name, c.code, l.job_id FROM product_categories c
		JOIN migration_links l ON l.target_id = c.id AND l.source_system = $1 AND l.source_table = 'category' AND l.source_id = 21
		WHERE c.id = $2`, string(fx.sys), got).Scan(&name, &code, &jobID); err != nil {
		t.Fatalf("登记没改指到重建的分类: %v", err)
	}
	if name != "托管" || code != fx.prefix()+"21-r2" || jobID != 900000000+fx.job {
		t.Fatalf("重建的分类不对: name=%q code=%q job=%d", name, code, jobID)
	}
	if c3, del3, parent := fx.productCategory(102); del3 || parent != got || c3 == got {
		t.Fatalf("新子分组应挂在重建的分类下: cat=%d parent=%d 删除=%v", c3, parent, del3)
	}
	if c := rep.Counts["categories"]; c == nil || c.Created != 2 || c.Skipped != 0 {
		t.Fatalf("分类计数不对（重建 1 + 新子分组 1）: %+v", c)
	}
	warned := false
	for _, is := range rep.Issues {
		warned = warned || (is.Entity == "categories" && strings.Contains(is.Message, "已按来源重新建了一个"))
	}
	if !warned {
		t.Error("重建分类要在报告里说一声")
	}
	if got, _, _ := fx.productCategory(100); got != orig {
		t.Fatal("已迁移的商品不该被挪动")
	}

	// 再跑一次：命中重建的分类，不再多建
	fx.run(cats, []*migrate.Product{p1, p2, p3})
	if alive, all := fx.countCategories(); alive != 2 || all != 3 {
		t.Fatalf("重跑不该再多建分类: 在用 %d / 全部 %d", alive, all)
	}
}

// 「迁移商品」兜底分类被删以后：以前同一进程里缓存着旧编号，新商品挂回删掉的那个；
// 换了进程则按原编码插入，撞上软删行占着的唯一键，整个任务失败。
func TestDefaultCategoryDeleted(t *testing.T) {
	fx := newCatFx(t)
	fx.run(nil, []*migrate.Product{prod(200, 999, "没有分类的商品")})
	first, _, _ := fx.productCategory(200)
	fx.softDelete(first)

	fx.run(nil, []*migrate.Product{prod(200, 999, "没有分类的商品"), prod(201, 999, "又一个")})
	got, del, _ := fx.productCategory(201)
	if del || got == first {
		t.Fatalf("新商品挂到了已删除的兜底分类上（%d）", got)
	}
	// 再跑：认出带 -r2 后缀的兜底分类，不再多建
	fx.run(nil, []*migrate.Product{prod(202, 999, "第三个")})
	if again, _, _ := fx.productCategory(202); again != got {
		t.Fatalf("应沿用重建的兜底分类 %d，实际 %d", got, again)
	}
}
