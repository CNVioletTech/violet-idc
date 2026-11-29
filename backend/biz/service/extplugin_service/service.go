// Package extplugin_service 进程外插件的登记、启停、刷新与启动装载。
//
// 数据在 external_plugins 表；运行态在 pkg/plugin 注册表（extplugin 适配器）。
// 后台登记 = 拉清单 → 校验 → 落库 → 注册；启动 = 按库里启用的行用缓存清单注册
// （不依赖插件服务此刻在线，避免一个第三方服务挂了拖慢主程序启动）。
package extplugin_service

import (
	"Printf/backend_template/plugins/provisioner"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Error 带业务码的错误：handler 用 code 查文案、用 Err 原话补充细节。
type Error struct {
	Code int
	Err  error
}

func (e *Error) Error() string    { return e.Err.Error() }
func fail(c int, err error) error { return &Error{Code: c, Err: err} }

// CodeOf 取业务码；不是本包错误时回 fallback。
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

// AllowInsecure 非生产环境放行 http:// 地址（本地联调）。
func AllowInsecure() bool {
	if globals.Cfg == nil {
		return true
	}
	return strings.ToLower(globals.Cfg.Project.Env) != "production"
}

func configOf(name string) map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(name)
}

func newClient(baseURL, secret string) *extplugin.Client {
	// 本机回环地址（同机 Docker 跑的插件）与非生产环境放行内网目标；其余一律过出站黑名单并钉 IP
	return &extplugin.Client{BaseURL: baseURL, Secret: secret,
		AllowPrivate: AllowInsecure() || extplugin.IsLoopbackHost(extplugin.HostOf(baseURL))}
}

// validateRow 登记行的地址按**当前**环境再校验一次：开发环境登记的 http://10.x 切到生产后
// 不能继续按明文用；地址失效的登记启用/探活/刷新时直接拒绝而不是把密钥发出去。
func validateRow(row *entity.ExternalPlugin) error {
	if _, err := extplugin.ValidateBaseURL(row.BaseUrl, AllowInsecure()); err != nil {
		return fail(code.ExtPluginInsecureURL, fmt.Errorf("插件 %s 的地址在当前环境不允许使用：%v", row.Slug, err))
	}
	return nil
}

// Probe 只拉清单不落库：后台「添加外部插件」先预览。
func Probe(ctx context.Context, baseURL, secret string) (*extplugin.Manifest, error) {
	base, err := extplugin.ValidateBaseURL(baseURL, AllowInsecure())
	if err != nil {
		return nil, fail(code.ExtPluginInsecureURL, err)
	}
	if err := extplugin.ValidateSecret(secret); err != nil {
		return nil, fail(code.ExtPluginManifestInvalid, err)
	}
	mf, err := newClient(base, secret).FetchManifest(ctx)
	if err != nil {
		return nil, fail(code.ExtPluginUnreachable, err)
	}
	if err := mf.Validate(); err != nil {
		if mf.Contract != extplugin.ContractVersion {
			return nil, fail(code.ExtPluginContractMismatch, err)
		}
		return nil, fail(code.ExtPluginManifestInvalid, err)
	}
	return mf, nil
}

// register 用清单构造适配器并放进注册表。
func register(row *entity.ExternalPlugin, mf *extplugin.Manifest) error {
	var p plugin.Plugin
	if mf.Type == plugin.TypeProvisioner {
		// 开通类：动词就是「HTTP 开通驱动」契约，直接用驱动实现，地址/密钥来自登记
		cfg := map[string]string{"base_url": row.BaseUrl, "secret": row.Secret}
		if n, ok := mf.Timeouts["provision"]; ok && n > 0 {
			cfg["timeout_seconds"] = strconv.Itoa(n)
		}
		p = provisioner.NewExternalHTTPDriver(mf.ToPlugin(), cfg)
	} else {
		var err error
		p, err = extplugin.New(mf, newClient(row.BaseUrl, row.Secret), configOf)
		if err != nil {
			return err
		}
	}
	if !plugin.Replace(p) {
		return fmt.Errorf("插件标识 %q 已被内置插件占用", mf.Name)
	}
	return nil
}

// Add 登记一个外部插件：拉清单 → 校验 → 落库 → 注册。
func Add(ctx context.Context, baseURL, secret string) (*entity.ExternalPlugin, error) {
	mf, err := Probe(ctx, baseURL, secret)
	if err != nil {
		return nil, err
	}
	if p, ok := plugin.Get(mf.Name); ok && !plugin.IsExternal(mf.Name) {
		return nil, fail(code.ExtPluginNameTaken, fmt.Errorf("插件标识 %q 是内置插件（%s），外部插件不能同名", mf.Name, p.Manifest().Title))
	}
	base, _ := extplugin.ValidateBaseURL(baseURL, true)
	raw, _ := sonic.Marshal(mf)
	row := &entity.ExternalPlugin{Slug: mf.Name, Type: string(mf.Type), Title: mf.Title, Version: mf.Version,
		BaseUrl: base, Secret: strings.TrimSpace(secret), Enabled: true, Health: "online"}
	if err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO external_plugins
		(slug, type, title, version, base_url, secret, manifest, enabled, health, last_seen_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, true, 'online', NOW(), NOW(), NOW()) RETURNING id`,
		row.Slug, row.Type, row.Title, row.Version, row.BaseUrl, row.Secret, string(raw)).Scan(&row.Id); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.ConstraintName == "uk_external_plugins_slug" {
			return nil, fail(code.ExtPluginNameTaken, fmt.Errorf("插件 %q 已登记过，如需换地址请先删除再添加", mf.Name))
		}
		return nil, fail(code.ExtPluginSaveFailed, err)
	}
	if err := register(row, mf); err != nil {
		if _, derr := globals.DB.Pool.Exec(ctx, `DELETE FROM external_plugins WHERE id = $1`, row.Id); derr != nil {
			hlog.CtxErrorf(ctx, "[EXTPLUGIN] 注册失败后回滚登记行失败 id=%d: %v", row.Id, derr)
		}
		return nil, fail(code.ExtPluginNameTaken, err)
	}
	hlog.CtxInfof(ctx, "[EXTPLUGIN] 登记 %s(%s) v%s @ %s", mf.Name, mf.Type, mf.Version, base)
	return row, nil
}

func load(ctx context.Context, id int64) (*entity.ExternalPlugin, *extplugin.Manifest, error) {
	var row entity.ExternalPlugin
	var raw string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT id, slug, type, title, version, base_url, secret, manifest::text, enabled, health
		FROM external_plugins WHERE id = $1`, id).Scan(&row.Id, &row.Slug, &row.Type, &row.Title, &row.Version,
		&row.BaseUrl, &row.Secret, &raw, &row.Enabled, &row.Health)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, fail(code.ExtPluginNotFound, err)
		}
		return nil, nil, fail(code.DBQueryFailed, err)
	}
	var mf extplugin.Manifest
	if err := sonic.UnmarshalString(raw, &mf); err != nil {
		return nil, nil, fail(code.ExtPluginManifestInvalid, err)
	}
	return &row, &mf, nil
}

// Remove 删除登记并从注册表注销；插件配置表里的启用状态与参数一并清掉。
func Remove(ctx context.Context, id int64) error {
	row, _, err := load(ctx, id)
	if err != nil {
		return err
	}
	plugin.Unregister(row.Slug)
	setOffline(row.Slug, false)
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM external_plugins WHERE id = $1`, id); err != nil {
		return fail(code.ExtPluginSaveFailed, err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM plugins WHERE name = $1`, row.Slug); err != nil {
		hlog.CtxWarnf(ctx, "[EXTPLUGIN] 删除 %s 的插件配置行失败: %v", row.Slug, err)
	}
	if globals.PluginManager != nil {
		_ = globals.PluginManager.Reload(ctx)
	}
	hlog.CtxInfof(ctx, "[EXTPLUGIN] 删除 %s", row.Slug)
	return nil
}

// SetEnabled 停用 = 从注册表注销（插件管理页看不到它，回调也不再分发）；启用 = 重新注册。
func SetEnabled(ctx context.Context, id int64, enabled bool) error {
	row, mf, err := load(ctx, id)
	if err != nil {
		return err
	}
	if enabled {
		if err := validateRow(row); err != nil {
			return err
		}
		if err := register(row, mf); err != nil {
			return fail(code.ExtPluginNameTaken, err)
		}
	} else {
		plugin.Unregister(row.Slug)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET enabled = $2, updated_at = NOW() WHERE id = $1`, id, enabled); err != nil {
		return fail(code.ExtPluginSaveFailed, err)
	}
	return nil
}

// Refresh 重新拉清单：版本、标题、配置项跟着远端走；标识不允许变（变了等于另一个插件）。
func Refresh(ctx context.Context, id int64) (*extplugin.Manifest, error) {
	row, old, err := load(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := validateRow(row); err != nil {
		return nil, err
	}
	mf, err := Probe(ctx, row.BaseUrl, row.Secret)
	if err != nil {
		setOffline(row.Slug, true)
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET health = 'offline', updated_at = NOW() WHERE id = $1`, id)
		return nil, err
	}
	setOffline(row.Slug, false)
	if mf.Name != row.Slug {
		return nil, fail(code.ExtPluginManifestInvalid, fmt.Errorf("远端清单的标识变成了 %q（登记的是 %q），请删除后重新添加", mf.Name, row.Slug))
	}
	// 类型与标识同等对待：payment 变 provisioner 这种语义跳变不能由远端单方面决定
	if old != nil && old.Type != "" && mf.Type != old.Type {
		return nil, fail(code.ExtPluginManifestInvalid, fmt.Errorf("远端清单的类型从 %s 变成了 %s，请删除后重新添加", old.Type, mf.Type))
	}
	raw, _ := sonic.Marshal(mf)
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET type = $2, title = $3, version = $4, manifest = $5::jsonb,
		health = 'online', last_seen_at = NOW(), updated_at = NOW() WHERE id = $1`,
		id, string(mf.Type), mf.Title, mf.Version, string(raw)); err != nil {
		return nil, fail(code.ExtPluginSaveFailed, err)
	}
	if row.Enabled {
		if err := register(row, mf); err != nil {
			return nil, fail(code.ExtPluginNameTaken, err)
		}
	}
	return mf, nil
}

// Health 探活一次并记录。
func Health(ctx context.Context, id int64) (string, error) {
	row, _, err := load(ctx, id)
	if err != nil {
		return "", err
	}
	if err := validateRow(row); err != nil {
		return "offline", err
	}
	state := "online"
	if herr := newClient(row.BaseUrl, row.Secret).Health(ctx); herr != nil {
		state = "offline"
		setOffline(row.Slug, true)
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET health = 'offline', updated_at = NOW() WHERE id = $1`, id)
		return state, herr
	}
	setOffline(row.Slug, false)
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET health = 'online', last_seen_at = NOW(), updated_at = NOW() WHERE id = $1`, id)
	return state, nil
}

// Item 列表项：库里的登记 + 运行态。
type Item struct {
	entity.ExternalPlugin
	Registered    bool     `json:"registered"`     // 当前进程里已注册
	Capabilities  []string `json:"capabilities"`   // 远端声明的可选动词
	PluginEnabled bool     `json:"plugin_enabled"` // 插件管理里是否已启用（与登记的 enabled 是两回事）
}

// List 全部登记。
func List(ctx context.Context) ([]Item, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, slug, type, title, version, base_url, manifest::text, enabled, health,
		latest_version, last_seen_at, created_at, updated_at FROM external_plugins ORDER BY id`)
	if err != nil {
		return nil, fail(code.DBQueryFailed, err)
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var raw string
		if err := rows.Scan(&it.Id, &it.Slug, &it.Type, &it.Title, &it.Version, &it.BaseUrl, &raw, &it.Enabled, &it.Health,
			&it.LatestVersion, &it.LastSeenAt, &it.CreatedAt, &it.UpdatedAt); err != nil {
			// 列变更之类的问题不能让列表静默变空
			return nil, fail(code.DBQueryFailed, err)
		}
		var mf extplugin.Manifest
		if sonic.UnmarshalString(raw, &mf) == nil {
			it.Capabilities = mf.Capabilities
			if it.Capabilities == nil {
				it.Capabilities = []string{}
			}
			it.Manifest = map[string]any{"config_schema": mf.ConfigSchema, "description": mf.Description, "author": mf.Author, "homepage": mf.Homepage, "contract": mf.Contract}
		}
		it.Registered = plugin.IsExternal(it.Slug)
		if globals.PluginManager != nil {
			it.PluginEnabled = globals.PluginManager.IsEnabled(it.Slug)
		}
		out = append(out, it)
	}
	return out, nil
}

// LoadAll 启动时按库里启用的登记用缓存清单注册，不访问远端。
func LoadAll(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, slug, base_url, secret, manifest::text, health FROM external_plugins WHERE enabled = true ORDER BY id`)
	if err != nil {
		hlog.CtxWarnf(ctx, "[EXTPLUGIN] 读取登记失败: %v", err)
		return
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var row entity.ExternalPlugin
		var raw, health string
		if rows.Scan(&row.Id, &row.Slug, &row.BaseUrl, &row.Secret, &raw, &health) != nil {
			continue
		}
		setOffline(row.Slug, health == "offline")
		if err := validateRow(&row); err != nil {
			hlog.CtxWarnf(ctx, "[EXTPLUGIN] %s 跳过装载: %v", row.Slug, err)
			continue
		}
		var mf extplugin.Manifest
		if err := sonic.UnmarshalString(raw, &mf); err != nil {
			hlog.CtxWarnf(ctx, "[EXTPLUGIN] %s 清单缓存损坏，跳过: %v", row.Slug, err)
			continue
		}
		if err := register(&row, &mf); err != nil {
			hlog.CtxWarnf(ctx, "[EXTPLUGIN] %s 注册失败: %v", row.Slug, err)
			continue
		}
		n++
	}
	if n > 0 {
		hlog.CtxInfof(ctx, "[EXTPLUGIN] 已装载 %d 个外部插件", n)
	}
}

// StartHealthLoop 每 5 分钟探一次活，结果写库；支付渠道离线时前端结账页据此隐藏它。
func StartHealthLoop(ctx context.Context) {
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				items, err := List(ctx)
				if err != nil {
					continue
				}
				for _, it := range items {
					if it.Enabled {
						_, _ = Health(ctx, it.Id)
					}
				}
			}
		}
	}()
}

// CheckUpdates 问门户市场每个已登记插件的最新版本（releases kind=plugin），回填 latest_version。
// 外部插件由开发者自己升级服务，这里只能提示"有新版本，请让插件方升级后点刷新清单"。
func CheckUpdates(ctx context.Context) (map[string]string, error) {
	items, err := List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var firstErr error
	for _, it := range items {
		latest, err := marketLatest(ctx, it.Slug, it.Version)
		if err != nil {
			// 一个查不到不影响其它的：已经回填的结果照样返回，最后再报第一个错
			hlog.CtxWarnf(ctx, "[EXTPLUGIN] 查询 %s 的市场版本失败: %v", it.Slug, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out[it.Slug] = latest
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE external_plugins SET latest_version = $2, updated_at = NOW() WHERE id = $1`, it.Id, latest)
	}
	if firstErr != nil && len(out) == 0 {
		return nil, fail(code.ExtPluginUnreachable, fmt.Errorf("查询市场失败: %v", firstErr))
	}
	return out, nil
}

// marketLatest 取市场上比 current 新的版本号；没有回空。
func marketLatest(ctx context.Context, slug, current string) (string, error) {
	if globals.Cfg == nil || strings.TrimSpace(globals.Cfg.License.ServerURL) == "" {
		return "", errors.New("未配置授权/更新服务器地址（APP_LICENSE_SERVER_URL）")
	}
	q := url.Values{}
	q.Set("product", "smart")
	q.Set("kind", "plugin")
	q.Set("slug", slug)
	q.Set("version", current)
	q.Set("channel", "stable")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(globals.Cfg.License.ServerURL, "/")+"/v1/update/check?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 20 * time.Second, CheckRedirect: httpx.NoRedirect}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, err := httpx.ReadLimited(resp.Body, 1<<20)
	if err != nil {
		return "", err
	}
	var body struct {
		OK        bool   `json:"ok"`
		HasUpdate bool   `json:"has_update"`
		Version   string `json:"version"`
	}
	if err := sonic.Unmarshal(data, &body); err != nil {
		return "", err
	}
	if !body.OK || !body.HasUpdate {
		return "", nil
	}
	return body.Version, nil
}

// offline 运行态：最近一次探活判为离线的外部插件（slug）。探活/刷新/删除时更新。
var (
	offlineMu sync.RWMutex
	offline   = map[string]bool{}
)

func setOffline(slug string, off bool) {
	offlineMu.Lock()
	defer offlineMu.Unlock()
	if off {
		offline[slug] = true
	} else {
		delete(offline, slug)
	}
}

// IsOffline 外部插件最近一次探活是否离线。结账页据此把打不开的支付渠道藏起来，
// 别让客户点「去支付」撞一个 502。
func IsOffline(slug string) bool {
	offlineMu.RLock()
	defer offlineMu.RUnlock()
	return offline[slug]
}
