package product_service

// 买家侧的分类导航（控制台购买页 /catalog/overview、商店 /product-categories）共用的组装逻辑。
//
// 分类最多两级，商品可以挂在任一级。导航里每个分类的数量是「子树」口径：自身直属的
// 商品 + 启用的子分类里的商品——点一级分类看到的就是整组商品，数字要对得上。
// 只露出子树里有商品的分类：子分类有货、自身没有直属商品的一级分类也要露出来当分组。

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
)

// NavCategory 买家侧分类导航的一项。
type NavCategory struct {
	Id          int64  `json:"id"`
	ParentId    int64  `json:"parent_id"` // 0 = 一级；上级不在导航里（被删）时也按一级
	Name        string `json:"name"`
	Code        string `json:"code"`
	Icon        string `json:"icon"`
	Badge       string `json:"badge"`
	Description string `json:"description"`
	Count       int    `json:"count"` // 子树（自身 + 启用的子孙）里的商品数
}

// NavCategoryRow 组装导航用的分类原始行（未软删的全部分类，含停用的）。
type NavCategoryRow struct {
	NavCategory
	Enabled bool
}

// LoadNavCategoryRows 读未软删的全部分类，sort_order ASC（数字越小越靠前）。
// 停用的也要读：停用的一级分类会连带把它的子分类藏起来，得知道它停用了。
func LoadNavCategoryRows(ctx context.Context) ([]NavCategoryRow, error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, COALESCE(parent_id, 0), name, code, COALESCE(icon, ''), COALESCE(badge, ''),
		       COALESCE(description, ''), status
		FROM product_categories WHERE deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NavCategoryRow
	for rows.Next() {
		var r NavCategoryRow
		var status int16
		if err := rows.Scan(&r.Id, &r.ParentId, &r.Name, &r.Code, &r.Icon, &r.Badge, &r.Description, &status); err != nil {
			return nil, err
		}
		r.Enabled = status == 1
		r.Description = PublicCategoryDescription(r.Description)
		out = append(out, r)
	}
	return out, rows.Err()
}

// BuildCategoryNav 把各分类「直属」的商品数沿上级链累加，返回导航里该露出的分类。
//
// 规则：
//   - 商品计入自身分类及其各级上级，遇到停用的分类就停（停用分类里的商品不算进上级）；
//   - 分类露出 = 自身启用 + 各级上级都启用 + 子树数量 > 0（停用一级分类 = 整组不露出）；
//   - 输出按树的先序排：一级分类后面紧跟它的子分类，同级保持 rows 的顺序。
//     只认扁平列表的老商店模板照样能用，看到的是「父、子、子、父…」的顺序。
func BuildCategoryNav(rows []NavCategoryRow, direct map[int64]int) []NavCategory {
	byID := make(map[int64]*NavCategoryRow, len(rows))
	for i := range rows {
		byID[rows[i].Id] = &rows[i]
	}
	parentOf := func(r *NavCategoryRow) int64 {
		if r.ParentId != 0 && r.ParentId != r.Id {
			if _, ok := byID[r.ParentId]; ok {
				return r.ParentId
			}
		}
		return 0
	}

	count := map[int64]int{}
	for cid, n := range direct {
		seen := map[int64]bool{}
		for cur := cid; cur != 0 && !seen[cur]; {
			seen[cur] = true
			r, ok := byID[cur]
			if !ok || !r.Enabled {
				break
			}
			count[cur] += n
			cur = parentOf(r)
		}
	}

	children := map[int64][]*NavCategoryRow{}
	var roots []*NavCategoryRow
	for i := range rows {
		r := &rows[i]
		if p := parentOf(r); p != 0 {
			children[p] = append(children[p], r)
		} else {
			roots = append(roots, r)
		}
	}

	out := []NavCategory{}
	visited := map[int64]bool{}
	var walk func(r *NavCategoryRow, parent int64)
	walk = func(r *NavCategoryRow, parent int64) {
		// 从一级往下走：走到这里说明各级上级都启用了，只需看自身
		if visited[r.Id] || !r.Enabled || count[r.Id] == 0 {
			return
		}
		visited[r.Id] = true
		nc := r.NavCategory
		nc.ParentId = parent
		nc.Count = count[r.Id]
		out = append(out, nc)
		for _, ch := range children[r.Id] {
			walk(ch, r.Id)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	return out
}

// categoryHiddenSQL 某分类和它一路往上的未删上级：自身行数、自身是否已删、链上停用的个数。
// 上级被删就停（BuildCategoryNav 里上级不在导航时按一级算）；深度封顶防环。
const categoryHiddenSQL = `
	WITH RECURSIVE up AS (
		SELECT id, parent_id, COALESCE(status, 1) AS status, deleted_at IS NOT NULL AS gone, 0 AS depth
		  FROM product_categories WHERE id = $1
		UNION ALL
		SELECT c.id, c.parent_id, COALESCE(c.status, 1), false, up.depth + 1
		  FROM product_categories c JOIN up ON c.id = up.parent_id
		 WHERE c.deleted_at IS NULL AND up.depth < 8 AND NOT up.gone
	)
	SELECT COUNT(*) FILTER (WHERE depth = 0),
	       COUNT(*) FILTER (WHERE depth = 0 AND gone),
	       COUNT(*) FILTER (WHERE status <> 1)
	FROM up`

// CategoryHidden 商品所在的分类买家看不见：分类被删了 / 不存在、停用了，或者某一级上级停用了
// （上级被删的按一级算）。口径与 BuildCategoryNav 一致——控制台目录、官网都不展示这种商品。
// categoryID<=0（没挂分类）不算看不见。
//
// 客户自助新购（直接下单、加购物车、购物车结算）据此拦下，和商品下架一个思路；
// 管理员代客下单、已有实例的续费和升降配不受影响。
func CategoryHidden(ctx context.Context, categoryID int64) (bool, error) {
	if categoryID <= 0 {
		return false, nil
	}
	var self, gone, disabled int
	if err := globals.DB.Pool.QueryRow(ctx, categoryHiddenSQL, categoryID).Scan(&self, &gone, &disabled); err != nil {
		return false, err
	}
	return self == 0 || gone > 0 || disabled > 0, nil
}

// ProductCategoryHidden 按商品编号判断它所在分类是否买家看不见（见 CategoryHidden）。商品不存在算看不见。
func ProductCategoryHidden(ctx context.Context, productID int64) (bool, error) {
	var catID int64
	err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(category_id, 0) FROM products WHERE id = $1 AND deleted_at IS NULL`, productID).Scan(&catID)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return CategoryHidden(ctx, catID)
}

// migratedNotePrefix 迁移工具早期写进分类描述的来源备注（「迁移自 魔方财务 3.x」）。
const migratedNotePrefix = "迁移自 "

// PublicCategoryDescription 分类描述在买家侧当副标题用。2.3.0 之前描述只在后台出现，
// 迁移工具往里写的是给管理员看的来源备注——这种不能原样摆到购买页上，按空处理
// （不改库：已经迁移进来的数据不动，管理员改过描述后自然就显示了）。
func PublicCategoryDescription(desc string) string {
	desc = strings.TrimSpace(desc)
	if strings.HasPrefix(desc, migratedNotePrefix) {
		return ""
	}
	return desc
}
