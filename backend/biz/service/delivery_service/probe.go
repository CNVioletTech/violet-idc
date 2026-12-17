package delivery_service

// 接入点测试连接与定时探测。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// ProbeIntervalKey 后台「系统配置」里的定时探测间隔（分钟），0 = 关闭定时探测。
	ProbeIntervalKey = "delivery.endpoint_probe_minutes"
	// ProbeLoginKey 后台「系统配置」：1 = 定时探测也对「每次都得重新登录上游」的接入点跑（默认不跑，见 plugin.ProbeLoginEachTime）。
	ProbeLoginKey = "delivery.endpoint_probe_login"
	// DefaultProbeMinutes 没配时的间隔。
	DefaultProbeMinutes = 5
	// probeTimeout 单次探测的上限：超过就记「超时」。
	probeTimeout = 15 * time.Second
	// probeBatch 一轮定时探测最多探多少个接入点（其余下一分钟接着探）。
	probeBatch = 50
	// probeParallel 一轮里同时探几个。
	probeParallel = 4
)

// 探测来源（provisioner_endpoint_health.last_source）。
const (
	ProbeSourceManual   = "manual"
	ProbeSourceSchedule = "schedule"
)

// ProbeResult 一次测试连接 / 探测的结果。
type ProbeResult struct {
	EndpointID int64  `json:"endpoint_id,omitempty"`
	Title      string `json:"title,omitempty"`
	PluginName string `json:"plugin_name"`
	// Supported 该类型接入点能不能探测；false 时 OK 恒为 false、Status=unsupported
	Supported bool `json:"supported"`
	OK        bool `json:"ok"`
	// Status ok / error / timeout / unsupported
	Status    string `json:"status"`
	LatencyMs int    `json:"latency_ms"`
	Error     string `json:"error"`
	ProbedAt  string `json:"probed_at"`
}

func decodeConfig(raw []byte) map[string]string {
	cfg := map[string]string{}
	if len(raw) > 0 {
		_ = sonic.Unmarshal(raw, &cfg)
	}
	return cfg
}

// probeWith 用一份配置造一个新的插件副本探测一次（测试还没保存的配置用）。不落库。
func probeWith(ctx context.Context, pluginName string, cfg map[string]string) ProbeResult {
	bound, f := boundPlugin(pluginName, cfg)
	if f != nil {
		return ProbeResult{PluginName: pluginName, ProbedAt: time.Now().Format(time.RFC3339),
			Status: entity.EndpointHealthError, Error: "插件不存在，或不是开通插件（可能是这个版本没有带这个插件）"}
	}
	return probeBound(ctx, pluginName, bound, cfg)
}

// probeSaved 探测一个已保存的接入点：用开通链路缓存的那个插件实例（globals.ProvisionerForExisting，
// 带着登录令牌，配置一改就自动换新实例），探测走现有会话，不会每次新登录。
//
// 以前每次都造一个新副本：魔方云、V10、老财务每次探测都登录一次（定时探测 5 分钟一次，一天 288 次）；
// 上游要是「新登录顶掉旧令牌」，探测还会把开通用的令牌顶掉（复查 S2）。
// 接入点停用、插件没启用时缓存里没有实例（只有手动测试会走到这里），才退回新副本——那时开通链路
// 本来就不用这个接入点，新副本登录不会和它抢令牌。
func probeSaved(ctx context.Context, e *endpointRow) ProbeResult {
	if inst, err := globals.ProvisionerForExisting(ctx, e.PluginName, e.ID); err == nil {
		return probeBound(ctx, e.PluginName, inst, e.Config)
	}
	return probeWith(ctx, e.PluginName, e.Config)
}

// probeBound 用一个插件实例探测一次。不落库。
func probeBound(ctx context.Context, pluginName string, bound plugin.Plugin, cfg map[string]string) ProbeResult {
	res := ProbeResult{PluginName: pluginName, ProbedAt: time.Now().Format(time.RFC3339)}
	prober, ok := bound.(plugin.EndpointProber)
	if !ok {
		res.Status = entity.EndpointHealthUnsupported
		res.Error = plugin.ErrProbeUnsupported.Error()
		return res
	}
	res.Supported = true
	pctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	start := time.Now()
	err := safeProbe(pctx, prober)
	res.LatencyMs = int(time.Since(start).Milliseconds())
	switch {
	case err == nil:
		res.OK = true
		res.Status = entity.EndpointHealthOK
	case isTimeout(pctx, err):
		logUpstreamErr(ctx, "探测「"+pluginName+"」", err, cfg)
		res.Status = entity.EndpointHealthTimeout
		res.Error = clip("连接超时或连不上："+upstreamErrText(err), 500)
	default:
		logUpstreamErr(ctx, "探测「"+pluginName+"」", err, cfg)
		res.Status = entity.EndpointHealthError
		res.Error = clip(upstreamErrText(err), 500)
	}
	return res
}

// 回给界面的上游错误不带上游的响应体原文（安全检查第 3 条）。插件的错误常常是「哪个接口 + 状态码 / 出了什么事 +
// 响应体原文」（truncate(body) 接在最后），原文里可能有账号信息、内部栈、内网服务的内容（测试未保存的配置能指向任意地址）。
// 以前只在「http 状态码后面跟着 { [ <」时去掉，正则不跨行，「响应不是 JSON」「解析失败」这类分支和纯文本 / 多行的
// 响应体都会原样回到界面。现在：
//   - 只留第一行（多行的后面多半是响应体、栈）；
//   - 「http NNN」后面的一律当响应体去掉（JSON、HTML、纯文本都算），我们自己写在后面的全角括号说明照留；
//   - 「响应解析失败 / 响应不是 JSON / 未返回 xx / 响应里没有 xx」这类标记后面接的原文去掉；
//   - 兜底：冒号后面直接是 JSON / HTML / XML 的，从那里截掉；最长 300 字。
//
// 原文只写日志（logUpstreamErr），日志里也去掉密钥（redactForLog）。
var (
	httpStatusRe = regexp.MustCompile(`http (\d{3})`)
	ownNoteRe    = regexp.MustCompile(`^\s*（[^）]*）`)
	bodyMarkerRe = regexp.MustCompile(`(响应解析失败|响应解析不了|响应不是 JSON( 对象)?|返回的不是 JSON|核验响应无法解析|响应缺[^:：]*|响应里没有[^:：]*|响应无[^:：]*|未返回[^:：]*|未拿到[^:：]*|登录凭证为空)\s*[:：]`)
	bodyStartRe  = regexp.MustCompile(`[:：]\s*[\{\[<]`)
)

// upstreamErrText 回给界面 / 落库的上游错误：只留「哪个接口、什么状态码 / 出了什么事」，不带上游响应体原文；
// 401 / 403 补一句排查方向。
func upstreamErrText(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if i := strings.IndexAny(msg, "\r\n"); i >= 0 {
		msg = strings.TrimSpace(msg[:i])
	}
	if loc := httpStatusRe.FindStringSubmatchIndex(msg); loc != nil {
		status, rest := msg[loc[2]:loc[3]], msg[loc[1]:]
		msg = msg[:loc[1]]
		if note := ownNoteRe.FindString(rest); note != "" {
			msg += strings.TrimSpace(note)
		} else if status == "401" || status == "403" {
			msg += "（认证失败：检查账号、密码或密钥）"
		}
		return clip(msg, 300)
	}
	if loc := bodyMarkerRe.FindStringIndex(msg); loc != nil {
		return clip(strings.TrimRight(msg[:loc[1]], ":： "), 300)
	}
	if loc := bodyStartRe.FindStringIndex(msg); loc != nil {
		msg = strings.TrimRight(msg[:loc[0]], ":： ")
	}
	return clip(msg, 300)
}

// secretKVRe 日志去密钥：JSON 里的 "xxx_secret":"…"、表单 / 查询串里的 password=…、请求头里的 Authorization: Bearer …
var secretKVRe = regexp.MustCompile(`(?i)("?[a-z0-9_-]*(?:pass|secret|token|pwd|api[_-]?key|access[_-]?key|authorization)[a-z0-9_-]*"?\s*[:=]\s*)(?:"[^"]*"|bearer\s+\S+|[^\s,&}"]+)`)

// secretNameHints 配置项名字里带这些的当密钥（与实例接入信息的口径一致）。
var secretNameHints = []string{"pass", "secret", "token", "key", "pwd"}

// redactForLog 写日志前去掉密钥：配置里密钥项的值（上游有时把它回显在响应体里）原样出现的地方，
// 以及「键=值 / "键":"值"」形式的密码、令牌。
func redactForLog(s string, cfg map[string]string) string {
	for k, v := range cfg {
		if len(v) < 4 || v == MaskValue {
			continue
		}
		lk := strings.ToLower(k)
		for _, h := range secretNameHints {
			if strings.Contains(lk, h) {
				s = strings.ReplaceAll(s, v, "******")
				break
			}
		}
	}
	return secretKVRe.ReplaceAllString(s, "${1}******")
}

// logUpstreamErr 上游错误的原文（含响应体）只写日志，供排查；界面上只给 upstreamErrText。
func logUpstreamErr(ctx context.Context, where string, err error, cfg map[string]string) {
	if err == nil {
		return
	}
	hlog.CtxWarnf(ctx, "delivery: %s 上游返回（原文，已去密钥）: %s", where, redactForLog(err.Error(), cfg))
}

// failUpstream 上游调用失败：原文写日志，界面上只回不带响应体的那句。
func failUpstream(ctx context.Context, c int, where string, err error, cfg map[string]string) *Fail {
	logUpstreamErr(ctx, where, err, cfg)
	return failErr(c, err)
}

// safeProbe 插件 panic 不能把定时任务带崩。
func safeProbe(ctx context.Context, p plugin.EndpointProber) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("插件探测异常: %v", r)
		}
	}()
	return p.ProbeEndpoint(ctx)
}

func isTimeout(ctx context.Context, err error) bool {
	// 拨号阶段被拦下的内网地址（netguard.PluginTransport）不是「连不上」，是配置不允许：记 error，文案原样给
	var blocked *httpx.BlockedDialError
	if errors.As(err, &blocked) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Op == "dial" {
		return true // 连接被拒 / 主机不可达：界面上同样显示「连不上」
	}
	return false
}

// recordProbe 把结果写进 provisioner_endpoint_health（不碰 provisioner_endpoints，见实体注释）。
func recordProbe(ctx context.Context, id int64, r ProbeResult, source string) {
	if id <= 0 || !dbReady() {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provisioner_endpoint_health AS h
		       (endpoint_id, status, latency_ms, last_error, consecutive_failures, last_probe_at, last_success_at, last_source, created_at, updated_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $5 OR $6 THEN 0 ELSE 1 END, NOW(), CASE WHEN $5 THEN NOW() END, $7, NOW(), NOW())
		ON CONFLICT (endpoint_id) DO UPDATE SET
		       status = EXCLUDED.status, latency_ms = EXCLUDED.latency_ms, last_error = EXCLUDED.last_error,
		       consecutive_failures = CASE WHEN $5 OR $6 THEN 0 ELSE h.consecutive_failures + 1 END,
		       last_probe_at = NOW(),
		       last_success_at = CASE WHEN $5 THEN NOW() ELSE h.last_success_at END,
		       last_source = EXCLUDED.last_source, updated_at = NOW()`,
		id, r.Status, r.LatencyMs, r.Error, r.OK, !r.Supported, source); err != nil {
		hlog.CtxWarnf(ctx, "delivery: 记录接入点 %d 探测结果失败: %v", id, err)
	}
}

// TestEndpoint 测试一个已保存的接入点（禁用的也能测），结果落库。
func TestEndpoint(ctx context.Context, id int64) (*ProbeResult, *Fail) {
	e, f := loadEndpoint(ctx, id)
	if f != nil {
		return nil, f
	}
	r := probeSaved(ctx, e)
	r.EndpointID, r.Title = e.ID, e.Title
	recordProbe(ctx, e.ID, r, ProbeSourceManual)
	return &r, nil
}

// TestConfig 测试一份还没保存的配置（新增 / 编辑弹窗里的「测试连接」）。不落库。
//
// endpointID > 0 时以库里那份配置为底合并（密钥字段前端回传的是掩码 ******，表示没改）。
// 但只要有任何非密钥的配置项和库里的不一样，就**不合并库里的密钥**：回传掩码的回 72916 要求重新填写，
// 没回传的密钥键也不从库里带。否则只有「测试连接」权限、没有修改权限的管理员可以带上 endpoint_id、
// 把地址换成自己的服务器、密钥留掩码，库里的上游密钥就会随探测请求发过去（复查 M2）。
// 出站地址照样过 SSRF 校验：和保存时同一道闸，不能借测试连接去探内网。
func TestConfig(ctx context.Context, pluginName string, cfg map[string]string, endpointID int64) (*ProbeResult, *Fail) {
	pluginName = strings.TrimSpace(pluginName)
	merged := map[string]string{}
	if endpointID > 0 {
		e, f := loadEndpoint(ctx, endpointID)
		if f != nil {
			return nil, f
		}
		if pluginName == "" {
			pluginName = e.PluginName
		}
		if pluginName != e.PluginName {
			return nil, fail(code.DeliveryInvalidRequest)
		}
		changed, secret, known := NonSecretChanged(pluginName, e.Config, cfg)
		if !known {
			return nil, fail(code.EndpointPluginInvalid)
		}
		for k, v := range e.Config {
			if changed && secret[k] {
				continue // 非密钥配置改了：库里的密钥一个都不带
			}
			merged[k] = v
		}
		if changed {
			for _, v := range cfg {
				if v == MaskValue {
					return nil, fail(code.EndpointSecretReentry)
				}
			}
		}
	}
	for k, v := range cfg {
		if v == MaskValue {
			continue
		}
		merged[k] = v
	}
	if _, ok := provisionerPlugin(pluginName); !ok {
		return nil, fail(code.EndpointPluginInvalid)
	}
	if err := netguard.ValidatePluginConfigURLs(ctx, merged); err != nil {
		return nil, failErr(code.DeliveryInvalidRequest, err)
	}
	r := probeWith(ctx, pluginName, merged)
	r.EndpointID = endpointID
	return &r, nil
}

// NonSecretChanged 一份要测试 / 保存的接入点配置 req 和库里存的 stored 比，有没有改动非密钥的配置项。
// 「测试未保存的配置」（复查 M2）和「修改接入点」（安全检查第 4 条）共用这一条规则：改了的话库里的密钥一个都不沿用，
// 密钥回传掩码（或修改时干脆没传）的要求重新填写（72916）——否则把地址换成别人的服务器、密钥留掩码，
// 库里的上游密钥就会随探测请求发过去。
//
// 只看 req 里带了的键；密钥项、回传掩码的跳过；库里没存的那一项（插件后来才加的配置项，比如「上游时区」）
// 按插件声明的默认值比——编辑弹窗回传的是默认值，不算改了。known=false 表示插件不存在或不是开通插件。
func NonSecretChanged(pluginName string, stored, req map[string]string) (changed bool, secret map[string]bool, known bool) {
	secret, defaults, known := configSchemaKeys(pluginName)
	if !known {
		return false, nil, false
	}
	for k, v := range req {
		if secret[k] || v == MaskValue {
			continue
		}
		s, has := stored[k]
		if !has {
			s = defaults[k]
		}
		if s != v {
			return true, secret, true
		}
	}
	return false, secret, true
}

// MaskValue 接口里回显密钥用的掩码（与 provendpoint 一致）。
const MaskValue = "******"

// configSchemaKeys 插件 ConfigSchema 里标记 Secret 的键（与 provendpoint 掩码同一口径），以及各项的默认值。
// ok 为 false 表示拿不到插件 schema，判断不了哪些是密钥。
func configSchemaKeys(pluginName string) (secret map[string]bool, defaults map[string]string, ok bool) {
	secret, defaults = map[string]bool{}, map[string]string{}
	p, ok := provisionerPlugin(pluginName)
	if !ok {
		return secret, defaults, false
	}
	for _, f := range p.Manifest().ConfigSchema {
		if f.Secret {
			secret[f.Key] = true
		}
		if f.Default != "" {
			defaults[f.Key] = f.Default
		}
	}
	return secret, defaults, true
}

// TestAllEndpoints 「全部测试连接」：探全部已启用的接入点，结果落库。
func TestAllEndpoints(ctx context.Context) ([]ProbeResult, *Fail) {
	if !dbReady() {
		return nil, fail(code.SystemError)
	}
	ids, err := enabledEndpointIDs(ctx)
	if err != nil {
		return nil, fail(code.SystemError)
	}
	return probeMany(ctx, ids, ProbeSourceManual), nil
}

func enabledEndpointIDs(ctx context.Context) ([]int64, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id FROM provisioner_endpoints WHERE enabled ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out, rows.Err()
}

// probeMany 并发探测一批接入点（最多 probeParallel 个同时），按传入顺序返回。
func probeMany(ctx context.Context, ids []int64, source string) []ProbeResult {
	out := make([]ProbeResult, len(ids))
	sem := make(chan struct{}, probeParallel)
	var wg sync.WaitGroup
	for i, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, id int64) {
			defer wg.Done()
			defer func() { <-sem }()
			e, f := loadEndpoint(ctx, id)
			if f != nil {
				out[i] = ProbeResult{EndpointID: id, Status: entity.EndpointHealthError, Error: "接入点不存在"}
				return
			}
			r := probeSaved(ctx, e)
			r.EndpointID, r.Title = e.ID, e.Title
			recordProbe(ctx, e.ID, r, source)
			out[i] = r
		}(i, id)
	}
	wg.Wait()
	return out
}

// ProbeIntervalMinutes 定时探测间隔（分钟）；0 = 关闭。读后台「系统配置」，没配用 5。
func ProbeIntervalMinutes(ctx context.Context) int {
	if !dbReady() {
		return DefaultProbeMinutes
	}
	v := strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, ProbeIntervalKey))
	if v == "" {
		return DefaultProbeMinutes
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return DefaultProbeMinutes
	}
	if n > 1440 {
		n = 1440
	}
	return n
}

// RunScheduledProbes 定时探测一轮（cron 每分钟调一次）：挑出距上次探测已超过间隔的
// 已启用接入点（插件本身也要启用），先认领再探测。返回探了几个。
//
// 多副本安全：认领是一条 INSERT … ON CONFLICT DO UPDATE … WHERE 过期，
// 同一时刻两个副本只有一个能把 last_probe_at 推到 now()，另一个拿不到这一行。
func RunScheduledProbes(ctx context.Context) int { return runScheduledProbes(ctx, nil) }

// runScheduledProbes only 非空时只考虑这些接入点（测试用：不去碰库里别的接入点）。
func runScheduledProbes(ctx context.Context, only []int64) int {
	if !dbReady() {
		return 0
	}
	mins := ProbeIntervalMinutes(ctx)
	if mins <= 0 {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH due AS (
		    SELECT e.id FROM provisioner_endpoints e
		      LEFT JOIN provisioner_endpoint_health h ON h.endpoint_id = e.id
		     WHERE e.enabled
		       AND ($4::bigint[] IS NULL OR e.id = ANY($4::bigint[]))
		       AND NOT (e.plugin_name = ANY($5::text[]))
		       AND (h.last_probe_at IS NULL OR h.last_probe_at < NOW() - make_interval(mins => $1))
		     ORDER BY h.last_probe_at NULLS FIRST, e.id
		     LIMIT $2)
		INSERT INTO provisioner_endpoint_health AS h (endpoint_id, last_probe_at, last_source, created_at, updated_at)
		SELECT id, NOW(), $3, NOW(), NOW() FROM due
		ON CONFLICT (endpoint_id) DO UPDATE SET last_probe_at = NOW(), last_source = EXCLUDED.last_source
		 WHERE h.last_probe_at IS NULL OR h.last_probe_at < NOW() - make_interval(mins => $1)
		RETURNING h.endpoint_id`, mins, probeBatch, ProbeSourceSchedule, only, loginProbeSkipped(ctx))
	if err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxWarnf(ctx, "delivery: 认领定时探测失败: %v", err)
		}
		return 0
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	// 插件整体停用的接入点不探（停用 = 管理员不想让它对外发请求）；认领照样推进，免得每分钟重挑
	kept := ids[:0]
	for _, id := range ids {
		if e, f := loadEndpoint(ctx, id); f == nil && pluginEnabled(e.PluginName) {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		return 0
	}
	res := probeMany(ctx, kept, ProbeSourceSchedule)
	for _, r := range res {
		if !r.OK && r.Supported {
			hlog.CtxWarnf(ctx, "delivery: 接入点 %d（%s）探测失败 status=%s: %s", r.EndpointID, r.Title, r.Status, r.Error)
		}
	}
	return len(res)
}

// loginProbeSkipped 定时探测要跳过的插件：探测每次都得重新登录上游的（plugin.ProbeLoginEachTime），
// 除非系统配置 delivery.endpoint_probe_login=1。不认领它们，接入点页上「上次探测」停在手动测试那次。
func loginProbeSkipped(ctx context.Context) []string {
	out := []string{}
	if strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, ProbeLoginKey)) == "1" {
		return out
	}
	for _, p := range plugin.ByType(plugin.TypeProvisioner) {
		if l, ok := p.(plugin.ProbeLoginEachTime); ok && l.ProbeLogsInEachTime() {
			out = append(out, p.Manifest().Name)
		}
	}
	return out
}

// pluginEnabled 插件开关开着。不看授权：开通类收费插件授权不可用时只停新开通，已开通的实例还在用这些接入点（Q71），
// 照样要探；和开通链路共用同一个缓存实例（ProvisionerForExisting），不会新登录抢令牌。
func pluginEnabled(name string) bool {
	return globals.PluginManager != nil && globals.PluginManager.SwitchedOn(name)
}
