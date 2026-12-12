package service_instance

import (
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"

	"github.com/bytedance/sonic"
)

// 回包是「原字段平铺 + 新字段」，老前端照旧读原字段。
func TestSyncNoticePayloadIsFlat(t *testing.T) {
	raw, err := sonic.Marshal(withSyncNotice(&service_instance.CommonResp{Code: 0, Msg: "ok"},
		&service_instance_service.SyncNotice{RemoteSync: "retrying", TaskID: 7, Verb: "suspend", VerbLabel: "暂停", Reason: "开通渠道不可用：x"}))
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
