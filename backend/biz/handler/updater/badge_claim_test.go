package updater

// 没激活的站点，授权页要有「去领免费授权码」链接（复查 smart-3）。
//
// 领取链接只存在内存里（license.ClaimURL），以前只有回连响应和「检查更新」被拒时会记下；没激活时回连根本不连服务器，
// 管理员要先去在线更新页点一次「检查更新」链接才出现，重启后又没了。后台每个页面都会拉的菜单角标（Badge）
// 其实已经问过更新服务器、拿到了 license_required + claim_url，只是没记。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/pkg/license"
)

func TestBadgeRemembersClaimURLWhenNotActivated(t *testing.T) {
	// 每次跑用不同的链接：领取链接是进程级的，别的用例（查更新被拒）也会记
	claim := fmt.Sprintf("https://www.example.com/console/store/me/community?t=%d", time.Now().UnixNano())
	var editions []string
	useUpdateServer(t, rejectServer(`{"ok":false,"code":"license_required","message":"在线更新需要授权码","claim_url":"`+claim+`"}`, &editions), "2.6.3.0")

	data := getJSON(t, "/api/v1/admin/update/badge")
	if len(editions) == 0 {
		t.Fatal("角标检查应去问更新服务器")
	}
	if data["product_update"] == true {
		t.Fatalf("没激活时角标不该提示有更新: %v", data)
	}
	if got := license.ClaimURL(); got != claim {
		t.Fatalf("角标检查拿到了 license_required + claim_url，授权页的领取链接应为 %q，得到 %q", claim, got)
	}
}
