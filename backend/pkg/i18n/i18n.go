// Package i18n 语言解析与请求外的文案渲染。
//
// 两个用途，分别对应两种场景：
//
//  1. 语言解析（Normalize / FromAcceptLanguage）：HTTP 中间件用它决定这次请求说哪种语言。
//  2. 文案渲染（T）：通知、邮件、短信这些是**异步**产生的，没有请求上下文，
//     hertz-i18n 那套基于 ctx 的 API 用不了。语言来自租户的偏好设置。
//
// 两者读的是同一份文案，不会出现「接口回英文、邮件发中文」。
//
// 文案随二进制走：locales/*.json 由 go:embed 编进来，部署时不需要任何外部文件。
// 这不是为了省事——文案目录读不到时 T() 按设计回落成 key 本身，于是站内信、
// 邮件、短信的正文全部变成 "notice.order.paid.subject" 这种裸串发给客户，
// 而调用方一无所察。放在磁盘上，这件事就取决于「解压时有没有带上那个目录」
// 和「进程的工作目录是不是预期的那个」，两个都不该由运气决定。
//
// APP_I18N_ROOT_PATH 仍然可以指向磁盘目录，用于现场临时改文案（改完调 Reload）；
// 指了但读不到的语言会退回内嵌那份，并打一条 Warn。
package i18n

import (
	"context"
	"embed"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Default 默认语言。文案缺失时回落到它，它再缺失就返回 key 本身——
// 宁可露出一个 key，也不要给用户一片空白。
const Default = "zh"

// supported 支持的语言。加新语言要同时加 pkg/i18n/locales/<lang>.json。
var supported = map[string]bool{"zh": true, "en": true}

// Normalize 规整语言标记：zh-CN / zh_TW / ZH → zh；en-US → en。
// 不支持的语言返回空串，由调用方决定回落策略。
func Normalize(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if l == "" {
		return ""
	}
	// 取主语言子标签：zh-Hans-CN → zh
	if i := strings.IndexAny(l, "-_"); i > 0 {
		l = l[:i]
	}
	if supported[l] {
		return l
	}
	return ""
}

// FromAcceptLanguage 解析 Accept-Language 头，返回第一个支持的语言。
//
// 按 q 值排序是标准做法，但实际客户端几乎都是按优先级顺序排列的，
// 这里按出现顺序取第一个命中——简单且与实际行为一致。
func FromAcceptLanguage(header string) string {
	for _, part := range strings.Split(header, ",") {
		// "zh-CN;q=0.9" → "zh-CN"
		if i := strings.IndexByte(part, ';'); i >= 0 {
			part = part[:i]
		}
		if lang := Normalize(part); lang != "" {
			return lang
		}
	}
	return ""
}

// ---------- 文案 ----------

//go:embed locales/*.json
var embedded embed.FS

// EmbedRoot 内嵌文案在 embed.FS 里的目录名。
const EmbedRoot = "locales"

var (
	bundleOnce sync.Once
	bundleMu   sync.RWMutex
	bundles    = map[string]map[string]string{}
	// rootPath 磁盘上的文案目录。空 = 只用内嵌那份（默认）。
	rootPath = ""
)

// SetRootPath 指定磁盘上的文案目录，须在首次 T 之前调用。
// 传空串 = 保持当前设置（沿用内嵌文案）。
//
// 加锁不是形式：load() 在 bundleOnce 里读 rootPath，而 T 可以被任意请求协程
// 并发触发。启动阶段"设置目录"和"第一个请求进来"这两件事是真会撞上的，
// 撞上就是一次对 string 的并发读写 —— race detector 直接报，运行时可能读到
// 半个指针。用同一把锁把 rootPath 和 bundles 一起护住。
func SetRootPath(p string) {
	if p == "" {
		return
	}
	bundleMu.Lock()
	rootPath = p
	bundleMu.Unlock()
}

func load() {
	bundleMu.Lock()
	defer bundleMu.Unlock()
	for lang := range supported {
		raw, err := readLocale(rootPath, lang)
		if err != nil {
			hlog.Warnf("[I18N] 读取文案失败 %s: %v", lang, err)
			continue
		}
		m := map[string]string{}
		if err := sonic.Unmarshal(raw, &m); err != nil {
			hlog.Warnf("[I18N] 解析文案失败 %s: %v", lang, err)
			continue
		}
		bundles[lang] = m
	}
}

// readLocale 读一种语言的文案：配了磁盘目录就优先读它，读不到退回内嵌。
//
// 退回而不是报错，是因为"磁盘上那份没了"与"这套部署根本不该有磁盘文案"
// 在这里区分不出来（升级到内嵌版之后，老部署的配置里仍留着旧路径）。
// 退回时打一条 Warn 说明用的是内嵌那份，比让全站文案变成裸 key 强。
func readLocale(dir, lang string) ([]byte, error) {
	if dir != "" {
		raw, err := os.ReadFile(filepath.Join(dir, lang+".json"))
		if err == nil {
			return raw, nil
		}
		hlog.Warnf("[I18N] %s 读取 %s.json 失败(%v)，改用内嵌文案", dir, lang, err)
	}
	return embedded.ReadFile(EmbedRoot + "/" + lang + ".json")
}

// BundleSource 给 hertz-contrib/i18n 的 Bundle 用：返回它该拼路径的根目录，
// 以及按该根目录读文件的函数（内嵌时读 embed.FS）。
//
// 中间件那套 Bundle 自己维护一份缓存，和上面的 bundles 是两条独立路径，
// 但必须读到同一份文件——否则会出现"接口回英文、邮件发中文"，
// 而这正是本包开头那段注释要避免的事。
func BundleSource() (root string, loader func(path string) ([]byte, error)) {
	bundleMu.RLock()
	dir := rootPath
	bundleMu.RUnlock()
	if dir != "" {
		if _, err := os.Stat(filepath.Join(dir, Default+".json")); err == nil {
			return dir, os.ReadFile
		}
	}
	return EmbedRoot, embedded.ReadFile
}

// Preload 立即加载文案并返回加载失败的语言列表。
//
// 存在的意义是让"文案没加载上"在**启动时**就暴露：T() 的设计是找不到 key 就
// 回落成 key 本身（对单条缺失的文案这是对的），但目录整个读不到时，这个回落
// 会把所有通知正文变成裸 key 发给客户，而调用方无从察觉。启动时调一次它，
// 返回非空就该按 ERROR 处理。返回 nil 表示每种语言都至少加载到了一条文案。
func Preload() []string {
	bundleOnce.Do(load)
	bundleMu.RLock()
	defer bundleMu.RUnlock()
	var missing []string
	for lang := range supported {
		if len(bundles[lang]) == 0 {
			missing = append(missing, lang)
		}
	}
	sort.Strings(missing)
	return missing
}

// T 渲染一条文案。
//
// vars 用 {name} 占位替换。找不到 key 时按「请求语言 → 默认语言 → key 本身」回落：
// 露出一个 key 至少能看出是哪条文案没配，返回空串则是用户面前的一片空白。
func T(lang, key string, vars map[string]string) string {
	bundleOnce.Do(load)
	l := Normalize(lang)
	if l == "" {
		l = Default
	}

	bundleMu.RLock()
	text, ok := bundles[l][key]
	if !ok {
		text, ok = bundles[Default][key]
	}
	bundleMu.RUnlock()
	if !ok {
		return key
	}
	for k, v := range vars {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// Reload 重新加载文案（在磁盘目录上改了 json 之后不用重启）。
func Reload() {
	bundleOnce.Do(func() {})
	load()
}

// ---------- 请求上下文 ----------

type ctxKey struct{}

// WithLang 把本次请求的语言放进 context，供下游非 HTTP 层读取
// （建租户、写通知这些地方拿不到 RequestContext）。
func WithLang(ctx context.Context, lang string) context.Context {
	l := Normalize(lang)
	if l == "" {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, l)
}

// FromContext 取出请求语言；没有则返回空串。
func FromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(ctxKey{}).(string); ok {
		return v
	}
	return ""
}

// Supported 返回支持的语言列表（顺序固定，便于前端稳定渲染）。
func Supported() []string {
	return []string{"zh", "en"}
}
