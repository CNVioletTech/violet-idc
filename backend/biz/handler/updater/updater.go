// Package updater 管理端在线更新接口。
package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"Printf/backend_template/biz/handler/backup"
	"Printf/backend_template/biz/handler/pluginmarket"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/licensecore"
	"Printf/backend_template/pkg/selfupdate"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 升级是全局互斥的：两个管理员同时点「立即升级」会同时往同一个二进制上写，
// 结果是一个谁也说不清的中间状态。宁可第二个人看到"正在升级中"。
var (
	mu         sync.Mutex
	running    bool
	downloader *selfupdate.Downloader
	lastResult updateResult
)

// updateResult 最近一次升级的结果。
//
// **写在后台 goroutine 里、读在 HTTP handler 里**，所以每一处访问都必须持 mu。
// 原先 running/downloader 有锁保护而 lastResult 没有：升级过程中前端正好轮询
// /progress 或 /check，就是一次货真价实的数据竞争（string 头是两个字，
// 能读到长度和指针不匹配的撕裂值 → 越界读）。竞态窗口只有几毫秒，
// 但升级恰恰是所有人都在盯着页面刷新的时候。
type updateResult struct {
	At      string `json:"at"`
	Version string `json:"version"`
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	Backup  string `json:"backup"`
}

// snapshotResult 取一份 lastResult 的副本供响应序列化（结构体全是值字段，拷贝即安全）。
func snapshotResult() updateResult {
	mu.Lock()
	r := lastResult
	mu.Unlock()
	// 备份路径只在本进程内存里。升级成功后进程会重启（AutoRestart），新进程
	// 不知道有备份，回滚按钮就没了——而回滚恰恰是升级之后才需要的。
	// 内存里没有就到二进制旁边找最新的 .bak-*（Apply 就是这样命名的）。
	if r.Backup == "" {
		if b := latestBackup(); b != "" {
			r.Backup = b
			if r.At == "" {
				// 本进程还没升级过但磁盘上有备份 = 上次升级成功并已重启到新版本
				r.OK = true
				r.Version = version()
				r.Message = "已升级到当前版本，可回滚到备份"
			}
		}
	}
	return r
}

// selfPath / doRollback 当前程序路径与回滚执行函数（测试替换用）。
var (
	selfPath   = os.Executable
	doRollback = selfupdate.Rollback
)

// latestBackup 返回当前二进制旁最新的备份文件路径，没有则返回空串。
// 备份名带 20060102-150405 时间戳，按名字排序即按时间排序。
func latestBackup() string {
	self, err := selfPath()
	if err != nil {
		return ""
	}
	matches, err := filepath.Glob(self + ".bak-*")
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return matches[len(matches)-1]
}

func checker() *selfupdate.Checker {
	cfg := globals.Cfg
	if cfg == nil {
		return nil
	}
	// 更新服务器和授权服务器是同一台（同一个仓库的两组接口）
	// 通道以后台设置为准（config 表），没设过才用配置文件的
	ck := selfupdate.NewChecker(cfg.License.ServerURL, cfg.License.Product,
		currentChannel(context.Background()), version())
	ck.LocalDev = isLocalDev()
	withEdition(ck)
	return ck
}

// withEdition 带上版本值与授权信息（接口约定 3.2）：统一报 oss；域名、机器码、授权码有就带。
// 2.6.3.0 起查更新必须带有效授权（免费的社区授权码就行）。没激活的站点也照常发请求（不带授权码），
// 好让服务端回领取链接；证书过期、被吊销了也照样带授权码，由服务端说为什么不给。
func withEdition(ck *selfupdate.Checker) {
	ck.Edition = edition.Name()
	ck.MachineID = license.MachineID()
	if m := license.Global(); m != nil {
		ck.Domain = m.Domain()
		ck.LicenseID = m.UpdateLicenseID()
		return
	}
	if globals.Cfg != nil {
		ck.Domain = licensecore.NormalizeHost(globals.Cfg.License.Domain)
	}
}

// rejectText 更新服务器没给说明时，各个错误码的默认说法（接口约定 3.2 错误码总表）。
var rejectText = map[string]string{
	selfupdate.CodeLicenseRequired: "在线更新需要授权码，免费的社区授权码就行。这不是故障：领一个授权码并激活后就能在线更新",
	selfupdate.CodeServiceExpired:  "售后服务已到期：不能在线更新、不能新买插件，网站和已买插件照常用。续费后自动恢复",
	selfupdate.CodeLicenseInvalid:  "授权码无效，在线更新不可用",
	selfupdate.CodeLicenseRevoked:  "授权已被停用，在线更新不可用",
	selfupdate.CodeLicenseExpired:  "授权已到期，在线更新不可用",
	selfupdate.CodeDomainMismatch:  "授权绑定的域名与本站域名不符，在线更新不可用",
	selfupdate.CodeMachineMismatch: "授权绑定的机器与当前服务器不符，在线更新不可用",
}

// notActivated 是不是「还没激活授权码」。老通道的 community_license_required 是同一个意思
// （授权服务器没升级完时可能还回它），一并当 license_required 处理。
func notActivated(c string) bool {
	return c == selfupdate.CodeLicenseRequired || c == selfupdate.CodeCommunityLicenseRequired
}

// checkErrorBody 更新服务器明确拒绝时给前端的结构（按 code 分支显示；链接直接用服务端给的，不要写死）。
//
// 没激活、授权无效、域名不符、售后服务到期都是正常的业务状态，不是故障，所以给结构化结果而不是报错。
// 链接只认 http / https；service 只用来显示。
func checkErrorBody(ce *selfupdate.CheckError, lang string) map[string]any {
	// 领取链接顺手记下，授权页的「去领授权码」按钮用同一个
	license.RememberClaimURL(ce.ClaimURL)
	c := ce.Code
	if notActivated(c) {
		c = selfupdate.CodeLicenseRequired
	}
	msg := strings.TrimSpace(ce.Message)
	if msg == "" {
		msg = rejectText[c]
	}
	return map[string]any{
		"code": c, "message": msg,
		"claim_url":       license.SafeLink(ce.ClaimURL),
		"licensed_domain": ce.LicensedDomain,
		"not_activated":   notActivated(ce.Code),
		"renew_url":       license.SafeLink(ce.RenewURL),
		// 档位名按看的人的语言挑（tier_names 里两种都有，接口约定 11.2）
		"service": license.ParseService(ce.Service).ForLang(lang),
	}
}

// editionFields 每个检查结果都带的版本信息（edition 固定 oss，包名 smart-<版本>）。
func editionFields(out map[string]any) map[string]any {
	out["edition"] = edition.Name()
	out["edition_label"] = edition.Label()
	out["version_label"] = edition.VersionLabel(version())
	out["package"] = edition.PackageName(version())
	return out
}

// isLocalDev 只认显式的 APP_PROJECT_ENV=local。
//
// 唯一用途是决定"构建里没注入发布公钥时"怎么办：local 打个 Warn 放行
// （开发机上没有发布私钥），其它任何环境（包括 Env 为空这种配错的情况）
// 一律拒绝升级。判断写成白名单而不是黑名单，配错时落到严格的那一边。
func isLocalDev() bool {
	return globals.Cfg != nil && globals.Cfg.Project.Env == "local"
}

func version() string {
	if globals.Cfg != nil && globals.Cfg.Project.Version != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}

// Check GET /v1/admin/update/check
func Check(ctx context.Context, c *app.RequestContext) {
	ck := checker()
	if ck == nil || ck.ServerURL == "" {
		utils.Ok(ctx, c, code.Success, editionFields(map[string]any{
			"enabled": false, "version": version(),
			"message": "未配置更新服务器地址（APP_LICENSE_SERVER_URL）",
		}))
		return
	}
	info, err := ck.Check(ctx)
	if err != nil {
		var ce *selfupdate.CheckError
		if errors.As(err, &ce) && ce.Code != "" {
			// 没激活 / 授权无效 / 域名不符 / 售后服务到期 都是正常的业务状态，不是故障，给结构化结果
			utils.Ok(ctx, c, code.Success, editionFields(map[string]any{
				"enabled": true, "version": version(), "channel": ck.Channel,
				"info": nil, "latest": nil, "error": checkErrorBody(ce, utils.RequestLang(ctx, c)),
				"running": isRunning(), "last": snapshotResult(),
			}))
			return
		}
		utils.BadRequest(ctx, c, err)
		return
	}
	// latest：该通道最新一条发布，**不管有没有更新**。已是最新时页面也要能看到
	// 当前这个版本的更新日志——"我装的这版改了什么"是升级完最常问的问题。
	latest := info
	if !info.HasUpdate {
		latest = latestRelease(ctx, ck)
	}
	setBadge(info, latest)
	utils.Ok(ctx, c, code.Success, editionFields(map[string]any{
		"enabled": true, "version": version(), "channel": ck.Channel,
		"info": info, "latest": latest, "running": isRunning(), "last": snapshotResult(),
	}))
}

// latestRelease 以 0.0.0 的身份去问一次更新服务器，拿到通道里最新的发布记录。
// 失败返回 nil（只是没有日志可看，不影响主流程）。
func latestRelease(ctx context.Context, ck *selfupdate.Checker) *selfupdate.Info {
	probe := selfupdate.NewChecker(ck.ServerURL, ck.Product, ck.Channel, "0.0.0")
	probe.LocalDev = ck.LocalDev
	probe.Edition, probe.Domain, probe.MachineID, probe.LicenseID = ck.Edition, ck.Domain, ck.MachineID, ck.LicenseID
	info, err := probe.Check(ctx)
	if err != nil || !info.HasUpdate {
		return nil
	}
	// blocked/min_version 是相对 0.0.0 算的，对"看日志"没有意义，清掉免得前端误显示
	info.Blocked = false
	return info
}

// ---- 菜单角标 ----
//
// 布局每隔一段时间问一次"有没有新版本/有没有要升级才能用的插件"，用来在
// 菜单上打角标。每个管理员会话都在问，所以结果在进程内缓存，不能每次都
// 打到更新服务器上；Check（用户点"检查更新"）的结果也回填进来。

const badgeTTL = 15 * time.Minute

// keepBackups 升级后保留的旧程序份数。
// 不能是 1：回滚用掉最近那一份之后，"升级→回滚→再升"这个来回就没有退路了。
const keepBackups = 2

type badgeInfo struct {
	ProductUpdate bool   `json:"product_update"`
	LatestVersion string `json:"latest_version"`
	PluginUpdates int    `json:"plugin_updates"`
	Version       string `json:"version"`
	CheckedAt     string `json:"checked_at"`
	checkedAt     time.Time
}

var (
	badgeMu    sync.Mutex
	badgeCache badgeInfo
)

func setBadge(info, latest *selfupdate.Info) {
	badgeMu.Lock()
	defer badgeMu.Unlock()
	badgeCache.ProductUpdate = info != nil && info.HasUpdate && !info.Blocked
	badgeCache.LatestVersion = ""
	if latest != nil {
		badgeCache.LatestVersion = latest.Version
	}
	badgeCache.Version = version()
	badgeCache.checkedAt = time.Now()
	badgeCache.CheckedAt = badgeCache.checkedAt.Format("2006-01-02 15:04:05")
}

// Badge GET /v1/admin/update/badge 菜单角标用的轻量检查（15 分钟缓存）。
// 更新服务器不可达时返回全零而不是报错——角标不该让布局出现错误提示。
func Badge(ctx context.Context, c *app.RequestContext) {
	badgeMu.Lock()
	cached := badgeCache
	fresh := time.Since(badgeCache.checkedAt) < badgeTTL
	badgeMu.Unlock()
	if fresh {
		utils.Ok(ctx, c, code.Success, cached)
		return
	}
	ck := checker()
	if ck == nil || ck.ServerURL == "" || version() == "dev" {
		utils.Ok(ctx, c, code.Success, badgeInfo{Version: version()})
		return
	}
	info, err := ck.Check(ctx)
	if err != nil {
		var ce *selfupdate.CheckError
		isReject := errors.As(err, &ce)
		if isReject {
			// 领取链接顺手记下（同 checkErrorBody）：没激活时回连不连服务器，后台每页都拉的角标是最早问到它的地方，
			// 不记的话授权页要等管理员去在线更新页点一次「检查更新」才有「去领授权码」，重启后又没了（复查 smart-3）
			license.RememberClaimURL(ce.ClaimURL)
		}
		if !(isReject && (notActivated(ce.Code) || ce.Code == selfupdate.CodeServiceExpired)) {
			// 没激活授权码、售后服务到期都不是故障，不刷日志
			hlog.CtxWarnf(ctx, "[UPDATE] 角标检查失败: %v", err)
		}
		setBadge(nil, nil)
	} else {
		latest := info
		if !info.HasUpdate {
			latest = latestRelease(ctx, ck)
		}
		setBadge(info, latest)
	}
	plugins := pluginmarket.UpgradeCount(ctx)
	badgeMu.Lock()
	badgeCache.PluginUpdates = plugins
	cached = badgeCache
	badgeMu.Unlock()
	utils.Ok(ctx, c, code.Success, cached)
}

// Progress GET /v1/admin/update/progress
func Progress(ctx context.Context, c *app.RequestContext) {
	mu.Lock()
	d := downloader
	mu.Unlock()
	p := selfupdate.Progress{}
	if d != nil {
		p = d.Progress()
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"running": isRunning(), "phase": currentPhase(), "progress": p, "last": snapshotResult(),
	})
}

// phase 升级当前阶段：backup（升级前备份）/ download（下载与替换）/ 空。
// 下载进度由 Downloader 提供，备份阶段它是全零，前端靠这个字段区分。
var phase string

func currentPhase() string {
	mu.Lock()
	defer mu.Unlock()
	return phase
}

func isRunning() bool {
	mu.Lock()
	defer mu.Unlock()
	return running
}

// Start POST /v1/admin/update/start 下载并替换二进制。
//
// **不自己 exec 新进程**。重启是部署方式的事：systemd / docker / supervisor 各有各的
// 拉起策略，程序自己 exec 一个新进程会绕过它们，出问题时没有任何东西负责
// 把服务拉回来。这里只把新二进制放到位；APP_UPDATE_AUTO_RESTART=true 时
// 额外做一件事——给自己发 SIGTERM 走优雅关闭，由外层拉起（见 scheduleRestart）。
func Start(ctx context.Context, c *app.RequestContext) {
	// 升级前备份：默认开。客户点一下就把库备了，出问题至少有得回。
	var opt struct {
		Backup    *bool `json:"backup"`
		UploadOSS bool  `json:"upload_oss"`
	}
	_ = c.BindJSON(&opt)
	doBackup := opt.Backup == nil || *opt.Backup

	mu.Lock()
	if running {
		mu.Unlock()
		utils.Ok(ctx, c, code.UpdateInProgress, nil)
		return
	}
	ck := checker()
	if ck == nil || ck.ServerURL == "" {
		mu.Unlock()
		utils.Ok(ctx, c, code.UpdateNotConfigured, nil)
		return
	}
	running = true
	phase = "backup"
	if !doBackup {
		phase = "download"
	}
	downloader = selfupdate.NewDownloader()
	downloader.LocalDev = isLocalDev()
	d := downloader
	mu.Unlock()

	// 后台跑：下载几百 MB 会远超 HTTP 超时，不能让请求挂着等。
	// 前端轮询 /progress 看进度。
	go func() {
		bg, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
		defer cancel()
		defer func() {
			mu.Lock()
			running = false
			phase = ""
			mu.Unlock()
		}()

		finish := func(ver string, err error, backup string) {
			res := updateResult{
				At:      time.Now().Format("2006-01-02 15:04:05"),
				Version: ver,
				Backup:  backup,
				OK:      err == nil,
			}
			if err != nil {
				res.Message = err.Error()
				hlog.Errorf("[UPDATE] 升级失败: %v", err)
			} else if globals.Cfg.Update.AutoRestart {
				res.Message = "升级完成，服务正在重启"
				hlog.Infof("[UPDATE] 已升级到 %s，备份 %s，即将重启", ver, backup)
			} else {
				res.Message = "升级完成，请重启服务生效"
				hlog.Infof("[UPDATE] 已升级到 %s，备份 %s，等待重启生效", ver, backup)
			}
			mu.Lock()
			lastResult = res
			mu.Unlock()
			if err == nil && backup != "" {
				scheduleRestart()
			}
		}

		info, err := ck.Check(bg)
		if err != nil {
			finish("", err, "")
			return
		}
		if !info.HasUpdate {
			finish("", nil, "")
			return
		}
		if info.Blocked {
			finish(info.Version, errBlocked(version(), info.MinVersion), "")
			return
		}
		if doBackup {
			// 备份失败就不升级：升级本身不会动数据库，但新版本启动时的迁移会，
			// 没有备份的迁移一旦出错就没有退路。
			if _, err := backup.Create(bg, backup.Options{Reason: "pre-upgrade", UploadOSS: opt.UploadOSS}); err != nil {
				finish(info.Version, fmt.Errorf("升级前备份失败，已放弃升级: %w", err), "")
				return
			}
			mu.Lock()
			phase = "download"
			mu.Unlock()
		}

		pkg, err := d.Download(bg, info, globals.Cfg.Update.WorkDir)
		if err != nil {
			finish(info.Version, err, "")
			return
		}
		// 装完就删包：几百 MB 留在磁盘上，升几次就把空间吃光了。
		defer os.Remove(pkg)

		self, err := os.Executable()
		if err != nil {
			finish(info.Version, err, "")
			return
		}
		backup, err := selfupdate.Apply(pkg, self)
		if err == nil {
			// 只留最近两份旧程序：一份用于本次回滚，一份是它的上一版。
			// 每份 130MB，不清理的话升十次就吃掉 1.3G ——
			// 单文件部署时这些文件就躺在程序目录里。
			if removed := selfupdate.PruneBackups(self, keepBackups); len(removed) > 0 {
				hlog.Infof("[UPDATE] 已清理 %d 个旧版本备份: %s", len(removed), strings.Join(removed, ", "))
			}
		}
		finish(info.Version, err, backup)
	}()

	utils.Ok(ctx, c, code.Success, map[string]any{"started": true})
}

// Rollback POST /v1/admin/update/rollback 回滚到升级前的版本。
func Rollback(ctx context.Context, c *app.RequestContext) {
	if isRunning() {
		utils.Ok(ctx, c, code.UpdateInProgress, nil)
		return
	}
	backup := snapshotResult().Backup
	if backup == "" {
		utils.Ok(ctx, c, code.UpdateNoBackup, nil)
		return
	}
	self, err := selfPath()
	if err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if detail := crossLineRollback(version(), backup); detail != "" {
		hlog.Warnf("[UPDATE] 拒绝在线回滚到 %s：%s", backup, detail)
		utils.ErrorDetail(ctx, c, code.UpdateRollbackCrossVersion, detail)
		return
	}
	if err := doRollback(backup, self); err != nil {
		// Docker 部署里镜像更新、又留不住这次回滚：说清楚要用安装包回滚，不要显示「已回滚」
		var newer *selfupdate.ImageNewerError
		if errors.As(err, &newer) {
			hlog.Warnf("[UPDATE] 拒绝在线回滚到 %s：%v", backup, err)
			utils.ErrorDetail(ctx, c, code.UpdateRollbackImageNewer, err.Error())
			return
		}
		utils.BadRequest(ctx, c, err)
		return
	}
	hlog.Warnf("[UPDATE] 已回滚到 %s，等待重启生效", backup)
	mu.Lock()
	lastResult.Backup = ""
	lastResult.Message = "已回滚，请重启服务生效"
	if globals.Cfg.Update.AutoRestart {
		lastResult.Message = "已回滚，服务正在重启"
	}
	mu.Unlock()
	utils.Ok(ctx, c, code.Success, nil)
	scheduleRestart()
}

// crossLineRollback 回滚到这份备份是不是跨版本（代码审查 upgrade-03）：按备份程序自己报的版本号判断，
// 和当前不是同一个版本线（代.功能，比如 2.6 回 2.5）就返回给站长看的原因，同一个版本线里的返回空串（照旧回滚）。
//
// 跨版本回滚不能一键完成：升级说明要求先停新版进程、按顺序跑回滚 SQL（lifecycle_rollback.sql 必须在旧版启动前跑），
// 再启动旧版。按钮这条路只换程序、马上自动重启，SQL 没机会跑，旧版一起来就照常执行新版留下的暂停 / 解除暂停 /
// 变配任务——付了钱的机器会在上游被停掉。读不出备份的版本号时也拒绝：拿不准的时候不能当成同一个版本。
func crossLineRollback(current, backup string) string {
	bv, err := selfupdate.BinaryVersion(backup)
	if err != nil {
		hlog.Warnf("[UPDATE] 读备份 %s 的版本号失败: %v", backup, err)
		return "读不出备份程序的版本号，无法确认和当前 " + current + " 是不是同一个版本线"
	}
	if selfupdate.SameLine(bv, current) {
		return ""
	}
	return fmt.Sprintf("备份程序是 %s，当前是 %s", bv, current)
}

// scheduleRestart 在 AutoRestart 开启时，稍后给自己发 SIGTERM。
//
// 延迟几秒是为了让当前这个 HTTP 响应先发出去、前端拿到"正在重启"再断连；
// SIGTERM 而不是 os.Exit：走 main 里的优雅关闭（停收新请求、等在途请求、
// 关连接池），跟运维手动 stop 完全一样的路径。退出码 0 —— docker 的
// restart: unless-stopped 对任何退出码都会拉起，systemd 需要 Restart=always。
func scheduleRestart() {
	if !globals.Cfg.Update.AutoRestart {
		return
	}
	go func() {
		time.Sleep(3 * time.Second)
		hlog.Warnf("[UPDATE] AutoRestart：向自身发送 SIGTERM，等待外层拉起新版本")
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			hlog.Errorf("[UPDATE] 发送 SIGTERM 失败: %v（请手动重启服务）", err)
		}
	}()
}
