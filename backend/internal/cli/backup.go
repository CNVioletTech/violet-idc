// 数据库备份（smart backup）。
//
//	smart backup            备份到数据目录下的 storage/backups
//	smart backup --keep 30  只保留最近 30 份，更早的删掉
//
// 与后台「运维 → 备份」用的是同一段代码（biz/handler/backup），
// 产物也是同一批文件：后台能看到、能下载命令行跑出来的这份，反之亦然。
//
// 存在的理由是定时任务：宝塔的计划任务与 crontab 里要有一条命令可写，
// 而这条命令不该是让客户自己拼一串带明文口令的 pg_dump ——
// 拼错的表现是备份文件是空的，而这件事只有在需要恢复的那天才会被发现。
package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"Printf/backend_template/biz/handler/backup"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
)

// Backup 执行一次备份，返回进程退出码。
func Backup(keep int, uploadOSS bool) int {
	// 只需要配置：备份走 pg_dump 子进程，不用连接池。
	// 走 globals.Init() 的话会白建一整套运行时资源（缓存、存储、MQ、定时任务），
	// 而这条命令是每天在 cron 里跑的。
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "读取配置失败: %v\n", err)
		return 1
	}
	globals.Adopt(&globals.Resources{Cfg: cfg})

	opts := backup.Options{Reason: "manual", UploadOSS: uploadOSS}
	it, err := backup.Create(context.Background(), opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "备份失败: %v\n", err)
		return 1
	}
	fmt.Printf("备份完成: %s (%.1f MB)\n", filepath.Join(backup.Dir(), it.Name),
		float64(it.Size)/(1<<20))
	if it.OSSURL != "" {
		fmt.Printf("已上传对象存储: %s\n", it.OSSURL)
	}

	if keep > 0 {
		if removed := pruneBackups(backup.Dir(), keep); len(removed) > 0 {
			fmt.Printf("已清理 %d 份旧备份: %s\n", len(removed), strings.Join(removed, ", "))
		}
	}
	fmt.Println("提醒：数据库备份只是一半。上传文件与配置文件（含密钥）在数据目录 " +
		cfg.DataDir + "，要一起备走，并至少放一份到另一台机器上。")
	return 0
}

// pruneBackups 只保留最近 keep 份数据库备份。
//
// 文件名形如 db-20260908-033000-1.9.0-manual.sql.gz，时间戳定长零填充，
// 字典序即时间序 —— 不看 mtime（拷贝/同步会把它改掉，文件名不会）。
// 只删 manual 与 pre-upgrade 这两种我们自己产出的文件名，
// 别人往这个目录里放的东西一概不碰。
func pruneBackups(dir string, keep int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && backup.ValidName(e.Name()) {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	if len(files) <= keep {
		return nil
	}
	var removed []string
	for _, name := range files[:len(files)-keep] {
		if err := os.Remove(filepath.Join(dir, name)); err == nil {
			removed = append(removed, name)
			// 上传记录跟着走，留下孤儿 .oss 文件会让后台列表出现幽灵条目
			_ = os.Remove(filepath.Join(dir, name+".oss"))
		}
	}
	return removed
}
