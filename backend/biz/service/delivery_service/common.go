// Package delivery_service 交付模块：接入点（测试连接、定时探测、影响面、上游位置候选）、
// 地域与可用区、镜像按接入点导入、开通任务集中管理。
//
// 边界（这一步的约定，改之前先看任务单）：
//   - 不碰开通执行路径：可用区绑定的接入点 / 上游位置只录入和展示，开通仍按商品开通参数走；
//     开通任务只读 provision_tasks 推算状态，人工动作记在 provision_task_reviews。
//   - 对上游只做只读调用（探测、列位置、列镜像），见 pkg/plugin/delivery.go。
//   - 版本归属统一问 edition.DeliveryHas（pkg/edition/delivery.go），这里不各自判断。
//   - 下单实名检查不在本包：在 biz/service/zone_policy（订单服务只依赖那个小包）。
package delivery_service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5/pgconn"
)

// Fail 业务失败：错误码 + 可选的具体原因（上游原话等，接在文案后面）。
type Fail struct {
	Code   int
	Detail string
}

func (f *Fail) Error() string { return f.Detail }

func fail(c int) *Fail                 { return &Fail{Code: c} }
func failDetail(c int, d string) *Fail { return &Fail{Code: c, Detail: clip(d, 300)} }
func failErr(c int, err error) *Fail {
	if err == nil {
		return fail(c)
	}
	return failDetail(c, upstreamErrText(err))
}

// clip 按字符截断（错误信息里常有中文，按字节截会截出半个字）。
func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

// isUndefinedTable 表还没建（APP_DATABASE_AUTO_MIGRATE=false 的环境升级后没跑迁移）。
func isUndefinedTable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42P01"
}

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

// provisionerPlugin 插件存在且是开通插件。
func provisionerPlugin(name string) (plugin.Plugin, bool) {
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeProvisioner {
		return nil, false
	}
	return p, true
}

// boundPlugin 用一份接入点配置造一个**独立的**插件副本（不进 globals 的接入点缓存）。
//
// 只给测试还没保存的配置用（还没保存的配置在缓存里本来就没有实例），以及 savedPlugin 取不到缓存实例时兜底。
// 已保存的接入点（手动测试、全部测试、定时探测、列位置、列镜像、导入镜像）用开通链路缓存的实例（见 savedPlugin）：
// 缓存按接入点的 updated_at 失效，配置一改就换新实例重新认证；不改配置时复用令牌，不会每次登录。
func boundPlugin(name string, cfg map[string]string) (plugin.Plugin, *Fail) {
	p, ok := provisionerPlugin(name)
	if !ok {
		return nil, fail(code.EndpointPluginInvalid)
	}
	conf, ok := p.(plugin.Configurable)
	if !ok {
		return nil, fail(code.EndpointPluginInvalid)
	}
	if cfg == nil {
		cfg = map[string]string{}
	}
	return conf.WithConfig(cfg), nil
}

// savedPlugin 已保存的接入点用哪个插件实例：开通链路缓存的那一份（globals.ProvisionerForEndpoint，带着登录令牌，
// 配置一改就自动换新实例），调上游走现有会话，不新登录（#40 调研：魔方云这类上游要是「新登录顶掉旧令牌」，
// 每次新建副本登录都可能把开通用的令牌顶掉）。接入点停用、插件没启用时缓存里没有实例，才退回新副本——那时开通链路
// 本来就不用这个接入点，新副本登录不会和它抢令牌。
func savedPlugin(ctx context.Context, e *endpointRow) (plugin.Plugin, *Fail) {
	if inst, err := globals.ProvisionerForEndpoint(ctx, e.PluginName, e.ID); err == nil {
		return inst, nil
	}
	return boundPlugin(e.PluginName, e.Config)
}

// endpointRow 接入点的基本信息与配置（明文，只在服务端用）。
type endpointRow struct {
	ID         int64
	PluginName string
	Title      string
	Enabled    bool
	Config     map[string]string
}

func loadEndpoint(ctx context.Context, id int64) (*endpointRow, *Fail) {
	if id <= 0 || !dbReady() {
		return nil, fail(code.EndpointNotFound)
	}
	var (
		e   endpointRow
		raw []byte
	)
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, plugin_name, title, enabled, config FROM provisioner_endpoints WHERE id = $1`, id).
		Scan(&e.ID, &e.PluginName, &e.Title, &e.Enabled, &raw); err != nil {
		return nil, fail(code.EndpointNotFound)
	}
	e.Config = decodeConfig(raw)
	return &e, nil
}

func sonicUnmarshal(raw []byte, v any) error { return sonic.Unmarshal(raw, v) }
