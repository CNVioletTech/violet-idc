package service_instance

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"

	"github.com/bytedance/sonic"
	"google.golang.org/protobuf/types/known/structpb"
)

// 回包是「原字段平铺 + 新字段」，老前端照旧读原字段。
func TestSyncNoticePayloadIsFlat(t *testing.T) {
	raw, err := sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"},
		&service_instance_service.SyncNotice{RemoteSync: "retrying", TaskID: 7, Verb: "suspend", VerbLabel: "暂停", Reason: "开通渠道不可用：x"}, false, ""))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = sonic.Unmarshal(raw, &m)
	n, _ := m["notice"].(map[string]any)
	if m["msg"] != "ok" || n == nil || n["remote_sync"] != "retrying" || n["task_id"] != float64(7) {
		t.Fatalf("notice 回包形状不对: %s", raw)
	}

	raw, _ = sonic.Marshal(withSyncPending(&service_instance.ServiceInstanceInfo{Id: 3, Name: "vm"},
		&service_instance_service.SyncPending{Verb: "unsuspend", VerbLabel: "解除暂停", Since: "2026-12-03T10:00:00+08:00"},
		service_instance_service.InstanceClientExtras{CustomerNote: "生产库"}))
	m = nil
	_ = sonic.Unmarshal(raw, &m)
	sp, _ := m["sync_pending"].(map[string]any)
	if m["id"] != float64(3) || m["name"] != "vm" || sp == nil || sp["verb"] != "unsuspend" || m["customer_note"] != "生产库" {
		t.Fatalf("sync_pending 回包形状不对: %s", raw)
	}
	raw, _ = sonic.Marshal(withSyncPending(&service_instance.ServiceInstanceInfo{Id: 3}, nil, service_instance_service.InstanceClientExtras{}))
	m = nil
	_ = sonic.Unmarshal(raw, &m)
	if v, ok := m["sync_pending"]; !ok || v != nil {
		t.Fatalf("没有在办同步时 sync_pending 应为 null: %s", raw)
	}
}

// E6：后台手工续费回包带 admin_suspend_kept（true 才带）；后台实例详情、列表每台带 renew_keeps_admin_suspend。
// 都是原字段平铺 + 新字段，老前端照旧读原字段。
func TestAdminSuspendKeptPayloadIsFlat(t *testing.T) {
	raw, _ := sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"}, nil, true, ""))
	var m map[string]any
	_ = sonic.Unmarshal(raw, &m)
	if _, has := m["notice"]; has || m["admin_suspend_kept"] != true || m["msg"] != "ok" {
		t.Fatalf("只有 admin_suspend_kept 时不应带 notice: %s", raw)
	}
	raw, _ = sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"},
		&service_instance_service.SyncNotice{RemoteSync: "queued", TaskID: 9, Verb: "renew"}, false, ""))
	m = nil
	_ = sonic.Unmarshal(raw, &m)
	if _, has := m["admin_suspend_kept"]; has || m["notice"] == nil {
		t.Fatalf("没停在管理员暂停时不应带 admin_suspend_kept: %s", raw)
	}

	adminSuspended := func(status int32) *service_instance.ServiceInstanceInfo {
		extra, _ := structpb.NewStruct(map[string]any{"suspension": map[string]any{"code": "admin", "text": ""}})
		return &service_instance.ServiceInstanceInfo{Id: 5, Name: "vm", Status: status, Extra: extra}
	}
	raw, _ = sonic.Marshal(withAdminDetail(adminSuspended(3), "客户备注"))
	m = nil
	_ = sonic.Unmarshal(raw, &m)
	if m["id"] != float64(5) || m["customer_note"] != "客户备注" || m["renew_keeps_admin_suspend"] != true {
		t.Fatalf("管理员暂停后过期的实例详情应带 renew_keeps_admin_suspend=true: %s", raw)
	}

	list := &service_instance.AdminListServiceInstanceResp{Count: 3, FilterProductName: "云主机",
		List: []*service_instance.ServiceInstanceInfo{adminSuspended(3), adminSuspended(1), {Id: 6, Status: 3}}}
	raw, _ = sonic.Marshal(withAdminListFlags(list))
	var lm struct {
		Count             int64            `json:"count"`
		FilterProductName string           `json:"filter_product_name"`
		List              []map[string]any `json:"list"`
	}
	if err := sonic.Unmarshal(raw, &lm); err != nil {
		t.Fatal(err)
	}
	if lm.Count != 3 || lm.FilterProductName != "云主机" || len(lm.List) != 3 {
		t.Fatalf("列表原字段应照旧: %s", raw)
	}
	want := []bool{true, false, false} // 管理员暂停后过期 / 运行中（标记是旧的）/ 普通过期
	for i, it := range lm.List {
		if it["renew_keeps_admin_suspend"] != want[i] || it["id"] == nil {
			t.Fatalf("列表第 %d 项 renew_keeps_admin_suspend 应为 %v: %s", i, want[i], raw)
		}
	}
}

// exec-10：后台恢复以后欠费没清的，回包带 overdue_kept（原因）；一起清了的不带。
func TestOverdueKeptPayloadIsFlat(t *testing.T) {
	raw, _ := sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"}, nil, false, "invoice"))
	var m map[string]any
	_ = sonic.Unmarshal(raw, &m)
	if _, has := m["notice"]; has || m["overdue_kept"] != "invoice" || m["msg"] != "ok" {
		t.Fatalf("回包形状不对: %s", raw)
	}
	raw, _ = sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"}, nil, true, ""))
	m = nil
	_ = sonic.Unmarshal(raw, &m)
	if _, has := m["overdue_kept"]; has {
		t.Fatalf("欠费清了的不应带 overdue_kept: %s", raw)
	}
}
