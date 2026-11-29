package storage

// 图片真实类型嗅探。
//
// 只看扩展名挡不住"把 shell.php 改名成 a.png"这类操作：本地存储虽然不解释脚本，
// 但换成 OSS/CDN 回源时行为就不由我们决定了，所以所有图片上传入口都必须额外
// 校验真实文件头。本文件是官网配图上传与通用上传接口共用的那份实现。

// ImageHeadLen 嗅探所需的最少字节数（webp 需要前 12 字节）。
const ImageHeadLen = 12

// imageMagic 文件头 → 该类型的位图扩展名。
var imageMagic = []struct {
	ext   string
	magic []byte
}{
	{".jpg", []byte{0xFF, 0xD8, 0xFF}},
	{".png", []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}},
	{".gif", []byte("GIF8")},
	{".webp", []byte("RIFF")}, // RIFF....WEBP，前 4 字节足够区分
}

// SniffImageExt 按文件头返回真实的位图扩展名，识别不出返回空串。
func SniffImageExt(head []byte) string {
	for _, m := range imageMagic {
		if len(head) >= len(m.magic) && string(head[:len(m.magic)]) == string(m.magic) {
			if m.ext == ".webp" && !(len(head) >= 12 && string(head[8:12]) == "WEBP") {
				continue
			}
			return m.ext
		}
	}
	return ""
}

// ImageMimeByExt 覆盖 AllowedImageTypes 的全部取值。
var ImageMimeByExt = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
}

// MatchesExt 判断嗅探结果与声明扩展名是否一致（.jpg/.jpeg 视为同一种）。
func MatchesExt(sniffed, ext string) bool {
	return sniffed == ext || (sniffed == ".jpg" && ext == ".jpeg")
}
