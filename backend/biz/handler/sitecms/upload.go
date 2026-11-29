package sitecms

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/storage"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// siteImageWant 期望的配图体积上限。
// 首屏轮播图是所有访客都要下载的，超过 5MB 基本等于把首屏拖垮，
// 与其等运营抱怨"官网好慢"，不如在上传时就拦住。
const siteImageWant = 5 << 20

// multipart 表单除了文件本体还有 boundary、字段头这些开销，
// 留一点余量，免得刚好卡在上限上被 Hertz 拦掉。
const multipartSlack = 64 << 10

// siteImageMaxSize 实际生效的上限。
//
// 不能直接用 siteImageWant：Hertz 有全局的 MaxRequestBodySize
// （APP_SERVER_MAX_REQUEST_BODY_SIZE，默认 4MiB），超过它的请求在进 handler 之前
// 就被框架回了一个裸的 413 "Request Entity Too Large" —— 不是 JSON，
// 前端拿不到 message，只能显示 "Request failed with status code 413"。
// 所以这里取两者的较小值：宣称的上限必须是真能收下的上限。
func siteImageMaxSize() int64 {
	limit := int64(siteImageWant)
	if globals.Cfg != nil && globals.Cfg.Server.MaxRequestBodySize > 0 {
		if body := int64(globals.Cfg.Server.MaxRequestBodySize) - multipartSlack; body < limit {
			limit = body
		}
	}
	if limit < 0 {
		limit = 0
	}
	return limit
}

// siteImageTypes 官网配图允许的扩展名 —— 与通用上传共用同一份位图白名单
// （storage.AllowedImageTypes 已排除 .svg/.ico：SVG 是 XML，可以内嵌 <script>，
// 上传后从 /uploads/ 提供，与控制台、官网同源，等于持久化 XSS）。
var siteImageTypes = storage.AllowedImageTypes

// AdminUploadSiteImage POST /v1/admin/site/upload
//
// 官网配图上传（轮播背景、解决方案配图、合作伙伴 logo…）。
//
// 为什么不直接用 /api/v1/upload：那个接口挂的是 middleware.JWTAuth()，
// 校验的是**用户** JWT。后台登录拿到的是管理员 JWT（独立密钥），
// 拿去请求只会 401 —— 后台配图必须走管理员鉴权这条线。
func AdminUploadSiteImage(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)

	if globals.StorageClient == nil {
		hlog.CtxErrorf(ctx, "[SITE] 存储未初始化，无法上传配图")
		utils.Error(ctx, c, code.SystemError)
		return
	}

	fh, err := c.FormFile("file")
	if err != nil {
		utils.BadRequest(ctx, c, fmt.Errorf("请选择图片文件"))
		return
	}
	if fh.Size <= 0 {
		utils.BadRequest(ctx, c, fmt.Errorf("图片内容为空"))
		return
	}
	if max := siteImageMaxSize(); fh.Size > max {
		utils.BadRequest(ctx, c, fmt.Errorf("图片不能超过 %.1f MB", float64(max)/(1<<20)))
		return
	}

	ext := strings.ToLower(filepath.Ext(fh.Filename))
	if !siteImageTypes[ext] {
		utils.BadRequest(ctx, c, fmt.Errorf("只支持 jpg / png / webp / gif 格式的图片"))
		return
	}

	src, err := fh.Open()
	if err != nil {
		utils.Error(ctx, c, code.FileReadFailed)
		return
	}
	defer src.Close()

	// 用 ReadFull 而不是裸 Read：Read 允许短读（返回的字节数少于缓冲区长度也算成功），
	// 真碰上一次的话 webp 的 12 字节魔数就凑不齐，一张合法图会被判成"不是图片"。
	head := make([]byte, storage.ImageHeadLen)
	n, err := io.ReadFull(src, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		utils.Error(ctx, c, code.FileReadFailed)
		return
	}
	sniffed := storage.SniffImageExt(head[:n])
	if sniffed == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("文件内容不是有效的图片"))
		return
	}
	// 扩展名与真实格式对不上时以真实格式落盘：改名上传不会因此绕过白名单，
	// 也不会让浏览器按错误的 Content-Type 去解析。
	if !storage.MatchesExt(sniffed, ext) {
		ext = sniffed
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		utils.Error(ctx, c, code.FileReadFailed)
		return
	}

	key := storage.GenerateKey("site-" + strings.TrimPrefix(ext, ".") + ext)
	info, err := globals.StorageClient.Upload(ctx, key, src, fh.Size, storage.ImageMimeByExt[ext])
	if err != nil {
		hlog.CtxErrorf(ctx, "[SITE] 配图上传失败 admin=%d name=%s: %v", adminID, fh.Filename, err)
		utils.Error(ctx, c, code.FileUploadFailed)
		return
	}

	hlog.CtxInfof(ctx, "[SITE] 配图上传成功 admin=%d url=%s size=%d", adminID, info.URL, info.Size)
	utils.Ok(ctx, c, code.FileUploadSuccess, map[string]any{
		"url":  info.URL,
		"key":  info.Key,
		"size": info.Size,
	})
}
