package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/caarlos0/env/v11"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/joho/godotenv"
)

// LoadedFile 本次实际读到的配置文件绝对路径。空串表示一个都没找到
// （全靠环境变量，容器部署就是这种）。启动日志会打印它 —— "配置到底读的
// 哪个文件"是排查配置不生效时的第一个问题，不该靠猜。
var LoadedFile string

// Load 加载配置：先找配置文件读进环境变量，再按 env 标签解析。
func Load() (*Config, error) {
	loadDotEnv()

	// 使用 env 标签从环境变量解析配置
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, fmt.Errorf("配置文件内容异常，无法加载: %w", err)
	}

	cfg.resolvePaths()

	if err := cfg.ensureSecrets(); err != nil {
		return nil, err
	}

	if err := cfg.validateSecrets(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// RemoveKey 把某个键从配置文件里删掉（连同它上面紧挨的注释行）。
//
// 给超级用户口令用：那行只在首次启动准备数据库时需要一次，留在磁盘上
// 就成了一个长期风险——而"用完请自己删掉"这种叮嘱，没人会回头去做。
// 没有配置文件（容器里全走环境变量）时什么都不做。
func RemoveKey(key string) error {
	if LoadedFile == "" {
		return nil
	}
	raw, err := os.ReadFile(LoadedFile)
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		if strings.HasPrefix(strings.TrimSpace(ln), key+"=") {
			// 连带删掉紧贴在它上面的注释块（那些注释是给这一行写的）
			for len(out) > 0 {
				prev := strings.TrimSpace(out[len(out)-1])
				if strings.HasPrefix(prev, "#") {
					out = out[:len(out)-1]
					continue
				}
				break
			}
			continue
		}
		out = append(out, ln)
	}
	st, err := os.Stat(LoadedFile)
	mode := os.FileMode(0o600)
	if err == nil {
		mode = st.Mode().Perm()
	}
	return os.WriteFile(LoadedFile, []byte(strings.Join(out, "\n")), mode)
}

// DefaultConfigName 单文件部署时配置文件的名字，放在可执行文件同目录。
const DefaultConfigName = "smart.conf"

// resolvePaths 把配置里的相对路径钉在数据目录上，全部转成绝对路径。
//
// 为什么需要这一步：uploads / logs / templates / license.json / 升级临时目录
// 原先都是 "./storage/xxx"，也就是**相对进程的工作目录**。容器里 WORKDIR=/app
// 正好对得上，所以一直没出过事；但装在宝塔这类面板上时，工作目录由面板决定，
// 不保证等于可执行文件所在目录 —— 运行用户在 / 下没有写权限，客户看到的是
// 一句 permission denied，而真正的问题是"数据目录跑到别的地方去了"。
//
// 数据目录的取值顺序：
//
//	APP_DATA_DIR         显式指定，优先级最高
//	配置文件所在目录       单文件部署：smart.conf 挨着可执行文件，数据也就在那儿
//	当前工作目录          都没有时维持原状（容器部署走这条，行为不变）
//
// 跟着配置文件走而不是直接用可执行文件目录，是因为 `go run .` 的可执行文件
// 在临时目录里 —— 那样本地开发会把上传文件写进 /tmp/go-build*，
// 而仓库根目录的 .env 恰好指向开发者预期的位置。
func (c *Config) resolvePaths() {
	base := strings.TrimSpace(c.DataDir)
	if base == "" && LoadedFile != "" {
		base = filepath.Dir(LoadedFile)
	}
	if base == "" {
		base, _ = os.Getwd()
	}
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	c.DataDir = base

	for _, p := range []*string{
		&c.Observability.Logging.FilePath,
		&c.Storage.Local.RootPath,
		&c.Storage.TemplateRoot,
		&c.License.StatePath,
		&c.Update.WorkDir,
		&c.I18n.RootPath, // 留空 = 用内嵌文案，下面的空值判断会跳过
	} {
		*p = resolveUnder(base, *p)
	}
}

// resolveUnder 相对路径钉到 base 下；空串与绝对路径原样返回。
func resolveUnder(base, p string) string {
	p = strings.TrimSpace(p)
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}

// ensureSecrets 首次启动时把留空的密钥生成好并写回配置文件。
//
// 交付给客户的 smart.conf 里这几行是空的，理由很直白：**密钥必须一机一份**。
// 打包时定死等于所有客户共用一把——任何一个客户都能伪造别人系统的管理员 token。
// 让客户自己跑 openssl 生成四个随机串再贴进去，是"部署太繁琐"里最没必要的那部分：
// 这件事机器自己就能做对，而人做这件事只会做错（贴少一个、贴重复、贴了带换行的）。
//
// 只在**从配置文件启动**且不是本地开发时做，并且只补空值：
//   - 已经有值的一律不动（改密钥 = 所有人当场掉线）；
//   - 写不进文件就直接报错停下来，不能拿一把"这次进程有效"的密钥跑起来——
//     那样每次重启都会把所有登录态作废，而症状（用户莫名其妙集体掉线）
//     跟密钥没关系的故障长得一模一样，极难查。
//
// 容器部署没有配置文件（密钥由 install.sh 生成后从 environment 注入），
// LoadedFile 为空，这里什么都不做。
func (c *Config) ensureSecrets() error {
	if LoadedFile == "" || c.isLocalEnv() {
		return nil
	}
	type slot struct {
		name    string
		dst     *string
		gen     func() (string, error)
		comment string
	}
	slots := []slot{
		{"APP_SECURITY_JWT_SECRET", &c.Security.JWT.Secret, func() (string, error) { return randomSecret() },
			"用户端 token 签名密钥"},
		{"APP_SECURITY_JWT_ADMIN_SECRET", &c.Security.JWT.AdminSecret, func() (string, error) { return randomSecret() },
			"管理端 token 签名密钥（与用户端分开，互相伪造不了）"},
		// 实名证件加密：AES-256 要求 key 恰好 32 字节、IV 恰好 16 字节。
		// 一并生成是为了和 Docker 版 install.sh 生成的那份配置对齐——
		// 两条部署路线装出来的系统能力应该一样，而不是"面板装的没有实名"。
		{"APP_SECURITY_REAL_KYC_KEY", &c.Security.RealKyc.Key, func() (string, error) { return randomAlnum(32) },
			"实名证件加密密钥（恰好 32 字节，改了之后已加密的证件号解不开）"},
		{"APP_SECURITY_REAL_KYC_IV", &c.Security.RealKyc.IV, func() (string, error) { return randomAlnum(16) },
			"实名证件加密 IV（恰好 16 字节）"},
	}

	var lines []string
	for _, sl := range slots {
		if strings.TrimSpace(*sl.dst) != "" {
			continue
		}
		v, err := sl.gen()
		if err != nil {
			return fmt.Errorf("生成 %s 失败: %w", sl.name, err)
		}
		*sl.dst = v
		lines = append(lines, "# "+sl.comment, sl.name+"="+v)
	}
	if len(lines) == 0 {
		return nil
	}

	block := "\n# ===== 以下密钥由程序首次启动时随机生成，请勿手改，也不要拷到别的机器 =====\n" +
		strings.Join(lines, "\n") + "\n"
	f, err := os.OpenFile(LoadedFile, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("需要往配置文件写入自动生成的密钥，但打不开 %s: %w\n"+
			"请把该文件的属主改成运行本程序的用户（宝塔默认是 www），或自行填好 %s 后重启",
			LoadedFile, err, lines[1])
	}
	defer f.Close()
	if _, err := f.WriteString(block); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", LoadedFile, err)
	}
	hlog.Warnf("[config] 已在 %s 生成 %d 个随机密钥（首次启动）。这个文件现在等同于本站的钥匙，"+
		"注意备份与权限（建议 chmod 600）", LoadedFile, len(lines)/2)
	return nil
}

// randomAlnum 生成恰好 n 个字符的随机串（大小写字母 + 数字）。
//
// 不用 base64：那套字母表带 +/=，贴进配置文件、URL、shell 里各有各的转义问题，
// 而这些串是要被人复制粘贴的。字符集 62 个，32 字符约 190 bit 熵，足够。
func randomAlnum(n int) (string, error) {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for attempt := 0; attempt < 8; attempt++ {
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		for i := range b {
			b[i] = charset[int(b[i])%len(charset)]
		}
		s := string(b)
		// 随机串命中弱密钥特征的概率极低，但真撞上了就得重来——
		// 否则会出现"自己生成的密钥被自己的校验拦下、服务起不来"。
		if weak, _ := isWeakSecret(s, false); !weak {
			return s, nil
		}
	}
	return "", errors.New("连续 8 次生成的随机密钥都命中了弱密钥特征，这不该发生")
}

// weakSecretMarkers 弱密钥特征。
//
// 原先只比对仓库里那两个占位串，但真正会被带上生产的是**开发用的 .env**——
// 里面写的是 dev-user-jwt-secret-change-me 这类，不在名单里就照样放行。
// 改成按特征识别：只要含有这些标记，就当作"没人认真改过"。
//
// 宁可误伤一个真的想叫 "dev-xxx" 的密钥（改个名即可），
// 也不能放过一个用公开字符串签发管理员 token 的生产环境。
var weakSecretMarkers = []string{
	"change-in-production", "change-me", "changeme",
	"your-secret", "your-admin-secret",
	"dev-", "test-", "demo-", "example",
	"secret-key", "123456", "password",
	// 部署文档/脚本里的"待办占位"形态：`<run: openssl rand -base64 48>`、
	// `<replace-me>`、`<PLACEHOLDER>`。这些是人照着模板抄配置时最容易原样留下的东西，
	// 而且长度往往超过 32、不含上面任何一个特征，光靠前面几条一律放行。
	"<run:", "<replace", "placeholder",
}

// minSecretLen JWT 密钥最短长度。32 字节以下的 HMAC 密钥抗暴力破解余量太小。
//
// KYC 密钥不适用这个下限：它是 AES-256 的 key，必须**正好 32 字节**，
// 长一个字节都会在初始化时报错。所以那一项只查占位特征，长度交给
// crypto 包自己校验——两处各管各的，别在这里把合法的 32 字节判成"太短"。
const minSecretLen = 32

// isWeakSecret 判断一个密钥是否明显不该用于生产。
// checkLen=false 时跳过长度下限（用于长度另有硬性要求的密钥）。
func isWeakSecret(v string, checkLen bool) (bool, string) {
	t := strings.ToLower(strings.TrimSpace(v))
	if t == "" {
		return true, "为空"
	}
	if checkLen && len(t) < minSecretLen {
		return true, fmt.Sprintf("长度 %d < %d", len(t), minSecretLen)
	}
	for _, m := range weakSecretMarkers {
		if strings.Contains(t, m) {
			return true, fmt.Sprintf("含占位特征 %q", m)
		}
	}
	return false, ""
}

// isLocalEnv 本地开发/CI 环境。只认**显式**的 APP_PROJECT_ENV=local。
//
// 原先 Env=="" 也算 local，这是个真实存在的口子：.env 里写一行光秃秃的
// `APP_PROJECT_ENV=`（值为空，变量确实存在，envDefault 因此不生效）就能拿到
// 本地环境的全部宽松待遇——JWT 密钥自动生成、KYC 占位密钥不校验。
// 生产上这意味着每次重启密钥都变（用户莫名其妙集体掉线），
// 而且实名证件是用一个公开字符串加密的。
//
// 现在 Env 既没有 envDefault、留空也直接在 validateSecrets 开头报错，
// 这个函数只需回答"是不是显式声明的 local"。
func (c *Config) isLocalEnv() bool {
	return c.Project.Env == "local"
}

// randomSecret 生成一个随机密钥（32 字节熵，hex 编码后 64 字符）。
//
// 用 hex 而不是 base64：base64 的字母表覆盖大小写全字母，生成的串有极小概率
// 撞上 weakSecretMarkers 里的特征（"dev-"、"demo-" 这些在 base64url 里都拼得出来），
// 那样会出现"自动生成的密钥被自己的弱密钥校验拦下、服务起不来"的荒唐失败。
// hex 只有 0-9a-f，唯一还拼得出的特征是 "123456"，下面的循环再兜一道：
// 生成完必须自检通过，否则重来。
func randomSecret() (string, error) {
	for attempt := 0; attempt < 8; attempt++ {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		s := hex.EncodeToString(b)
		if weak, _ := isWeakSecret(s, true); !weak {
			return s, nil
		}
	}
	return "", errors.New("连续 8 次生成的随机密钥都命中了弱密钥特征，这不该发生")
}

// validateSecrets 拒绝使用弱密钥启动（fail-closed），**所有环境**都生效。
//
// 这几个密钥泄露的后果没有运行时症状，只在被利用时才暴露：
//   - JWT 密钥：任何人都能伪造管理员 token，RBAC、双密钥隔离、租户校验全部失效
//   - KYC 密钥：加密的是真实身份证号，用公开密钥等于明文存储
//
// 所以宁可让服务起不来，也不能带着它对外提供服务。
//
// 原先「Env==local 直接 return nil」的写法，配合 config.go 里的内置默认值，
// 意味着任何忘记设 APP_PROJECT_ENV 的部署都在拿公开字符串签发管理员 token，
// 而且完全没有告警。现在改成：
//   - JWT 密钥为空且 Env==local：当场生成随机密钥并 Warn（本地开发依旧零配置可跑，
//     但每次重启密钥都变，签发过的 token 会失效——这正是提醒你去 .env 里配一个的信号）
//   - 其余情况（含 local 环境里写着占位串）：一律报错
//
// KYC 密钥是可选功能（不配则不启用实名加密），只在非 local 环境校验占位特征。
func (c *Config) validateSecrets() error {
	// APP_PROJECT_ENV 必须显式声明，且必须先于一切密钥判断。
	//
	// 留空不是"按最严格规则校验"就够了：真正的问题是这台机器没人说清楚它是什么环境，
	// 而所有 fail-closed 的分支（密钥、CORS、调试接口）都以此为开关。
	// 直接拦在启动阶段，报错里把该填什么写清楚，比让人对着"密钥太弱"猜半天强。
	if strings.TrimSpace(c.Project.Env) == "" {
		return errors.New("APP_PROJECT_ENV 未设置（或被设成了空值）。" +
			"这一项决定所有安全校验的松紧，没有默认值：本地开发填 local" +
			"（JWT 密钥留空会自动生成），其它部署填 production / staging / compose 等。" +
			"请在 .env 里显式声明后重启")
	}

	// 本地环境允许"不配"，但不允许"配了个假的"：空值当场补一个随机密钥。
	if c.isLocalEnv() {
		for _, f := range []struct {
			name string
			dst  *string
		}{
			{"APP_SECURITY_JWT_SECRET", &c.Security.JWT.Secret},
			{"APP_SECURITY_JWT_ADMIN_SECRET", &c.Security.JWT.AdminSecret},
		} {
			if strings.TrimSpace(*f.dst) != "" {
				continue
			}
			gen, err := randomSecret()
			if err != nil {
				return fmt.Errorf("%s 未配置，且随机密钥生成失败: %w", f.name, err)
			}
			*f.dst = gen
			hlog.Warnf("[config] %s 未配置，已为本地开发生成临时随机密钥；"+
				"进程重启后此前签发的 token 全部失效。正式环境必须显式配置", f.name)
		}
	}

	checks := []struct {
		env, val string
		checkLen bool
	}{
		{"APP_SECURITY_JWT_SECRET", c.Security.JWT.Secret, true},
		{"APP_SECURITY_JWT_ADMIN_SECRET", c.Security.JWT.AdminSecret, true},
	}
	if !c.isLocalEnv() {
		// KYC 密钥是**可选功能**：留空 = 不启用实名加密。
		//
		// 留空不能当启动失败处理 —— .env.example 明确写着"留空 = 加密器不初始化，
		// 实名核验被直接拒绝"，绝大多数部署根本不做实名。把它拦在启动阶段，
		// 等于逼所有人为一个用不到的功能编一个 32 字节密钥出来。
		// 真正的风险只在"配了个占位串"：那会让实名证件用公开字符串加密，
		// 而且看起来功能是好的。所以：配了才查，没配只提醒。
		//
		// 下游已经 fail-closed（certify / submit_real_name 在加密器缺失时直接拒绝），
		// 不会出现"没配密钥却把身份证号明文落库"。
		if strings.TrimSpace(c.Security.RealKyc.Key) == "" {
			hlog.Warnf("[config] APP_SECURITY_REAL_KYC_KEY 未配置，实名功能不可用" +
				"（证件号加密器不会初始化，实名核验接口一律拒绝）。" +
				"需要实名请填一个恰好 32 字节的随机密钥")
		} else {
			// AES-256 要求恰好 32 字节，长度由 crypto 包校验，这里只查占位特征。
			checks = append(checks, struct {
				env, val string
				checkLen bool
			}{"APP_SECURITY_REAL_KYC_KEY", c.Security.RealKyc.Key, false})
		}
	}
	var bad []string
	for _, ck := range checks {
		if weak, why := isWeakSecret(ck.val, ck.checkLen); weak {
			bad = append(bad, fmt.Sprintf("%s(%s)", ck.env, why))
		}
	}
	// CORS "*" + AllowCredentials 是任意站点带 Cookie 调 API 的组合。
	// hertz-contrib/cors 对 "*" 会原样回 Access-Control-Allow-Origin: *，
	// 浏览器会拒绝带凭证的响应，看起来"没事"，但一旦哪天换成反射 Origin 的
	// 实现就是全站 CSRF。非本地环境直接拦在启动阶段。
	if !c.isLocalEnv() && c.Security.CORS.Enabled && c.Security.CORS.AllowCredentials {
		for _, o := range c.Security.CORS.AllowOrigins {
			if strings.TrimSpace(o) == "*" {
				return errors.New("APP_SECURITY_CORS_ALLOW_ORIGINS 含 \"*\" 且 APP_SECURITY_CORS_ALLOW_CREDENTIALS=true：" +
					"这等于允许任意站点带着用户 Cookie 调用本 API。请显式列出前端域名，或关闭 ALLOW_CREDENTIALS")
			}
		}
	}
	if len(bad) > 0 {
		// Env 为空的情况已在函数开头拦下，这里只剩 local / 非 local 两种。
		hint := "请用 openssl rand -base64 48 生成随机值后重启"
		if c.isLocalEnv() {
			hint = "本地开发可以直接把这些行从 .env 里删掉，启动时会自动生成随机密钥"
		}
		return fmt.Errorf(
			"检测到不适合生产的密钥（env=%s）：%s。"+
				"这些密钥一旦是公开或可猜的字符串，任何人都能伪造管理员 token、"+
				"或解密已加密的实名证件信息，且不会有任何运行时症状。%s",
			c.Project.Env, strings.Join(bad, "、"), hint)
	}
	return nil
}

// loadDotEnv 找到配置文件并把里面的键值读进环境变量。
//
// 查找顺序（命中一个就停）：
//
//	APP_CONFIG_FILE      显式指定（主程序的 -c 参数写的也是它）
//	<可执行文件目录>/smart.conf   单文件部署的标准位置
//	<可执行文件目录>/.env
//	<工作目录>及其各级父目录/.env  本地开发：在子目录里跑 go test 也能读到仓库根的 .env
//
// 已经存在的环境变量优先级更高（godotenv.Load 不覆盖），
// 所以容器里用 environment 注入的值不会被镜像里残留的文件盖掉。
func loadDotEnv() {
	for _, path := range candidateConfigFiles() {
		if path == "" {
			continue
		}
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		if err := godotenv.Load(path); err != nil {
			hlog.Warnf("[config] 读取配置文件 %s 失败: %v", path, err)
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		LoadedFile = path
		warnIfWorldReadable(path, st.Mode())
		return
	}
}

// warnIfWorldReadable 配置文件对同机其它账号可读时提醒。
//
// 这个文件里有数据库口令、JWT 签名密钥、实名证件加密密钥 —— 拿到 JWT 密钥就能
// 伪造管理员令牌。打包时给的是 600，但客户用面板解压后多半变成 755
// （线上真见过），而"权限太宽"这件事没有任何运行时症状，只有出事时才知道。
// 只提醒不拒绝启动：拒绝会让一个本来能用的系统装不起来，提醒至少让人看得见。
func warnIfWorldReadable(path string, mode os.FileMode) {
	if mode.Perm()&0o077 == 0 {
		return
	}
	hlog.Warnf("[config] %s 的权限是 %04o，同机其它账号也能读到里面的数据库口令与密钥；"+
		"建议 chmod 600 %s", path, mode.Perm(), path)
}

// candidateConfigFiles 按优先级列出待尝试的配置文件路径。
func candidateConfigFiles() []string {
	var out []string
	if p := strings.TrimSpace(os.Getenv("APP_CONFIG_FILE")); p != "" {
		out = append(out, p)
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		dir := filepath.Dir(exe)
		out = append(out, filepath.Join(dir, DefaultConfigName), filepath.Join(dir, ".env"))
	}
	cwd, err := os.Getwd()
	if err != nil {
		return append(out, ".env")
	}
	for dir := cwd; ; {
		out = append(out, filepath.Join(dir, ".env"))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return out
}
