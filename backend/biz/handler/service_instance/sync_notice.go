package service_instance

// 生命周期同步的回包附加信息（不改 proto，照代客下单 notice 的做法在 handler 里平铺加字段）：
//   - 后台暂停 / 恢复 / 终止 / 手工续费：上游没当场同步上时带 notice（本地已生效，已转后台任务）；
//     手工续费让实例停在「已暂停」（管理员暂停期间到期，E6）时带 admin_suspend_kept: true；
//     恢复了但欠费没清、下一次欠费检查还会再停（exec-10）时带 overdue_kept："invoice" 租户还有逾期账单 / "expired" 到期没续；
//   - 后台实例详情、列表：每台带 renew_keeps_admin_suspend（续费以后会不会仍是管理员暂停，给续费弹窗提示，E6）；
//   - 客户端实例详情：带 sync_pending（有在办的解除暂停 / 变配任务时非空）。

import (
	"context"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// okWithSyncNotice 操作成功、且上游转了后台任务、续费后仍是管理员暂停、或恢复后欠费没清时，
// 在原响应旁边加 notice / admin_suspend_kept / overdue_kept；否则原样回。
func okWithSyncNotice(ctx context.Context, c *app.RequestContext, code int, resp *service_instance.CommonResp, slot *service_instance_service.SyncNoticeSlot) {
	if pkgcode.IsSuccess(code) {
		if n, kept, od := slot.Notice(), slot.AdminSuspendKept(), slot.OverdueKept(); n != nil || kept || od != "" {
			utils.Ok(ctx, c, code, withSyncNotice(resp, n, kept, od))
			return
		}
	}
	utils.Ok(ctx, c, code, resp)
}

// withSyncNotice 原响应字段平铺 + notice（有才带）+ admin_suspend_kept（true 才带）+ overdue_kept（非空才带）。
func withSyncNotice(resp *service_instance.CommonResp, n *service_instance_service.SyncNotice, adminSuspendKept bool, overdueKept string) any {
	if resp == nil {
		resp = &service_instance.CommonResp{}
	}
	return struct {
		*service_instance.CommonResp
		Notice           *service_instance_service.SyncNotice `json:"notice,omitempty"`
		AdminSuspendKept bool                                 `json:"admin_suspend_kept,omitempty"`
		OverdueKept      string                               `json:"overdue_kept,omitempty"`
	}{resp, n, adminSuspendKept, overdueKept}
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

// withAdminDetail 管理端实例详情：原字段平铺 + 客户备注（只读，2.6.1 #110 A2）+ renew_keeps_admin_suspend（E6）。
func withAdminDetail(resp *service_instance.ServiceInstanceInfo, note string) any {
	return struct {
		*service_instance.ServiceInstanceInfo
		CustomerNote           string `json:"customer_note"`
		RenewKeepsAdminSuspend bool   `json:"renew_keeps_admin_suspend"`
	}{resp, note, service_instance_service.RenewKeepsAdminSuspend(resp)}
}

// adminListItem 管理端实例列表的一项：原字段平铺 + renew_keeps_admin_suspend（E6）。
type adminListItem struct {
	*service_instance.ServiceInstanceInfo
	RenewKeepsAdminSuspend bool `json:"renew_keeps_admin_suspend"`
}

// withAdminListFlags 管理端实例列表：原响应字段平铺，list 换成每项多带 renew_keeps_admin_suspend 的版本。
func withAdminListFlags(resp *service_instance.AdminListServiceInstanceResp) any {
	items := make([]adminListItem, 0, len(resp.List))
	for _, it := range resp.List {
		items = append(items, adminListItem{it, service_instance_service.RenewKeepsAdminSuspend(it)})
	}
	return struct {
		*service_instance.AdminListServiceInstanceResp
		List []adminListItem `json:"list"`
	}{resp, items}
}
