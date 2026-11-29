package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func main() {
	root := flag.String("root", ".", "仓库根目录")
	verbose := flag.Bool("v", false, "打印扫描统计")
	baseline := flag.Bool("baseline", false, "把当前所有新问题追加进 allow 清单（标记为 TODO 存量缺口）")
	only := flag.String("only", "", "只跑一个方向：req、resp 或 write")
	flag.Parse()

	// 未指定 -only 时三个方向都跑
	runReq := *only == "" || *only == "req"
	runResp := *only == "" || *only == "resp"
	runWrite := *only == "" || *only == "write"

	failed := false
	if runReq {
		failed = runRequestDirection(*root, *verbose, *baseline) || failed
	}
	if runResp {
		failed = runResponseDirection(*root, *verbose, *baseline) || failed
	}
	if runWrite {
		failed = runWriteDirection(*root, *verbose, *baseline) || failed
	}
	if *baseline {
		return
	}
	if failed {
		os.Exit(1)
	}
	fmt.Println("\nlistfiltercheck: 通过")
}

// runRequestDirection 请求方向：HTTP 请求字段有没有被服务层消费
func runRequestDirection(root string, verbose, baseline bool) bool {
	res, err := Run(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "listfiltercheck[请求方向]:", err)
		os.Exit(2)
	}

	if baseline {
		if err := appendBaseline(root, res.New); err != nil {
			fmt.Fprintln(os.Stderr, "listfiltercheck[请求方向]:", err)
			os.Exit(2)
		}
		fmt.Printf("已把 %d 条新问题写入 %s\n", len(res.New), allowRelPath)
		return false
	}

	for _, f := range res.New {
		fmt.Printf("%s:%d: %s 的字段 %s 未被消费（%s）\n    %s\n",
			f.File, f.Line, f.ReqType, f.Field, f.Func, f.Reason)
		fmt.Printf("    修不了就登记到 %s: %s | TODO: <原因>\n", allowRelPath, f.Key)
	}
	for _, key := range res.Stale {
		fmt.Printf("%s: %s 已不再命中（问题已修好？），请删除该条目\n", allowRelPath, key)
	}

	if verbose || len(res.Known) > 0 {
		fmt.Printf("\n[请求方向] 存量待办 %d 条（allow.txt 中标 TODO 的）:\n", len(res.Known))
		for _, f := range res.Known {
			fmt.Printf("  - %s  (%s)\n", f.Key, f.File)
		}
	}
	if verbose {
		fmt.Printf("\n[请求方向] 扫描函数 %d 个，因请求对象被整体传走而无法判定 %d 个\n", res.Scanned, res.Opaque)
	}

	if res.Failed() {
		fmt.Printf("\nlistfiltercheck[请求方向]: 失败 —— 新增未消费字段 %d 处，失效登记 %d 条\n", len(res.New), len(res.Stale))
		return true
	}
	return false
}

// runResponseDirection 响应方向：DTO 字段会不会因为源里没有同名字段而恒为零值
func runResponseDirection(root string, verbose, baseline bool) bool {
	res, err := RunResponse(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "listfiltercheck[响应方向]:", err)
		os.Exit(2)
	}

	if baseline {
		n, err := appendRespBaseline(root, res.New)
		if err != nil {
			fmt.Fprintln(os.Stderr, "listfiltercheck[响应方向]:", err)
			os.Exit(2)
		}
		fmt.Printf("已把 %d 条新问题（去重后 %d 行）写入 %s\n", len(res.New), n, respAllowPath)
		return false
	}

	for _, f := range res.New {
		fmt.Printf("%s:%d: %s.%s 拿不到值（%s）\n    %s\n",
			f.File, f.Line, f.DstType, f.Field, f.Func, f.Reason)
		fmt.Printf("    改法：在 %s 里补一个同名字段，或在 service 里显式赋值（显式 mapper）；\n", f.SrcType)
		fmt.Printf("    确认无需处理就登记到 %s: %s | TODO: <原因>\n", respAllowPath, f.Key)
	}
	for _, key := range res.Stale {
		fmt.Printf("%s: %s 已不再命中（问题已修好？），请删除该条目\n", respAllowPath, key)
	}

	// 存量条目按 key 去重后再展示：同一个 DTO 字段在多个接口里命中很常见，
	// 逐个站点列出来会刷屏，反而让新问题淹没在里面
	seen := map[string]bool{}
	uniq := make([]RespFinding, 0, len(res.Known))
	for _, f := range res.Known {
		if seen[f.Key] {
			continue
		}
		seen[f.Key] = true
		uniq = append(uniq, f)
	}
	if len(uniq) > 0 {
		fmt.Printf("\n[响应方向] 存量待办 %d 条（resp_allow.txt 中标 TODO 的，命中 %d 处）\n", len(uniq), len(res.Known))
	}
	if verbose {
		for _, f := range uniq {
			fmt.Printf("  - %s  (%s)\n", f.Key, f.File)
		}
		fmt.Printf("\n[响应方向] 扫描泛型拷贝调用点 %d 个\n", res.Sites)
	}

	if res.Failed() {
		fmt.Printf("\nlistfiltercheck[响应方向]: 失败 —— 新增无来源字段 %d 处，失效登记 %d 条\n", len(res.New), len(res.Stale))
		return true
	}
	return false
}

// runWriteDirection 写入方向：写请求 DTO 字段会不会因为 entity 没有同名列、
// service 也没显式读取而被静默丢弃
func runWriteDirection(root string, verbose, baseline bool) bool {
	res, err := RunWrite(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "listfiltercheck[写入方向]:", err)
		os.Exit(2)
	}

	if baseline {
		n, err := appendWriteBaseline(root, res.New)
		if err != nil {
			fmt.Fprintln(os.Stderr, "listfiltercheck[写入方向]:", err)
			os.Exit(2)
		}
		fmt.Printf("已把 %d 条新问题（去重后 %d 行）写入 %s\n", len(res.New), n, writeAllowPath)
		return false
	}

	for _, f := range res.New {
		fmt.Printf("%s:%d: %s 的字段 %s 填了会被静默丢弃（%s）\n    %s\n",
			f.File, f.Line, f.ReqType, f.Field, f.Func, f.Reason)
		fmt.Printf("    改法：在 %s 里补一列，或在 service 里显式 req.Get%s() 读取后落列/落 extra；\n", f.EntityType, f.Field)
		fmt.Printf("    确认无需处理就登记到 %s: %s | TODO: <原因>\n", writeAllowPath, f.Key)
	}
	for _, key := range res.Stale {
		fmt.Printf("%s: %s 已不再命中（问题已修好？），请删除该条目\n", writeAllowPath, key)
	}

	seen := map[string]bool{}
	uniq := make([]WriteFinding, 0, len(res.Known))
	for _, f := range res.Known {
		if seen[f.Key] {
			continue
		}
		seen[f.Key] = true
		uniq = append(uniq, f)
	}
	if len(uniq) > 0 {
		fmt.Printf("\n[写入方向] 存量待办 %d 条（write_allow.txt 中标 TODO 的）\n", len(uniq))
	}
	if verbose {
		for _, f := range uniq {
			fmt.Printf("  - %s  (%s)\n", f.Key, f.File)
		}
		fmt.Printf("\n[写入方向] 扫描写入拷贝调用点 %d 个\n", res.Sites)
	}

	if res.Failed() {
		fmt.Printf("\nlistfiltercheck[写入方向]: 失败 —— 新增静默丢弃字段 %d 处，失效登记 %d 条\n", len(res.New), len(res.Stale))
		return true
	}
	return false
}

// appendBaseline 把当前发现追加为 TODO 条目，供工具首次接入时使用
func appendBaseline(root string, findings []Finding) error {
	path := filepath.Join(root, filepath.FromSlash(allowRelPath))
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := make([]string, 0, len(findings))
	for _, f := range findings {
		lines = append(lines, fmt.Sprintf("%s | TODO: 存量缺口，%s", f.Key, f.Reason))
	}
	sort.Strings(lines)
	body := string(old)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	body += strings.Join(lines, "\n") + "\n"
	return os.WriteFile(path, []byte(body), 0o644)
}
