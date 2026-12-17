package migration

// 分片上传备份文件到备份目录。
//
// 请求体上限是 4 MiB（APP_SERVER_MAX_REQUEST_BODY_SIZE），几 GB 的备份只能切片：
// 浏览器把文件按 ChunkSize 切开，顺序 PUT 到同一个上传会话上，最后 finish 校验大小并
// 落到备份目录。会话就是备份目录下 .parts/<id>.part 一个文件，进程重启也不丢。
// 只允许顺序追加（offset 必须等于已收到的字节数），乱序/重复直接拒，简单可靠。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ChunkSize 每片字节数：留出请求体上限（4 MiB）之下的余量。
const ChunkSize = 3 * 1024 * 1024

// maxUploadBytes 单个备份上限（64 GiB，够用；防止把磁盘写爆）
const maxUploadBytes = 64 << 30

var uploadIDRe = regexp.MustCompile(`^[0-9a-f]{24}$`)

func partsDir() string { return filepath.Join(backupDir(), ".parts") }

func partPath(id string) (string, error) {
	if !uploadIDRe.MatchString(id) {
		return "", errors.New("bad upload id")
	}
	return filepath.Join(partsDir(), id+".part"), nil
}

// safeName 只留文件名本身，去掉路径与危险字符。
func safeName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\' || r == 0 || r == '\n' || r == '\r':
			return '_'
		}
		return r
	}, name)
	if name == "." || name == ".." || name == "" {
		return "backup.sql"
	}
	return name
}

// InitUpload POST /api/v1/admin/migration/uploads {name, size} → {upload_id, chunk_size}
func InitUpload(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	name := safeName(b.Name)
	if !migrate.Ext(name) {
		utils.ErrorDetail(ctx, c, code.MigrationFileInvalid, "只接受 .sql / .sql.gz / .zip / .tar.gz")
		return
	}
	if b.Size <= 0 || b.Size > maxUploadBytes {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, "文件大小不合法")
		return
	}
	if err := os.MkdirAll(partsDir(), 0o755); err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, err.Error())
		return
	}
	raw := make([]byte, 12)
	if _, err := rand.Read(raw); err != nil {
		utils.ServerError(ctx, c)
		return
	}
	id := hex.EncodeToString(raw)
	p, _ := partPath(id)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, err.Error())
		return
	}
	_ = f.Close()
	// 会话元数据：目标文件名与总大小，finish 时校验
	_ = os.WriteFile(p+".meta", []byte(fmt.Sprintf("%s\n%d\n", name, b.Size)), 0o644)
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"upload_id": id, "chunk_size": ChunkSize, "name": name})
}

// PutChunk PUT /api/v1/admin/migration/uploads/:id?offset=N  raw body = 一片
func PutChunk(ctx context.Context, c *app.RequestContext) {
	p, err := partPath(c.Param("id"))
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	st, err := os.Stat(p)
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	offset, _ := strconv.ParseInt(c.Query("offset"), 10, 64)
	if offset != st.Size() {
		// 乱序 / 重传：告诉前端当前应该从哪继续
		utils.ErrorWithData(ctx, c, code.MigrationUploadOffset, map[string]any{"expected_offset": st.Size()})
		return
	}
	body := c.Request.Body()
	if len(body) == 0 {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, "空分片")
		return
	}
	if st.Size()+int64(len(body)) > maxUploadBytes {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, "超过大小上限")
		return
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, err.Error())
		return
	}
	n, werr := f.Write(body)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, "写入失败")
		return
	}
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"received": st.Size() + int64(n)})
}

// FinishUpload POST /api/v1/admin/migration/uploads/:id/finish → {path, name, size}
func FinishUpload(ctx context.Context, c *app.RequestContext) {
	p, err := partPath(c.Param("id"))
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	st, err := os.Stat(p)
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	meta, err := os.ReadFile(p + ".meta")
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	lines := strings.SplitN(strings.TrimSpace(string(meta)), "\n", 2)
	if len(lines) != 2 {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	name := safeName(lines[0])
	want, _ := strconv.ParseInt(strings.TrimSpace(lines[1]), 10, 64)
	if want != st.Size() {
		utils.ErrorWithData(ctx, c, code.MigrationUploadOffset, map[string]any{"expected_offset": st.Size(), "size": want})
		return
	}
	// 落到备份目录；重名加序号，不覆盖
	target := filepath.Join(backupDir(), name)
	for i := 1; ; i++ {
		if _, err := os.Stat(target); os.IsNotExist(err) {
			break
		}
		ext := longExt(name)
		target = filepath.Join(backupDir(), strings.TrimSuffix(name, ext)+"-"+strconv.Itoa(i)+ext)
	}
	if err := os.Rename(p, target); err != nil {
		utils.ErrorDetail(ctx, c, code.MigrationUploadFailed, err.Error())
		return
	}
	_ = os.Remove(p + ".meta")
	utils.Ok(ctx, c, code.MigrationSuccess, map[string]any{"path": target, "name": filepath.Base(target), "size": st.Size()})
}

// AbortUpload DELETE /api/v1/admin/migration/uploads/:id
func AbortUpload(ctx context.Context, c *app.RequestContext) {
	p, err := partPath(c.Param("id"))
	if err != nil {
		utils.Error(ctx, c, code.MigrationUploadNotFound)
		return
	}
	_ = os.Remove(p)
	_ = os.Remove(p + ".meta")
	utils.Ok(ctx, c, code.MigrationSuccess, nil)
}

// longExt 取带压缩后缀的扩展名：a.sql.tar.gz → .sql.tar.gz
func longExt(name string) string {
	lower := strings.ToLower(name)
	for _, e := range []string{".sql.tar.gz", ".sql.gz", ".sql.zip", ".tar.gz", ".tgz", ".zip", ".gz", ".sql"} {
		if strings.HasSuffix(lower, e) {
			return name[len(name)-len(e):]
		}
	}
	return filepath.Ext(name)
}
