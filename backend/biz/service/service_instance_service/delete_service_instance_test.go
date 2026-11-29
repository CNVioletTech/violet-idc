package service_instance_service

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// 2026-09-13 内测反馈：租户端退订后机器从租户端/后台/CRM 全部消失。
// 退订只能翻状态（status=4 + terminated_at），不能写 deleted_at；
// 列表默认仍列出已终止实例，exclude_terminated=true 才过滤掉。
func TestServiceInstanceService_DeleteKeepsInstanceVisible(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()

	ctx := context.Background()
	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId)
	s := Get()

	reason := "不用了"
	_, ret := s.DeleteServiceInstance(ctx, c, &service_instance.DeleteServiceInstanceReq{Id: fx.instanceId, Reason: &reason})
	if ret != code.Success {
		t.Fatalf("DeleteServiceInstance code=%d", ret)
	}

	// 库里：status=4、terminated_at 有值、deleted_at 仍为 NULL、原因带「用户退订」前缀
	var status int16
	var terminatedAtSet, deletedAtNull bool
	var terminationReason string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT status, terminated_at IS NOT NULL, deleted_at IS NULL, COALESCE(termination_reason, '')
		FROM service_instances WHERE id = $1`, fx.instanceId,
	).Scan(&status, &terminatedAtSet, &deletedAtNull, &terminationReason); err != nil {
		t.Fatalf("query instance: %v", err)
	}
	if status != repo.ServiceInstanceStatusTerminated {
		t.Fatalf("expected status=4 after unsubscribe, got %d", status)
	}
	if !terminatedAtSet {
		t.Fatalf("expected terminated_at to be set")
	}
	if !deletedAtNull {
		t.Fatalf("unsubscribe must not soft-delete: deleted_at should stay NULL")
	}
	if terminationReason != "用户退订："+reason {
		t.Fatalf("unexpected termination_reason %q", terminationReason)
	}

	// 用户端详情照常可见，并透出终止时间/原因
	info, ret := s.GetServiceInstance(ctx, c, &service_instance.GetServiceInstanceReq{Id: fx.instanceId})
	if ret != code.Success || info == nil {
		t.Fatalf("GetServiceInstance after unsubscribe code=%d info=%v", ret, info)
	}
	if info.TerminatedAt == "" || info.TerminationReason == "" {
		t.Fatalf("expected terminated_at/termination_reason in detail, got %q / %q", info.TerminatedAt, info.TerminationReason)
	}

	// 用户端列表：默认列得出
	found := func(excludeTerminated bool) bool {
		resp, ret := s.ListServiceInstance(ctx, c, &service_instance.ListServiceInstanceReq{
			Page: 1, Limit: 50, ExcludeTerminated: excludeTerminated,
		})
		if ret != code.Success || resp == nil {
			t.Fatalf("ListServiceInstance(exclude=%v) code=%d", excludeTerminated, ret)
		}
		for _, it := range resp.List {
			if it.Id == fx.instanceId {
				return true
			}
		}
		return false
	}
	if !found(false) {
		t.Fatalf("terminated instance should still be listed by default")
	}
	// exclude_terminated=true：列不出
	if found(true) {
		t.Fatalf("terminated instance must be hidden when exclude_terminated=true")
	}

	// 重复退订幂等返回成功，不报错
	if _, ret := s.DeleteServiceInstance(ctx, c, &service_instance.DeleteServiceInstanceReq{Id: fx.instanceId}); ret != code.Success {
		t.Fatalf("second DeleteServiceInstance code=%d", ret)
	}

	// 已终止后的续费 / 升配 / 降配 / 自动续费入口统一拒绝
	if _, ret := s.RenewServiceInstance(ctx, c, &service_instance.RenewServiceInstanceReq{Id: fx.instanceId, BillingCycle: 1}); ret != code.ServiceInstanceTerminated {
		t.Fatalf("renew on terminated instance: expected ServiceInstanceTerminated, got %d", ret)
	}
	if _, ret := s.UpgradeServiceInstance(ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: fx.instanceId}); ret != code.ServiceInstanceTerminated {
		t.Fatalf("upgrade on terminated instance: expected ServiceInstanceTerminated, got %d", ret)
	}
	if _, ret := s.DowngradeServiceInstance(ctx, c, &service_instance.DowngradeServiceInstanceReq{Id: fx.instanceId}); ret != code.ServiceInstanceTerminated {
		t.Fatalf("downgrade on terminated instance: expected ServiceInstanceTerminated, got %d", ret)
	}
}
