package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func respFixtureRoot() string {
	return filepath.Join("testdata", "respfixture")
}

// TestRespFixture 用夹具验证响应方向的检查器：该报的报、不该报的不报
func TestRespFixture(t *testing.T) {
	res, err := RunResponse(respFixtureRoot())
	if err != nil {
		t.Fatalf("RunResponse: %v", err)
	}
	got := make([]string, 0, len(res.New))
	for _, f := range res.New {
		got = append(got, f.Func+"/"+f.Key)
	}
	sort.Strings(got)

	want := []string{
		// 裸拷贝：entity 叫 Type，DTO 叫 DemoType，配不上
		"ListDemo/demo.DemoInfo.DemoType <- entity.Demo",
		// 裸拷贝：entity 里压根没有 Extra
		"ListDemo/demo.DemoInfo.Extra <- entity.Demo",
		// 同包 helper 补了 DemoType，只剩 Extra
		"ListDemoFilled/demo.DemoInfo.Extra <- entity.Demo",
		// ListDemoMapper 走显式 mapper，没有拷贝调用点，一条都不该报
		// Remark 有 copy:"Remark" 别名、Internal 有 copy:"-"、state 未导出，都不该报
	}
	if len(got) != len(want) {
		t.Fatalf("发现的问题不符：\n got %v\nwant %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("发现的问题不符：\n got %v\nwant %v", got, want)
		}
	}
	// 只有两处拷贝调用点是响应方向；BuildRepoReq 的目标是 repo 请求，不该被计入
	if res.Sites != 2 {
		t.Fatalf("响应方向调用点数不符：got %d, want 2", res.Sites)
	}
}

// TestRespFixtureAllowlist 登记后不再报，并且登记条目失效时会被指出
func TestRespFixtureAllowlist(t *testing.T) {
	root := respFixtureRoot()
	allowPath := filepath.Join(root, "tools", "listfiltercheck", "resp_allow.txt")
	content := "demo.DemoInfo.DemoType <- entity.Demo | TODO: 夹具用\n" +
		"demo.DemoInfo.Extra <- entity.Demo | 夹具用：确认无需处理\n" +
		"demo.DemoInfo.Gone <- entity.Demo | 已经修好了的条目\n"
	// git 不跟踪空目录，夹具里的 tools/listfiltercheck/ 提交不上去，
	// 不自己建就只有"本地跑过一次"才通过，新克隆必挂。
	if err := os.MkdirAll(filepath.Dir(allowPath), 0o755); err != nil {
		t.Fatalf("建夹具目录: %v", err)
	}
	if err := os.WriteFile(allowPath, []byte(content), 0o644); err != nil {
		t.Fatalf("写 resp_allow.txt: %v", err)
	}
	defer os.Remove(allowPath)

	res, err := RunResponse(root)
	if err != nil {
		t.Fatalf("RunResponse: %v", err)
	}
	if len(res.New) != 0 {
		t.Fatalf("登记过的条目不应再报: %+v", res.New)
	}
	if len(res.Known) != 1 || res.Known[0].Key != "demo.DemoInfo.DemoType <- entity.Demo" {
		t.Fatalf("TODO 条目应进入存量待办: %+v", res.Known)
	}
	if len(res.Stale) != 1 || res.Stale[0] != "demo.DemoInfo.Gone <- entity.Demo" {
		t.Fatalf("失效条目应被指出: %+v", res.Stale)
	}
	if !res.Failed() {
		t.Fatal("存在失效条目时应当失败")
	}
}

// TestRepositoryResponse 对真实仓库跑一遍：出现未登记的新问题就失败。
// 这是响应方向的落地点 —— 谁加了一个源结构里没有对应字段的 DTO 字段，这里会红。
func TestRepositoryResponse(t *testing.T) {
	res, err := RunResponse(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("RunResponse: %v", err)
	}
	for _, f := range res.New {
		t.Errorf("%s:%d %s.%s 拿不到值（%s）\n    %s\n    登记到 %s: %s | TODO: <原因>",
			f.File, f.Line, f.DstType, f.Field, f.Func, f.Reason, respAllowPath, f.Key)
	}
	for _, key := range res.Stale {
		t.Errorf("%s 里的 %s 已不再命中，请删除该条目", respAllowPath, key)
	}
	t.Logf("扫描响应方向拷贝调用点 %d 个，存量待办 %d 条", res.Sites, len(res.Known))
}
