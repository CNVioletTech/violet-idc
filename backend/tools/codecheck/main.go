// codecheck 扫 pkg/code/*.go 与 pkg/i18n/locales/*.json，卡住三类错误码问题。
//
// 为什么需要这个：这三类问题**没有任何自动信号**，编译和测试全都会通过。
//
//  1. 重复码值 —— Go 里两个常量取同一个数字完全合法，不报错、不告警。
//     实际踩过：给提现新增 WithdrawAccountTypeNotAllowed 时取了 60636，
//     而 DeductFailed 已经占着它。编译通过、测试通过，但用户看到的文案是
//     「扣款失败」——因为 i18n 是按数字查的，两个语义抢同一条文案。
//
//  2. 缺文案 —— 常量定义了但 zh/en 里没有对应条目。前端拿到的是裸错误码，
//     或者退化成一句通用提示，用户不知道自己错在哪。
//     实际踩过：60724（无效的资源域ID）加了常量忘了 i18n。
//
//  3. 孤儿文案 —— 文案还在但常量已删。属于噪音，也说明有人改了一半。
//
// 第 2 类还有个更隐蔽的坑：往 i18n 里补文案的脚本如果写成
// `if key not in dict: dict[key] = ...`，遇到「码值撞车」时会因为 key 已存在而
// **静默跳过**，于是新语义悄悄继承了旧文案。检查 1 能挡住这种情况的源头。
//
// 用法：
//
//	go run ./tools/codecheck          # 有问题时退出码 1
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

const (
	codeDir     = "pkg/code"
	localizeDir = "pkg/i18n/locales"
)

// 只认「行首缩进 + 标识符 + = + 纯数字」这一种形式。
// 有意不认表达式（如 Base + 1）：那种写法在这个仓库里不存在，
// 硬去解析反而会引入误报，而误报会让人习惯性忽略护栏输出。
var constRe = regexp.MustCompile(`(?m)^\s+([A-Za-z_]\w*)\s*=\s*(\d+)\s*(?://.*)?$`)

type constDef struct {
	Name string
	File string
	Line int
}

func main() {
	root, err := repoRoot()
	if err != nil {
		fatal("定位仓库根目录失败: %v", err)
	}

	codes, err := scanConsts(filepath.Join(root, codeDir))
	if err != nil {
		fatal("扫描 %s 失败: %v", codeDir, err)
	}
	if len(codes) == 0 {
		fatal("在 %s 下没扫到任何错误码常量——正则或目录结构变了，这本身就是问题", codeDir)
	}

	langs, err := loadLocalize(filepath.Join(root, localizeDir))
	if err != nil {
		fatal("读取 %s 失败: %v", localizeDir, err)
	}

	var problems int
	problems += reportDuplicates(codes)
	problems += reportMissing(codes, langs)
	problems += reportOrphans(codes, langs)

	total := 0
	for _, defs := range codes {
		total += len(defs)
	}
	fmt.Printf("\ncodecheck: %d 个常量 / %d 个不同码值 / %d 份文案\n", total, len(codes), len(langs))
	if problems > 0 {
		fmt.Printf("codecheck: 发现 %d 个问题\n", problems)
		os.Exit(1)
	}
	fmt.Println("codecheck: 通过")
}

func reportDuplicates(codes map[int][]constDef) int {
	var dups []int
	for v, defs := range codes {
		if len(defs) > 1 {
			dups = append(dups, v)
		}
	}
	if len(dups) == 0 {
		return 0
	}
	sort.Ints(dups)
	fmt.Println("\n[重复码值] 同一个数字被多个常量占用 —— i18n 按数字查，两个语义会抢同一条文案：")
	for _, v := range dups {
		fmt.Printf("  %d\n", v)
		for _, d := range codes[v] {
			fmt.Printf("      %s  (%s:%d)\n", d.Name, d.File, d.Line)
		}
	}
	return len(dups)
}

func reportMissing(codes map[int][]constDef, langs map[string]map[string]any) int {
	type miss struct {
		code int
		lang string
		def  constDef
	}
	var misses []miss
	for v, defs := range codes {
		for lang, m := range langs {
			if _, ok := m[strconv.Itoa(v)]; !ok {
				misses = append(misses, miss{v, lang, defs[0]})
			}
		}
	}
	if len(misses) == 0 {
		return 0
	}
	sort.Slice(misses, func(i, j int) bool {
		if misses[i].code != misses[j].code {
			return misses[i].code < misses[j].code
		}
		return misses[i].lang < misses[j].lang
	})
	fmt.Println("\n[缺文案] 常量有了但 i18n 没有 —— 用户会看到裸码或通用提示：")
	for _, m := range misses {
		fmt.Printf("  %d %-6s %s  (%s:%d)\n", m.code, m.lang, m.def.Name, m.def.File, m.def.Line)
	}
	return len(misses)
}

func reportOrphans(codes map[int][]constDef, langs map[string]map[string]any) int {
	var orphans []string
	for lang, m := range langs {
		for k := range m {
			v, err := strconv.Atoi(k)
			if err != nil {
				// 非数字 key 是别的用途的文案，不归本检查管
				continue
			}
			if _, ok := codes[v]; !ok {
				orphans = append(orphans, fmt.Sprintf("  %d %-6s（文案在、常量没了）", v, lang))
			}
		}
	}
	if len(orphans) == 0 {
		return 0
	}
	sort.Strings(orphans)
	fmt.Println("\n[孤儿文案] 常量已删但文案还在 —— 说明有人改了一半：")
	for _, o := range orphans {
		fmt.Println(o)
	}
	return len(orphans)
}

func scanConsts(dir string) (map[int][]constDef, error) {
	out := map[int][]constDef{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".go" || isTestFile(name) {
			continue
		}
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		for _, m := range constRe.FindAllSubmatchIndex(src, -1) {
			ident := string(src[m[2]:m[3]])
			v, err := strconv.Atoi(string(src[m[4]:m[5]]))
			if err != nil {
				continue
			}
			out[v] = append(out[v], constDef{
				Name: ident,
				File: filepath.Join(codeDir, name),
				Line: lineOf(src, m[0]),
			})
		}
	}
	return out, nil
}

func loadLocalize(dir string) (map[string]map[string]any, error) {
	out := map[string]map[string]any{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || filepath.Ext(name) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name[:len(name)-len(filepath.Ext(name))]] = m
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s 下没有任何 json 文案文件", dir)
	}
	return out, nil
}

func isTestFile(name string) bool {
	return len(name) > 8 && name[len(name)-8:] == "_test.go"
}

func lineOf(src []byte, off int) int {
	line := 1
	for i := 0; i < off && i < len(src); i++ {
		if src[i] == '\n' {
			line++
		}
	}
	return line
}

// repoRoot 从当前目录往上找 go.mod，让这个工具在仓库任意子目录下都能跑。
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("向上找不到 go.mod")
		}
		dir = parent
	}
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "codecheck: "+format+"\n", args...)
	os.Exit(2)
}
