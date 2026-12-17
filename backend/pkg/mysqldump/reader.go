// Package mysqldump 是一个流式的 MySQL 备份（mysqldump / phpMyAdmin / 宝塔导出）解析器。
//
// 迁移导入用：不依赖 MySQL，从 .sql / .sql.gz / .zip / .tar.gz 里按表读出行，
// 常数内存，几 GB 的备份也能过。只关心两种语句：
//
//   - CREATE TABLE：取表名与列名（列顺序就是 INSERT 值的顺序）
//   - INSERT INTO ... VALUES (...),(...)：逐行回调
//
// 其他语句（SET / LOCK / DROP / ALTER / 视图 / 条件注释）原样跳过。
// 不需要的表（日志表动辄几个 GB）在 OnTable 里返回 false，解析器会按字节跳过整条
// INSERT，不做值解析。
package mysqldump

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Open 按扩展名打开备份文件，返回 SQL 文本流。
//
//	.sql            原文
//	.gz / .sql.gz   gzip
//	.zip            压缩包里第一个 .sql 成员
//	.tar.gz / .tgz  tar 流里第一个 .sql 成员（宝塔备份就是这种）
func Open(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".zip"):
		st, err := f.Stat()
		if err != nil {
			f.Close()
			return nil, err
		}
		zr, err := zip.NewReader(f, st.Size())
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("mysqldump: 不是有效的 zip: %w", err)
		}
		for _, m := range zr.File {
			if m.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(m.Name), ".sql") {
				continue
			}
			rc, err := m.Open()
			if err != nil {
				f.Close()
				return nil, err
			}
			return &multiCloser{Reader: rc, closers: []io.Closer{rc, f}}, nil
		}
		f.Close()
		return nil, errors.New("mysqldump: zip 里没有 .sql 文件")
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("mysqldump: 不是有效的 gzip: %w", err)
		}
		tr := tar.NewReader(gz)
		for {
			h, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				gz.Close()
				f.Close()
				return nil, fmt.Errorf("mysqldump: 读 tar 失败: %w", err)
			}
			if h.Typeflag == tar.TypeReg && strings.HasSuffix(strings.ToLower(h.Name), ".sql") {
				return &multiCloser{Reader: tr, closers: []io.Closer{gz, f}}, nil
			}
		}
		gz.Close()
		f.Close()
		return nil, errors.New("mysqldump: tar.gz 里没有 .sql 文件")
	case strings.HasSuffix(lower, ".gz"):
		gz, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("mysqldump: 不是有效的 gzip: %w", err)
		}
		return &multiCloser{Reader: gz, closers: []io.Closer{gz, f}}, nil
	default:
		return f, nil
	}
}

// Ext 判断是否是支持的备份文件扩展名。
func Ext(path string) bool {
	lower := strings.ToLower(filepath.Base(path))
	for _, s := range []string{".sql", ".sql.gz", ".gz", ".zip", ".tar.gz", ".tgz"} {
		if strings.HasSuffix(lower, s) {
			return true
		}
	}
	return false
}

type multiCloser struct {
	io.Reader
	closers []io.Closer
}

func (m *multiCloser) Close() error {
	var first error
	for _, c := range m.closers {
		if err := c.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}
