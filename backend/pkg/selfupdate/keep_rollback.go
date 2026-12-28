package selfupdate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// keepRollbackMark 后台回滚时在程序旁边放的标记文件名（只有 Docker 部署才放）。
// 内容是当时镜像里那份程序的 sha256。deploy/docker/docker-entrypoint.sh 按它决定要不要用镜像覆盖，改名要两边一起改。
const keepRollbackMark = ".keep-rollback"

// 容器里镜像自带的程序和入口脚本（deploy/docker/Dockerfile.runtime 定的位置；测试换成临时目录）。
var (
	imageBinary     = "/app/server"
	imageEntrypoint = "/app/docker-entrypoint.sh"
)

// ImageNewerError 镜像里的程序比备份新，而镜像里的入口脚本又不认回滚标记：回滚了也留不住。
type ImageNewerError struct{ Image, Backup string }

func (e *ImageNewerError) Error() string {
	return fmt.Sprintf("镜像里的程序是 %s，备份是 %s", e.Image, e.Backup)
}

// keepRollback 让接下来的回滚在 Docker 部署里留得住。Rollback 换文件之前先调它，返回错误就不回滚。
//
// 容器每次启动都由入口脚本在「镜像里的程序」和「卷里的程序」之间选新的那个。回滚把卷里的换成旧版，
// 镜像比它新时，一重启又被镜像盖回新版：后台显示「已回滚」，跑的还是有问题的那版。所以放一个标记，
// 告诉入口脚本「卷里这份旧的是有意换的」。镜像换过以后（装了新的安装包）标记自动作废。
//
// 老站在线更新上来时换的只是程序，镜像里的入口脚本还是旧的，不认这个标记。这时镜像要是比备份新，
// 回滚注定留不住，返回 *ImageNewerError 让站长改用安装包回滚，不要假装成功。
//
// 单文件部署没有镜像，什么都不做。
func keepRollback(backupPath, targetBinary string) error {
	script, err := os.ReadFile(imageEntrypoint)
	if err != nil {
		return nil
	}
	if _, err := os.Stat(imageBinary); err != nil {
		return nil
	}
	if !bytes.Contains(script, []byte(keepRollbackMark)) {
		img, err := BinaryVersion(imageBinary)
		if err != nil {
			return nil // 入口脚本读不出镜像的版本号时按 0 处理，不会拿它覆盖
		}
		if bak, err := BinaryVersion(backupPath); err == nil && Compare(img, bak) > 0 {
			return &ImageNewerError{Image: img, Backup: bak}
		}
		return nil
	}
	sum, err := fileSHA256(imageBinary)
	if err != nil {
		return fmt.Errorf("读镜像里的程序失败: %w", err)
	}
	mark := filepath.Join(filepath.Dir(targetBinary), keepRollbackMark)
	if err := os.WriteFile(mark, []byte(sum+"\n"), 0o644); err != nil {
		return fmt.Errorf("写回滚标记失败，没有它容器一重启又会换回新版: %w", err)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
