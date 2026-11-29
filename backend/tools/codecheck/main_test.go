package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// 用临时目录搭一套最小的 pkg/code + pkg/i18n/locales，逐个验三类问题。
//
// 不直接跑真实仓库：真实仓库当前是干净的，只能验「通过」这一半。
// 而护栏最重要的是**真的会失败**——「通过」本身证明不了任何事。
func fixture(t *testing.T, goSrc string, zh, en map[string]string) (map[int][]constDef, map[string]map[string]any) {
	t.Helper()
	root := t.TempDir()
	cd := filepath.Join(root, codeDir)
	ld := filepath.Join(root, localizeDir)
	// git 不跟踪空目录，所以测试必须自己建（listfiltercheck 的 fixture 测试
	// 就因为依赖已存在的目录，在别人机器上跑不起来）。
	for _, d := range []string{cd, ld} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cd, "demo.go"), []byte(goSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]map[string]string{"zh": zh, "en": en} {
		b, _ := json.Marshal(m)
		if err := os.WriteFile(filepath.Join(ld, name+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	codes, err := scanConsts(cd)
	if err != nil {
		t.Fatal(err)
	}
	langs, err := loadLocalize(ld)
	if err != nil {
		t.Fatal(err)
	}
	return codes, langs
}

const cleanSrc = `package code

const (
	Alpha = 100 // 甲
	Beta  = 101 // 乙
)
`

func TestClean(t *testing.T) {
	codes, langs := fixture(t, cleanSrc,
		map[string]string{"100": "甲", "101": "乙"},
		map[string]string{"100": "a", "101": "b"})
	if n := reportDuplicates(codes) + reportMissing(codes, langs) + reportOrphans(codes, langs); n != 0 {
		t.Errorf("干净输入不该报问题，got %d", n)
	}
}

// 这条对应真实故障：给提现新增 WithdrawAccountTypeNotAllowed 时取了 60636，
// 而 DeductFailed 已占着它。Go 不报错、测试也过，用户却看到「扣款失败」。
func TestDuplicateCode(t *testing.T) {
	src := `package code

const (
	Alpha = 100 // 甲
	Beta  = 100 // 乙(撞码)
)
`
	codes, _ := fixture(t, src,
		map[string]string{"100": "甲"}, map[string]string{"100": "a"})
	if n := reportDuplicates(codes); n != 1 {
		t.Errorf("应报 1 个重复码值，got %d", n)
	}
}

func TestMissingTranslation(t *testing.T) {
	codes, langs := fixture(t, cleanSrc,
		map[string]string{"100": "甲"}, // 101 缺 zh
		map[string]string{"100": "a"}) // 101 缺 en
	if n := reportMissing(codes, langs); n != 2 {
		t.Errorf("应报 2 条缺文案(zh+en)，got %d", n)
	}
}

func TestOrphanTranslation(t *testing.T) {
	codes, langs := fixture(t, cleanSrc,
		map[string]string{"100": "甲", "101": "乙", "999": "没有常量"},
		map[string]string{"100": "a", "101": "b"})
	if n := reportOrphans(codes, langs); n != 1 {
		t.Errorf("应报 1 条孤儿文案，got %d", n)
	}
}

// 非数字 key 是别的用途的文案（如表单校验提示），不该被当成孤儿。
func TestNonNumericKeysIgnored(t *testing.T) {
	codes, langs := fixture(t, cleanSrc,
		map[string]string{"100": "甲", "101": "乙", "welcome": "欢迎"},
		map[string]string{"100": "a", "101": "b", "welcome": "hi"})
	if n := reportOrphans(codes, langs); n != 0 {
		t.Errorf("非数字 key 不该报孤儿，got %d", n)
	}
}

// 常量后面跟行尾注释是这个仓库的通用写法，正则必须认。
// 认不出的话扫到 0 个常量，护栏会「静默通过」——比不做还危险。
func TestParsesTrailingComment(t *testing.T) {
	codes, _ := fixture(t, cleanSrc, map[string]string{}, map[string]string{})
	if len(codes) != 2 {
		t.Fatalf("应解析出 2 个常量，got %d", len(codes))
	}
	if defs := codes[100]; len(defs) != 1 || defs[0].Name != "Alpha" {
		t.Errorf("解析结果不对: %+v", codes[100])
	}
}
