// Package provendpoint provisioner 接入点管理接口。
// 手写路由，见 internal/app/common_routes.go 注册（AdminJWTAuth）。
//
// 同一 provisioner 插件可建多个接入点（多 PVE 集群/多魔方云上游），
// 配置键集与插件 ConfigSchema 一致。Secret 字段读接口掩码回显，
// 更新时收到掩码值保留旧值。
package provendpoint

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/delivery_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const maskValue = "******"

// secretKeys 取插件 ConfigSchema 里标记 Secret 的键集。
//
// 第二个返回值表示"这份键集是否可信"：插件没注册/已下架时拿不到 ConfigSchema，
// 返回 false。调用方**必须**据此把整份 config 掩掉 —— 以前这里静默返回空集合，
// 于是一个禁用掉的渠道插件，它的接入点 API Key / 密钥就会在列表接口里明文回显。
func secretKeys(pluginName string) (map[string]bool, bool) {
	out := map[string]bool{}
	p, ok := plugin.Get(pluginName)
	if !ok {
		return out, false
	}
	for _, f := range p.Manifest().ConfigSchema {
		if f.Secret {
			out[f.Key] = true
		}
	}
	return out, true
}

// validProvisioner 插件存在、是 provisioner 且支持接入点（Configurable）。
func validProvisioner(name string) bool {
	p, ok := plugin.Get(name)
	if !ok || p.Manifest().Type != plugin.TypeProvisioner {
		return false
	}
	_, ok = p.(plugin.Configurable)
	return ok
}

type endpointRow struct {
	Id         int64             `json:"id"`
	PluginName string            `json:"plugin_name"`
	Title      string            `json:"title"`
	Config     map[string]string `json:"config"`
	Enabled    bool              `json:"enabled"`
	CreatedAt  string            `json:"created_at"`
	// 交付模块附加的字段（插件名称、API 地址、通讯状态、绑定可用区、镜像数…），平铺在同一层
	*delivery_service.EndpointExtras
}

// List GET /v1/admin/provisioner-endpoints?plugin_name=
func List(ctx context.Context, c *app.RequestContext) {
	q := `SELECT id, plugin_name, title, config, enabled, to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
	      FROM provisioner_endpoints`
	args := []any{}
	if pn := c.Query("plugin_name"); pn != "" {
		q += ` WHERE plugin_name = $1`
		args = append(args, pn)
	}
	q += ` ORDER BY plugin_name, id`
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	defer rows.Close()
	list := []endpointRow{}
	keys := []delivery_service.EndpointKey{}
	for rows.Next() {
		var r endpointRow
		var cfgRaw []byte
		if err := rows.Scan(&r.Id, &r.PluginName, &r.Title, &cfgRaw, &r.Enabled, &r.CreatedAt); err != nil {
			continue
		}
		cfg := map[string]string{}
		_ = sonic.Unmarshal(cfgRaw, &cfg)
		// Secret 掩码。拿不到插件 schema 时无法判断哪些键是密钥，
		// 一律全掩（宁可让页面少显示，也不能明文吐凭据）。
		secrets, known := secretKeys(r.PluginName)
		// 交付字段里的「API 地址」：只在能确认它不是密钥时给（同上，插件不在就不给）
		addr := map[string]string{}
		for _, k := range []string{"base_url", "api_url"} {
			if known && !secrets[k] {
				addr[k] = cfg[k]
			}
		}
		keys = append(keys, delivery_service.EndpointKey{ID: r.Id, PluginName: r.PluginName, Config: addr})
		for k := range cfg {
			if cfg[k] == "" {
				continue
			}
			if !known || secrets[k] {
				cfg[k] = maskValue
			}
		}
		r.Config = cfg
		list = append(list, r)
	}
	rows.Close()
	extras := delivery_service.EndpointExtrasFor(ctx, keys)
	for i := range list {
		list[i].EndpointExtras = extras[list[i].Id]
	}
	utils.SuccessPage(ctx, c, code.Success, int64(len(list)), list)
}

type saveBody struct {
	PluginName string            `json:"plugin_name"`
	Title      string            `json:"title"`
	Config     map[string]string `json:"config"`
	Enabled    *bool             `json:"enabled"`
}

// Create POST /v1/admin/provisioner-endpoints
func Create(ctx context.Context, c *app.RequestContext) {
	var b saveBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.Title = strings.TrimSpace(b.Title)
	if b.Title == "" || !validProvisioner(b.PluginName) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if b.Config == nil {
		b.Config = map[string]string{}
	}
	// 出站地址过 SSRF 校验（base_url / api_url）：接入点配置同样是后台自由填的，
	// 它会被 provisioner 插件直接拿去发请求。理由同 plugin.SaveConfig。
	if err := netguard.ValidatePluginConfigURLs(ctx, b.Config); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	cfgRaw, _ := sonic.Marshal(b.Config)
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled)
		VALUES ($1, $2, $3::jsonb, $4)`, b.PluginName, b.Title, string(cfgRaw), enabled); err != nil {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Update PUT /v1/admin/provisioner-endpoints/:id
// Config 里的掩码值（******）保留库中旧值；plugin_name 不允许改。
func Update(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var b saveBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	var pluginName string
	var oldRaw []byte
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT plugin_name, config FROM provisioner_endpoints WHERE id = $1`, id).
		Scan(&pluginName, &oldRaw); err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	oldCfg := map[string]string{}
	_ = sonic.Unmarshal(oldRaw, &oldCfg)
	// 非密钥项改了（比如地址），库里的密钥就不能沿用：密钥回传掩码、或者干脆没传而库里存着的，要求重新填写，
	// 什么都不改（安全检查第 4 条，与「测试连接」同一条规则）。否则把地址换成别人的服务器、密钥留掩码，保存以后
	// 定时探测就会带着库里的上游密钥去连新地址。只改标题 / 启停、配置没变的不受影响。
	if changed, secret, known := delivery_service.NonSecretChanged(pluginName, oldCfg, b.Config); known && changed {
		for k := range secret {
			v, sent := b.Config[k]
			if (sent && v == maskValue) || (!sent && oldCfg[k] != "") {
				utils.Error(ctx, c, code.EndpointSecretReentry)
				return
			}
		}
	}
	// 以旧配置为基底做合并，而不是拿请求里的 config 整份覆盖。
	//
	// 覆盖语义下，前端只要漏传一个键（新增字段前端还没跟上、某个 tab 没渲染、
	// 或者调用方只想改 title 而没带 config），那个键就被静默删掉了——
	// 表现是接入点某天突然"配置丢了"，且没有任何操作痕迹指向这次保存。
	// PUT 一份完整对象是理想情况，但这里的真实调用方是一个逐步演进的后台表单，
	// 合并才是安全的那个方向：漏传 = 不改。要清空某个键，显式传空串。
	merged := make(map[string]string, len(oldCfg)+len(b.Config))
	for k, v := range oldCfg {
		merged[k] = v
	}
	for k, v := range b.Config {
		// 掩码值代表"这个密钥我没改"，回填旧值
		if v == maskValue {
			continue
		}
		merged[k] = v
	}
	// 校验的是**合并后**的配置：只改 title 的请求不带 config，
	// 合并后仍是库里那份地址，校验一次不会误伤；而改了地址的请求必须过闸。
	if err := netguard.ValidatePluginConfigURLs(ctx, merged); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	cfgRaw, _ := sonic.Marshal(merged)
	sets := `config = $2::jsonb, updated_at = NOW()`
	args := []any{id, string(cfgRaw)}
	if t := strings.TrimSpace(b.Title); t != "" {
		sets += `, title = $` + strconv.Itoa(len(args)+1)
		args = append(args, t)
	}
	if b.Enabled != nil {
		sets += `, enabled = $` + strconv.Itoa(len(args)+1)
		args = append(args, *b.Enabled)
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`UPDATE provisioner_endpoints SET `+sets+` WHERE id = $1`, args...); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	globals.InvalidateEndpointCache(id)
	utils.Ok(ctx, c, code.Success, nil)
}

// Delete DELETE /v1/admin/provisioner-endpoints/:id
// 有存活实例仍路由到该接入点时拒绝删除（删了动词转发会打到错误配置）。
func Delete(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var refs int
	// 引用计数查失败必须 fail-closed：原来忽略 err，扫描不到值时 refs 保持 0，
	// 于是"数据库抖了一下"和"真的没有实例在用"变成同一个结果——
	// 接入点被删掉，那些实例的开通/停机/退订动词就再也发不出去了。
	// 这里 extra->>'endpoint_id' 还带 ::bigint 转换，某行 extra 里塞了非数字
	// 就会整条查询报错，正是最容易踩中的那种失败。
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM service_instances
		WHERE deleted_at IS NULL AND status <> 4
		  AND (extra->>'endpoint_id')::bigint = $1`, id).Scan(&refs); err != nil {
		hlog.CtxErrorf(ctx, "provendpoint: 统计接入点 %d 的实例引用失败，拒绝删除: %v", id, err)
		utils.Error(ctx, c, code.EndpointInUse)
		return
	}
	if refs > 0 {
		utils.Error(ctx, c, code.EndpointInUse)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM provisioner_endpoints WHERE id = $1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	globals.InvalidateEndpointCache(id)
	utils.Ok(ctx, c, code.Success, nil)
}
