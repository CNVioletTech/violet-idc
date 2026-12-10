package main

// 2.6.0.0 跟进 #18：实名状态的叫法统一成「已实名 / 未实名」（不再用「已认证 / 未认证」），不改取值。
// 前端的状态标签来自这里生成的 REAL_NAME_STATUS；后端给人看的文字（日志、通知、错误提示）也一并看住。

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestRealNameStatusLabels(t *testing.T) {
	var d *enumDef
	for i := range registry {
		if registry[i].TSName == "REAL_NAME_STATUS" {
			d = &registry[i]
		}
	}
	if d == nil {
		t.Fatal("registry 里没有 REAL_NAME_STATUS")
	}
	want := map[int]string{0: "未实名", 1: "已实名", 2: "审核中", 3: "认证失败"}
	if len(d.Entries) != len(want) {
		t.Fatalf("档位数不对: %+v", d.Entries)
	}
	for _, e := range d.Entries {
		if want[e.Value] != e.Label {
			t.Errorf("REAL_NAME_STATUS[%d] = %q，应为 %q", e.Value, e.Label, want[e.Value])
		}
	}
	out := render()
	for _, s := range []string{`0: { text: "未实名", type: "info" }`, `1: { text: "已实名", type: "success" }`} {
		if !strings.Contains(out, s) {
			t.Errorf("生成的前端常量里没有 %s", s)
		}
	}
	// 说明里引用 proto 原文（「写成“1审核中 2已认证”」）可以，自己的叫法不能再是「已认证 / 未认证」
	if strings.Contains(d.Doc, "认证状态") || strings.Contains(strings.ReplaceAll(d.WrongNote, "“1审核中 2已认证”", ""), "已认证") {
		t.Errorf("说明文字里还在用旧叫法: Doc=%q WrongNote=%q", d.Doc, d.WrongNote)
	}
	// proto 方向写反这件事照旧要被认出来（只提示、不失败）
	if !d.ProtoKnownWrong || valueDrift(*d) == "" {
		t.Error("proto 的 1/2 写反仍要登记为已知错误")
	}
}

// 后端给人看的文字（Go 代码里的字符串：日志、错误、通知；i18n 文案）说实名状态时不再用「已认证 / 未认证」。
// 只看同时提到「实名」的字符串：「已认证服务号」（微信）、「未认证请求」（登录态）不是实名状态。
// 生成的代码（「Code generated … DO NOT EDIT」：proto 生成物、库列注释）不在这里管：要改得改 idl 再生成，
// 库列注释一改每个站点启动迁移都会多一条 DDL，这一轮不动（见 2.6.0.0 跟进后端报告）。
func TestNoOldRealNameWordingInBackendTexts(t *testing.T) {
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	bad := func(s string) bool {
		return strings.Contains(s, "实名") && (strings.Contains(s, "已认证") || strings.Contains(s, "未认证"))
	}
	for _, dir := range []string{"biz", "pkg", "internal", "plugins", "services"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(path string, de fs.DirEntry, err error) error {
			if err != nil || de.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
				strings.HasSuffix(path, ".pb.go") {
				return nil
			}
			fset := token.NewFileSet()
			f, perr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution|parser.ParseComments)
			if perr != nil || ast.IsGenerated(f) {
				return nil
			}
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if v, err := strconv.Unquote(lit.Value); err == nil && bad(v) {
					rel, _ := filepath.Rel(root, path)
					t.Errorf("%s:%d 还在用「已认证 / 未认证」说实名状态: %q", rel, fset.Position(lit.Pos()).Line, v)
				}
				return true
			})
			return nil
		})
	}
	for _, lang := range []string{"zh", "en"} {
		raw, err := os.ReadFile(filepath.Join(root, "pkg", "i18n", "locales", lang+".json"))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(raw), "\n") {
			if bad(line) {
				t.Errorf("pkg/i18n/locales/%s.json:%d 还在用旧叫法: %s", lang, i+1, strings.TrimSpace(line))
			}
		}
	}
}
