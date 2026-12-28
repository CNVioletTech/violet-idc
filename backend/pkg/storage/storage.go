package storage

import (
	"context"
	"io"
)

// FileInfo 文件信息
type FileInfo struct {
	Key      string `json:"key"`       // 存储路径/键
	URL      string `json:"url"`       // 访问 URL
	Size     int64  `json:"size"`      // 文件大小（字节）
	MimeType string `json:"mime_type"` // MIME 类型
}

// Storage 存储抽象接口
type Storage interface {
	// Upload 上传文件
	Upload(ctx context.Context, key string, reader io.Reader, size int64, contentType string) (*FileInfo, error)
	// Delete 删除文件
	Delete(ctx context.Context, key string) error
	// GetURL 获取文件访问 URL
	GetURL(key string) string
}

// Opener 能按存储键读回文件的存储（可选能力）。
//
// 绝大多数上传物（配图、头像）走公开地址，用不着读回；需要"先鉴权再下发"的私有文件
// （工单附件）才用它：文件放在 PrivatePrefix 下，经业务接口校验权限后由服务端读出来转发。
type Opener interface {
	Open(ctx context.Context, key string) (io.ReadCloser, error)
}

// PrivateUploader 能把对象设成私有再存的存储（可选能力）。
//
// 同一个桶里还放着官网配图、头像，桶多半是公开读的；数据库备份这类文件要单独设成私有，
// 匿名拿到地址也打不开，只能带签名读回（Opener）。
type PrivateUploader interface {
	UploadPrivate(ctx context.Context, key string, reader io.Reader, size int64, contentType string) (*FileInfo, error)
}

// PrivatePrefix 私有文件的存储键前缀。本地存储的 /uploads 静态服务对它一律 404
// （见 internal/server/hertz/server.go 的 uploadPrivateDirs）。
const PrivatePrefix = "private/"
