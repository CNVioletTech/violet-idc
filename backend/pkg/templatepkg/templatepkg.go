// Package templatepkg 模板包的解析、校验与安全解压。
//
// 模板包是一个 zip，根部（或单层目录内）须含 template.json 清单：
//
//	{
//	  "key": "tech-blue", "scope": "home", "name": "科技蓝",
//	  "version": "1.0.0", "author": "…", "description": "…",
//	  "entry": "index.html", "preview": "preview.png",
//	  "config": [ {"key":"primary","label":"主色","type":"color","default":"#1657e0"} ]
//	}
//
// ⚠️ 安全边界（改这里前务必读完）
//
// 模板包里是会被浏览器执行的 HTML/JS，启用后直接对公众提供。也就是说，**能上传模板
// 就等于能在站点上执行任意脚本**（窃取访客 Cookie、挂马、篡改支付引导都做得到）。
// 这是该功能的固有属性（WordPress 主题同理），无法靠代码消除，只能收敛：
//
//  1. 上传入口必须限管理员，并按高危操作留痕；
//  2. 解压严防 zip-slip：任何条目的最终路径必须仍在目标目录内，否则可覆盖
//     系统任意文件（如二进制、定时任务）导致直接 RCE；
//  3. 拒绝符号链接条目：否则可指向 /etc/passwd 之类实现越权读取；
//  4. 白名单文件类型：只放行前端静态资源，杜绝 .php/.jsp/.sh/.so 等可被
//     其它组件执行的类型；
//  5. 限制解压总大小与条目数：防 zip 炸弹把磁盘写满。
//
// 这些校验**在写盘之前**完成，任一条不通过则整包拒绝，不做"部分解压"。
package templatepkg

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bytedance/sonic"
)

// Manifest 模板包清单
type Manifest struct {
	Key         string        `json:"key"`
	Scope       string        `json:"scope"`
	Name        string        `json:"name"`
	Version     string        `json:"version"`
	Author      string        `json:"author"`
	Description string        `json:"description"`
	Entry       string        `json:"entry"`
	Preview     string        `json:"preview"`
	Config      []ConfigField `json:"config"`
}

// ConfigField 模板可配置项（后台据此渲染表单）
type ConfigField struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Type    string `json:"type"` // text/color/number/bool/select/image
	Default string `json:"default"`
	Help    string `json:"help"`
}

const (
	manifestName = "template.json"
	maxEntries   = 2000
)

// ValidScopes 允许的页面域
var ValidScopes = map[string]bool{
	"home": true, "user": true, "admin": true, "cart": true,
	// shop：独立商店（商品浏览/购买/订单），模板包自带完整前端，
	// 入口 GET /shop 重定向到启用模板的 entry_file
	"shop": true,
}

// EffectiveScopes 当前版本真有页面去读「启用中的模板」的页面域。
//
// home/user/admin/cart 还在 ValidScopes 里（已有的行、内置定义不受影响），但官网首页、
// 控制台都不读它们的模板：传上去、点了启用，页面一点不变（有客户就这么白忙过）。
// 所以新上传只收 shop，后台把其余几个标成「暂未开放」。
var EffectiveScopes = map[string]bool{"shop": true}

// allowedExt 允许落盘的文件扩展名（小写）。
// 只放行浏览器直接消费的静态资源；任何可能被服务端/其它中间件执行的类型一律拒绝。
var allowedExt = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".js": true, ".mjs": true,
	".json": true, ".map": true, ".txt": true, ".md": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true,
	".webp": true, ".ico": true, ".avif": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	".mp4": true, ".webm": true,
}

var (
	ErrNoManifest     = errors.New("模板包缺少 template.json 清单")
	ErrBadManifest    = errors.New("template.json 解析失败")
	ErrInvalidScope   = errors.New("模板 scope 非法（仅支持 home/user/admin/cart）")
	ErrMissingKey     = errors.New("模板 key/name 不能为空")
	ErrTooLarge       = errors.New("模板包解压后超过大小上限")
	ErrTooManyEntries = errors.New("模板包条目过多")
	ErrUnsafePath     = errors.New("模板包内含非法路径（疑似目录穿越）")
	ErrUnsafeType     = errors.New("模板包内含不允许的文件类型")
	ErrSymlink        = errors.New("模板包内含符号链接")
	ErrInvalidKey     = errors.New("模板 key 非法（仅允许字母/数字/下划线/连字符，最长 64）")
	ErrInvalidFileRef = errors.New("模板 entry/preview 非法（仅允许单个文件名，不得含路径分隔符）")
)

// keyRe 模板 key 会被直接拼进落盘目录（<root>/<scope>/<key>）与对外 URL，
// 必须限制成纯标识符字符集，杜绝 ".."、"/" 之类的目录穿越。
var keyRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

// fileRefRe entry/preview 是模板目录内的单个文件名，允许扩展名点号，
// 但不接受任何路径分隔符或上跳。
var fileRefRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

// validFileRef 校验 entry/preview 这类文件名引用。
func validFileRef(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	if strings.ContainsAny(v, `/\`) || strings.Contains(v, "..") {
		return false
	}
	return fileRefRe.MatchString(v)
}

// safeJoin 把 zip 条目名安全地拼到目标目录下。
// 返回错误即代表该条目试图逃逸出 dest（zip-slip）。
func safeJoin(dest, name string) (string, error) {
	raw := strings.ReplaceAll(name, "\\", "/")

	// 先做"显式拒绝"，再做归一化。
	//
	// 顺序很关键：path.Clean 会把 "../../etc/x" 悄悄压成 "etc/x"，结果虽然仍落在
	// dest 内（不构成穿越），但攻击路径被**静默改写**成了另一个合法路径——既掩盖了
	// 恶意意图，也让排查时看不出问题。合法模板包不可能需要 ".." 或绝对路径，
	// 因此这里一律拒绝、让它响亮地失败。
	if strings.HasPrefix(raw, "/") {
		return "", ErrUnsafePath
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", ErrUnsafePath
		}
	}
	// Windows 盘符形式（C:\evil）在类 Unix 下不会被 filepath 识别为绝对路径，单独挡掉
	if len(raw) >= 2 && raw[1] == ':' {
		return "", ErrUnsafePath
	}

	clean := path.Clean("/" + raw)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "" || clean == "." {
		return "", ErrUnsafePath
	}
	target := filepath.Join(dest, filepath.FromSlash(clean))

	// 最终判据：目标必须严格位于 dest 之内。
	// 用 filepath.Rel 而非字符串前缀比较——后者会被 /a/bc 冒充 /a/b 骗过。
	rel, err := filepath.Rel(dest, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", ErrUnsafePath
	}
	return target, nil
}

// stripRoot 去掉模板包常见的单层根目录（如 tech-blue/index.html → index.html）。
// 打包时习惯把内容放在一个文件夹里，这里做一次归一化，避免多一层路径。
func stripRoot(names []string) string {
	root := ""
	for _, n := range names {
		n = strings.TrimPrefix(strings.ReplaceAll(n, "\\", "/"), "./")
		if n == "" || strings.HasPrefix(n, "__MACOSX/") {
			continue
		}
		idx := strings.Index(n, "/")
		if idx <= 0 {
			return "" // 根部就有文件，说明没有统一的外层目录
		}
		cur := n[:idx]
		if root == "" {
			root = cur
		} else if root != cur {
			return ""
		}
	}
	return root
}

// Inspect 只读校验：解析清单并检查所有条目是否合规，不写盘。
func Inspect(zr *zip.Reader, maxSize int64) (*Manifest, string, error) {
	if len(zr.File) > maxEntries {
		return nil, "", ErrTooManyEntries
	}
	names := make([]string, 0, len(zr.File))
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	root := stripRoot(names)

	var (
		mf    *Manifest
		total int64
	)
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, "/.DS_Store") {
			continue
		}
		rel := name
		if root != "" {
			rel = strings.TrimPrefix(name, root+"/")
			if rel == name { // 不在统一根目录下
				continue
			}
		}
		if rel == "" || strings.HasSuffix(rel, "/") {
			continue // 目录条目
		}

		// 符号链接：zip 用文件模式位标记，必须拒绝
		if f.Mode()&os.ModeSymlink != 0 {
			return nil, "", ErrSymlink
		}
		// 路径安全（用临时基准目录做判定，不实际写盘）
		if _, err := safeJoin(string(os.PathSeparator)+"tpl", rel); err != nil {
			return nil, "", fmt.Errorf("%w: %s", ErrUnsafePath, f.Name)
		}
		// 类型白名单
		ext := strings.ToLower(filepath.Ext(rel))
		if !allowedExt[ext] {
			return nil, "", fmt.Errorf("%w: %s", ErrUnsafeType, rel)
		}
		// 累计解压后大小（用声明值预检，实际写入时仍会二次限流）
		total += int64(f.UncompressedSize64) //nolint:gosec
		if total > maxSize {
			return nil, "", ErrTooLarge
		}

		if rel == manifestName {
			rc, err := f.Open()
			if err != nil {
				return nil, "", ErrBadManifest
			}
			data, err := io.ReadAll(io.LimitReader(rc, 1<<20))
			rc.Close()
			if err != nil {
				return nil, "", ErrBadManifest
			}
			var m Manifest
			if err := sonic.Unmarshal(data, &m); err != nil {
				return nil, "", ErrBadManifest
			}
			mf = &m
		}
	}

	if mf == nil {
		return nil, "", ErrNoManifest
	}
	if strings.TrimSpace(mf.Key) == "" || strings.TrimSpace(mf.Name) == "" {
		return nil, "", ErrMissingKey
	}
	// key 决定落盘目录与对外路径，必须是纯标识符
	if !keyRe.MatchString(mf.Key) {
		return nil, "", ErrInvalidKey
	}
	if !ValidScopes[mf.Scope] {
		return nil, "", ErrInvalidScope
	}
	if mf.Entry == "" {
		mf.Entry = "index.html"
	}
	// entry/preview 会被拼进 URL 与磁盘路径，只允许模板目录内的单个文件名
	if !validFileRef(mf.Entry) {
		return nil, "", ErrInvalidFileRef
	}
	if mf.Preview != "" && !validFileRef(mf.Preview) {
		return nil, "", ErrInvalidFileRef
	}
	if mf.Version == "" {
		mf.Version = "1.0.0"
	}
	return mf, root, nil
}

// Extract 校验通过后把内容解压到 dest。
// 调用方须先执行 Inspect；这里仍重复做路径与类型判定（纵深防御：
// 即便将来有人改动调用顺序，写盘这一层也不会被绕过）。
func Extract(zr *zip.Reader, dest, root string, maxSize int64) error {
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return fmt.Errorf("创建模板目录失败: %w", err)
	}
	var written int64
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "__MACOSX/") || strings.HasSuffix(name, "/.DS_Store") {
			continue
		}
		rel := name
		if root != "" {
			rel = strings.TrimPrefix(name, root+"/")
			if rel == name {
				continue
			}
		}
		if rel == "" || strings.HasSuffix(rel, "/") {
			continue
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return ErrSymlink
		}
		if !allowedExt[strings.ToLower(filepath.Ext(rel))] {
			return fmt.Errorf("%w: %s", ErrUnsafeType, rel)
		}
		target, err := safeJoin(dest, rel)
		if err != nil {
			return fmt.Errorf("%w: %s", ErrUnsafePath, f.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return fmt.Errorf("创建目录失败: %w", err)
		}

		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("读取条目失败 %s: %w", rel, err)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
		if err != nil {
			rc.Close()
			return fmt.Errorf("写入文件失败 %s: %w", rel, err)
		}
		// 按剩余额度限流拷贝：即使 zip 头里的 UncompressedSize 撒谎，
		// 也不会把磁盘写爆（zip 炸弹的典型手法就是伪造该字段）。
		remain := maxSize - written
		n, cErr := io.Copy(out, io.LimitReader(rc, remain+1))
		out.Close()
		rc.Close()
		if cErr != nil {
			return fmt.Errorf("写入文件失败 %s: %w", rel, cErr)
		}
		written += n
		if written > maxSize {
			return ErrTooLarge
		}
	}
	return nil
}
