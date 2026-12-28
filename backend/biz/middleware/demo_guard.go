package middleware

import (
	"context"
	"path"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DemoRouteRule 演示站允许放行的一条管理端写接口规则（方法 + 精确路径段模式）。
// 路径里的 :param 只匹配单个非空路径段，不做宽前缀放行，避免误放行同前缀下的危险子路径。
type DemoRouteRule struct {
	Method  string
	Pattern string
}

// DemoGuard 演示站保护（#124 cont-10）：管理端改为「默认拒绝，按清单放行」，并拦截敏感读取。
//
// 演示站公开的后台账号拥有完整权限，不能靠黑名单追着堵：
//   - 所有管理端写操作（POST/PUT/DELETE/PATCH 及其他非读方法）默认拒绝，只有列入
//     demoAllowedAdminWrites 的演示安全操作才放行（登录退出、铃铛已读、每日重置会清空且不触发
//     真实外网支付/上游开通的本地业务操作；绝不触碰 keepTables 商品/定价/规格/优惠券模板、
//     账号/权限/配置/插件/证书/更新/备份/代登录/上游实例绑定）。
//   - 管理端读操作（GET/HEAD）默认放行以便访客浏览后台页面，但显式拦截会泄露全库明文
//     配置/口令、宿主机日志/目录、完整实名证件、实例密码/控制台/SSL 私钥、工单附件或后台入口码的接口。
//   - 同时校验规范化后的请求路径与 Hertz 路由模板 c.FullPath()，并拒绝携带 ? / \ / %3f / %5c 的管理端路径，
//     防止路径编码解析差异绕过中间件。
//   - 仅在证书带 FeatureDemo 时生效，正式客户站不受任何影响。
func DemoGuard() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if !license.DemoMode() {
			c.Next(ctx)
			return
		}
		rawPath := string(c.Request.URI().Path())
		origPath := string(c.Request.URI().PathOriginal())
		fullPath := c.FullPath()
		method := string(c.Request.Method())
		if !isDemoBlocked(rawPath, origPath, fullPath, method) {
			c.Next(ctx)
			return
		}
		hlog.CtxWarnf(ctx, "[DEMO] 演示站拒绝受限管理操作: %s %s (route=%s)", method, rawPath, fullPath)
		utils.Error(ctx, c, code.DemoReadOnlyAdmin)
		c.Abort()
	}
}

// DemoAllowedAdminWrites 返回演示站放行的管理端写操作白名单（只读副本，供路由一致性测试校验）。
func DemoAllowedAdminWrites() []DemoRouteRule {
	out := make([]DemoRouteRule, len(demoAllowedAdminWrites))
	copy(out, demoAllowedAdminWrites)
	return out
}

// demoAllowedAdminWrites 演示站管理端写操作白名单。
// 新增接口如果不在此表内，演示站默认拦截，不会因遗漏而放开高危入口。
//
// 收口原则（必须同时满足）：
//  1. 不修改 demo_service.keepTables（商品/定价/规格/优惠券模板/配置/插件等每日重置不还原的表）；
//  2. 不触发真实支付渠道退款/查单、上游云厂商开通/绑定、外部邮件/短信/Webhook（通知层另设 DemoMode 熔断）；
//  3. 不签发客户代登录 JWT（防止借用户端接口绕过管理端限制操作实例）。
var demoAllowedAdminWrites = []DemoRouteRule{
	// 登录与会话
	{Method: "POST", Pattern: "/api/v1/admin/login"},
	{Method: "POST", Pattern: "/api/v1/admin/logout"},
	{Method: "POST", Pattern: "/api/v1/admin/messages/read-all"},

	// 订单、账单与本地财务审批（全部在每日重置清空范围；不含支付确认/余额支付/调价取消的网关查单与上游开通，
	// 审批中心按安全类型显式放行，绝不放行 refund / offline_payment 的 approve）
	{Method: "POST", Pattern: "/api/v1/admin/orders"},
	{Method: "PUT", Pattern: "/api/v1/admin/orders/:id"},
	{Method: "POST", Pattern: "/api/v1/admin/invoices"},
	{Method: "POST", Pattern: "/api/v1/admin/invoices/:id/adjust"},
	{Method: "POST", Pattern: "/api/v1/admin/invoices/:id/void"},
	{Method: "POST", Pattern: "/api/v1/admin/refunds/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/withdrawal/:id/approve"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/fapiao/:id/approve"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/withdrawal/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/fapiao/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/refund/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/approvals/offline_payment/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/fapiao-requests/:id/issue"},
	{Method: "POST", Pattern: "/api/v1/admin/fapiao-requests/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/withdrawals/:id/approve"},
	{Method: "POST", Pattern: "/api/v1/admin/withdrawals/:id/reject"},

	// 客户、租户、余额、工单、实名人工审核与代理审核（均在每日重置清空范围；不含代登录、AI 建议与附件上传）
	{Method: "POST", Pattern: "/api/v1/admin/users"},
	{Method: "PUT", Pattern: "/api/v1/admin/users/:id"},
	{Method: "PATCH", Pattern: "/api/v1/admin/users/:user_id"},
	{Method: "POST", Pattern: "/api/v1/admin/users/:user_id/reset-password"},
	{Method: "PUT", Pattern: "/api/v1/admin/tenants/:id"},
	{Method: "PUT", Pattern: "/api/v1/admin/tenants/:id/profile"},
	{Method: "POST", Pattern: "/api/v1/admin/tenants/:id/freeze"},
	{Method: "POST", Pattern: "/api/v1/admin/tenants/:id/unfreeze"},
	{Method: "POST", Pattern: "/api/v1/admin/tenants/:id/notes"},
	{Method: "PUT", Pattern: "/api/v1/admin/tenants/:id/notes/:note_id"},
	{Method: "DELETE", Pattern: "/api/v1/admin/tenants/:id/notes/:note_id"},
	{Method: "POST", Pattern: "/api/v1/admin/tenants/:id/real-name-status"},
	{Method: "POST", Pattern: "/api/v1/admin/asset-accounts/:id/adjust"},
	{Method: "POST", Pattern: "/api/v1/admin/asset-accounts/:id/freeze"},
	{Method: "POST", Pattern: "/api/v1/admin/asset-accounts/:id/unfreeze"},
	{Method: "POST", Pattern: "/api/v1/admin/real-name/:id/approve"},
	{Method: "POST", Pattern: "/api/v1/admin/real-name/:id/reject"},
	{Method: "PUT", Pattern: "/api/v1/admin/reals/:id"},
	{Method: "PUT", Pattern: "/api/v1/admin/tickets/:id"},
	{Method: "POST", Pattern: "/api/v1/admin/tickets/:id/assign"},
	{Method: "POST", Pattern: "/api/v1/admin/tickets/:id/close"},
	{Method: "POST", Pattern: "/api/v1/admin/tickets/:id/reply"},
	{Method: "POST", Pattern: "/api/v1/admin/health/tenants/:id/follow-up"},
	{Method: "POST", Pattern: "/api/v1/admin/resellers/:id/approve"},
	{Method: "POST", Pattern: "/api/v1/admin/resellers/:id/reject"},
	{Method: "POST", Pattern: "/api/v1/admin/resellers/:id/disable"},

	// 实例本地账务与暂停说明（不含 PUT /:id 改 extra、/:id/activate 或 /:id/host 绑定上游、也不含上游运维动作）
	{Method: "PUT", Pattern: "/api/v1/admin/service-instances/:id/billing"},
	{Method: "PUT", Pattern: "/api/v1/admin/service-instances/:id/suspend-reason"},
}

// cleanDemoPath 规范化请求路径：合并多余斜杠、消解 . 与 ..、去掉末尾斜杠。
// 注意：不做按 '?' 截断——Hertz 的 URI().Path() 已剥离真实查询串，路径里出现 '?' 只可能是
// 经 %3f 解码而来的恶意字符，若截断会导致中间件看到的前缀与路由器实际分发不一致。
func cleanDemoPath(raw string) string {
	if raw == "" {
		return "/"
	}
	return path.Clean("/" + strings.TrimPrefix(raw, "/"))
}

// hasSuspiciousDemoPathChars 检查路径里是否夹带 '?'、'\' 或其百分号编码（%3f / %5c）。
// 正常管理端 API 路径段绝不会包含这些字符；出现时一律按绕过尝试拦截。
func hasSuspiciousDemoPathChars(rawPath, origPath string) bool {
	if strings.ContainsAny(rawPath, "?\\") || strings.ContainsAny(origPath, "?\\") {
		return true
	}
	lower := strings.ToLower(origPath)
	return strings.Contains(lower, "%3f") || strings.Contains(lower, "%5c")
}

func isAdminAPIPath(clean string) bool {
	return clean == "/api/v1/admin" || strings.HasPrefix(clean, "/api/v1/admin/")
}

// isBlockedDemoRead 演示站下禁止访问的敏感/带副作用只读管理接口：
// 下载整库备份、读宿主机日志/目录、读明文证件、拿实例密码/控制台/面板直达/SSL 私钥、下载工单附件、读后台入口码。
func isBlockedDemoRead(clean string) bool {
	// 备份下载（含本地与 ?from=oss）：列表 GET /api/v1/admin/backups 照常展示，具体文件一律拦
	if strings.HasPrefix(clean, "/api/v1/admin/backups/") {
		return true
	}
	// 宿主机应用日志文件与迁移目录清单
	if clean == "/api/v1/admin/logs/system" || strings.HasPrefix(clean, "/api/v1/admin/logs/system/") {
		return true
	}
	if clean == "/api/v1/admin/migration/files" || strings.HasPrefix(clean, "/api/v1/admin/migration/files/") {
		return true
	}
	// 完整明文实名证件/KYC
	if clean == "/api/v1/admin/reals/kyc" || strings.HasPrefix(clean, "/api/v1/admin/reals/kyc/") {
		return true
	}
	if matchDemoPattern("/api/v1/admin/real-name/pending/:tenant_id/full", clean) ||
		matchDemoPattern("/api/v1/admin/real-name/verifications/:id/full-cert", clean) {
		return true
	}
	// 实例高敏凭据/面板直达/SSL 私钥与带副作用的控制台（会向上游申请并签发 noVNC 令牌）
	if matchDemoPattern("/api/v1/admin/service-instances/:id/console", clean) ||
		matchDemoPattern("/api/v1/admin/service-instances/:id/credentials", clean) ||
		matchDemoPattern("/api/v1/admin/service-instances/:id/panel-url", clean) ||
		matchDemoPattern("/api/v1/admin/service-instances/:id/ssl/download", clean) ||
		matchDemoPattern("/api/v1/admin/service-instances/:id/ssl/certificate", clean) {
		return true
	}
	// 工单私有附件下载与签发直链（policy / settings 配置读取不受影响）
	if matchDemoPattern("/api/v1/admin/ticket-attachments/:id/link", clean) {
		return true
	}
	if matchDemoPattern("/api/v1/admin/ticket-attachments/:id", clean) &&
		clean != "/api/v1/admin/ticket-attachments/policy" &&
		clean != "/api/v1/admin/ticket-attachments/settings" {
		return true
	}
	// 后台入口码单键读取（config/list 在服务层对 admin.entry_code 同步掩码）
	if clean == "/api/v1/admin/entry-code" || strings.EqualFold(clean, "/api/v1/admin/config/admin.entry_code") {
		return true
	}
	return false
}

// matchDemoPattern 按路径段逐段精确匹配，:param 仅匹配单个非空段。
func matchDemoPattern(pattern, actual string) bool {
	pSegs := strings.Split(strings.Trim(pattern, "/"), "/")
	aSegs := strings.Split(strings.Trim(actual, "/"), "/")
	if len(pSegs) != len(aSegs) {
		return false
	}
	for i := range pSegs {
		if strings.HasPrefix(pSegs[i], ":") {
			if aSegs[i] == "" {
				return false
			}
			continue
		}
		if pSegs[i] != aSegs[i] {
			return false
		}
	}
	return true
}

// MatchDemoRouteTemplate 校验白名单规则是否与 Hertz 实际匹配到的路由模板兼容：
//   - 拒绝任意 * 通配捕获路由；
//   - 规则里的 :param 段要求路由模板对应段也是 :param（避免未来新增静态子路径借 :id 规则绕过）；
//   - 规则里的字面量段要求路由模板完全一致，或路由模板用 :param 参数化了该段（如 /approvals/:type/...，
//     实际请求路径的字面量已由 matchDemoPattern 校验锁死在安全枚举值上）。
func MatchDemoRouteTemplate(rulePattern, routeTemplate string) bool {
	rSegs := strings.Split(strings.Trim(rulePattern, "/"), "/")
	fSegs := strings.Split(strings.Trim(routeTemplate, "/"), "/")
	if len(rSegs) != len(fSegs) {
		return false
	}
	for i := range rSegs {
		if strings.HasPrefix(fSegs[i], "*") {
			return false
		}
		if strings.HasPrefix(rSegs[i], ":") {
			if !strings.HasPrefix(fSegs[i], ":") {
				return false
			}
			continue
		}
		if fSegs[i] != rSegs[i] && !strings.HasPrefix(fSegs[i], ":") {
			return false
		}
	}
	return true
}

// isDemoBlocked 演示站保护总判断：非管理端放行；管理端默认拒绝写操作、白名单放行、并拦截敏感只读。
// 同时参考实际请求路径（rawPath / origPath）与 Hertz 匹配路由模板（fullPath），消除路径解析差异。
func isDemoBlocked(rawPath, origPath, fullPath, method string) bool {
	cleanRaw := cleanDemoPath(rawPath)
	cleanFull := ""
	if fullPath != "" {
		cleanFull = cleanDemoPath(fullPath)
	}
	isAdmin := isAdminAPIPath(cleanRaw) || (cleanFull != "" && isAdminAPIPath(cleanFull))
	if !isAdmin {
		// 兼容异常原始路径（如带反斜杠或 %5c 尝试绕过前缀识别）
		if origPath != "" && hasSuspiciousDemoPathChars(rawPath, origPath) {
			alt := strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(origPath), "%5c", "/"), "\\", "/")
			if isAdminAPIPath(cleanDemoPath(alt)) {
				return true
			}
		}
		return false
	}
	if hasSuspiciousDemoPathChars(rawPath, origPath) {
		return true
	}

	m := strings.ToUpper(strings.TrimSpace(method))
	switch m {
	case "OPTIONS":
		return false
	case "GET", "HEAD":
		return isBlockedDemoRead(cleanRaw) || (cleanFull != "" && isBlockedDemoRead(cleanFull))
	}
	for _, r := range demoAllowedAdminWrites {
		if r.Method != m {
			continue
		}
		if !matchDemoPattern(r.Pattern, cleanRaw) {
			continue
		}
		if cleanFull != "" && !MatchDemoRouteTemplate(r.Pattern, cleanFull) {
			continue
		}
		return false
	}
	return true
}
