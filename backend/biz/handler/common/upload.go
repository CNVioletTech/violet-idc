package common

import (
	"context"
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

// UploadFile 上传文件
//
// 白名单只按扩展名判定是不够的：上传物从 /uploads/ 提供，与控制台、官网同源，
// 声明成 .png 的 SVG/HTML 一旦被浏览器嗅探成标记语言就是持久化 XSS。
// 因此图片类扩展名必须再过一次文件头校验（与 sitecms 配图上传同一份实现），
// 且真实格式与扩展名不符时以真实格式落盘。
func UploadFile(ctx context.Context, c *app.RequestContext) {
	file, err := c.FormFile("file")
	if err != nil {
		utils.Error(ctx, c, code.FileUploadFailed)
		return
	}

	// 检查文件类型
	if !storage.IsAllowedType(file.Filename, storage.AllowedImageTypes, storage.AllowedDocTypes) {
		utils.Error(ctx, c, code.FileInvalidType)
		return
	}

	// 打开上传的文件
	src, err := file.Open()
	if err != nil {
		utils.Error(ctx, c, code.FileReadFailed)
		return
	}
	defer src.Close()

	ext := strings.ToLower(filepath.Ext(file.Filename))
	contentType := file.Header.Get("Content-Type")
	if storage.AllowedImageTypes[ext] {
		// 用 ReadFull 而不是裸 Read：Read 允许短读，webp 的 12 字节魔数会凑不齐，
		// 一张合法图会被误判成"不是图片"。
		head := make([]byte, storage.ImageHeadLen)
		n, rErr := io.ReadFull(src, head)
		if rErr != nil && rErr != io.ErrUnexpectedEOF && rErr != io.EOF {
			utils.Error(ctx, c, code.FileReadFailed)
			return
		}
		sniffed := storage.SniffImageExt(head[:n])
		if sniffed == "" {
			utils.Error(ctx, c, code.FileInvalidType)
			return
		}
		if !storage.MatchesExt(sniffed, ext) {
			ext = sniffed
		}
		contentType = storage.ImageMimeByExt[ext]
		if _, sErr := src.Seek(0, io.SeekStart); sErr != nil {
			utils.Error(ctx, c, code.FileReadFailed)
			return
		}
	} else {
		// 非图片：不能把客户端声明的 Content-Type 直接透传下去。
		// 那个头是上传方随便填的，填成 text/html 就意味着一个 .pdf 落到
		// /uploads/ 之后被浏览器当页面渲染——与控制台、官网同源，等于持久化 XSS。
		// 按扩展名给一个确定的类型，认不出来的一律 application/octet-stream。
		contentType = docContentType(ext)
	}

	// 生成存储键（图片用嗅探后的真实扩展名，改名上传绕不过白名单）
	key := storage.GenerateKey("upload" + ext)

	// 上传到存储后端
	info, err := globals.StorageClient.Upload(ctx, key, src, file.Size, contentType)
	if err != nil {
		hlog.Errorf("文件上传失败: %v", err)
		utils.Error(ctx, c, code.FileUploadFailed)
		return
	}

	utils.Ok(ctx, c, code.FileUploadSuccess, info)
}

// docContentType 按扩展名给出服务端认定的 MIME。
func docContentType(ext string) string {
	if ct, ok := storage.DocMimeByExt[strings.ToLower(ext)]; ok {
		return ct
	}
	return "application/octet-stream"
}
