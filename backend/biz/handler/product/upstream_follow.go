package product

// 「跟随上游」定价的管理端接口。都是手写路由（见 internal/app/common_routes.go），
// 出错把原因原样给运营看，别只回一个"失败"。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func failWith(c *app.RequestContext, code int, err error) {
	c.JSON(200, utils.ApiResult{Code: code, Message: err.Error()})
}

// PreviewUpstreamProduct GET /api/v1/admin/products/upstream-preview
//
//	?resource_type_id=&endpoint_id=&upstream_product_id=&upstream_module=&markup_type=&markup_value=&rounding=&markup_basis=
//
// 向导里选好上游商品后拉全貌、套加价规则给运营看，不落库。
func PreviewUpstreamProduct(ctx context.Context, c *app.RequestContext) {
	rtID, _ := strconv.ParseInt(string(c.Query("resource_type_id")), 10, 64)
	params := map[string]any{}
	for _, k := range []string{"endpoint_id", "upstream_product_id", "upstream_pid", "upstream_module"} {
		if v := strings.TrimSpace(string(c.Query(k))); v != "" {
			params[k] = v
		}
	}
	markup := map[string]any{
		"type": string(c.Query("markup_type")), "value": string(c.Query("markup_value")), "rounding": string(c.Query("rounding")),
		"basis": string(c.Query("markup_basis")),
	}
	fp, err := product_service.PreviewUpstreamProduct(ctx, rtID, params, markup)
	if err != nil {
		failWith(c, pkgcode.ProductInvalidResource, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, fp)
}

// ImportUpstreamProduct POST /api/v1/admin/products/import-upstream
func ImportUpstreamProduct(ctx context.Context, c *app.RequestContext) {
	var req product_service.ImportUpstreamReq
	if err := c.BindAndValidate(&req); err != nil {
		failWith(c, pkgcode.ProductCreateFailed, err)
		return
	}
	res, err := product_service.Get().ImportUpstreamProduct(ctx, &req)
	if err != nil {
		failWith(c, pkgcode.ProductCreateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, res)
}

// ResyncUpstreamProduct POST /api/v1/admin/products/:id/resync-upstream  {"apply": false}
//
// apply=false 只回差异清单；运营看过确认后再带 apply=true 写入。
func ResyncUpstreamProduct(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	var body struct {
		Apply bool `json:"apply"`
	}
	_ = c.BindJSON(&body)
	res, err := product_service.ResyncUpstreamProduct(ctx, id, body.Apply)
	if err != nil {
		failWith(c, pkgcode.ProductUpdateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, res)
}

// SetFollowMarkup PUT /api/v1/admin/products/:id/markup  {"markup": {type,value,rounding,basis}}
func SetFollowMarkup(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	var body struct {
		Markup map[string]any `json:"markup"`
	}
	if err := c.BindJSON(&body); err != nil {
		failWith(c, pkgcode.ProductUpdateFailed, err)
		return
	}
	res, err := product_service.SetFollowMarkup(ctx, id, body.Markup)
	if err != nil {
		failWith(c, pkgcode.ProductUpdateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, res)
}

// SwitchFollowOff POST /api/v1/admin/products/:id/follow-off  转成自定价
func SwitchFollowOff(ctx context.Context, c *app.RequestContext) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		utils.Error(ctx, c, pkgcode.ProductNotFound)
		return
	}
	if err := product_service.SwitchFollowOff(ctx, id); err != nil {
		failWith(c, pkgcode.ProductUpdateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.ProductSuccess, nil)
}
