package migration_service

// #100 第 2 项：迁移进来时就是暂停状态的实例，记一份给客户看的暂停原因（不用老系统的暂停原因原文）。

import (
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/suspendreason"
)

func TestMigratedSuspensionReason(t *testing.T) {
	extra := map[string]any{"suspend_reason": "老系统里管理员写的内部说明"}
	markMigratedSuspension(extra, repo.ServiceInstanceStatusSuspended)
	got := suspendreason.Text(repo.ServiceInstanceStatusSuspended, "normal", extra)
	if s, _ := extra[suspendreason.ExtraKey].(map[string]any); s["code"] != suspendreason.CodeMigrated || got != suspendreason.TextMigrated {
		t.Fatalf("迁移来的暂停实例应记 code=%s、客户看到 %q，得到 extra=%v 客户看到 %q", suspendreason.CodeMigrated, suspendreason.TextMigrated, extra, got)
	}
	active := map[string]any{}
	markMigratedSuspension(active, repo.ServiceInstanceStatusActive)
	if _, ok := active[suspendreason.ExtraKey]; ok {
		t.Fatalf("不是暂停状态的不该记：%v", active)
	}
}
