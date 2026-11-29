package main

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestWriteFixture 用夹具验证写入方向的检查器：该报的报、不该报的不报
func TestWriteFixture(t *testing.T) {
	res, err := RunWrite(respFixtureRoot())
	if err != nil {
		t.Fatalf("RunWrite: %v", err)
	}
	got := make([]string, 0, len(res.New))
	for _, f := range res.New {
		got = append(got, f.Func+"/"+f.Key)
	}
	sort.Strings(got)

	want := []string{
		// 裸拷贝：entity 没有 Nickname 列，也没人显式读 -> 静默丢弃
		"SaveWrite/demo.SaveWriteReq.Nickname -> entity.WriteTarget",
		// CopyInto：目标类型靠 existing 变量推导，同样查得出来
		"UpdateWrite/demo.SaveWriteReq.Nickname -> entity.WriteTarget",
		// SaveWriteViaHelper：req 交给同包 helper，helper 读了 Nickname/Bio -> 不该报
		// SaveWriteOpaque：req 传进跨包黑盒 -> 保守跳过，不该报
		// Id/Name/Extra 有同名列，Bio 被显式读，都不该报
	}
	if len(got) != len(want) {
		t.Fatalf("发现的问题不符：\n got %v\nwant %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("发现的问题不符：\n got %v\nwant %v", got, want)
		}
	}
}

// TestWriteFixtureAllowlist 登记后不再报，并且登记条目失效时会被指出
func TestWriteFixtureAllowlist(t *testing.T) {
	root := respFixtureRoot()
	allowPath := filepath.Join(root, "tools", "listfiltercheck", "write_allow.txt")
	content := "demo.SaveWriteReq.Nickname -> entity.WriteTarget | TODO: 夹具用\n" +
		"demo.SaveWriteReq.Gone -> entity.WriteTarget | 已经修好了的条目\n"
	if err := os.MkdirAll(filepath.Dir(allowPath), 0o755); err != nil {
		t.Fatalf("建夹具目录: %v", err)
	}
	if err := os.WriteFile(allowPath, []byte(content), 0o644); err != nil {
		t.Fatalf("写 write_allow.txt: %v", err)
	}
	defer os.Remove(allowPath)

	res, err := RunWrite(root)
	if err != nil {
		t.Fatalf("RunWrite: %v", err)
	}
	if len(res.New) != 0 {
		t.Fatalf("登记过的条目不应再报: %+v", res.New)
	}
	// Nickname 在两个函数各命中一次，去重后是一条 TODO
	if len(res.Known) != 2 || res.Known[0].Key != "demo.SaveWriteReq.Nickname -> entity.WriteTarget" {
		t.Fatalf("TODO 条目应进入存量待办: %+v", res.Known)
	}
	if len(res.Stale) != 1 || res.Stale[0] != "demo.SaveWriteReq.Gone -> entity.WriteTarget" {
		t.Fatalf("失效条目应被指出: %+v", res.Stale)
	}
	if !res.Failed() {
		t.Fatal("存在失效条目时应当失败")
	}
}

// TestRepositoryWrite 对真实仓库跑一遍：出现未登记的新问题就失败。
// 这是写入方向的落地点 —— 谁加了一个 entity 存不下、又没显式处理的写请求字段，这里会红。
func TestRepositoryWrite(t *testing.T) {
	res, err := RunWrite(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("RunWrite: %v", err)
	}
	for _, f := range res.New {
		t.Errorf("%s:%d %s 的字段 %s 填了会被静默丢弃（%s）\n    %s\n    登记到 %s: %s | TODO: <原因>",
			f.File, f.Line, f.ReqType, f.Field, f.Func, f.Reason, writeAllowPath, f.Key)
	}
	for _, key := range res.Stale {
		t.Errorf("%s 里的 %s 已不再命中，请删除该条目", writeAllowPath, key)
	}
	t.Logf("扫描写入拷贝调用点 %d 个，存量待办 %d 条", res.Sites, len(res.Known))
}
