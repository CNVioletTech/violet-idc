package product_service

import (
	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetProductDomains 商品支持的资源域 (架构 §6.3)
func (s *ProductService) GetProductDomains(ctx context.Context, c *app.RequestContext, req *product.GetProductDomainsReq) (*product.GetProductDomainsResp, int) {
	resp := &product.GetProductDomainsResp{}

	prod := (&repo.ProductRepoImpl{}).FindByID(ctx, req.Id)
	if prod == nil {
		return resp, code.ProductNotFound
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT d.id, d.code, d.name, COALESCE(d.provider, 'self') AS provider, d.status
		FROM resource_domains d
		JOIN resource_pools p ON p.domain_id = d.id
		WHERE p.resource_type_id = $1
		  AND d.deleted_at IS NULL
		  AND p.deleted_at IS NULL
		ORDER BY d.id`, prod.ResourceTypeId)
	if err != nil {
		return resp, code.ProductSuccess
	}
	defer rows.Close()

	for rows.Next() {
		item := &product.ProductDomainInfo{}
		var status int16
		if err := rows.Scan(&item.Id, &item.Code, &item.Name, &item.Provider, &status); err != nil {
			continue
		}
		item.Status = int32(status)
		resp.List = append(resp.List, item)
	}
	resp.Count = int64(len(resp.List))
	return resp, code.ProductSuccess
}
