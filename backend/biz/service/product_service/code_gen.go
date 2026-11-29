package product_service

import (
	"strconv"
	"strings"
	"time"
)

// genCode 生成一个短唯一编码：前缀 + base36(纳秒时间戳)。
// 用于分类/资源类型/商品在用户留空编码时自动生成，如 cat-mf3k9x2。
func genCode(prefix string) string {
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)
	return prefix + "-" + strings.ToLower(suffix)
}
