package storage

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LocalStorage 本地文件系统存储
type LocalStorage struct {
	rootPath string
	baseURL  string
}

// NewLocal 创建本地存储实例
func NewLocal(rootPath, baseURL string) (*LocalStorage, error) {
	if err := os.MkdirAll(rootPath, 0o755); err != nil {
		return nil, fmt.Errorf("创建存储根目录失败: %w", err)
	}
	return &LocalStorage{
		rootPath: rootPath,
		baseURL:  strings.TrimRight(baseURL, "/"),
	}, nil
}

func (l *LocalStorage) Upload(_ context.Context, key string, reader io.Reader, size int64, contentType string) (*FileInfo, error) {
	fullPath := filepath.Join(l.rootPath, key)

	// 确保子目录存在
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}

	f, err := os.Create(fullPath)
	if err != nil {
		return nil, fmt.Errorf("创建文件失败: %w", err)
	}
	defer f.Close()

	written, err := io.Copy(f, reader)
	if err != nil {
		return nil, fmt.Errorf("写入文件失败: %w", err)
	}

	return &FileInfo{
		Key:      key,
		URL:      l.GetURL(key),
		Size:     written,
		MimeType: contentType,
	}, nil
}

func (l *LocalStorage) Delete(_ context.Context, key string) error {
	fullPath := filepath.Join(l.rootPath, key)
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("删除文件失败: %w", err)
	}
	return nil
}

func (l *LocalStorage) GetURL(key string) string {
	return l.baseURL + "/" + key
}

// DateSubDir 生成基于日期的子目录路径
func DateSubDir() string {
	now := time.Now()
	return fmt.Sprintf("%d/%02d/%02d", now.Year(), now.Month(), now.Day())
}

// Open 读回一个文件（键里带 .. 之类越界成分的一律拒绝）。
func (l *LocalStorage) Open(_ context.Context, key string) (io.ReadCloser, error) {
	clean := filepath.Clean("/" + key)
	if strings.Contains(key, "..") || clean == "/" {
		return nil, fmt.Errorf("非法存储键")
	}
	return os.Open(filepath.Join(l.rootPath, clean))
}
