package app

import (
	"fmt"
	"strings"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// preflight 启动自检：非本地环境下把「配置得不对但不会报错」的项目大声念出来。
//
// 这些项的共同点是**没有运行时症状**：
//   - 定时任务关着 → 出账、扣款、欠费停机一件都不发生，客户白用你还不知道
//   - 限流关着 → 登录接口可被慢速暴力破解，日志里只看到一堆失败登录
//   - CORS 还留着 localhost → 生产前端跨域失败，但表现是「页面白屏」，查半天
//
// 密钥类问题在 config.validateSecrets 里 fail-closed（服务直接起不来）；
// 这里的项目做不到那么绝对——有的部署确实会故意关限流（前面有网关），
// 所以只警告。但警告要足够显眼，不能混在启动日志里被划过去。
func preflight(cfg *config.Config) {
	if cfg == nil {
		return
	}
	// 配置读自哪个文件、数据写到哪个目录 —— 排查"改了配置没生效"和
	// "上传的文件去哪了"时，这两句能省掉半小时。所有环境都打。
	if config.LoadedFile != "" {
		hlog.Infof("[config] 配置文件: %s", config.LoadedFile)
	} else {
		hlog.Infof("[config] 未找到配置文件，全部取自环境变量")
	}
	hlog.Infof("[config] 数据目录: %s", cfg.DataDir)

	if cfg.Project.Env == "" || cfg.Project.Env == "local" {
		return
	}

	type issue struct{ title, detail string }
	var issues []issue

	if !cfg.Billing.JobsEnabled {
		issues = append(issues, issue{
			"定时任务已关闭",
			"出账、自动扣款、欠费停机、到期提醒全部不会执行。设 APP_BILLING_JOBS_ENABLED=true",
		})
	}
	if !cfg.Security.RateLimit.Enabled {
		issues = append(issues, issue{
			"接口限流已关闭",
			"登录等接口无速率限制。若前置网关未做限流，设 APP_SECURITY_RATE_LIMIT_ENABLED=true",
		})
	}
	if !cfg.Security.Secure.Enabled {
		issues = append(issues, issue{
			"安全响应头已关闭",
			"缺少 HSTS 等头。若未由网关统一注入，设 APP_SECURITY_SECURE_ENABLED=true",
		})
	}
	// 版本号没注入 → 二进制自报 dev → 在线更新静默失效，
	// 插件市场也判不出「需要升级到哪一版」。这个不报出来根本发现不了。
	if projectVersion(cfg) == "dev" {
		issues = append(issues, issue{
			"版本号未注入",
			"在线更新与插件市场的版本判断都会失效。构建时传 " +
				"--build-arg APP_VERSION=x.y.z（见 deploy/docker/Dockerfile.backend）",
		})
	}

	if cfg.License.Enabled {
		if cfg.License.ServerURL == "" {
			issues = append(issues, issue{
				"已启用授权但未配置服务器地址",
				"无法激活、无法续签，14 天宽限期一过就会进只读模式。" +
					"设 APP_LICENSE_SERVER_URL",
			})
		}
		if cfg.License.PublicKey == "" && license.BuiltinPublicKey == "" {
			issues = append(issues, issue{
				"已启用授权但没有公钥",
				"授权校验会被整体跳过（等于没启用）。构建时注入 " +
					"BuiltinPublicKey，或设 APP_LICENSE_PUBLIC_KEY",
			})
		}
		// APP_LICENSE_DOMAIN 不在这里警告：它已经是 setupLicense 里的
		// fail-closed 必填项（缺了直接起不来），不该再出现在"只警告"的清单里。
	}

	for _, o := range cfg.Security.CORS.AllowOrigins {
		if strings.Contains(o, "localhost") || strings.Contains(o, "127.0.0.1") {
			issues = append(issues, issue{
				"CORS 仍允许本地来源",
				fmt.Sprintf("APP_SECURITY_CORS_ALLOW_ORIGINS 含 %q，生产应改为真实域名", o),
			})
			break
		}
	}

	if len(issues) == 0 {
		hlog.Infof("[启动自检] 环境 %s：配置检查通过", cfg.Project.Env)
		return
	}

	var b strings.Builder
	b.WriteString("\n")
	b.WriteString("╔══════════════════════════════════════════════════════════════╗\n")
	b.WriteString(fmt.Sprintf("║  启动自检发现 %d 项需要确认（env=%s）\n", len(issues), cfg.Project.Env))
	b.WriteString("╠══════════════════════════════════════════════════════════════╣\n")
	for i, is := range issues {
		b.WriteString(fmt.Sprintf("║  %d. %s\n║     %s\n", i+1, is.title, is.detail))
	}
	b.WriteString("╚══════════════════════════════════════════════════════════════╝")
	hlog.Warn(b.String())
}
