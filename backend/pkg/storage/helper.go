package storage

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AllowedImageTypes 允许的图片类型。
//
// 刻意不含 .svg / .ico：SVG 是 XML，可以内嵌 <script>；上传后从 /uploads/ 提供，
// 与控制台、官网同源，等于给任意上传者一个持久化 XSS 的入口。
// ICO 同样能被浏览器按 XML/HTML 嗅探。位图之外的格式一律不收。
var AllowedImageTypes = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
}

// AllowedDocTypes 允许的文档类型
var AllowedDocTypes = map[string]bool{
	".pdf":  true,
	".doc":  true,
	".docx": true,
	".xls":  true,
	".xlsx": true,
	".ppt":  true,
	".pptx": true,
	".txt":  true,
	".csv":  true,
	".zip":  true,
	".rar":  true,
}

// DocMimeByExt 文档类白名单扩展名 → 服务端认定的 MIME（覆盖 AllowedDocTypes 的全部取值）。
// 不能透传客户端声明的 Content-Type：填成 text/html 的 .pdf 落盘后会被浏览器当页面渲染。
var DocMimeByExt = map[string]string{
	".pdf":  "application/pdf",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".txt":  "text/plain; charset=utf-8",
	".csv":  "text/csv; charset=utf-8",
	".zip":  "application/zip",
	".rar":  "application/vnd.rar",
}

// IsAllowedType 检查文件扩展名是否在允许列表中
func IsAllowedType(filename string, allowedTypes ...map[string]bool) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	for _, types := range allowedTypes {
		if types[ext] {
			return true
		}
	}
	return false
}

// GenerateKey 生成唯一的存储键（基于日期子目录 + UUID + 原始扩展名）
func GenerateKey(originalName string) string {
	ext := strings.ToLower(filepath.Ext(originalName))
	now := time.Now()
	return fmt.Sprintf("%d/%02d/%02d/%s%s", now.Year(), now.Month(), now.Day(), uuid.New().String(), ext)
}
