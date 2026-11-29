package common

import (
	"context"
	"sort"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/dict"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetDict 获取指定类型的字典项
func GetDict(ctx context.Context, c *app.RequestContext) {
	typeCode := c.Param("type")
	if typeCode == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	items := dict.Default().Get(typeCode)
	if items == nil {
		items = []dict.Item{}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Sort < items[j].Sort
	})
	utils.Ok(ctx, c, code.Success, items)
}

// ListDicts 列出所有字典
func ListDicts(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, dict.Default().List())
}

// SetDictReq 设置字典请求
type SetDictReq struct {
	TypeCode string      `json:"type_code" vd:"len($)>0"`
	Items    []dict.Item `json:"items" vd:"len($)>0"`
}

// SetDict 设置字典项（管理员）
func SetDict(ctx context.Context, c *app.RequestContext) {
	var req SetDictReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	dict.Default().Set(req.TypeCode, req.Items)
	utils.Ok(ctx, c, code.Success, nil)
}
