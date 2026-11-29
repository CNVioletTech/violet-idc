package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestFixture 用夹具验证检查器本身：该报的报、不该报的不报
func TestFixture(t *testing.T) {
	res, err := Run(filepath.Join("testdata", "fakeroot"))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := make([]string, 0, len(res.New))
	for _, f := range res.New {
		got = append(got, f.Key)
	}
	sort.Strings(got)

	want := []string{
		"demo.ListDemoReq.Keyword",        // 泛型拷贝目标没有同名字段
		"demo.ManualListDemoReq.DemoType", // 手工构造时漏了赋值
		"demo.SplitListDemoReq.Ignored",   // 转交给同包辅助函数后仍然没人读
	}
	if len(got) != len(want) {
		t.Fatalf("发现的问题不符：got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("发现的问题不符：got %v, want %v", got, want)
		}
	}
}

// TestFixtureAllowlist 登记后不再报，并且登记条目失效时会被指出
func TestFixtureAllowlist(t *testing.T) {
	root := filepath.Join("testdata", "fakeroot")
	allowPath := filepath.Join(root, "tools", "listfiltercheck", "allow.txt")
	content := "demo.ListDemoReq.Keyword | TODO: 夹具用\n" +
		"demo.ManualListDemoReq.DemoType | 夹具用：确认无需处理\n" +
		"demo.SplitListDemoReq.Ignored | 夹具用：确认无需处理\n" +
		"demo.NotExist.Field | 已经修好了的条目\n"
	// git 不跟踪空目录，夹具里的 tools/listfiltercheck/ 提交不上去，
	// 不自己建就只有"本地跑过一次"才通过，新克隆必挂。
	if err := os.MkdirAll(filepath.Dir(allowPath), 0o755); err != nil {
		t.Fatalf("建夹具目录: %v", err)
	}
	if err := os.WriteFile(allowPath, []byte(content), 0o644); err != nil {
		t.Fatalf("写 allow.txt: %v", err)
	}
	defer os.Remove(allowPath)

	res, err := Run(root)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.New) != 0 {
		t.Fatalf("登记过的条目不应再报: %+v", res.New)
	}
	if len(res.Known) != 1 || res.Known[0].Key != "demo.ListDemoReq.Keyword" {
		t.Fatalf("TODO 条目应进入存量待办: %+v", res.Known)
	}
	if len(res.Stale) != 1 || res.Stale[0] != "demo.NotExist.Field" {
		t.Fatalf("失效条目应被指出: %+v", res.Stale)
	}
	if !res.Failed() {
		t.Fatal("存在失效条目时应当失败")
	}
}

// TestRepository 对真实仓库跑一遍：出现未登记的新问题就失败。
// 这是这个机制的落地点 —— 谁加了一个仓储不支持的筛选参数，这里会红。
func TestRepository(t *testing.T) {
	res, err := Run(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, f := range res.New {
		t.Errorf("%s:%d %s 的字段 %s 未被消费（%s）\n    %s\n    修不了就登记到 %s",
			f.File, f.Line, f.ReqType, f.Field, f.Func, f.Reason, allowRelPath)
	}
	for _, key := range res.Stale {
		t.Errorf("%s 里的 %s 已不再命中，请删除该条目", allowRelPath, key)
	}
	t.Logf("扫描服务函数 %d 个，存量待办 %d 条，无法判定 %d 个", res.Scanned, len(res.Known), res.Opaque)
}
