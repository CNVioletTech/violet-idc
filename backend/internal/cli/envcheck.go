// 配置文件变量名校验（smart envcheck）。
//
// 存在的理由：**写错一个变量名不会报错，只会静默退回默认值**。
// 部署脚本曾经写成 APP_SECURITY_JWT_USER_SECRET（真名是 APP_SECURITY_JWT_SECRET），
// 于是每次部署都在用仓库里公开的占位密钥 your-secret-key-change-in-production
// 跑着，而且没有任何提示 —— 任何看过这个仓库的人都能伪造用户 token。
//
//	smart envcheck /www/wwwroot/smart/smart.conf
//
// 返回码非 0 表示有问题，可以直接串进部署流程。
package cli

import (
	"bufio"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/config"
)

// directEnvVars 绕过 Config 结构体、在代码里直接 os.Getenv 读取的开关。
//
//   - APP_OEM_WEBHOOK_ALLOW_PRIVATE: biz/service/oem_webhook/webhook.go
//   - APP_AI_ALLOW_PRIVATE_URL:      plugins/ai/providers.go
//   - APP_PLUGIN_ALLOW_PRIVATE_URL:  pkg/netguard（插件 / 接入点地址的写入侧校验，2.6.0.0 起开通插件拨号阶段也看它）
//
// 三者都是「部署形态决定、进程启动后不会变」的 SSRF 放行开关，语义对称。
//
// 另外三个是 /zjmf 供货兼容层回给下游魔方的 reserver 模块名与版本
// （biz/handler/zjmfcompat）：不同大版本的魔方自带模块版本不同（10.4.6 是 2.1.0，
// 10.7.x 已到 4.x），报低了新版下游判「不支持以接口代理」，报高了老版下游会去下载
// 我们给不出的 zip，只能按对接方的版本配。
var directEnvVars = []string{
	"APP_OEM_WEBHOOK_ALLOW_PRIVATE",
	"APP_AI_ALLOW_PRIVATE_URL",
	"APP_PLUGIN_ALLOW_PRIVATE_URL",
	"APP_INTEROP_ZJMF_MODULE",
	"APP_INTEROP_ZJMF_MODULE_VERSION",
	"APP_INTEROP_FINANCE_MODULE",
}

// knownVars 反射出 Config 认识的全部变量名。
func knownVars() map[string]string {
	out := map[string]string{}
	var walk func(t reflect.Type, prefix string)
	walk = func(t reflect.Type, prefix string) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if p, ok := f.Tag.Lookup("envPrefix"); ok {
				walk(f.Type, prefix+p)
				continue
			}
			if e, ok := f.Tag.Lookup("env"); ok {
				out[prefix+e] = f.Tag.Get("envDefault")
				continue
			}
			if f.Type.Kind() == reflect.Struct {
				walk(f.Type, prefix)
			}
		}
	}
	walk(reflect.TypeOf(config.Config{}), "")
	// 不经 Config 结构体、由代码直接 os.Getenv 读的开关。
	// 它们同样是合法的 APP_* 变量，写进 .env 是有效的，只是不走 env.Parse，
	// 所以反射看不到 —— 不登记在这里就会被误报成「拼错的变量名」。
	// 新增这类直读开关时必须同步加进来，否则 envcheck 会把它拦下来。
	for _, k := range directEnvVars {
		if _, dup := out[k]; !dup {
			out[k] = ""
		}
	}
	return out
}

// suggest 给拼错的名字找最接近的真名。
// 只报「不认识」没什么用，人还得自己去翻结构体。
func suggest(bad string, known map[string]string) string {
	best, bestScore := "", 0
	for k := range known {
		s := commonPrefixLen(bad, k) + commonSuffixLen(bad, k)
		if s > bestScore {
			best, bestScore = k, s
		}
	}
	// 相似度太低就别乱猜，给个错的提示比不给更浪费时间
	if bestScore < len(bad)/2 {
		return ""
	}
	return best
}

func commonPrefixLen(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return n
}

func commonSuffixLen(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n
}

// EnvCheck 校验一批配置文件里的变量名，返回进程退出码。
func EnvCheck(files []string) int {
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "用法: smart envcheck <配置文件> [更多文件...]")
		return 2
	}
	known := knownVars()

	var unknown []string
	seen := map[string]bool{}
	values := map[string]string{}

	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "打不开 %s: %v\n", path, err)
			return 2
		}
		sc := bufio.NewScanner(f)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			values[key] = strings.Trim(strings.TrimSpace(val), `"'`)
			// 只管 APP_ 开头的。别的（DB_PASSWORD 之类）是 compose 用的，
			// 不该在这里判死。
			if !strings.HasPrefix(key, "APP_") {
				continue
			}
			seen[key] = true
			if _, ok := known[key]; !ok {
				msg := fmt.Sprintf("%s:%d  %s", path, lineNo, key)
				if s := suggest(key, known); s != "" {
					msg += fmt.Sprintf("   （是不是想写 %s？）", s)
				}
				unknown = append(unknown, msg)
			}
		}
		f.Close()
	}

	if len(unknown) > 0 {
		fmt.Fprintln(os.Stderr, "以下变量名 Config 不认识，会被静默忽略：")
		for _, u := range unknown {
			fmt.Fprintln(os.Stderr, "  ✗ "+u)
		}
		fmt.Fprintln(os.Stderr, "\n变量名写错不会报错，只会退回默认值 —— 而 JWT 密钥的默认值")
		fmt.Fprintln(os.Stderr, "是仓库里公开的占位串。请改正后重新部署。")
		return 1
	}

	// 生产环境下还要确认几个「有默认值但默认值不能用」的项确实被覆盖了
	var missing []string
	// 只列「一定要在 env 文件里」的。APP_DATABASE_URL 由 compose 的
	// environment 注入，不在文件里是正常的 —— 列进来会让每次部署都误报。
	mustSet := []string{
		"APP_PROJECT_ENV",
		"APP_SECURITY_JWT_SECRET",
		"APP_SECURITY_JWT_ADMIN_SECRET",
	}
	for _, k := range mustSet {
		if !seen[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		fmt.Fprintln(os.Stderr, "以下变量没有设置，会用默认值（生产不可接受）：")
		for _, m := range missing {
			fmt.Fprintf(os.Stderr, "  ✗ %s  （默认 %q）\n", m, known[m])
		}
		fmt.Fprintln(os.Stderr, "\n缺 APP_PROJECT_ENV=production 的话，密钥强度校验和启动自检全部不生效。")
		return 1
	}

	// 本站域名没填只提醒、不算失败：支付插件里填了「异步回调地址」就用不上它（cr-1210 pay-N2）。
	// 回调地址不再按请求的 Host 推导，两处都空的渠道下单会被拒绝。
	if raw := strings.TrimSpace(values["APP_LICENSE_DOMAIN"]); utils.SiteDomainForNotify(raw) == "" {
		if raw == "" {
			fmt.Fprintln(os.Stderr, "提醒：没填 APP_LICENSE_DOMAIN（本站域名）。支付回调地址按它拼：https://本站域名/api/v1/payments/<渠道>/notify。")
		} else {
			fmt.Fprintf(os.Stderr, "提醒：APP_LICENSE_DOMAIN=%s 是通配或写了多个域名，拼不出支付回调地址（https://本站域名/api/v1/payments/<渠道>/notify），和没填一样。\n", raw)
		}
		fmt.Fprintln(os.Stderr, "  没填的话，微信支付 / 支付宝 / 易支付要在后台「插件管理」里各自填上「异步回调地址」，否则这些渠道下单会被拒绝。")
		fmt.Fprintln(os.Stderr, "  二选一：这个文件里写 APP_LICENSE_DOMAIN=你的域名（只写本站对外访问的那一个，不带 http://、端口和 *）后重启；或者去插件里填回调地址。")
	}

	fmt.Printf("✓ 检查通过：%d 个变量，全部能被识别\n", len(seen))
	return 0
}
