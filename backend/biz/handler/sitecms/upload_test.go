package sitecms

import (
	"testing"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/storage"
)

// 文件头嗅探是这条链路上唯一挡住"改个扩展名就传上来"的东西，
// 白名单本身只看扩展名，靠它兜底，所以单独测。
func TestSniffImageExt(t *testing.T) {
	cases := []struct {
		name string
		head []byte
		want string
	}{
		{"jpeg", []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0, 0, 0, 0, 0, 0, 0}, ".jpg"},
		{"png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, 0, 0, 0, 0}, ".png"},
		{"gif", []byte("GIF89a______"), ".gif"},
		{"webp", []byte("RIFF\x00\x00\x00\x00WEBP"), ".webp"},

		// RIFF 不只有 WEBP 一种（wav/avi 也是 RIFF），只认前四字节会放进非图片
		{"riff 但不是 webp", []byte("RIFF\x00\x00\x00\x00WAVE"), ""},
		{"纯文本", []byte("not an image"), ""},
		// 典型的"改名绕过"：内容是 PHP，扩展名写成 .png
		{"php 改名", []byte("<?php system("), ""},
		{"空", nil, ""},
		{"太短", []byte{0x89, 'P'}, ""},
	}
	for _, c := range cases {
		if got := storage.SniffImageExt(c.head); got != c.want {
			t.Errorf("%s: storage.SniffImageExt = %q, want %q", c.name, got, c.want)
		}
	}
}

// siteImageTypes 刻意不含 svg / ico：SVG 是 XML，能内嵌 <script>，
// 从同源的 /uploads 提供出去就等于给官网挂了个持久化 XSS。
// 有人日后为了"支持矢量 logo"把 svg 加回来时，这条测试会拦住。
func TestSiteImageTypesExcludesSVG(t *testing.T) {
	for _, ext := range []string{".svg", ".ico", ".html", ".htm", ".xml"} {
		if siteImageTypes[ext] {
			t.Errorf("%s 不应出现在官网配图白名单里（可被当作可执行内容提供）", ext)
		}
	}
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif"} {
		if !siteImageTypes[ext] {
			t.Errorf("%s 应该是允许的图片格式", ext)
		}
		if _, ok := storage.ImageMimeByExt[ext]; !ok {
			t.Errorf("%s 在白名单里却没有对应的 MIME，落盘时 Content-Type 会是空", ext)
		}
	}
}

// 宣称的上限必须是真能收下的上限。
// Hertz 的 MaxRequestBodySize 比 5MB 小的时候（默认 4MiB 就是），
// 超出的请求在进 handler 之前就被框架回一个裸的 413，
// 我们自己那句"图片不能超过 5 MB"根本没机会执行 —— 用户看到的是
// "Request failed with status code 413"。
func TestSiteImageMaxSizeClampedToBodyLimit(t *testing.T) {
	old := globals.Cfg
	defer func() { globals.Cfg = old }()

	globals.Cfg = &config.Config{}
	globals.Cfg.Server.MaxRequestBodySize = 4 << 20
	if got, want := siteImageMaxSize(), int64(4<<20-multipartSlack); got != want {
		t.Errorf("body 上限 4MiB 时应压到 %d，实得 %d", want, got)
	}

	// body 上限放得很宽时，回到我们自己期望的 5MB
	globals.Cfg.Server.MaxRequestBodySize = 64 << 20
	if got := siteImageMaxSize(); got != siteImageWant {
		t.Errorf("body 上限充裕时应为 %d，实得 %d", siteImageWant, got)
	}

	// 没有配置（单测、裸跑）时不该炸，也不该返回负数
	globals.Cfg = nil
	if got := siteImageMaxSize(); got != siteImageWant {
		t.Errorf("无配置时应回落到 %d，实得 %d", siteImageWant, got)
	}
}
