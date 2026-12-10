package product_service

// 商品的删除拦截、批量删除 / 批量改状态、已删除商品列表与恢复（2.6.0.0 需求表 #13 #14 #16，两版都有）。
// 「在用」口径只有一个：repo.InstanceInUseCond（没终止、没删除的实例）。接口约定见《前端对接说明》商品管理一节。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// MaxBatchProducts 批量删除 / 批量改状态一次最多多少个商品。
const MaxBatchProducts = 500

// 批量操作跳过的原因（skipped[].reason）。
const (
	SkipReasonInUse    = "in_use"    // 有在用实例
	SkipReasonNotFound = "not_found" // 不存在或已删除
	SkipReasonFailed   = "failed"    // 写库失败，可重试
)

// deleteOutcome 删一个商品的结果。
type deleteOutcome struct {
	Name    string
	InUse   int64
	Code    int
	Deleted bool
}

// deleteProductGuarded 有在用实例就不删；没有就软删。
//
// 判断和删除在**同一条 UPDATE** 里（NOT EXISTS 子查询）：先查后删的话，查完到删之间客户刚好下单开出一台，
// 就会删掉一个有人在用的商品。删不动时再查一次是「不存在」还是「有人在用」，顺便取台数给提示用。
func deleteProductGuarded(ctx context.Context, id int64) deleteOutcome {
	pool := globals.DB.Pool
	var name string
	err := pool.QueryRow(ctx, `UPDATE products p SET deleted_at = NOW(), updated_at = NOW()
		WHERE p.id = $1 AND p.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM service_instances si WHERE si.product_id = p.id AND `+repo.InstanceInUseCondAs("si")+`)
		RETURNING p.name`, id).Scan(&name)
	if err == nil {
		return deleteOutcome{Name: name, Code: code.ProductSuccess, Deleted: true}
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		hlog.CtxErrorf(ctx, "delete product %d: %v", id, err)
		return deleteOutcome{Code: code.ProductDeleteFailed}
	}
	var alive bool
	if err := pool.QueryRow(ctx, `SELECT name, deleted_at IS NULL FROM products WHERE id = $1`, id).Scan(&name, &alive); err != nil || !alive {
		return deleteOutcome{Name: name, Code: code.ProductNotFound}
	}
	counts, err := repo.CountInUseByProducts(ctx, []int64{id})
	if err != nil {
		hlog.CtxErrorf(ctx, "delete product %d: count in use: %v", id, err)
		return deleteOutcome{Name: name, Code: code.ProductDeleteFailed}
	}
	return deleteOutcome{Name: name, InUse: counts[id], Code: code.ProductInUse}
}

// inUseText 「还有 N 台在用」。
func inUseText(n int64) string { return fmt.Sprintf("还有 %d 台在用", n) }

// DeleteProductResult 单个删除的结果：Code 是业务码，InUse 是 ProductInUse 时的在用台数。
type DeleteProductResult struct {
	Code  int
	InUse int64
}

// DeleteProductChecked 删除商品（管理端，软删除）。有在用实例时不删，回 ProductInUse，
// 并往 ctx 记一句「还有 N 台在用，不再售卖请改为下架」接在文案后面（utils 层拼）。
func (s *ProductService) DeleteProductChecked(ctx context.Context, id int64) DeleteProductResult {
	out := deleteProductGuarded(ctx, id)
	if out.Code == code.ProductInUse {
		errdetail.Set(ctx, inUseText(out.InUse)+"，不再售卖请改为下架")
	}
	return DeleteProductResult{Code: out.Code, InUse: out.InUse}
}

// BatchProductRef 批量结果里的一个商品。
type BatchProductRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// BatchSkipped 批量操作跳过的商品。
type BatchSkipped struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Reason     string `json:"reason"`
	ReasonText string `json:"reason_text"`
	InUseCount int64  `json:"in_use_count"`
}

// BatchDeleteResult 批量删除的结果。
type BatchDeleteResult struct {
	Deleted []BatchProductRef `json:"deleted"`
	Skipped []BatchSkipped    `json:"skipped"`
}

// normalizeBatchIDs 去重、去掉非正数，保持原顺序；空或超过上限返回 false。
func normalizeBatchIDs(ids []int64) ([]int64, bool) {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, len(out) > 0 && len(out) <= MaxBatchProducts
}

// BatchDeleteProducts 批量删除：逐个按单个删除的规则删，有人在用的跳过，最后列出删了哪些、跳过哪些和原因。
func (s *ProductService) BatchDeleteProducts(ctx context.Context, ids []int64) (*BatchDeleteResult, int) {
	list, ok := normalizeBatchIDs(ids)
	if !ok {
		return nil, code.ProductBatchInvalid
	}
	res := &BatchDeleteResult{Deleted: []BatchProductRef{}, Skipped: []BatchSkipped{}}
	for _, id := range list {
		out := deleteProductGuarded(ctx, id)
		switch out.Code {
		case code.ProductSuccess:
			res.Deleted = append(res.Deleted, BatchProductRef{ID: id, Name: out.Name})
		case code.ProductInUse:
			res.Skipped = append(res.Skipped, BatchSkipped{ID: id, Name: out.Name, Reason: SkipReasonInUse,
				ReasonText: inUseText(out.InUse), InUseCount: out.InUse})
		case code.ProductNotFound:
			res.Skipped = append(res.Skipped, BatchSkipped{ID: id, Name: out.Name, Reason: SkipReasonNotFound, ReasonText: "商品不存在或已删除"})
		default:
			res.Skipped = append(res.Skipped, BatchSkipped{ID: id, Name: out.Name, Reason: SkipReasonFailed, ReasonText: "删除失败，请重试"})
		}
	}
	return res, code.ProductSuccess
}

// BatchStatusResult 批量改状态的结果。
type BatchStatusResult struct {
	Updated []BatchProductRef `json:"updated"`
	Skipped []BatchSkipped    `json:"skipped"`
}

// BatchSetProductStatus 批量上架 / 下架 / 转草稿（1 / 2 / 3）。已经是目标状态的也算更新成功（幂等）。
// 已删除、不存在的跳过。与单个编辑一样只改 status，下架不影响老客户续费、升降配。
func (s *ProductService) BatchSetProductStatus(ctx context.Context, ids []int64, status int32) (*BatchStatusResult, int) {
	if status < 1 || status > 3 {
		return nil, code.ProductInvalidStatus
	}
	list, ok := normalizeBatchIDs(ids)
	if !ok {
		return nil, code.ProductBatchInvalid
	}
	rows, err := globals.DB.Pool.Query(ctx, `UPDATE products SET status = $2, updated_at = NOW()
		WHERE id = ANY($1) AND deleted_at IS NULL RETURNING id, name`, list, status)
	if err != nil {
		hlog.CtxErrorf(ctx, "batch set product status: %v", err)
		return nil, code.ProductUpdateFailed
	}
	names := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			hlog.CtxErrorf(ctx, "batch set product status: scan: %v", err)
			return nil, code.ProductUpdateFailed
		}
		names[id] = name
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "batch set product status: %v", err)
		return nil, code.ProductUpdateFailed
	}
	res := &BatchStatusResult{Updated: []BatchProductRef{}, Skipped: []BatchSkipped{}}
	var missing []int64
	for _, id := range list {
		if name, hit := names[id]; hit {
			res.Updated = append(res.Updated, BatchProductRef{ID: id, Name: name})
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		gone := s.productRepo.FindByIDsIncludingDeleted(ctx, missing)
		for _, id := range missing {
			name := ""
			if p := gone[id]; p != nil {
				name = p.Name
			}
			res.Skipped = append(res.Skipped, BatchSkipped{ID: id, Name: name, Reason: SkipReasonNotFound, ReasonText: "商品不存在或已删除"})
		}
	}
	return res, code.ProductSuccess
}

// DeletedProductItem 已删除商品列表的一行。
type DeletedProductItem struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Code         string `json:"code"`
	CategoryID   int64  `json:"category_id"`
	CategoryName string `json:"category_name"`
	Status       int32  `json:"status"`
	DeletedAt    string `json:"deleted_at"`
	InUseCount   int64  `json:"in_use_count"`
	Provisioner  string `json:"provisioner"`
	EndpointID   int64  `json:"endpoint_id"`
}

// DeletedProductList 已删除商品列表。
type DeletedProductList struct {
	List  []DeletedProductItem `json:"list"`
	Count int64                `json:"count"`
}

// ListDeletedProducts 已删除商品（按删除时间倒序），带在用台数：2.6 以前删除时不拦，老数据里有删了还有人在用的。
func (s *ProductService) ListDeletedProducts(ctx context.Context, page, limit int32, name string) (*DeletedProductList, int) {
	res := s.productRepo.ListDeletedProducts(ctx, page, limit, name)
	out := &DeletedProductList{List: []DeletedProductItem{}, Count: res.Count}
	if len(res.List) == 0 {
		return out, code.ProductSuccess
	}
	ids := make([]int64, 0, len(res.List))
	for i := range res.List {
		ids = append(ids, res.List[i].Id)
	}
	inUse, err := repo.CountInUseByProducts(ctx, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "list deleted products: count in use: %v", err)
	}
	cats := s.categoryNameMap(ctx)
	provs := provisionerByResourceType(ctx)
	for i := range res.List {
		p := &res.List[i]
		out.List = append(out.List, DeletedProductItem{
			ID: p.Id, Name: p.Name, Code: p.Code, CategoryID: p.CategoryId, CategoryName: cats[p.CategoryId],
			Status: int32(p.Status), DeletedAt: p.DeletedAt.ToTime().Format("2006-01-02 15:04:05"),
			InUseCount: inUse[p.Id], Provisioner: provs[p.ResourceTypeId], EndpointID: paramEndpointIDOf(p.ProvisionParams),
		})
	}
	return out, code.ProductSuccess
}

// RestoreResult 恢复商品的结果。
type RestoreResult struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Status   int32    `json:"status"`
	Warnings []string `json:"warnings"`
}

// RestoreProduct 恢复已删除的商品：清删除时间，规格、价格、开通参数原样回来。
//
// 原来是「上架」的恢复成「下架」：删除前在卖的商品一恢复就直接对外卖，运营还没检查价格和库存（上游可能早下架了），
// 先停在下架让人确认再上架。草稿、下架保持原样。分类 / 资源类型已被删时给提示，不拦。
func (s *ProductService) RestoreProduct(ctx context.Context, id int64) (*RestoreResult, int) {
	p := s.productRepo.FindByIDIncludingDeleted(ctx, id)
	if p == nil {
		return nil, code.ProductNotFound
	}
	if p.DeletedAt.ToTime().IsZero() {
		return nil, code.ProductNotDeleted
	}
	var status int32
	err := globals.DB.Pool.QueryRow(ctx, `UPDATE products
		SET deleted_at = NULL, status = CASE WHEN status = 1 THEN 2 ELSE status END, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NOT NULL RETURNING status`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, code.ProductNotDeleted // 并发：别人刚恢复过
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "restore product %d: %v", id, err)
		return nil, code.ProductUpdateFailed
	}
	res := &RestoreResult{ID: p.Id, Name: p.Name, Status: status, Warnings: []string{}}
	if s.productRepo.GetCategoryByID(ctx, p.CategoryId) == nil {
		res.Warnings = append(res.Warnings, "原来的分类已被删除，请编辑商品重新选分类")
	}
	if s.productRepo.GetCloudResourceTypeByID(ctx, p.ResourceTypeId) == nil {
		res.Warnings = append(res.Warnings, "原来的资源类型已被删除，请编辑商品重新选资源类型")
	}
	return res, code.ProductSuccess
}

// provisionerByResourceType 资源类型 id → 对接模块名。含已删除的资源类型：商品（和它的实例）还挂着它，
// 与列表按 provisioner 筛选（repo.ListProductAdmin）、来源筛选项（ListUpstreamSources）同一口径。
func provisionerByResourceType(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(provisioner_type, '') FROM cloud_resource_types`)
	if err != nil {
		hlog.CtxWarnf(ctx, "load resource type provisioners: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var p string
		if rows.Scan(&id, &p) == nil {
			out[id] = strings.TrimSpace(p)
		}
	}
	return out
}

// paramEndpointIDOf 商品开通参数里的接入点 id（没填 / 不是纯数字 = 0），口径同 repo.ProductEndpointIDExpr。
// 两版都要用，不能借商业版批量导入里的 paramEndpointID。
func paramEndpointIDOf(v any) int64 {
	m, ok := v.(map[string]any)
	if !ok || m["endpoint_id"] == nil {
		return 0
	}
	s := strings.TrimSpace(fmt.Sprint(m["endpoint_id"]))
	if s == "" || len(s) > 18 || strings.Trim(s, "0123456789") != "" {
		return 0
	}
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
