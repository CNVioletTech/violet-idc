package service_instance

// 生命周期同步的回包附加信息（不改 proto，照代客下单 notice 的做法在 handler 里平铺加字段）：
//   - 后台暂停 / 恢复 / 终止 / 手工续费：上游没当场同步上时带 notice（本地已生效，已转后台任务）；
//   - 客户端实例详情：带 sync_pending（有在办的解除暂停 / 变配任务时非空）。

import (
	"context"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// okWithSyncNotice 操作成功且上游转了后台任务时，在原响应旁边加 notice；否则原样回。
func okWithSyncNotice(ctx context.Context, c *app.RequestContext, code int, resp *service_instance.CommonResp, slot *service_instance_service.SyncNoticeSlot) {
	if n := slot.Notice(); n != nil && pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, withSyncNotice(resp, n))
		return
	}
	utils.Ok(ctx, c, code, resp)
}

// withSyncNotice 原响应字段平铺 + notice。
func withSyncNotice(resp *service_instance.CommonResp, n *service_instance_service.SyncNotice) any {
	if resp == nil {
		resp = &service_instance.CommonResp{}
	}
	return struct {
		*service_instance.CommonResp
		Notice *service_instance_service.SyncNotice `json:"notice"`
	}{resp, n}
}

// okWithSyncPending 客户端实例详情：原字段平铺，另加 sync_pending（没有在办的同步时为 null）
// 和客户备注等平铺字段（2.6.1 #110，见 InstanceClientExtras）。
func okWithSyncPending(ctx context.Context, c *app.RequestContext, code int, resp *service_instance.ServiceInstanceInfo) {
	if resp == nil || !pkgcode.IsSuccess(code) {
		utils.Ok(ctx, c, code, resp)
		return
	}
	utils.Ok(ctx, c, code, withSyncPending(resp, service_instance_service.SyncPendingOf(ctx, resp.Id),
		service_instance_service.ClientExtraOf(ctx, resp)))
}

// withSyncPending 原响应字段平铺 + sync_pending + 客户端平铺字段。
func withSyncPending(resp *service_instance.ServiceInstanceInfo, sp *service_instance_service.SyncPending, ex service_instance_service.InstanceClientExtras) any {
	return struct {
		*service_instance.ServiceInstanceInfo
		SyncPending *service_instance_service.SyncPending `json:"sync_pending"`
		service_instance_service.InstanceClientExtras
	}{resp, sp, ex}
}

// withCustomerNote 管理端实例详情：原字段平铺 + 客户备注（只读，2.6.1 #110 A2）。
func withCustomerNote(resp *service_instance.ServiceInstanceInfo, note string) any {
	return struct {
		*service_instance.ServiceInstanceInfo
		CustomerNote string `json:"customer_note"`
	}{resp, note}
}
