// Package wasmplugin_service WASM 插件的安装（上传 / 从市场下载）、启停、删除、启动装载、检查更新。
//
// 数据在 wasm_plugins 表，文件在 <数据目录>/plugins/wasm/；运行态在 pkg/plugin 注册表
// （pkg/wasmplugin 适配器 + pkg/wasmhost 沙箱）。签名策略与主程序在线更新一致：
// 有内置发布公钥必须验过，没公钥只有 local 环境放行。
package wasmplugin_service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/selfupdate"
	"Printf/backend_template/pkg/wasmhost"
	"Printf/backend_template/pkg/wasmplugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// MaxWasmBytes 插件文件上限：Go 编的 wasm 三四 MB，Rust 几百 KB，32MB 已经很宽。
const MaxWasmBytes = 32 << 20

// Error 带业务码的错误。
type Error struct {
	Code int
	Err  error
}

func (e *Error) Error() string    { return e.Err.Error() }
func fail(c int, err error) error { return &Error{Code: c, Err: err} }

// CodeOf 取业务码与原话。
func CodeOf(err error, fallback int) (int, string) {
	var e *Error
	if errors.As(err, &e) {
		return e.Code, e.Err.Error()
	}
	if err == nil {
		return fallback, ""
	}
	return fallback, err.Error()
}

// LocalDev 本地开发环境：允许未签名的插件、允许宿主 http 访问内网。
func LocalDev() bool {
	if globals.Cfg == nil {
		return true
	}
	return strings.ToLower(globals.Cfg.Project.Env) == "local"
}

// Dir 插件文件目录。
func Dir() string {
	base := "data"
	if globals.Cfg != nil && globals.Cfg.DataDir != "" {
		base = globals.Cfg.DataDir
	}
	return filepath.Join(base, "plugins", "wasm")
}

func configOf(name string) map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(name)
}

// pgKV plugin_kv 表：key 已由宿主拼成 "<slug>:<键>"。
type pgKV struct{}

func (pgKV) Get(ctx context.Context, key string) (string, bool, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return "", false, errors.New("db unavailable")
	}
	var v string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT v FROM plugin_kv WHERE k = $1 AND (expires_at IS NULL OR expires_at > NOW())`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// MaxKVKeysPerPlugin 每个插件在 plugin_kv 里最多保留的键数。单键单值都有上限，
// 但键的数量没有的话插件能在一次调用里把库写满。
const MaxKVKeysPerPlugin = 1000

func (pgKV) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	if globals.DB == nil || globals.DB.Pool == nil {
		return errors.New("db unavailable")
	}
	var exp any
	if ttl > 0 {
		exp = time.Now().Add(ttl)
	}
	// 配额：新键才计数（已有键覆盖不占新额度）。键形如 "<slug>:<插件自己的键>"。
	if i := strings.IndexByte(key, ':'); i > 0 {
		var n int64
		if err := globals.DB.Pool.QueryRow(ctx,
			`SELECT count(*) FROM plugin_kv WHERE k LIKE $1 AND k <> $2 AND (expires_at IS NULL OR expires_at > NOW())`,
			escapeLike(key[:i+1])+"%", key).Scan(&n); err != nil {
			return err
		}
		if n >= MaxKVKeysPerPlugin {
			return fmt.Errorf("插件 kv 已达 %d 个键的上限", MaxKVKeysPerPlugin)
		}
	}
	_, err := globals.DB.Pool.Exec(ctx, `INSERT INTO plugin_kv (k, v, expires_at, updated_at) VALUES ($1, $2, $3, NOW())
		ON CONFLICT (k) DO UPDATE SET v = EXCLUDED.v, expires_at = EXCLUDED.expires_at, updated_at = NOW()`, key, value, exp)
	return err
}

// escapeLike 把 LIKE 模式里的通配符转义（slug 只含 [a-z0-9_]，下划线是 LIKE 的单字符通配）。
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// loaded 当前进程里每个 slug 对应的已编译模块。编译产物是数十 MB 量级，
// 删除/停用/覆盖安装时必须从运行时缓存里释放，否则反复上传即可把内存撑爆。
var (
	loadedMu sync.Mutex
	loaded   = map[string]*wasmhost.Module{}
)

// track 记下 slug 当前用的模块；被替换的旧模块（sha 不同）释放掉。
func track(ctx context.Context, slug string, mod *wasmhost.Module) {
	loadedMu.Lock()
	old := loaded[slug]
	loaded[slug] = mod
	loadedMu.Unlock()
	if old != nil && (mod == nil || old.SHA256 != mod.SHA256) && !inUse(old.SHA256) {
		wasmhost.Default().Release(ctx, old)
	}
}

// untrack 停用/删除：释放该 slug 的模块（同一份字节还被别的 slug 用着就不释放）。
func untrack(ctx context.Context, slug string) {
	loadedMu.Lock()
	old := loaded[slug]
	delete(loaded, slug)
	loadedMu.Unlock()
	if old != nil && !inUse(old.SHA256) {
		wasmhost.Default().Release(ctx, old)
	}
}

func inUse(sha string) bool {
	loadedMu.Lock()
	defer loadedMu.Unlock()
	for _, m := range loaded {
		if m != nil && m.SHA256 == sha {
			return true
		}
	}
	return false
}

// releaseIfUnused 预览/安装失败后的编译产物：不是任何已装插件在用的就释放。
func releaseIfUnused(ctx context.Context, mod *wasmhost.Module) {
	if mod != nil && !inUse(mod.SHA256) {
		wasmhost.Default().Release(ctx, mod)
	}
}

func hostEnv(slug string) func() *wasmhost.Env {
	return func() *wasmhost.Env {
		return &wasmhost.Env{Plugin: slug, KV: pgKV{}, AllowPrivate: LocalDev()}
	}
}

// Inspect 只编译 + 读清单，不落库（上传前预览、plugin-check 也用）。
//
// 读清单要执行 guest 代码，这一步发生在验签之前（签名原文里的版本号只能从清单里拿）。
// 沙箱本身就是信任边界：读清单时没有 kv、没有出网、10 秒超时；未通过验签的字节
// 绝不落盘、不注册，编译产物也随即释放（见 releaseIfUnused）。
func Inspect(ctx context.Context, wasm []byte) (*wasmhost.Module, *extplugin.Manifest, error) {
	if len(wasm) > MaxWasmBytes {
		return nil, nil, fail(code.WasmPluginTooLarge, fmt.Errorf("插件文件 %d 字节超过上限 %d", len(wasm), MaxWasmBytes))
	}
	mod, err := wasmhost.Default().Compile(ctx, wasm)
	if err != nil {
		return nil, nil, fail(code.WasmPluginInvalid, err)
	}
	mf, err := wasmplugin.ReadManifest(ctx, mod)
	if err != nil {
		releaseIfUnused(ctx, mod)
		return nil, nil, fail(code.WasmPluginInvalid, err)
	}
	if err := checkManifestLimits(mf); err != nil {
		releaseIfUnused(ctx, mod)
		return nil, nil, fail(code.WasmPluginInvalid, err)
	}
	return mod, mf, nil
}

// Preview 上传前预览：读完清单就释放编译产物（预览不是安装，不能在缓存里留东西）。
func Preview(ctx context.Context, wasm []byte) (*extplugin.Manifest, error) {
	mod, mf, err := Inspect(ctx, wasm)
	if err != nil {
		return nil, err
	}
	releaseIfUnused(ctx, mod)
	return mf, nil
}

// checkManifestLimits 清单字符串入库前限长（列宽 title 128 / version 32），
// 否则超长直接变成一段 PG 报错原文回到界面上。
func checkManifestLimits(mf *extplugin.Manifest) error {
	if n := len([]rune(mf.Title)); n > 128 {
		return fmt.Errorf("清单 title 超过 128 字（%d）", n)
	}
	if len(mf.Version) > 32 {
		return fmt.Errorf("清单 version 超过 32 字符")
	}
	if err := extplugin.ValidateHTTPURL(mf.Homepage); err != nil {
		return fmt.Errorf("清单 homepage 非法: %w", err)
	}
	return nil
}

func register(row *entity.WasmPlugin, mod *wasmhost.Module, mf *extplugin.Manifest) error {
	p, err := wasmplugin.New(mod, mf, configOf, hostEnv(mf.Name))
	if err != nil {
		return err
	}
	if !plugin.Replace(p) {
		return fmt.Errorf("插件标识 %q 已被内置插件占用", mf.Name)
	}
	track(context.Background(), mf.Name, mod)
	return nil
}

// Install 安装（同名已装则升级：换文件、换版本，保留启用状态与配置）。
// source: upload / market。signature 为空时按签名策略决定是否放行。
func Install(ctx context.Context, wasm []byte, signature, source string) (*entity.WasmPlugin, error) {
	mod, mf, err := Inspect(ctx, wasm)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(wasm)
	sha := hex.EncodeToString(sum[:])
	// 签名原文绑定 slug（PluginSigningMessage）：同一把发布私钥签过的别的插件包不能当这个插件装
	if err := selfupdate.VerifyPluginSignature(mf.Name, mf.Version, sha, signature, LocalDev(), false); err != nil {
		releaseIfUnused(ctx, mod)
		return nil, fail(code.WasmPluginUnsigned, fmt.Errorf("%v（插件包必须由发布方签名后才能安装；本地开发环境例外）", err))
	}
	if p, ok := plugin.Get(mf.Name); ok && !plugin.IsExternal(mf.Name) {
		releaseIfUnused(ctx, mod)
		return nil, fail(code.WasmPluginNameTaken, fmt.Errorf("插件标识 %q 是内置插件（%s），不能同名", mf.Name, p.Manifest().Title))
	}
	var extID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT id FROM external_plugins WHERE slug = $1`, mf.Name).Scan(&extID); err == nil {
		releaseIfUnused(ctx, mod)
		return nil, fail(code.WasmPluginNameTaken, fmt.Errorf("插件标识 %q 已被一个外部（HTTP）插件登记，请先删除它", mf.Name))
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fail(code.WasmPluginSaveFailed, err)
	}
	rel := filepath.Join("plugins", "wasm", fmt.Sprintf("%s-%s.wasm", mf.Name, sanitize(mf.Version)))
	abs := filepath.Join(dir, filepath.Base(rel))
	if err := os.WriteFile(abs, wasm, 0o640); err != nil {
		return nil, fail(code.WasmPluginSaveFailed, err)
	}
	raw, _ := sonic.Marshal(mf)
	row := &entity.WasmPlugin{Slug: mf.Name, Type: string(mf.Type), Title: mf.Title, Version: mf.Version, Path: rel,
		Sha256: sha, Signature: strings.TrimSpace(signature), Source: source, Enabled: true, Size: int64(len(wasm))}
	var oldPath, oldVersion string
	var enabled bool
	err = globals.DB.Pool.QueryRow(ctx, `SELECT path, enabled, version FROM wasm_plugins WHERE slug = $1`, mf.Name).Scan(&oldPath, &enabled, &oldVersion)
	switch {
	case err == nil:
		// 只升不降：被控/被冒充的市场不能推一个曾经真实发布过、含已修漏洞的旧版回来。
		// 手工上传同版本（本地反复调试）放行；上传更低版本要先删掉再装。
		if oldVersion != "" && selfupdate.Compare(mf.Version, oldVersion) < 0 {
			_ = os.Remove(abs)
			releaseIfUnused(ctx, mod)
			return nil, fail(code.WasmPluginInvalid, fmt.Errorf("插件 %s 已安装 v%s，不能降级到 v%s；确需回退请先删除再安装", mf.Name, oldVersion, mf.Version))
		}
		row.Enabled = enabled
		if err := globals.DB.Pool.QueryRow(ctx, `UPDATE wasm_plugins SET type=$2, title=$3, version=$4, path=$5, sha256=$6, signature=$7,
			manifest=$8::jsonb, source=$9, size=$10, latest_version='', updated_at=NOW() WHERE slug=$1 RETURNING id`,
			mf.Name, row.Type, row.Title, row.Version, row.Path, row.Sha256, row.Signature, string(raw), source, row.Size).Scan(&row.Id); err != nil {
			return nil, fail(code.WasmPluginSaveFailed, err)
		}
		if oldPath != "" && oldPath != rel {
			_ = os.Remove(filepath.Join(dir, filepath.Base(oldPath)))
		}
	case errors.Is(err, pgx.ErrNoRows):
		if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO wasm_plugins (slug, type, title, version, path, sha256, signature, manifest, source, enabled, size, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,true,$10,NOW(),NOW()) RETURNING id`,
			mf.Name, row.Type, row.Title, row.Version, row.Path, row.Sha256, row.Signature, string(raw), source, row.Size).Scan(&row.Id); err != nil {
			return nil, fail(code.WasmPluginSaveFailed, err)
		}
	default:
		return nil, fail(code.WasmPluginSaveFailed, err)
	}
	if row.Enabled {
		if err := register(row, mod, mf); err != nil {
			return nil, fail(code.WasmPluginNameTaken, err)
		}
	} else {
		releaseIfUnused(ctx, mod)
	}
	hlog.CtxInfof(ctx, "[WASM] 安装 %s(%s) v%s 来源=%s sha=%s", mf.Name, mf.Type, mf.Version, source, sha[:12])
	return row, nil
}

func sanitize(v string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, v)
}

// marketInfo 问门户市场某插件的最新版本（releases 表 kind=plugin）。
func marketInfo(ctx context.Context, slug, current string) (*selfupdate.Info, error) {
	if globals.Cfg == nil || strings.TrimSpace(globals.Cfg.License.ServerURL) == "" {
		return nil, errors.New("未配置授权/更新服务器地址（APP_LICENSE_SERVER_URL）")
	}
	q := url.Values{}
	q.Set("product", "smart")
	q.Set("kind", "plugin")
	q.Set("slug", slug)
	q.Set("version", current)
	q.Set("channel", "stable")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(globals.Cfg.License.ServerURL, "/")+"/v1/update/check?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second, CheckRedirect: httpx.NoRedirect}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := httpx.ReadLimited(resp.Body, 1<<20)
	if err != nil {
		return nil, err
	}
	var body struct {
		OK        bool `json:"ok"`
		HasUpdate bool `json:"has_update"`
		selfupdate.Info
	}
	if err := sonic.Unmarshal(data, &body); err != nil {
		return nil, fmt.Errorf("市场响应无法解析: %v", err)
	}
	if !body.OK {
		return nil, errors.New("市场返回失败")
	}
	if !body.HasUpdate || body.Version == "" {
		return nil, nil
	}
	return &body.Info, nil
}

// InstallFromMarket 从门户市场下载并安装（验 https、sha256、签名）。
func InstallFromMarket(ctx context.Context, slug string) (*entity.WasmPlugin, error) {
	slug = strings.TrimSpace(strings.ToLower(slug))
	if slug == "" {
		return nil, fail(code.WasmPluginMarketFailed, errors.New("缺少插件标识"))
	}
	info, err := marketInfo(ctx, slug, "0.0.0")
	if err != nil {
		return nil, fail(code.WasmPluginMarketFailed, err)
	}
	if info == nil {
		return nil, fail(code.WasmPluginMarketFailed, fmt.Errorf("市场上没有插件 %q 的可安装版本", slug))
	}
	d := selfupdate.NewDownloader()
	d.LocalDev = LocalDev()
	tmp := filepath.Join(Dir(), "tmp")
	path, err := d.Download(ctx, info, tmp)
	if err != nil {
		return nil, fail(code.WasmPluginMarketFailed, err)
	}
	defer os.Remove(path)
	wasm, err := os.ReadFile(path)
	if err != nil {
		return nil, fail(code.WasmPluginMarketFailed, err)
	}
	// 请求装 a、下载回来的清单自称 b：门户端配错条目就会静默装错插件，直接拒绝
	mod, mf, err := Inspect(ctx, wasm)
	if err != nil {
		return nil, err
	}
	if mf.Name != slug {
		releaseIfUnused(ctx, mod)
		return nil, fail(code.WasmPluginMarketFailed, fmt.Errorf("市场条目 %s 下载到的插件清单标识是 %s，已拒绝安装", slug, mf.Name))
	}
	return Install(ctx, wasm, info.Signature, "market")
}

func load(ctx context.Context, id int64) (*entity.WasmPlugin, error) {
	var row entity.WasmPlugin
	var raw string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT id, slug, type, title, version, path, sha256, signature, manifest::text, source, enabled, latest_version, size
		FROM wasm_plugins WHERE id = $1`, id).Scan(&row.Id, &row.Slug, &row.Type, &row.Title, &row.Version, &row.Path, &row.Sha256,
		&row.Signature, &raw, &row.Source, &row.Enabled, &row.LatestVersion, &row.Size)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fail(code.WasmPluginNotFound, err)
		}
		return nil, fail(code.WasmPluginSaveFailed, err)
	}
	var m map[string]any
	_ = sonic.UnmarshalString(raw, &m)
	row.Manifest = m
	return &row, nil
}

func compileRow(ctx context.Context, row *entity.WasmPlugin) (*wasmhost.Module, *extplugin.Manifest, error) {
	wasm, err := os.ReadFile(filepath.Join(Dir(), filepath.Base(row.Path)))
	if err != nil {
		return nil, nil, fmt.Errorf("读取插件文件失败: %w", err)
	}
	sum := sha256.Sum256(wasm)
	if hex.EncodeToString(sum[:]) != row.Sha256 {
		return nil, nil, errors.New("插件文件与安装时的 sha256 不一致，文件可能被改过，拒绝加载")
	}
	// 装载时再验一次发布签名（纵深防御）：只能写文件的人过不了 sha 校验，
	// 能写库的人可以同时改 path 与 sha256，签名列不复验就等于没存。
	// 主程序升级前装好的插件签名可能还是旧格式：装载时容忍并提醒，新安装不放行（见 Install）
	if err := selfupdate.VerifyPluginSignature(row.Slug, row.Version, row.Sha256, row.Signature, LocalDev(), true); err != nil {
		if !errors.Is(err, selfupdate.ErrLegacyPluginSignature) {
			return nil, nil, fmt.Errorf("发布签名复验失败: %w", err)
		}
		hlog.CtxWarnf(ctx, "[WASM] %s 使用旧格式签名装载，建议从市场重新安装：%v", row.Slug, err)
	}
	mod, err := wasmhost.Default().Compile(ctx, wasm)
	if err != nil {
		return nil, nil, err
	}
	mf, err := wasmplugin.ReadManifest(ctx, mod)
	if err != nil {
		return nil, nil, err
	}
	return mod, mf, nil
}

// SetEnabled 启用 = 编译并注册；停用 = 注销。
func SetEnabled(ctx context.Context, id int64, enabled bool) error {
	row, err := load(ctx, id)
	if err != nil {
		return err
	}
	if enabled {
		mod, mf, err := compileRow(ctx, row)
		if err != nil {
			return fail(code.WasmPluginInvalid, err)
		}
		if err := register(row, mod, mf); err != nil {
			return fail(code.WasmPluginNameTaken, err)
		}
	} else {
		plugin.Unregister(row.Slug)
		untrack(ctx, row.Slug)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE wasm_plugins SET enabled = $2, updated_at = NOW() WHERE id = $1`, id, enabled); err != nil {
		return fail(code.WasmPluginSaveFailed, err)
	}
	return nil
}

// Remove 注销、删文件、删行、清插件配置与 kv。
func Remove(ctx context.Context, id int64) error {
	row, err := load(ctx, id)
	if err != nil {
		return err
	}
	plugin.Unregister(row.Slug)
	untrack(ctx, row.Slug)
	_ = os.Remove(filepath.Join(Dir(), filepath.Base(row.Path)))
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM wasm_plugins WHERE id = $1`, id); err != nil {
		return fail(code.WasmPluginSaveFailed, err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM plugins WHERE name = $1`, row.Slug); err != nil {
		hlog.CtxWarnf(ctx, "[WASM] 删除 %s 的插件配置行失败: %v", row.Slug, err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM plugin_kv WHERE k LIKE $1`, escapeLike(row.Slug+":")+"%"); err != nil {
		hlog.CtxWarnf(ctx, "[WASM] 清理 %s 的 kv 失败: %v", row.Slug, err)
	}
	if globals.PluginManager != nil {
		_ = globals.PluginManager.Reload(ctx)
	}
	return nil
}

// Item 列表项。
type Item struct {
	entity.WasmPlugin
	Registered    bool     `json:"registered"`
	PluginEnabled bool     `json:"plugin_enabled"`
	Capabilities  []string `json:"capabilities"`
	HostAllow     []string `json:"host_allow"`
	Signed        bool     `json:"signed"`
}

// List 全部已安装。
func List(ctx context.Context) ([]Item, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, slug, type, title, version, path, sha256, signature, manifest::text, source, enabled, latest_version, size, created_at, updated_at
		FROM wasm_plugins ORDER BY id`)
	if err != nil {
		return nil, fail(code.DBQueryFailed, err)
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var raw string
		if err := rows.Scan(&it.Id, &it.Slug, &it.Type, &it.Title, &it.Version, &it.Path, &it.Sha256, &it.Signature, &raw, &it.Source,
			&it.Enabled, &it.LatestVersion, &it.Size, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, fail(code.DBQueryFailed, err)
		}
		var mf extplugin.Manifest
		if sonic.UnmarshalString(raw, &mf) == nil {
			it.Capabilities, it.HostAllow = mf.Capabilities, mf.HostAllow
			it.Manifest = map[string]any{"config_schema": mf.ConfigSchema, "description": mf.Description, "author": mf.Author, "homepage": mf.Homepage, "contract": mf.Contract}
		}
		if it.Capabilities == nil {
			it.Capabilities = []string{}
		}
		if it.HostAllow == nil {
			it.HostAllow = []string{}
		}
		it.Signed = it.Signature != ""
		it.Signature = ""
		it.Registered = plugin.IsExternal(it.Slug)
		if globals.PluginManager != nil {
			it.PluginEnabled = globals.PluginManager.IsEnabled(it.Slug)
		}
		out = append(out, it)
	}
	return out, nil
}

// CheckUpdates 问市场每个已安装插件的最新版本并回填。
func CheckUpdates(ctx context.Context) (map[string]string, error) {
	items, err := List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var firstErr error
	for _, it := range items {
		info, err := marketInfo(ctx, it.Slug, it.Version)
		if err != nil {
			hlog.CtxWarnf(ctx, "[WASM] 查询 %s 的市场版本失败: %v", it.Slug, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		latest := ""
		if info != nil {
			latest = info.Version
		}
		out[it.Slug] = latest
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE wasm_plugins SET latest_version = $2, updated_at = NOW() WHERE id = $1`, it.Id, latest)
	}
	if firstErr != nil && len(out) == 0 {
		return nil, fail(code.WasmPluginMarketFailed, firstErr)
	}
	return out, nil
}

// Upgrade 从市场装最新版（Install 会覆盖同名；Install 里有"只升不降"的闸）。
func Upgrade(ctx context.Context, id int64) (*entity.WasmPlugin, error) {
	row, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	return InstallFromMarket(ctx, row.Slug)
}

// LoadAll 启动时按库里启用的行编译注册。
func LoadAll(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, slug, path, sha256, version, signature FROM wasm_plugins WHERE enabled = true ORDER BY id`)
	if err != nil {
		hlog.CtxWarnf(ctx, "[WASM] 读取已安装插件失败: %v", err)
		return
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var row entity.WasmPlugin
		if err := rows.Scan(&row.Id, &row.Slug, &row.Path, &row.Sha256, &row.Version, &row.Signature); err != nil {
			hlog.CtxWarnf(ctx, "[WASM] 读取已安装插件行失败: %v", err)
			continue
		}
		mod, mf, err := compileRow(ctx, &row)
		if err != nil {
			hlog.CtxWarnf(ctx, "[WASM] %s 加载失败: %v", row.Slug, err)
			continue
		}
		if err := register(&row, mod, mf); err != nil {
			hlog.CtxWarnf(ctx, "[WASM] %s 注册失败: %v", row.Slug, err)
			continue
		}
		n++
	}
	if n > 0 {
		hlog.CtxInfof(ctx, "[WASM] 已装载 %d 个 WASM 插件", n)
	}
}

// StartMaintenance 每小时清一次过期的 plugin_kv 行（读取时已忽略过期行，这里只是不让它堆积）。
func StartMaintenance(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if globals.DB == nil || globals.DB.Pool == nil {
					continue
				}
				if tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM plugin_kv WHERE expires_at IS NOT NULL AND expires_at < NOW()`); err == nil && tag.RowsAffected() > 0 {
					hlog.CtxInfof(ctx, "[WASM] 清理过期 kv %d 行", tag.RowsAffected())
				}
			}
		}
	}()
}
