package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// 匹配 var file_xxx_proto_rawDesc = []byte{...} 的开始
	rawDescVarBytePattern = regexp.MustCompile(`^var\s+file_[\w_]+_proto_rawDesc\s*=\s*\[\]byte\{`)
	// 匹配 const file_xxx_proto_rawDesc = "" + 的开始
	rawDescConstStringPattern = regexp.MustCompile(`^const\s+file_[\w_]+_proto_rawDesc\s*=\s*""?\s*\+?`)
	// 匹配 rawDescOnce 和 rawDescData 变量
	rawDescVarPattern = regexp.MustCompile(`^\s*(file_[\w_]+_proto_rawDescOnce|file_[\w_]+_proto_rawDescData)\s+`)
	// 匹配 rawDescGZIP 函数
	rawDescFuncPattern = regexp.MustCompile(`^func\s+file_[\w_]+_proto_rawDescGZIP\(\)`)
	// 匹配 sync 和 unsafe 导入（可能变成未使用）
	syncImportPattern   = regexp.MustCompile(`^\s+"sync"\s*$`)
	unsafeImportPattern = regexp.MustCompile(`^\s+"unsafe"\s*$`)
)

type ProcessStats struct {
	FilesProcessed int
	FilesModified  int
	RawDescRemoved int
	BytesSaved     int64
}

func main() {
	var (
		dirPath = flag.String("dir", "biz/model/hertz", "Directory to scan for .pb.go files")
		dryRun  = flag.Bool("dry-run", false, "Dry run mode (don't modify files)")
		verbose = flag.Bool("v", false, "Verbose output")
	)
	flag.Parse()

	fmt.Printf("🔍 Scanning directory: %s\n", *dirPath)
	if *dryRun {
		fmt.Println("⚠️  Dry run mode - no files will be modified")
	}
	fmt.Println()

	stats := &ProcessStats{}

	err := filepath.Walk(*dirPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// 只处理 .pb.go 文件
		if !info.IsDir() && strings.HasSuffix(path, ".pb.go") {
			if *verbose {
				fmt.Printf("📄 Processing: %s\n", path)
			}

			if err := processFile(path, stats, *dryRun, *verbose); err != nil {
				fmt.Printf("❌ Error processing %s: %v\n", path, err)
				return err
			}
		}

		return nil
	})

	if err != nil {
		fmt.Printf("❌ Error: %v\n", err)
		os.Exit(1)
	}

	// 打印统计信息
	fmt.Println("\n" + strings.Repeat("=", 60))
	fmt.Println("📊 Statistics:")
	fmt.Printf("  Files processed: %d\n", stats.FilesProcessed)
	fmt.Printf("  Files modified:  %d\n", stats.FilesModified)
	fmt.Printf("  Raw descriptors removed: %d\n", stats.RawDescRemoved)
	fmt.Printf("  Bytes saved: %d (%.2f KB)\n", stats.BytesSaved, float64(stats.BytesSaved)/1024)
	fmt.Println(strings.Repeat("=", 60))

	if *dryRun {
		fmt.Println("\n⚠️  This was a dry run. Use without --dry-run to apply changes.")
	} else if stats.FilesModified > 0 {
		fmt.Println("\n✅ Raw descriptors successfully removed!")
	} else {
		fmt.Println("\n✅ No raw descriptors found or already removed.")
	}
}

func processFile(path string, stats *ProcessStats, dryRun, verbose bool) error {
	stats.FilesProcessed++

	// 读取文件
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("failed to read file: %w", err)
	}

	originalSize := len(content)

	// 处理内容
	newContent, removed := stripRawDescriptor(content)

	if removed > 0 {
		stats.FilesModified++
		stats.RawDescRemoved += removed
		stats.BytesSaved += int64(originalSize - len(newContent))

		if verbose {
			fmt.Printf("  ✓ Removed %d raw descriptor(s), saved %d bytes\n", removed, originalSize-len(newContent))
		}

		// 如果不是 dry run，写回文件
		if !dryRun {
			if err := os.WriteFile(path, newContent, 0644); err != nil {
				return fmt.Errorf("failed to write file: %w", err)
			}

		}
	} else if verbose {
		fmt.Println("  ℹ No raw descriptors found")
	}

	return nil
}

func runGoImports(path string) error {
	// 先尝试使用 goimports
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	// 简单的方法：移除 sync 导入如果没有使用
	contentStr := string(content)
	if !strings.Contains(contentStr, "sync.") &&
		!strings.Contains(contentStr, "Once") &&
		!strings.Contains(contentStr, "Mutex") &&
		!strings.Contains(contentStr, "WaitGroup") {
		// 移除 sync 导入
		lines := strings.Split(contentStr, "\n")
		var newLines []string
		for _, line := range lines {
			if !syncImportPattern.MatchString(line) {
				newLines = append(newLines, line)
			}
		}
		return os.WriteFile(path, []byte(strings.Join(newLines, "\n")), 0644)
	}

	return nil
}

func stripRawDescriptor(content []byte) ([]byte, int) {
	lines := bytes.Split(content, []byte("\n"))
	var result [][]byte
	removed := 0

	// 状态机
	type State int
	const (
		StateNormal State = iota
		StateInRawDescByteArray
		StateInRawDescStringConst
		StateInRawDescFunc
		StateInVarBlock
		StateSkipEmptyLine
	)

	state := StateNormal
	braceCount := 0
	varBlockHasRawDesc := false
	varBlockHasOther := false

	for i := 0; i < len(lines); i++ {
		line := string(lines[i])
		trimmed := strings.TrimSpace(line)

		// 跳过空行（在删除内容后）
		if state == StateSkipEmptyLine {
			if trimmed == "" {
				state = StateNormal
				continue
			}
			continue
		}

		// 状态：在 rawDesc 字节数组内
		if state == StateInRawDescByteArray {
			braceCount += strings.Count(line, "{")
			braceCount -= strings.Count(line, "}")

			if braceCount == 0 && trimmed == "}" {
				state = StateSkipEmptyLine
			}
			continue
		}

		// 状态：在 rawDesc 字符串常量内（多行拼接）
		if state == StateInRawDescStringConst {
			// 如果这一行不是以 " 开头或不包含 +，则字符串常量结束
			lineTrimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(lineTrimmed, "\"") &&
				!strings.Contains(line, "+") &&
				lineTrimmed != "" {
				// 字符串常量已结束，这一行是其他内容
				state = StateNormal
				// 检查这一行是否应该被保留
				// 继续处理这一行（不要continue）
			} else {
				// 还在字符串常量内
				continue
			}
		}

		// 状态：在 rawDescGZIP 函数内
		if state == StateInRawDescFunc {
			if trimmed == "}" {
				state = StateSkipEmptyLine
			}
			continue
		}

		// 状态：在 var (...) 块内
		if state == StateInVarBlock {
			if trimmed == ")" {
				// var 块结束
				state = StateNormal
				if varBlockHasRawDesc && !varBlockHasOther {
					// 整个块都是 rawDesc 相关，需要移除整个 var (...) 块
					// 从result中移除最后添加的 "var (" 行
					if len(result) > 0 {
						lastLine := strings.TrimSpace(string(result[len(result)-1]))
						if lastLine == "var (" {
							result = result[:len(result)-1]
						}
					}
					state = StateSkipEmptyLine
					continue
				}
				// 有其他变量，保留结束括号
				result = append(result, lines[i])
				continue
			}

			// 检查是否是 rawDesc 相关变量
			if rawDescVarPattern.MatchString(line) {
				varBlockHasRawDesc = true
				removed++
				continue
			}

			// 其他变量
			if trimmed != "" && !strings.HasPrefix(trimmed, "//") {
				varBlockHasOther = true
			}
			result = append(result, lines[i])
			continue
		}

		// 检测：var file_xxx_proto_rawDesc = []byte{
		if rawDescVarBytePattern.MatchString(line) {
			state = StateInRawDescByteArray
			removed++
			braceCount = strings.Count(line, "{") - strings.Count(line, "}")
			continue
		}

		// 检测：const file_xxx_proto_rawDesc = "" +
		if rawDescConstStringPattern.MatchString(line) {
			state = StateInRawDescStringConst
			removed++
			continue
		}

		// 检测：var ( 块开始
		if trimmed == "var (" {
			// 预读下一行检查是否包含 rawDesc
			if i+1 < len(lines) {
				nextLine := string(lines[i+1])
				if rawDescVarPattern.MatchString(nextLine) || strings.TrimSpace(nextLine) == "" {
					// 可能是包含 rawDesc 的 var 块，先假设添加，后面会移除
					state = StateInVarBlock
					varBlockHasRawDesc = false
					varBlockHasOther = false
					result = append(result, lines[i]) // 先添加 "var ("
					continue
				}
			}
		}

		// 检测：func file_xxx_proto_rawDescGZIP()
		if rawDescFuncPattern.MatchString(line) {
			// 提取函数名
			funcName := extractFunctionName(line)
			if funcName != "" {
				// 替换为返回 nil 的简单实现
				result = append(result, []byte(fmt.Sprintf("func %s() []byte {", funcName)))
				result = append(result, []byte("\treturn nil"))
				result = append(result, []byte("}"))
				removed++

				// 跳过原函数体
				state = StateInRawDescFunc
				continue
			}
		}

		// 检查：RawDescriptor: 引用（支持多种格式）
		if strings.Contains(line, "RawDescriptor:") {
			// 可能是以下格式之一：
			// 1. RawDescriptor: file_xxx_proto_rawDesc,
			// 2. RawDescriptor: unsafe.Slice(unsafe.StringData(file_xxx_proto_rawDesc), ...),
			if strings.Contains(line, "_proto_rawDesc") || strings.Contains(line, "unsafe.") {
				result = append(result, []byte("\t\t\t// RawDescriptor: removed by strip-raw-descriptor"))
				continue
			}
		}

		// 检查：file_xxx_proto_rawDesc = nil
		if strings.Contains(line, "_proto_rawDesc") && strings.Contains(line, "= nil") {
			continue
		}

		// 保留这一行
		result = append(result, lines[i])
	}

	finalResult := bytes.Join(result, []byte("\n"))

	// 后处理：移除未使用的导入（如果移除了 rawDesc）
	if removed > 0 {
		finalStr := string(finalResult)

		// 检查 sync 是否使用
		hasSyncUsage := strings.Contains(finalStr, "sync.") ||
			strings.Contains(finalStr, "Once") ||
			strings.Contains(finalStr, "Mutex") ||
			strings.Contains(finalStr, "WaitGroup")

		if !hasSyncUsage {
			// 移除 sync 导入行
			finalStr = regexp.MustCompile(`(?m)^\s*sync\s+"sync"\s*$\n`).ReplaceAllString(finalStr, "")
		}

		// 检查 unsafe 是否使用（需要排除导入行本身）
		hasUnsafeUsage := false
		for _, line := range strings.Split(finalStr, "\n") {
			if strings.Contains(line, "unsafe") && !strings.Contains(line, `"unsafe"`) {
				// 这一行使用了 unsafe（但不是导入行）
				if strings.Contains(line, "unsafe.") {
					hasUnsafeUsage = true
					break
				}
			}
		}

		if !hasUnsafeUsage {
			// 移除 unsafe 导入行（支持多种格式）
			finalStr = regexp.MustCompile(`(?m)^\s+unsafe\s+"unsafe"\s*$\n`).ReplaceAllString(finalStr, "")
		}

		finalResult = []byte(finalStr)
	}

	return finalResult, removed
}

// extractFunctionName 从函数声明行中提取函数名
func extractFunctionName(line string) string {
	re := regexp.MustCompile(`^func\s+(\w+)\s*\(`)
	matches := re.FindStringSubmatch(line)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}
