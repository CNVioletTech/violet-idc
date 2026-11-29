package license

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// 集成测试：跑真的授权服务器（127.0.0.1:9402），不 mock。
// 环境变量没设就跳过，这样普通 go test ./... 不受影响。
func TestIntegrationAgainstRealServer(t *testing.T) {
	lid := os.Getenv("LIC_ID")
	pub := os.Getenv("LIC_PUB")
	if lid == "" || pub == "" {
		t.Skip("未设置 LIC_ID / LIC_PUB，跳过集成测试")
	}
	dir := t.TempDir()
	m, err := New(Options{
		Product: "smart", PublicKey: pub, ServerURL: "http://127.0.0.1:9402",
		Version: "1.0.0", StatePath: dir + "/license.json",
	})
	if err != nil {
		t.Fatalf("构造失败: %v", err)
	}

	if st := m.Status(); st.State != StateUnlicensed {
		t.Fatalf("激活前应为 unlicensed，实际 %s", st.State)
	}
	t.Logf("激活前: %s", m.Status().State)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := m.Activate(ctx, lid); err != nil {
		t.Fatalf("激活失败: %v", err)
	}
	st := m.Status()
	if st.State != StateActive {
		t.Fatalf("激活后应为 active，实际 %s (%s)", st.State, st.Message)
	}
	t.Logf("激活后: %s | %s | %s版 | 限额 %v",
		st.State, st.Licensee, st.Edition, st.Limits)

	// 证书落盘了没有——重启后必须还认得出授权
	if _, err := os.Stat(dir + "/license.json"); err != nil {
		t.Fatalf("证书未落盘: %v", err)
	}
	m2, err := New(Options{Product: "smart", PublicKey: pub,
		ServerURL: "http://127.0.0.1:9402", StatePath: dir + "/license.json"})
	if err != nil {
		t.Fatal(err)
	}
	if m2.Status().State != StateActive {
		t.Fatalf("重启后应恢复 active，实际 %s", m2.Status().State)
	}
	t.Log("重启后从磁盘恢复: active ✓")

	// 限额
	if !Allowed("max_instances", 49) {
		t.Error("49 < 50 应放行")
	}
	SetGlobal(m)
	defer SetGlobal(nil)
	if Allowed("max_instances", 50) {
		t.Error("到达上限 50 应拦截")
	}
	if !Allowed("no_such_limit", 999999) {
		t.Error("未定义的限额应视为不限")
	}
	t.Log("限额判定正确 ✓")

	// 机器码不符：把证书塞给另一台"机器"
	m3, _ := New(Options{Product: "smart", PublicKey: pub, StatePath: dir + "/license.json"})
	m3.machineID = "MC-someone-elses-machine"
	if st := m3.Status(); st.State != StateReadOnly {
		t.Fatalf("机器码不符应降级，实际 %s", st.State)
	} else {
		t.Logf("换机器后: readonly ✓ — %s", st.Message)
	}

	// 服务器连不上：不该动本地证书，应进入宽限而不是立刻失效
	m4, _ := New(Options{Product: "smart", PublicKey: pub,
		ServerURL: "http://127.0.0.1:1", StatePath: dir + "/license.json"})
	_ = m4.Refresh(context.Background())
	if st := m4.Status(); st.State != StateActive {
		t.Fatalf("连不上服务器不该立刻失效，实际 %s", st.State)
	}
	t.Log("服务器连不上仍 active（宽限期生效）✓")
}

// 吊销必须真的生效。
//
// 这条是浏览器实测抓出来的：原先收到「已吊销」答复就把证书整个删掉，
// 状态于是退化成「未激活」，而未激活是**不拦截**的——被吊销的客户
// 照样能下单，吊销完全形同虚设。
func TestRevocationCausesReadOnly(t *testing.T) {
	lid := os.Getenv("LIC_ID_REVOKE")
	pub := os.Getenv("LIC_PUB")
	if lid == "" || pub == "" {
		t.Skip("未设置 LIC_ID_REVOKE / LIC_PUB，跳过")
	}
	dir := t.TempDir()
	mk := func() *Manager {
		m, err := New(Options{Product: "smart", PublicKey: pub,
			ServerURL: "http://127.0.0.1:9402", StatePath: dir + "/license.json"})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}

	m := mk()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := m.Activate(ctx, lid); err != nil {
		t.Fatalf("激活失败: %v", err)
	}
	if st := m.Status(); st.State != StateActive {
		t.Fatalf("激活后应 active，实际 %s", st.State)
	}

	// 由外部（测试脚本）吊销后，再回连一次
	revokeVia(t, lid)
	_ = m.Refresh(context.Background())

	st := m.Status()
	if st.State != StateReadOnly {
		t.Fatalf("吊销后必须进入只读，实际 %s（%s）", st.State, st.Message)
	}
	// 证书要留着：管理员得看得出是谁的授权被停了
	if st.Licensee == "" {
		t.Error("吊销后仍应能看出被授权方是谁")
	}
	t.Logf("吊销后: %s | %s | %s", st.State, st.Licensee, st.Message)

	// 重启后仍然是只读——标记必须落盘，否则重启一下就"解封"了
	if st2 := mk().Status(); st2.State != StateReadOnly {
		t.Fatalf("重启后仍应只读，实际 %s", st2.State)
	}
	t.Log("重启后仍为只读 ✓（标记已落盘）")

	// 服务商恢复授权（误吊销）后，回连一次必须回到 active。
	// 恢复后签发的证书 jti 与原来相同，黑名单不清就会永远只读——线上踩过。
	unrevokeVia(t, lid)
	m3 := mk()
	if err := m3.Refresh(context.Background()); err != nil {
		t.Fatalf("恢复授权后回连失败: %v", err)
	}
	if st3 := m3.Status(); st3.State != StateActive {
		t.Fatalf("恢复授权并回连后应 active，实际 %s（%s）", st3.State, st3.Message)
	}
	// 重启后也得是 active：黑名单文件里的记录必须已经清掉
	if st4 := mk().Status(); st4.State != StateActive {
		t.Fatalf("恢复后重启仍应 active，实际 %s（%s）", st4.State, st4.Message)
	}
	t.Log("恢复授权后回到 active ✓（黑名单已清）")
}

func unrevokeVia(t *testing.T, id string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost,
		"http://127.0.0.1:9402/v1/admin/licenses/"+id+"/unrevoke", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+os.Getenv("AUTH_ADMIN_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("恢复请求失败: %v", err)
	}
	resp.Body.Close()
}

func revokeVia(t *testing.T, id string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost,
		"http://127.0.0.1:9402/v1/admin/licenses/"+id+"/revoke",
		strings.NewReader(`{"note":"测试"}`))
	req.Header.Set("Authorization", "Bearer "+os.Getenv("AUTH_ADMIN_TOKEN"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("吊销请求失败: %v", err)
	}
	resp.Body.Close()
}
