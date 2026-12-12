package vmops

import (
	"context"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// UpdateCustomerNote PUT /v1/service-instances/:id/customer-note  {"note": "..."}（2.6.1 #110 A2）
//
// 客户改自己实例的备注：只能改自己名下的（ownedInstance），实例暂停中、已过期也能改（不碰上游，
// 不走 boundPlugin 的状态限制）。去首尾空白后最多 100 个字，空串 = 清空。
// 操作记录由路由组上的 ActionLog 中间件落（动作名 customer-note.update）。
func UpdateCustomerNote(ctx context.Context, c *app.RequestContext) {
	id, _, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Note string `json:"note"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	note, fits := service_instance_service.NormalizeCustomerNote(b.Note)
	if !fits {
		utils.Error(ctx, c, code.VMNoteTooLong)
		return
	}
	if err := service_instance_service.SetCustomerNote(ctx, id, note, utils.CurrentUserID(c)); err != nil {
		hlog.CtxErrorf(ctx, "customer note: save si=%d: %v", id, err)
		utils.Error(ctx, c, code.ServiceInstanceUpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"note": note})
}
