package spec

// 规格组合规则（后台「组合规则」页签）。hz 生成的 spec 路由组不便手改，路由挂在 internal/app/common_routes.go。

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// failMsg 把业务原因（「「内存」没有 3GB 这一档」）原话回给运营。
func failMsg(c *app.RequestContext, code int, err error) {
	c.JSON(200, utils.ApiResult{Code: code, Message: err.Error()})
}

func pathID(c *app.RequestContext) int64 {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// ListSpecRules GET /api/v1/admin/products/:id/spec-rules
// 全部规则（含停用的）、每条的一句话描述与检查结果，以及编辑器用的规格清单。
func ListSpecRules(ctx context.Context, c *app.RequestContext) {
	id := pathID(c)
	if id == 0 {
		utils.Error(ctx, c, pkgcode.SpecTemplateInvalidProduct)
		return
	}
	res, err := specrules.ListForAdmin(ctx, id)
	if err != nil {
		failMsg(c, pkgcode.SpecTemplateInvalidProduct, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.SpecSuccess, res)
}

// CreateSpecRule POST /api/v1/admin/products/:id/spec-rules  {when, then, remark, status, sort_order}
// 返回新规则 id 与保存后的检查提示（死路组合、默认配置不满足等，只提示不拦）。
func CreateSpecRule(ctx context.Context, c *app.RequestContext) {
	id := pathID(c)
	if id == 0 {
		utils.Error(ctx, c, pkgcode.SpecTemplateInvalidProduct)
		return
	}
	var in specrules.RuleInput
	if err := c.BindJSON(&in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	ruleID, warns, err := specrules.CreateManual(ctx, id, &in)
	if err != nil {
		failMsg(c, pkgcode.SpecTemplateCreateFailed, err)
		return
	}
	utils.SetCreatedID(c, ruleID)
	utils.Ok(ctx, c, pkgcode.SpecSuccess, map[string]any{"id": ruleID, "warnings": nonNilStrings(warns)})
}

// UpdateSpecRule PUT /api/v1/admin/spec-rules/:id  上游同步的规则只读。
func UpdateSpecRule(ctx context.Context, c *app.RequestContext) {
	id := pathID(c)
	if id == 0 {
		utils.Error(ctx, c, pkgcode.SpecTemplateNotFound)
		return
	}
	var in specrules.RuleInput
	if err := c.BindJSON(&in); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	warns, err := specrules.UpdateManual(ctx, id, &in)
	if err != nil {
		failMsg(c, pkgcode.SpecTemplateUpdateFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.SpecSuccess, map[string]any{"warnings": nonNilStrings(warns)})
}

// DeleteSpecRule DELETE /api/v1/admin/spec-rules/:id  上游同步的规则不能删。
func DeleteSpecRule(ctx context.Context, c *app.RequestContext) {
	id := pathID(c)
	if id == 0 {
		utils.Error(ctx, c, pkgcode.SpecTemplateNotFound)
		return
	}
	if err := specrules.DeleteManual(ctx, id); err != nil {
		failMsg(c, pkgcode.SpecTemplateDeleteFailed, err)
		return
	}
	utils.Ok(ctx, c, pkgcode.SpecSuccess, nil)
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
