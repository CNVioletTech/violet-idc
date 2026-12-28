package selfupdate

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Apply 用下载好的包替换当前程序。
//
// 顺序是：解出新二进制 → 试跑一下 → 备份旧的 → 换上新的。
// 任何一步失败都不动已经在跑的程序。
//
// 「试跑一下」这步不能省：编译产物架构不对、动态库缺失、
// 甚至包传错了产品，都只有真正执行一次才知道。等替换完再发现，
// 服务就已经起不来了，而这时通常是深夜的自动升级窗口。
func Apply(pkgPath, targetBinary string) (backupPath string, err error) {
	dir := filepath.Dir(targetBinary)
	staged := filepath.Join(dir, ".update-staged")
	defer os.Remove(staged)

	if err := extractBinary(pkgPath, staged); err != nil {
		return "", err
	}
	if err := os.Chmod(staged, 0o755); err != nil {
		return "", err
	}
	if err := smokeTest(staged); err != nil {
		return "", fmt.Errorf("新版本自检失败，已放弃升级: %w", err)
	}

	// 备份文件名带时间戳：升级失败后回滚，需要知道退回的是哪一版。
	// 同名覆盖的话，连续升两次就把真正能用的那份盖掉了。
	backupPath = fmt.Sprintf("%s.bak-%s", targetBinary, time.Now().Format("20060102-150405"))
	if err := os.Rename(targetBinary, backupPath); err != nil {
		return "", fmt.Errorf("备份当前版本失败: %w", err)
	}
	if err := os.Rename(staged, targetBinary); err != nil {
		// 换上新的失败了，把旧的放回去——不能留下一个没有主程序的目录。
		if rbErr := os.Rename(backupPath, targetBinary); rbErr != nil {
			return backupPath, fmt.Errorf(
				"替换失败且回滚也失败！当前程序在 %s，请手工改名回 %s：%v",
				backupPath, targetBinary, rbErr)
		}
		return "", fmt.Errorf("替换失败，已回滚: %w", err)
	}
	return backupPath, nil
}

// PruneBackups 删掉旧的备份二进制，只留最近 keep 份。
//
// 每升一次留一个 130MB 的 smart.bak-<时间戳>，升十次就是 1.3G ——
// 单文件部署时它们和程序在同一个目录（多半就是系统盘），
// 而"磁盘满"这件事的第一个症状通常是数据库写不进去，跟升级看起来毫无关系。
//
// 保留份数不能是 1：回滚用的是最近那一份，只留一份意味着"升级 → 发现问题 →
// 回滚 → 再升"这个来回中间没有任何退路。默认留 2。
//
// 返回删掉的文件名。删不掉只记不报错：清理失败不该让一次成功的升级变成失败。
func PruneBackups(targetBinary string, keep int) []string {
	if keep < 1 {
		keep = 1
	}
	dir := filepath.Dir(targetBinary)
	prefix := filepath.Base(targetBinary) + ".bak-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var backups []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			backups = append(backups, e.Name())
		}
	}
	// 文件名里的时间戳是 20060102-150405，定长且零填充，
	// 字典序等于时间序 —— 不用去 stat 每个文件的 mtime
	//（mtime 会被 cp/rsync 改掉，文件名不会）。
	sort.Strings(backups)
	if len(backups) <= keep {
		return nil
	}
	var removed []string
	for _, name := range backups[:len(backups)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			removed = append(removed, name)
		}
	}
	return removed
}

// Rollback 把备份换回来。Docker 部署里还要让容器重启后继续用它，见 keepRollback；
// 留不住时返回 *ImageNewerError，什么都不动。
func Rollback(backupPath, targetBinary string) error {
	if _, err := os.Stat(backupPath); err != nil {
		return fmt.Errorf("备份不存在: %w", err)
	}
	if err := keepRollback(backupPath, targetBinary); err != nil {
		return err
	}
	if err := os.Rename(backupPath, targetBinary); err != nil {
		// 没换成，标记不能留着：不然下次用安装包升级同一个版本时会被它挡住
		_ = os.Remove(filepath.Join(filepath.Dir(targetBinary), keepRollbackMark))
		return err
	}
	return nil
}

// extractBinary 从 .tar.gz 里取出可执行文件。
//
// 只认包里名为 smart / backend_template / app 的文件，或唯一的可执行文件。
// 不是随便挑一个——包里通常还有 README、配置样例，挑错了自检会失败，
// 但更糟的情况是挑中一个恰好能执行的脚本。
func extractBinary(pkgPath, dest string) error {
	f, err := os.Open(pkgPath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("升级包不是有效的 gzip: %w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	var candidates []string
	tmpDir, err := os.MkdirTemp(filepath.Dir(dest), ".extract-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		name := filepath.Base(hdr.Name)
		// 路径穿越防护：包里写 ../../etc/cron.d/x 的话，
		// 直接按 hdr.Name 落盘就是任意文件写入。只取 basename。
		if name == "" || name == "." || name == ".." || strings.Contains(name, string(os.PathSeparator)) {
			continue
		}
		// 只有带执行位的文件才可能是主程序
		if hdr.FileInfo().Mode()&0o111 == 0 {
			continue
		}
		out := filepath.Join(tmpDir, name)
		w, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		if _, err := io.Copy(w, io.LimitReader(tr, MaxPackageSize)); err != nil {
			w.Close()
			return err
		}
		w.Close()
		candidates = append(candidates, out)
	}

	if len(candidates) == 0 {
		return fmt.Errorf("升级包里没有可执行文件")
	}
	pick := candidates[0]
	if len(candidates) > 1 {
		pick = ""
		for _, c := range candidates {
			switch filepath.Base(c) {
			case "smart", "backend_template", "app", "server":
				pick = c
			}
		}
		if pick == "" {
			return fmt.Errorf("升级包里有 %d 个可执行文件，无法判断哪个是主程序",
				len(candidates))
		}
	}
	return moveFile(pick, dest)
}

// moveFile 跨设备安全的移动。os.Rename 在临时目录与目标不同挂载点时会失败。
func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
