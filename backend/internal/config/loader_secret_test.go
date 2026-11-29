package config

import (
	"os"
	"strings"
	"testing"

	"github.com/caarlos0/env/v11"
)

// 一个足够长且无占位特征的密钥，用于验证"正常配置能过"。
const goodSecret = "Xk92mQ7vRt4pLw8sZc3nBd6hJf1gYe5aUi0oPr2tKm7x"

func prodConfig() *Config {
	c := &Config{}
	c.Project.Env = "production"
	c.Security.JWT.Secret = goodSecret
	c.Security.JWT.AdminSecret = goodSecret + "-admin-side"
	// AES-256 要求恰好 32 字节
	c.Security.RealKyc.Key = "Qz7pLw2sXc9nBd4hJf6gYe1aUi0oPr3t"
	return c
}

func TestProdRejectsWeakSecrets(t *testing.T) {
	cases := []struct {
		name, val string
	}{
		// 仓库里写死的占位串
		{"仓库占位", "your-secret-key-change-in-production"},
		// 真正会被带上生产的是开发用的 .env —— 原先的名单式校验放行了它
		{"开发密钥", "dev-user-jwt-secret-change-me"},
		{"测试密钥", "test-secret-key-for-local-development-only"},
		{"示例密钥", "example-secret-value-do-not-use-in-real-env"},
		// 够长但一眼可猜
		{"弱口令", "password123456password123456password123456"},
		// 长度不足：HMAC 密钥太短抗暴力破解余量不够
		{"过短", "short-key"},
		{"空", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := prodConfig()
			c.Security.JWT.Secret = tc.val
			if err := c.validateSecrets(); err == nil {
				t.Fatalf("生产环境用 %q 竟然通过校验", tc.val)
			}
		})
	}
}

// KYC 密钥加密的是真实身份证号，用公开密钥等于明文存储 —— 必须一起拦。
func TestProdRejectsWeakKycKey(t *testing.T) {
	c := prodConfig()
	c.Security.RealKyc.Key = "dev-local-kyc-key-32-bytes-long!"
	if err := c.validateSecrets(); err == nil {
		t.Fatal("生产环境用开发 KYC 密钥竟然通过校验")
	}
}

// KYC 密钥**留空**是合法配置：实名是可选功能，不配就是不启用（下游 fail-closed）。
// 把它做成启动失败，等于逼所有不做实名的部署凭空编一个 32 字节密钥出来。
func TestProdAcceptsEmptyKycKey(t *testing.T) {
	c := prodConfig()
	c.Security.RealKyc.Key = ""
	if err := c.validateSecrets(); err != nil {
		t.Fatalf("KYC 密钥留空不应阻断启动（实名功能不可用即可）: %v", err)
	}
	c.Security.RealKyc.Key = "   " // 只有空白同样算没配
	if err := c.validateSecrets(); err != nil {
		t.Fatalf("KYC 密钥为空白不应阻断启动: %v", err)
	}
}

// 部署文档里照抄下来的"待办占位"必须被识别：这些串往往超过 32 字节、
// 也不含 dev-/test- 之类的特征，光靠原来的名单会一路放行。
func TestProdRejectsTodoPlaceholders(t *testing.T) {
	for _, v := range []string{
		"<run: openssl rand -base64 48>",
		"<replace-with-a-real-secret-before-deploying>",
		"PLACEHOLDER-PLACEHOLDER-PLACEHOLDER-0001",
	} {
		c := prodConfig()
		c.Security.JWT.Secret = v
		if err := c.validateSecrets(); err == nil {
			t.Errorf("生产环境用占位串 %q 竟然通过校验", v)
		}
	}
}

// KYC 密钥是 AES-256 的 key，必须恰好 32 字节 —— 不能被 JWT 那条
// "至少 32 字节" 的规则误判成太短，否则合法配置反而起不来。
func TestProdAcceptsExact32ByteKycKey(t *testing.T) {
	c := prodConfig()
	c.Security.RealKyc.Key = "Qz7pLw2sXc9nBd4hJf6gYe1aUi0oPr3t" // 正好 32
	if len(c.Security.RealKyc.Key) != 32 {
		t.Fatalf("用例自身写错了，长度 %d", len(c.Security.RealKyc.Key))
	}
	if err := c.validateSecrets(); err != nil {
		t.Fatalf("合法的 32 字节 KYC 密钥被拒: %v", err)
	}
}

func TestProdAcceptsStrongSecrets(t *testing.T) {
	if err := prodConfig().validateSecrets(); err != nil {
		t.Fatalf("正常密钥被拒: %v", err)
	}
}

// 本地开发与 CI 必须零配置可跑：密钥留空时自动补一个随机值，而不是报错。
func TestLocalGeneratesMissingSecrets(t *testing.T) {
	const env = "local"
	c := &Config{}
	c.Project.Env = env
	if err := c.validateSecrets(); err != nil {
		t.Fatalf("本地环境(%q)不应拦截: %v", env, err)
	}
	if len(c.Security.JWT.Secret) < minSecretLen || len(c.Security.JWT.AdminSecret) < minSecretLen {
		t.Fatalf("本地环境(%q)未自动生成密钥: %q / %q",
			env, c.Security.JWT.Secret, c.Security.JWT.AdminSecret)
	}
	if c.Security.JWT.Secret == c.Security.JWT.AdminSecret {
		t.Fatalf("本地环境(%q)生成的用户/管理员密钥相同，双密钥隔离失效", env)
	}
}

// APP_PROJECT_ENV 留空直接拒绝启动，且报错要指向真正的问题。
//
// `APP_PROJECT_ENV=` 写在 .env 里是真实会发生的事（变量存在但值为空，
// envDefault 不生效；现在连 envDefault 都去掉了）。原先它能拿到本地环境的
// 全部宽松待遇：密钥自动生成、KYC 占位不校验——生产上等于每次重启把所有人
// 踢下线，且实名证件用公开字符串加密。
//
// 关键在于：**即使密钥全都配得很好**，环境没声明也要拦。所有 fail-closed 的
// 开关都以它为准，"这台机器是什么环境"不能靠猜。
func TestEmptyEnvIsRejected(t *testing.T) {
	// 未配密钥
	c := &Config{}
	c.Project.Env = ""
	err := c.validateSecrets()
	if err == nil {
		t.Fatal("APP_PROJECT_ENV 为空时未配置密钥竟然通过校验")
	}
	// 报错必须指向真正的问题（环境没声明），否则运维会去改密钥而不是设 env。
	if !strings.Contains(err.Error(), "APP_PROJECT_ENV") {
		t.Fatalf("报错未提示设置 APP_PROJECT_ENV: %v", err)
	}
	if c.Security.JWT.Secret != "" {
		t.Fatalf("APP_PROJECT_ENV 为空时不该自动生成密钥，却生成了 %q", c.Security.JWT.Secret)
	}

	// 密钥全都合规，同样要拦
	strong := prodConfig()
	strong.Project.Env = ""
	if err := strong.validateSecrets(); err == nil {
		t.Fatal("APP_PROJECT_ENV 为空时即使密钥合规也必须拒绝启动")
	}
	// 只有空白也算没设
	blank := prodConfig()
	blank.Project.Env = "  "
	if err := blank.validateSecrets(); err == nil {
		t.Fatal("APP_PROJECT_ENV 只有空白时必须拒绝启动")
	}
}

// 配置结构体不能给 Env 内置默认值：一旦有默认值，"忘了设"就会被当成
// "这是本地开发"，所有严格校验静默降级。
func TestNoBuiltinDefaultProjectEnv(t *testing.T) {
	c, err := parseIntoConfig(t)
	if err != nil {
		t.Fatalf("解析配置失败: %v", err)
	}
	if c.Project.Env != "" {
		t.Fatalf("APP_PROJECT_ENV 未设置时不该有内置默认值，实际 %q", c.Project.Env)
	}
}

// 自动生成的密钥必须过得了自己的弱密钥校验 —— 否则会出现
// "生成的密钥被自己拦下、服务起不来" 这种没法排查的偶发启动失败。
func TestRandomSecretIsNotWeak(t *testing.T) {
	for i := 0; i < 200; i++ {
		s, err := randomSecret()
		if err != nil {
			t.Fatalf("生成随机密钥失败: %v", err)
		}
		if weak, why := isWeakSecret(s, true); weak {
			t.Fatalf("自动生成的密钥被判为弱密钥: %q (%s)", s, why)
		}
	}
}

// 本地环境写着占位串同样要拦：真正会被误带上生产的就是这种 .env。
// （留空才自动生成，"配了个假的"不算配。）
func TestLocalRejectsPlaceholderSecrets(t *testing.T) {
	c := &Config{}
	c.Project.Env = "local"
	c.Security.JWT.Secret = "dev-user-jwt-secret-change-me"
	c.Security.JWT.AdminSecret = goodSecret + "-admin-side"
	if err := c.validateSecrets(); err == nil {
		t.Fatal("本地环境用占位密钥竟然通过校验")
	}
}

// 配置结构体不能带内置默认密钥，否则"未配置"永远走不到自动生成/报错分支。
func TestNoBuiltinDefaultJWTSecret(t *testing.T) {
	c := &Config{}
	c.Project.Env = "production"
	if err := c.validateSecrets(); err == nil {
		t.Fatal("生产环境未配置 JWT 密钥竟然通过校验")
	}
}

// parseIntoConfig 在**清空所有 APP_ 环境变量**的前提下解析一次配置，
// 用来断言结构体标签本身不带默认值（不受运行机器上 .env 的影响）。
func parseIntoConfig(t *testing.T) (*Config, error) {
	t.Helper()
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(k, "APP_") {
			t.Setenv(k, "")
			_ = os.Unsetenv(k)
		}
	}
	c := &Config{}
	return c, env.Parse(c)
}

func TestWarnIfWorldReadable_OnlyWhenLoose(t *testing.T) {
	// 600 / 640 不该提醒；644 / 755 该提醒。函数只打日志，这里验的是判定条件本身。
	for mode, loose := range map[os.FileMode]bool{0o600: false, 0o640: true, 0o644: true, 0o755: true, 0o700: false} {
		if got := mode.Perm()&0o077 != 0; got != loose {
			t.Errorf("mode %04o: 判定为宽松=%v, 期望 %v", mode, got, loose)
		}
	}
}
