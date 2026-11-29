package cart

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/utils"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 购物车非商品行（域名等，见 cart_service/ext_lines.go） ====================

// ExtAdd POST /v1/cart/ext
// 单条 {"kind":"domain","payload":{...}} 或批量 {"items":[{"kind":"domain","payload":{...}}]}。
func ExtAdd(ctx context.Context, c *app.RequestContext) {
	var req cart_service.ExtAddReq
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	ids, ret := cart_service.Get().ExtAdd(ctx, c, &req)
	if ids == nil {
		ids = []int64{}
	}
	utils.Ok(ctx, c, ret, map[string]any{"ids": ids})
}

// ExtUpdate PUT /v1/cart/ext/:id  body = 要改的 payload 字段（与原 payload 合并）
func ExtUpdate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var patch map[string]any
	if err := sonic.Unmarshal(c.Request.Body(), &patch); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, cart_service.Get().ExtUpdate(ctx, c, id, patch), nil)
}

// ExtRemove DELETE /v1/cart/ext/:id
func ExtRemove(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	utils.Ok(ctx, c, cart_service.Get().ExtRemove(ctx, c, id), nil)
}
