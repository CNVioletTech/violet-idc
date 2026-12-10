package globals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"Printf/backend_template/pkg/plugin"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PluginManager 全局插件管理器（运行时启停/配置）。app 初始化后可用。
var PluginManager *plugin.Manager

// pgPluginStore 用 PostgreSQL 持久化插件运行时状态。
type pgPluginStore struct{ pool *pgxpool.Pool }

const pluginTableDDL = `
CREATE TABLE IF NOT EXISTS plugins (
	name        varchar(64) PRIMARY KEY,
	enabled     boolean     NOT NULL DEFAULT false,
	config      jsonb       NOT NULL DEFAULT '{}'::jsonb,
	created_at  timestamptz NOT NULL DEFAULT now(),
	updated_at  timestamptz NOT NULL DEFAULT now()
)`

func (s *pgPluginStore) LoadAll(ctx context.Context) (map[string]plugin.State, error) {
	rows, err := s.pool.Query(ctx, `SELECT name, enabled, config FROM plugins`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]plugin.State{}
	for rows.Next() {
		var name string
		var enabled bool
		var cfgRaw []byte
		if err := rows.Scan(&name, &enabled, &cfgRaw); err != nil {
			return nil, err
		}
		cfg := map[string]string{}
		if len(cfgRaw) > 0 {
			_ = json.Unmarshal(cfgRaw, &cfg)
		}
		out[name] = plugin.State{Name: name, Enabled: enabled, Config: cfg}
	}
	return out, rows.Err()
}

func (s *pgPluginStore) Save(ctx context.Context, st plugin.State) error {
	cfgRaw, err := json.Marshal(st.Config)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO plugins (name, enabled, config, updated_at)
		VALUES ($1, $2, $3::jsonb, now())
		ON CONFLICT (name) DO UPDATE
		SET enabled = EXCLUDED.enabled, config = EXCLUDED.config, updated_at = now()`,
		st.Name, st.Enabled, string(cfgRaw))
	return err
}

// InitPluginManager 建表并初始化全局插件管理器。在 DB 就绪后调用。
func InitPluginManager(ctx context.Context) error {
	if DB == nil || DB.Pool == nil {
		return nil
	}
	if _, err := DB.Pool.Exec(ctx, pluginTableDDL); err != nil {
		return err
	}
	if err := initCloudImageStore(ctx); err != nil {
		return err
	}
	store := &pgPluginStore{pool: DB.Pool}
	m, err := plugin.NewManager(ctx, store)
	if err != nil {
		return err
	}
	PluginManager = m

	// 首次播种：把已注册但库中缺失的插件落库，**一律停用**（须显式开启）。
	//
	// payment 类曾经默认启用，理由是"保持现有支付行为不变"。但插件的配置同时
	// 也是空的：一个启用了却没配密钥的收款渠道，回调验签退化成"用空密钥验"，
	// 任何人都能伪造一条已支付通知（易支付即如此）。渠道必须先配好再开。
	existing, _ := store.LoadAll(ctx)
	for _, p := range plugin.All() {
		mf := p.Manifest()
		if _, ok := existing[mf.Name]; ok {
			continue
		}
		_ = store.Save(ctx, plugin.State{
			Name:    mf.Name,
			Enabled: false,
			Config:  map[string]string{},
		})
	}
	return m.Reload(ctx)
}

// ManualPaymentMethod 线下渠道：没有网关回调，靠人工/外部确认到账。
func ManualPaymentMethod(name string) bool {
	return name == "offline" || name == "usdt"
}

// OnlinePaymentEnabled 站点是否至少启用了一个在线收款网关（支付宝/微信/易支付…）。
func OnlinePaymentEnabled() bool {
	if PluginManager == nil {
		return false
	}
	for _, p := range plugin.ByType(plugin.TypePayment) {
		name := p.Manifest().Name
		if !ManualPaymentMethod(name) && PluginManager.IsEnabled(name) {
			return true
		}
	}
	return false
}

// OfflineFallback 一个在线网关都没启用时，对公转账自动作为兜底渠道可用（不要求
// 后台显式启用）。否则新站点没有任何收款口子：用户充不了值、付不了单，资产账户页
// 却提示"完成一次充值后自动开通"。
func OfflineFallback() bool {
	return PluginManager != nil && !OnlinePaymentEnabled()
}

// PaymentPluginFor 取指定支付方式对应的、已启用的 payment 插件（含兜底的对公转账）。
// （放这里是因为 globals 持有 PluginManager；纯类型断言，无 DB 依赖。）
func PaymentPluginFor(method string) (plugin.PaymentPlugin, bool) {
	if PluginManager == nil {
		return nil, false
	}
	if !PluginManager.IsEnabled(method) && !(method == "offline" && OfflineFallback()) {
		return nil, false
	}
	p, ok := plugin.Get(method)
	if !ok {
		return nil, false
	}
	pp, ok := p.(plugin.PaymentPlugin)
	return pp, ok
}

// ProvisionerPluginFor 取指定名称的、已启用的 provisioner 插件。
func ProvisionerPluginFor(name string) (plugin.ProvisionerPlugin, bool) {
	pp, err := provisionerFor(name)
	return pp, err == nil
}

// ErrProvisionerUnavailable 商品配了开通渠道，但渠道现在用不了（插件未启用 / 不存在、
// 接入点停用 / 不存在 / 与商品的插件不一致）。ProvisionerForEndpoint 返回的错误都包着它，
// 错误文本说清是哪一种——开通任务把它写进失败原因，管理员在开通任务页能看到。
var ErrProvisionerUnavailable = errors.New("开通渠道不可用")

func unavailable(format string, args ...any) error {
	return fmt.Errorf("%w：%s", ErrProvisionerUnavailable, fmt.Sprintf(format, args...))
}

func provisionerFor(name string) (plugin.ProvisionerPlugin, error) {
	if PluginManager == nil || !PluginManager.IsEnabled(name) {
		return nil, unavailable("开通插件「%s」未启用", name)
	}
	p, ok := plugin.Get(name)
	if !ok {
		return nil, unavailable("开通插件「%s」不存在（这个版本没有带这个插件）", name)
	}
	pp, ok := p.(plugin.ProvisionerPlugin)
	if !ok {
		return nil, unavailable("插件「%s」不是开通插件", name)
	}
	return pp, nil
}

// ==================== provisioner 接入点 ====================

// endpointCacheEntry 接入点绑定插件实例缓存（按 updated_at 失效：
// 配置一改 updated_at 变化，下一次调用自动重建实例）。
type endpointCacheEntry struct {
	updatedAt time.Time
	plug      plugin.ProvisionerPlugin
}

var endpointPluginCache sync.Map // endpointID(int64) -> endpointCacheEntry

// InvalidateEndpointCache 主动失效某接入点的实例缓存（删除接入点时调用）。
func InvalidateEndpointCache(endpointID int64) {
	endpointPluginCache.Delete(endpointID)
}

// ProvisionerPluginForEndpoint 取绑定了指定接入点配置的 provisioner 插件实例。
// endpointID<=0 回退全局配置（兼容旧行为）。要求：基础插件已启用（总开关）、
// 接入点存在且启用且插件名匹配、插件实现 Configurable。
func ProvisionerPluginForEndpoint(ctx context.Context, name string, endpointID int64) (plugin.ProvisionerPlugin, bool) {
	pp, err := ProvisionerForEndpoint(ctx, name, endpointID)
	return pp, err == nil
}

// ProvisionerForEndpoint 同 ProvisionerPluginForEndpoint（判断条件逐条相同），取不到时返回原因。
// 渠道配置层面的原因都包着 ErrProvisionerUnavailable；读库失败是另一种错误（暂时性的）。
func ProvisionerForEndpoint(ctx context.Context, name string, endpointID int64) (plugin.ProvisionerPlugin, error) {
	if endpointID <= 0 {
		return provisionerFor(name)
	}
	if PluginManager == nil || !PluginManager.IsEnabled(name) {
		return nil, unavailable("开通插件「%s」未启用", name)
	}
	if DB == nil || DB.Pool == nil {
		return nil, errors.New("数据库未就绪，读不到接入点")
	}
	var (
		pluginName string
		title      string
		cfgRaw     []byte
		enabled    bool
		updatedAt  time.Time
	)
	if err := DB.Pool.QueryRow(ctx, `
		SELECT plugin_name, title, config, enabled, updated_at
		FROM provisioner_endpoints WHERE id = $1`, endpointID).
		Scan(&pluginName, &title, &cfgRaw, &enabled, &updatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, unavailable("接入点 #%d 不存在（可能已被删除）", endpointID)
		}
		return nil, fmt.Errorf("读取接入点 #%d 失败: %w", endpointID, err)
	}
	if !enabled {
		return nil, unavailable("接入点 #%d「%s」已停用", endpointID, title)
	}
	if pluginName != name {
		return nil, unavailable("接入点 #%d「%s」属于插件「%s」，与商品的开通插件「%s」不一致", endpointID, title, pluginName, name)
	}
	if v, ok := endpointPluginCache.Load(endpointID); ok {
		if e := v.(endpointCacheEntry); e.updatedAt.Equal(updatedAt) {
			return e.plug, nil
		}
	}
	base, ok := plugin.Get(name)
	if !ok {
		return nil, unavailable("开通插件「%s」不存在（这个版本没有带这个插件）", name)
	}
	conf, ok := base.(plugin.Configurable)
	if !ok {
		return nil, unavailable("开通插件「%s」不支持接入点", name)
	}
	cfg := map[string]string{}
	if len(cfgRaw) > 0 {
		_ = json.Unmarshal(cfgRaw, &cfg)
	}
	bound, ok := conf.WithConfig(cfg).(plugin.ProvisionerPlugin)
	if !ok {
		return nil, unavailable("插件「%s」不是开通插件", name)
	}
	endpointPluginCache.Store(endpointID, endpointCacheEntry{updatedAt: updatedAt, plug: bound})
	return bound, nil
}

// EnabledEndpointIDs 列出某插件全部已启用接入点 ID（指标采集等遍历用）。
func EnabledEndpointIDs(ctx context.Context, pluginName string) []int64 {
	if DB == nil || DB.Pool == nil {
		return nil
	}
	rows, err := DB.Pool.Query(ctx, `
		SELECT id FROM provisioner_endpoints WHERE plugin_name = $1 AND enabled = true ORDER BY id`, pluginName)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}
