package data_transfer_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres/types"
	"context"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// parseJSONAny 把 JSON 字符串解析为 jsonb 列可用的值；空返回 nil，非法回退原串
func parseJSONAny(s string) types.ANY {
	if s == "" {
		return types.ANY(nil)
	}
	var v interface{}
	if err := sonic.Unmarshal([]byte(s), &v); err != nil {
		return types.ANY(s)
	}
	return types.ANY(v)
}

func (s *DataTransferService) CreateTemplate(ctx context.Context, c *app.RequestContext, req *data_transfer.CreateTemplateReq) (*data_transfer.CommonResp, int) {
	// 表名 / 列名会被直接拼进 SQL，且模板内容完全由请求方决定：
	// 必须先过服务端硬编码的表白名单与敏感列黑名单（见 table_guard.go）。
	if !isAllowedTransferTable(req.TableName) {
		return &data_transfer.CommonResp{}, code.InvalidRequest
	}
	if !validateTemplateColumns(req.Columns) {
		return &data_transfer.CommonResp{}, code.InvalidRequest
	}
	entityData := utils.Copy[entity.DataTemplate](req)
	// columns/filters 是 jsonb 列，请求传的是 JSON 字符串，需解析后赋值
	entityData.Columns = parseJSONAny(req.Columns)
	if req.Filters != nil {
		entityData.Filters = parseJSONAny(*req.Filters)
	}
	ok := s.templateRepo.Create(ctx, entityData)
	if !ok {
		return &data_transfer.CommonResp{}, code.CreateFailed
	}
	return &data_transfer.CommonResp{}, code.Success
}
