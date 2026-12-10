package product_service

// 管理端商品列表的「在用」列与上游来源筛选（需求表 #15 #16）、按实例取商品详情（需求表 #13，升降配弹窗用）。两版都有。

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminProductItem 管理端商品列表的一行：原 ProductInfo 平铺 + 新字段（只加不删，老调用方不受影响）。
type AdminProductItem struct {
	*product.ProductInfo
	// InUseCount 在用台数（口径 repo.InstanceInUseCond）。前端点数字跳实例列表 ?product_id=<id>
	InUseCount int64 `json:"in_use_count"`
	// Provisioner 对接平台（资源类型的 provisioner_type）
	Provisioner string `json:"provisioner"`
	// EndpointID 开通参数里的接入点 id，没填为 0
	EndpointID int64 `json:"endpoint_id"`
	// ImportBatch 批量导入批次号（商业版批量导入写在 extra.upstream_import.batch），不是批量导入建的为空串
	ImportBatch string `json:"import_batch"`
}

// AdminProductList 管理端商品列表。
type AdminProductList struct {
	List  []AdminProductItem `json:"list"`
	Count int64              `json:"count"`
}

// ListProductAdmin 管理端商品列表：原 ListProduct 的筛选 + 上游来源筛选，每行带在用台数和来源。
func (s *ProductService) ListProductAdmin(ctx context.Context, req *product.ListProductReq, f repo.ProductSourceFilter) (*AdminProductList, int) {
	res := s.productRepo.ListProductAdmin(ctx, &repo.ProductFindListReq{
		Page:           req.GetPage(),
		Limit:          req.GetLimit(),
		Name:           req.Name,
		CategoryId:     req.CategoryId,
		ResourceTypeId: req.ResourceTypeId,
		Status:         req.Status,
	}, f)
	out := &AdminProductList{List: []AdminProductItem{}}
	if res == nil {
		return out, code.ProductSuccess
	}
	out.Count = res.Count
	if len(res.List) == 0 {
		return out, code.ProductSuccess
	}
	ids := make([]int64, 0, len(res.List))
	for i := range res.List {
		ids = append(ids, res.List[i].Id)
	}
	inUse, err := repo.CountInUseByProducts(ctx, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "list products: count in use: %v", err)
	}
	catNames := s.categoryNameMap(ctx)
	provs := provisionerByResourceType(ctx)
	for i := range res.List {
		p := &res.List[i]
		info := toProductInfo(p)
		info.CategoryName = catNames[info.CategoryId]
		out.List = append(out.List, AdminProductItem{
			ProductInfo: info,
			InUseCount:  inUse[p.Id],
			Provisioner: provs[p.ResourceTypeId],
			EndpointID:  paramEndpointIDOf(p.ProvisionParams),
			ImportBatch: importBatchOf(p),
		})
	}
	return out, code.ProductSuccess
}

// importBatchOf 商品的批量导入批次号（extra.upstream_import.batch），口径同 repo.ProductImportBatchExpr。
func importBatchOf(p *entity.Product) string {
	extra, ok := any(p.Extra).(map[string]any)
	if !ok {
		return ""
	}
	ui, ok := extra["upstream_import"].(map[string]any)
	if !ok {
		return ""
	}
	b, _ := ui["batch"].(string)
	return b
}

// UpstreamBatchGroup 来源下的一个批量导入批次。
type UpstreamBatchGroup struct {
	Batch        string `json:"batch"`
	At           string `json:"at"`
	ProductCount int64  `json:"product_count"`
}

// UpstreamSource 商品列表「上游来源」筛选的一项：对接平台 + 接入点。
type UpstreamSource struct {
	Provisioner      string               `json:"provisioner"`
	ProvisionerTitle string               `json:"provisioner_title"`
	EndpointID       int64                `json:"endpoint_id"`
	EndpointTitle    string               `json:"endpoint_title"`
	ProductCount     int64                `json:"product_count"`
	Batches          []UpstreamBatchGroup `json:"batches"`
}

// provisionerTitle 对接模块的显示名：插件名称；manual 叫「手动开通」；插件没装回退成模块名本身。
func provisionerTitle(name string) string {
	switch name {
	case "":
		return "未设置对接模块"
	case "manual":
		return "手动开通"
	}
	if p, ok := plugin.Get(name); ok && p != nil {
		if t := strings.TrimSpace(p.Manifest().Title); t != "" {
			return t
		}
	}
	return name
}

// ListUpstreamSources 未删除商品按（对接平台, 接入点）分组的来源，带每组的批量导入批次（商业版才有）。
// 只列有商品的来源；顺序：对接平台、接入点 id；批次按导入时间倒序。
func (s *ProductService) ListUpstreamSources(ctx context.Context) ([]UpstreamSource, int) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT COALESCE(rt.provisioner_type, '') AS prov, `+repo.ProductEndpointIDExpr("p")+` AS ep,
		       `+repo.ProductImportBatchExpr("p")+` AS batch,
		       COALESCE(MIN(p.extra->'upstream_import'->>'at'), '') AS at, COUNT(*)
		  FROM products p
		  LEFT JOIN cloud_resource_types rt ON rt.id = p.resource_type_id
		 WHERE p.deleted_at IS NULL
		 GROUP BY 1, 2, 3`)
	if err != nil {
		hlog.CtxErrorf(ctx, "list upstream sources: %v", err)
		return nil, code.ProductInvalidResource
	}
	type key struct {
		prov string
		ep   int64
	}
	groups := map[key]*UpstreamSource{}
	var order []key
	for rows.Next() {
		var k key
		var batch, at string
		var n int64
		if err := rows.Scan(&k.prov, &k.ep, &batch, &at, &n); err != nil {
			rows.Close()
			hlog.CtxErrorf(ctx, "list upstream sources: scan: %v", err)
			return nil, code.ProductInvalidResource
		}
		g := groups[k]
		if g == nil {
			g = &UpstreamSource{Provisioner: k.prov, ProvisionerTitle: provisionerTitle(k.prov), EndpointID: k.ep, Batches: []UpstreamBatchGroup{}}
			groups[k] = g
			order = append(order, k)
		}
		g.ProductCount += n
		if batch != "" {
			g.Batches = append(g.Batches, UpstreamBatchGroup{Batch: batch, At: at, ProductCount: n})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		hlog.CtxErrorf(ctx, "list upstream sources: %v", err)
		return nil, code.ProductInvalidResource
	}
	titles := endpointTitles(ctx)
	out := make([]UpstreamSource, 0, len(order))
	sort.Slice(order, func(i, j int) bool {
		if order[i].prov != order[j].prov {
			return order[i].prov < order[j].prov
		}
		return order[i].ep < order[j].ep
	})
	for _, k := range order {
		g := groups[k]
		if g.EndpointID > 0 {
			if t, ok := titles[g.EndpointID]; ok {
				g.EndpointTitle = t
			} else {
				g.EndpointTitle = "接入点 #" + strconv.FormatInt(g.EndpointID, 10) + "（已删除）"
			}
		}
		sort.SliceStable(g.Batches, func(i, j int) bool {
			if g.Batches[i].At != g.Batches[j].At {
				return g.Batches[i].At > g.Batches[j].At
			}
			return g.Batches[i].Batch > g.Batches[j].Batch
		})
		out = append(out, *g)
	}
	return out, code.ProductSuccess
}

func endpointTitles(ctx context.Context) map[int64]string {
	out := map[int64]string{}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(title, '') FROM provisioner_endpoints`)
	if err != nil {
		hlog.CtxWarnf(ctx, "load provisioner endpoints: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t string
		if rows.Scan(&id, &t) == nil {
			out[id] = t
		}
	}
	return out
}

// InstanceProductDetail 按实例取商品详情（升降配弹窗用）：与公开商品详情同结构，多三个字段。
type InstanceProductDetail struct {
	*product.ProductDetailInfo
	SpecRules []specrules.PublicRule `json:"spec_rules"`
	// ProductDeleted 商品已被后台删除
	ProductDeleted bool `json:"product_deleted"`
	// ProductOnSale 商品现在上架（status=1 且没删）
	ProductOnSale bool `json:"product_on_sale"`
	// HiddenSpecs 由线路决定、弹窗里要锁住的规格 code（route_policy.LockedSpecs）
	HiddenSpecs []string `json:"hidden_specs"`
}

// GetInstanceProduct 按实例取它的商品详情：**只给实例的主人**，商品下架、已删除也给。
//
// 公开的 GET /api/v1/products/:id 照旧只给上架商品——下架商品不能借这条重新对所有人可见。
// 这里的门槛是「这台实例是不是你的」：租户取不到（匿名）一律当实例不存在（fail-closed，与实例详情一致）。
func (s *ProductService) GetInstanceProduct(ctx context.Context, instanceID, tenantID int64) (*InstanceProductDetail, int) {
	if tenantID <= 0 || instanceID <= 0 {
		return nil, code.ServiceInstanceNotFound
	}
	si := repo.NewServiceInstanceRepo().GetServiceInstance(ctx, instanceID, tenantID)
	if si == nil {
		return nil, code.ServiceInstanceNotFound
	}
	p := s.productRepo.FindByIDIncludingDeleted(ctx, si.ProductId)
	if p == nil {
		return nil, code.ProductNotFound
	}
	deleted := !p.DeletedAt.ToTime().IsZero()
	hidden, err := route_policy.LockedSpecs(ctx, p.Id)
	if err != nil {
		hlog.CtxWarnf(ctx, "instance %d product %d: locked specs: %v", instanceID, p.Id, err)
		hidden = []string{}
	}
	return &InstanceProductDetail{
		ProductDetailInfo: s.publicDetailOf(ctx, p),
		SpecRules:         specrules.PublicRules(ctx, p.Id),
		ProductDeleted:    deleted,
		ProductOnSale:     !deleted && p.Status == 1,
		HiddenSpecs:       hidden,
	}, code.Success
}
