package excel

import (
	"fmt"
	"net/url"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/xuri/excelize/v2"
)

// SendExcel 将 Excel 文件作为 HTTP 下载响应发送
func SendExcel(c *app.RequestContext, f *excelize.File, filename string) error {
	if filename == "" {
		filename = fmt.Sprintf("export_%s.xlsx", time.Now().Format("20060102_150405"))
	}

	c.Response.Header.Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Response.Header.Set("Content-Disposition",
		fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(filename)))
	c.Response.Header.Set("Content-Transfer-Encoding", "binary")
	c.Response.Header.Set("Cache-Control", "no-cache")

	// 必须写进 c.Response，不能写 c.GetResponse()：后者返回的是
	// ctx.Response.CopyTo(&protocol.Response{}) 出来的**副本**，
	// 拿它的 BodyWriter 写，整个 xlsx 落进一个随后就被丢弃的缓冲区 ——
	// 客户端收到的是 200 + 一个 0 字节的 .xlsx，所有导出接口都在下载空文件。
	return WriteToWriter(f, c.Response.BodyWriter())
}
