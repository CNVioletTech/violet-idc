package approval_service_test

// 安全检查第 5 条：开票的文件地址只接受 http / https、必须带主机名、限制长度（审批中心和原开票接口都过同一道校验）。
// 客户控制台把它直接当链接打开，不校验的话能填 javascript: 之类的地址。商业版（开票只在商业版）。

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/pkg/code"
)

func TestFapiaoFileURLValidated(t *testing.T) {
	f := setup(t)
	sa := f.superAdmin()
	bad := []string{"javascript:alert(document.cookie)", "data:text/html,<b>x</b>", "ftp://files.example.com/a.pdf",
		"//files.example.com/a.pdf", "https:///nohost", "files.example.com/a.pdf", "https://files.example.com/" + strings.Repeat("a", 600)}
	for _, u := range bad {
		id := f.fapiao("10")
		mustCode(t, "审批中心开票 "+u[:min(len(u), 40)], f.call(sa, "POST", fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d/approve", id),
			map[string]any{"file_url": u}), code.FapiaoFileURLInvalid)
		mustCode(t, "原开票接口 "+u[:min(len(u), 40)], f.call(sa, "POST", fmt.Sprintf("/api/v1/admin/fapiao-requests/%d/issue", id),
			map[string]any{"file_url": u}), code.FapiaoFileURLInvalid)
		if s := f.status("fapiao_requests", id); s != 1 {
			t.Fatalf("地址不合法时开票申请不能动，状态 %d（%s）", s, u)
		}
	}
	id := f.fapiao("10")
	mustOK(t, "正常的 https 地址", f.call(sa, "POST", fmt.Sprintf("/api/v1/admin/approvals/fapiao/%d/approve", id),
		map[string]any{"file_url": "https://files.example.com/fp/2026/12/a.pdf"}))
}
