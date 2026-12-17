// Package setup 首次部署的配置引导。
//
// 空系统部署完，管理员面对的是一个什么都没有的后台：没有商品、没有支付方式、
// 没有开通渠道，站点信息还是空的。引导要回答的是「我现在该做什么」。
//
// 状态**尽量从实际数据推导**，不另存一份「已完成」标记：
// 管理员完全可能不走向导、直接去商品页建了商品，这时向导必须自动打勾。
// 存标记的话就会出现「明明配好了，向导还说没配」——那比没有向导更让人困惑。
//
// 唯一存标记的是「改密码」：密码是否被改过没法从哈希推导，
// 所以 seed --minimal 建号时在 admins.extra 里打一个 must_change_password。
package setup

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgconn"
)

// Step 一个引导步骤。
type Step struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
	Done  bool   `json:"done"`
	// Required 为 true 时未完成会阻断后续步骤（目前只有授权）。
	Required bool `json:"required"`
	// Path 该步骤对应的配置页，前端直接跳过去。
	//
	// **必须是控制台真实存在的路由**（前端 src/utils/menu-util.ts 里的 path）。
	// 这里写错不会有任何编译期或运行期报错，只会让点击的人掉进 404 页面 ——
	// 「授权激活」这一条就这么错过一次（写成 /system/license，当时的真实路由是 /sys/license），
	// 而它恰恰是新装系统的第一步。前端跳转前会再校验一次路由存在性作为兜底；
	// 两个仓库并排检出时 setup_paths_test.go 会逐条核对。
	Path string `json:"path"`
	// Detail 未完成时的具体缺口，比如「支付插件均未配置」
	Detail string `json:"detail"`
}

// Status GET /v1/admin/setup/status
func Status(ctx context.Context, c *app.RequestContext) {
	steps := []Step{
		licenseStep(ctx),
		passwordStep(ctx, utils.CurrentAdminID(c)),
		siteStep(ctx),
		paymentStep(ctx),
		provisionerStep(ctx),
		productStep(ctx),
	}
	done := 0
	blocked := false
	for i := range steps {
		if steps[i].Done {
			done++
			continue
		}
		// 必做步骤未完成时，后面的步骤即使数据齐了也不算数——
		// 授权没激活，配再多商品也开不了张。
		if steps[i].Required {
			blocked = true
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"steps":     steps,
		"total":     len(steps),
		"done":      done,
		"completed": done == len(steps),
		"blocked":   blocked,
		// 部署自检：反代少配了什么。与上面的步骤不同，这些不是"还没做的配置"，
		// 而是"已经在坏了但不会报错的东西"，所以配完之后也要继续报。
		"deploy_issues": deployIssues(ctx),
	})
}

// DeployIssue 一条部署问题：怎么了、有什么后果、怎么改。
type DeployIssue struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// Fix 直接给出要往站点配置里加的那一行/那一段，让管理员能照抄。
	Fix   string `json:"fix"`
	Count int64  `json:"count"`
	// Level 醒目程度：error（红色，比如数据库缺表）；空 = warning（黄色，反代少配了什么）。
	Level string `json:"level,omitempty"`
}

// DeployIssueMissingTables 数据库缺表（关了自动迁移、升级时没跑 smart migrate，主人 Q72）。
const DeployIssueMissingTables = "db_missing_tables"

// deployIssues 把探针的观测翻译成"照着改就能好"的说明。
//
// 这里不做任何判断，只翻译 —— 判定逻辑在 biz/middleware/deploy_probe.go，
// 而"该怎么改"属于面向管理员的话术，放在 handler 层。
func deployIssues(ctx context.Context) []DeployIssue {
	out := []DeployIssue{}
	// 数据库缺表放最前面、标红：它比反代少一行严重得多——用到这些表的页面和定时任务一直在报错。
	// 判据是启动时对着迁移清单查的（internal/globals/schema_check.go），缺过的每次打开都重查，跑完 smart migrate 自己消失。
	if missing := globals.MissingTables(ctx); len(missing) > 0 {
		out = append(out, DeployIssue{
			Key:    DeployIssueMissingTables,
			Level:  "error",
			Count:  int64(len(missing)),
			Title:  "数据库缺表：请先运行 smart migrate",
			Detail: globals.SchemaHint(missing) + "怎么办：" + globals.SchemaFix,
			Fix:    globals.SchemaFixCommand,
		})
	}
	for _, sig := range middleware.DeployProbeRead() {
		switch sig.Key {
		case middleware.DeployIssueForwardedProto:
			out = append(out, DeployIssue{
				Key:   sig.Key,
				Count: sig.Count,
				Title: "反向代理没有传协议头（X-Forwarded-Proto）",
				Detail: "24 小时内有 " + strconv.FormatInt(sig.Count, 10) + " 次请求来自本站的 https 页面，" +
					"但反代没告诉后端这是 https。后果：登录 Cookie 不带 Secure 标记、" +
					"支付回调与跳转地址会拼成 http（收不到回调）。",
				Fix: "在站点配置的 location 里加一行： proxy_set_header X-Forwarded-Proto $scheme;",
			})
		case middleware.DeployIssueWebSocket:
			out = append(out, DeployIssue{
				Key:   sig.Key,
				Count: sig.Count,
				Title: "反向代理没有传 WebSocket 升级头",
				Detail: "24 小时内有 " + strconv.FormatInt(sig.Count, 10) + " 次 WebSocket 连接被降级成了普通请求" +
					"（最近一次 " + sig.Sample + "）。后果：控制台的实时刷新退回 60 秒轮询、" +
					"云主机的远程控制台连不上。",
				Fix: "为 /api/v1/ws、/api/v1/admin/ws、/api/v1/console/ws/ 三个路径加上：" +
					"proxy_http_version 1.1; proxy_set_header Upgrade $http_upgrade; " +
					"proxy_set_header Connection \"upgrade\"; proxy_read_timeout 3600s;",
			})
		}
	}
	// 前置 CDN 未配可信网段：判据在 proxy_probe，同属部署问题，一并报出来。
	// 原先它只在「客户健康」页显示 —— 那是最不可能有人去找部署问题的地方。
	if p := middleware.ProxyProbeRead(); p.Count > 0 {
		out = append(out, DeployIssue{
			Key:   "trusted_proxy",
			Title: "前置 CDN / 负载均衡未配可信网段",
			Detail: "24 小时内有 " + strconv.FormatInt(p.Count, 10) + " 次请求的来源 IP 被记成了代理节点" +
				"（见过的对端：" + strings.Join(p.Peers, "、") + "）。后果：登录限流把所有人算成同一个人，" +
				"审计日志、风控、在线列表里的 IP 全部失真。",
			Fix: "把上面这些对端所属的 CDN 回源网段（CDN 服务商一般有公布，节点不止一个）填进可信名单后重启：" +
				"Docker 部署改 .env 的 TRUSTED_PROXY_CIDRS 并重启前端网关；宝塔/单文件部署改 smart.conf 的 " +
				"APP_SECURITY_TRUSTED_PROXY_CIDRS（空格分隔，可填单个 IP）并重启程序。",
			Count: p.Count,
		})
	}
	return out
}

// licenseStep 授权码（可选）。
//
// 不激活也能用全部功能：授权只管在线更新和收费插件，所以这一步永远不是必做。
func licenseStep(_ context.Context) Step {
	st := Step{
		// 不能以 license 结尾：宝塔站点默认规则会把这类网址在 nginx 拦成 404
		Key: "license", Title: "授权码（可选）", Path: "/sys/authorization",
		Desc: "激活授权码（免费的社区授权码就行）后可以在线更新、使用收费插件；不激活也能使用全部功能",
	}
	m := license.Global()
	if m == nil {
		// 未启用授权（从源码自建的部署）。这一步不适用，标记完成 ——
		// 否则引导条会一直显示"还差 1 步"，而那一步永远做不完。
		st.Done = true
		st.Desc = "本部署未启用授权（全部功能照常；在线更新和收费插件需要启用授权并激活）"
		return st
	}
	s := m.Status()
	switch s.State {
	case license.StateActive:
		st.Done = true
		st.Detail = s.Licensee
		if s.ExpiresAt > 0 {
			st.Detail += "（证书到期 " + time.Unix(s.ExpiresAt, 0).Format("2006-01-02") + "）"
		}
	default:
		// 没激活 / 宽限中 / 授权不可用：把原因直接写进引导条 —— 管理员通常只看这一条。
		st.Detail = s.Message
	}
	return st
}

// passwordStep 修改初始密码。
//
// --minimal 生成的随机密码在部署日志里明文出现过，不改掉等于留了一把明文钥匙。
func passwordStep(ctx context.Context, adminID int64) Step {
	s := Step{
		// Path 必须是控制台里真实存在的路由。/account/profile 在前端不存在，
		// 点向导里的「修改初始密码」直接落到 404——而这一步偏偏是安全上最要紧的一步。
		Key: "password", Title: "修改初始密码", Path: "/user/profile",
		Desc: "初始密码在部署日志里明文出现过，务必改掉",
	}
	if adminID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		s.Done = true // 拿不到身份时不误报未完成
		return s
	}
	var raw string
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(extra::text, '{}') FROM admins WHERE id = $1`, adminID).Scan(&raw)
	if err != nil {
		hlog.CtxWarnf(ctx, "[SETUP] 读取管理员标记失败: %v", err)
		s.Done = true
		return s
	}
	var ex struct {
		MustChangePassword bool `json:"must_change_password"`
	}
	if err := sonic.Unmarshal([]byte(raw), &ex); err != nil {
		hlog.Warnf("setup status: 初始密码标记 JSON 无法解析: %v", err)
	}
	s.Done = !ex.MustChangePassword
	if !s.Done {
		s.Detail = "仍在使用部署时生成的初始密码"
	}
	return s
}

// siteStep 站点信息。只要求最基本的站点名称——
// 把十几个配置项全设成必填，管理员会直接放弃走向导。
func siteStep(ctx context.Context) Step {
	s := Step{
		Key: "site", Title: "站点信息", Path: "/site/content",
		Desc: "站点名称、Logo、备案号、客服联系方式",
	}
	var filled int
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM site_configs
		WHERE config_key = 'site.name' AND COALESCE(config_value, '') <> ''`).Scan(&filled); err != nil {
		hlog.CtxWarnf(ctx, "[SETUP] 读取站点配置失败: %v", err)
		return s
	}
	s.Done = filled > 0
	if !s.Done {
		s.Detail = "站点名称尚未填写"
	}
	return s
}

// paymentStep 至少一个可用的支付方式。
//
// 判定是「启用 且 必填项齐了」：只启用不配置的插件在下单时才会失败，
// 而那时客户已经在付款页上了。
func paymentStep(ctx context.Context) Step {
	s := Step{
		Key: "payment", Title: "支付方式", Path: "/platform/plugins",
		Desc: "至少配好一种收款方式，否则客户下单后付不了款",
	}
	n, err := countReadyPlugins(ctx, "payment")
	if err != nil {
		hlog.CtxWarnf(ctx, "[SETUP] 统计支付插件失败: %v", err)
		return s
	}
	s.Done = n > 0
	if !s.Done {
		s.Detail = "没有已启用且配置完整的支付插件"
	}
	return s
}

// provisionerStep 至少一个可用的开通渠道。
//
// 除插件全局配置外，接入点（provisioner_endpoints）也算数：
// 商品可以指定 endpoint_id，那种情况下插件本身不需要全局配置。
func provisionerStep(ctx context.Context) Step {
	s := Step{
		Key: "provisioner", Title: "开通渠道", Path: "/platform/plugins",
		Desc: "配好资源开通渠道，否则客户付款后开不出机器",
	}
	n, err := countReadyPlugins(ctx, "provisioner")
	if err != nil {
		hlog.CtxWarnf(ctx, "[SETUP] 统计开通插件失败: %v", err)
		return s
	}
	if n == 0 {
		var eps int
		_ = globals.DB.Pool.QueryRow(ctx,
			`SELECT COUNT(*) FROM provisioner_endpoints WHERE enabled = true`).Scan(&eps)
		n = eps
	}
	s.Done = n > 0
	if !s.Done {
		s.Detail = "没有已启用且配置完整的开通插件或接入点"
	}
	return s
}

// productStep 第一个上架商品。
func productStep(ctx context.Context) Step {
	s := Step{
		Key: "product", Title: "第一个商品", Path: "/catalog/products",
		Desc: "建一个商品并配好计价方案，客户才有东西可买",
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM products p
		WHERE p.deleted_at IS NULL AND p.status = 1
		  AND EXISTS (SELECT 1 FROM pricing_plans pp
		              WHERE pp.product_id = p.id AND pp.deleted_at IS NULL AND pp.status = 1)`).Scan(&n); err != nil {
		hlog.CtxWarnf(ctx, "[SETUP] 统计商品失败: %v", err)
		return s
	}
	s.Done = n > 0
	if !s.Done {
		s.Detail = "还没有「已上架且配了计价方案」的商品"
	}
	return s
}

// countReadyPlugins 数「已启用且必填项齐全」的插件。
//
// 必填项来自插件自己的 ConfigSchema，不在这里硬编码字段名：
// 插件加一个必填项，这里要跟着改就迟早会漏——而漏掉的后果是
// 向导显示「已配置」，客户下单时才发现付不了款。
func countReadyPlugins(_ context.Context, kind string) (int, error) {
	if globals.PluginManager == nil {
		return 0, nil
	}
	ready := 0
	for _, p := range plugin.ByType(plugin.Type(kind)) {
		mf := p.Manifest()
		if !globals.PluginManager.IsEnabled(mf.Name) {
			continue
		}
		cfg := globals.PluginManager.Config(mf.Name)
		complete := true
		for _, f := range mf.ConfigSchema {
			if f.Required && strings.TrimSpace(cfg[f.Key]) == "" {
				complete = false
				break
			}
		}
		if complete {
			ready++
		}
	}
	return ready, nil
}

// DismissPasswordStep POST /v1/admin/setup/password-done
//
// 只**查询**标记是否已被清掉，不再自己去清。
//
// 原先这里是一条无条件的 UPDATE：任何管理员点一下就把 must_change_password 抹了，
// 向导立刻打勾——而初始密码一个字符都没改。那把在部署日志里明文出现过的密码
// 就这样带着一个"已完成"的对勾留在生产上，这一步等于一个装饰。
//
// 现在标记的唯一清除者是自助改密接口 PUT /api/v1/admin/password
// （见 biz/handler/adminentry/password.go），它校验旧密码 + 强度之后
// 和写新哈希在同一条 UPDATE 里清掉标记。密码没真改，这里就一直返回未完成。
func DismissPasswordStep(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	step := passwordStep(ctx, adminID)
	if !step.Done {
		hlog.CtxWarnf(ctx, "[SETUP] 管理员 %d 试图跳过改密步骤，但初始密码尚未更换", adminID)
		utils.Error(ctx, c, code.AdminPasswordExpired)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"done": true})
}

// MarkMustChangePassword 给指定管理员打上「仍在用初始密码」标记。
// 由 seed --minimal 在创建超管时调用。
func MarkMustChangePassword(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, adminID int64) error {
	_, err := db.Exec(ctx, `
		UPDATE admins
		SET extra = COALESCE(extra, '{}'::jsonb) || '{"must_change_password": true}'::jsonb
		WHERE id = $1`, adminID)
	return err
}
