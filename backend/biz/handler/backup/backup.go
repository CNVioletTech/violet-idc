// Package backup 数据库备份：后台手动备份、升级前自动备份，可选上传到对象存储。
//
// 备份就是 `pg_dump --no-owner --no-privileges | gzip`，纯 SQL，客户拿任何一个
// psql 都能恢复，不依赖我们的程序。产物放在 storage/backups（部署时挂成数据卷
// /opt/smart/data/backups），文件名里带时间与程序版本，不用另建元数据表。
//
// pg_dump 来自镜像里的 postgresql16-client；裸机部署没装的话会给出明确错误。
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// dirName 备份目录，相对数据目录。compose 里挂成卷（/opt/smart/data/backups）。
const dirName = "storage/backups"

// Dir 备份目录的实际位置。
//
// 跟着 APP_DATA_DIR 走，而不是相对进程的工作目录：单文件部署时工作目录由
// 面板决定，不保证是程序所在目录 —— 那样备份会写到一个谁也找不到的地方，
// 而"备份文件在哪"这个问题只有在需要恢复的那天才会被问起。
func Dir() string {
	if globals.Cfg != nil && globals.Cfg.DataDir != "" {
		return filepath.Join(globals.Cfg.DataDir, dirName)
	}
	return dirName
}

// dumpTimeout pg_dump 的时间上限。几十 GB 的库也在这个范围内；超时多半是库锁死了。
const dumpTimeout = 30 * time.Minute

var (
	mu      sync.Mutex // 同一时间只跑一个备份：两个 pg_dump 并发只会互相拖慢
	running bool
)

// Item 一个备份文件。
type Item struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"created_at"`
	// Version 备份时的程序版本（从文件名解析）
	Version string `json:"version"`
	// Reason manual / pre-upgrade
	Reason string `json:"reason"`
	// OSSURL 上传到对象存储后的地址；没传为空
	OSSURL string `json:"oss_url,omitempty"`
}

// Options 备份选项。
type Options struct {
	// Reason 写进文件名：manual / pre-upgrade
	Reason string
	// UploadOSS 备份完成后上传到对象存储（需 APP_STORAGE_DRIVER=oss）
	UploadOSS bool
}

var nameRe = regexp.MustCompile(`^db-(\d{8}-\d{6})-([A-Za-z0-9._+-]+)-(manual|pre-upgrade)\.sql\.gz$`)

func version() string {
	if globals.Cfg != nil && globals.Cfg.Project.Version != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}

// OSSAvailable 对象存储是否可用于上传备份。
func OSSAvailable() bool {
	return globals.Cfg != nil && globals.Cfg.Storage.Driver == "oss" && globals.StorageClient != nil
}

// PgDumpAvailable 运行环境里有没有 pg_dump。
//
// 在线更新只换二进制，pg_dump 在镜像里：老镜像升到带备份功能的版本后这里是 false，
// 前端据此提示"重新部署镜像后可用"，而不是让人点了备份才看到报错。
func PgDumpAvailable() bool {
	_, err := exec.LookPath("pg_dump")
	return err == nil
}

// IsRunning 是否有备份正在进行。
func IsRunning() bool {
	mu.Lock()
	defer mu.Unlock()
	return running
}

// Create 执行一次备份，返回备份项。
func Create(ctx context.Context, opt Options) (*Item, error) {
	mu.Lock()
	if running {
		mu.Unlock()
		return nil, errors.New("已有备份正在进行")
	}
	running = true
	mu.Unlock()
	defer func() {
		mu.Lock()
		running = false
		mu.Unlock()
	}()

	if globals.Cfg == nil || globals.Cfg.Database.URL == "" {
		return nil, errors.New("数据库连接未配置")
	}
	if _, err := exec.LookPath("pg_dump"); err != nil {
		return nil, errors.New("系统里没有 pg_dump（镜像需包含 postgresql16-client；裸机请安装 postgresql-client）")
	}
	if err := os.MkdirAll(Dir(), 0o750); err != nil {
		return nil, fmt.Errorf("创建备份目录失败: %w", err)
	}
	reason := opt.Reason
	if reason != "pre-upgrade" {
		reason = "manual"
	}
	ver := strings.ReplaceAll(version(), "/", "_")
	name := fmt.Sprintf("db-%s-%s-%s.sql.gz", time.Now().Format("20060102-150405"), ver, reason)
	dest := filepath.Join(Dir(), name)
	tmp := dest + ".part"

	cctx, cancel := context.WithTimeout(ctx, dumpTimeout)
	defer cancel()
	// --no-owner/--no-privileges：恢复到别的用户名/别的实例时不会因为角色不存在而失败。
	// 口令走连接串（pg_dump 支持 --dbname=URL），不落到进程参数以外的地方。
	cmd := exec.CommandContext(cctx, "pg_dump", "--dbname="+libpqDSN(globals.Cfg.Database.URL),
		"--no-owner", "--no-privileges", "--encoding=UTF8")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(f)
	if err := cmd.Start(); err != nil {
		f.Close()
		os.Remove(tmp)
		return nil, fmt.Errorf("启动 pg_dump 失败: %w", err)
	}
	n, copyErr := io.Copy(gz, stdout)
	waitErr := cmd.Wait()
	gzErr := gz.Close()
	closeErr := f.Close()
	if copyErr != nil || waitErr != nil || gzErr != nil || closeErr != nil {
		os.Remove(tmp)
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = errors.Join(copyErr, waitErr, gzErr, closeErr).Error()
		}
		return nil, fmt.Errorf("pg_dump 失败: %s", msg)
	}
	if n == 0 {
		os.Remove(tmp)
		return nil, errors.New("pg_dump 没有输出任何内容")
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.Remove(tmp)
		return nil, err
	}
	st, _ := os.Stat(dest)
	it := &Item{Name: name, Size: st.Size(), CreatedAt: time.Now().Format("2006-01-02 15:04:05"), Version: ver, Reason: reason}
	hlog.CtxInfof(ctx, "[BACKUP] 数据库备份完成 %s (%d bytes, 原始 %d bytes)", name, st.Size(), n)

	if opt.UploadOSS {
		if !OSSAvailable() {
			return it, errors.New("备份已完成，但未配置对象存储（APP_STORAGE_DRIVER=oss），未上传")
		}
		url, err := uploadOSS(ctx, dest, name)
		if err != nil {
			return it, fmt.Errorf("备份已完成，但上传对象存储失败: %w", err)
		}
		it.OSSURL = url
	}
	return it, nil
}

// libpqDSN 把 pgx 风格的连接串整理成 libpq 认得的。
//
// pgx 允许在 URL 里带运行时参数（如 ?timezone=Asia/Shanghai，本项目的默认连接串
// 就是这样写的），而 libpq 对不认识的查询参数直接报 "invalid URI query parameter"。
// 只保留 libpq 连接参数，其余丢掉——它们只影响会话行为，对导出没有意义。
func libpqDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.RawQuery == "" {
		return dsn
	}
	keep := map[string]bool{
		"sslmode": true, "sslcert": true, "sslkey": true, "sslrootcert": true, "sslcrl": true,
		"connect_timeout": true, "application_name": true, "options": true, "host": true,
		"port": true, "dbname": true, "user": true, "password": true, "passfile": true,
		"target_session_attrs": true, "gssencmode": true, "channel_binding": true,
	}
	q := u.Query()
	for k := range q {
		if !keep[k] {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func uploadOSS(ctx context.Context, path, name string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	info, err := globals.StorageClient.Upload(ctx, "backups/"+name, f, st.Size(), "application/gzip")
	if err != nil {
		return "", err
	}
	url := ""
	if info != nil {
		url = info.URL
	}
	if url == "" {
		url = globals.StorageClient.GetURL("backups/" + name)
	}
	// 旁路文件记住已上传到哪里，列表时带出来
	_ = os.WriteFile(path+".oss", []byte(url), 0o640)
	return url, nil
}

// List 列出备份，新的在前。
func List() ([]Item, error) {
	entries, err := os.ReadDir(Dir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []Item{}, nil
		}
		return nil, err
	}
	list := []Item{}
	for _, e := range entries {
		m := nameRe.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		it := Item{Name: e.Name(), Size: st.Size(), CreatedAt: st.ModTime().Format("2006-01-02 15:04:05"), Version: m[2], Reason: m[3]}
		if b, err := os.ReadFile(filepath.Join(Dir(), e.Name()+".oss")); err == nil {
			it.OSSURL = strings.TrimSpace(string(b))
		}
		list = append(list, it)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name > list[j].Name })
	return list, nil
}

func validName(name string) bool { return nameRe.MatchString(name) }

// ValidName 这个文件名是不是本程序产出的备份。
// 给命令行的清理逻辑用：别人往备份目录里放的东西一概不碰。
func ValidName(name string) bool { return validName(name) }

// ---- HTTP ----

// ListHandler GET /v1/admin/backups
func ListHandler(ctx context.Context, c *app.RequestContext) {
	list, err := List()
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"list": list, "running": IsRunning(), "oss_available": OSSAvailable(), "dir": Dir(),
		"pg_dump_available": PgDumpAvailable(),
	})
}

// CreateHandler POST /v1/admin/backups {"upload_oss":bool}
//
// 同步执行：库不大时几秒就完；大库要等，但比"后台跑、前端轮询"简单得多，
// 而备份本来就是坐等的事。HTTP 层的超时由 nginx proxy_read_timeout 决定。
func CreateHandler(ctx context.Context, c *app.RequestContext) {
	var b struct {
		UploadOSS bool `json:"upload_oss"`
	}
	_ = c.BindJSON(&b)
	it, err := Create(ctx, Options{Reason: "manual", UploadOSS: b.UploadOSS})
	if err != nil {
		if it != nil {
			// 备份成功、上传失败：把备份项一起带回去，前端能看到文件已经在了
			utils.Ok(ctx, c, code.Success, map[string]any{"item": it, "warning": err.Error()})
			return
		}
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"item": it})
}

// DownloadHandler GET /v1/admin/backups/:name
func DownloadHandler(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	if !validName(name) {
		c.AbortWithStatus(404)
		return
	}
	path := filepath.Join(Dir(), name)
	if st, err := os.Stat(path); err != nil || st.IsDir() {
		c.AbortWithStatus(404)
		return
	}
	c.FileAttachment(path, name)
}

// DeleteHandler DELETE /v1/admin/backups/:name
func DeleteHandler(ctx context.Context, c *app.RequestContext) {
	name := c.Param("name")
	if !validName(name) {
		utils.BadRequest(ctx, c, errors.New("文件名不合法"))
		return
	}
	if err := os.Remove(filepath.Join(Dir(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		utils.BadRequest(ctx, c, err)
		return
	}
	_ = os.Remove(filepath.Join(Dir(), name+".oss"))
	utils.Ok(ctx, c, code.Success, nil)
}
