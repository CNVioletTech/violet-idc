package config

import (
	"time"
)

// Config 应用程序所有配置
type Config struct {
	Project ProjectConfig `envPrefix:"APP_PROJECT_"`

	Server        ServerConfig        `envPrefix:"APP_SERVER_"`
	Kitex         KitexConfig         `envPrefix:"APP_KITEX_"`
	Database      DatabaseConfig      `envPrefix:"APP_DATABASE_"`
	Observability ObservabilityConfig `envPrefix:"APP_OBSERVABILITY_"`
	I18n          I18nConfig          `envPrefix:"APP_I18N_"`
	Security      SecurityConfig      `envPrefix:"APP_SECURITY_"`

	Alipay AlipayConfig `envPrefix:"APP_ALIPAY_"`

	OAuth       OAuthConfig       `envPrefix:"APP_OAUTH_"`
	OAuthServer OAuthServerConfig `envPrefix:"APP_OAUTH_SERVER_"`

	Cache   CacheConfig   `envPrefix:"APP_CACHE_"`
	Storage StorageConfig `envPrefix:"APP_STORAGE_"`
	Module  ModuleConfig  `envPrefix:"APP_MODULE_"`

	MQ MQConfig `envPrefix:"APP_MQ_"`

	Billing BillingConfig `envPrefix:"APP_BILLING_"`

	License LicenseConfig `envPrefix:"APP_LICENSE_"`
	Update  UpdateConfig  `envPrefix:"APP_UPDATE_"`

	WechatPay WechatPayConfig `envPrefix:"APP_WECHATPAY_"`

	// DataDir 运行期数据的根目录（上传文件、日志、模板、授权证书、升级临时件）。
	// 留空时按「配置文件所在目录 → 工作目录」推导，见 loader.resolvePaths。
	DataDir string `env:"APP_DATA_DIR"`

	BuiltAt   time.Time `env:"BUILT_AT"`
	BuiltHash string    `env:"BUILT_HASH"`
}

// ProjectConfig 应用元信息
type ProjectConfig struct {
	Name string `env:"NAME" envDefault:"backend-template"`
	// Env 部署环境，**必须显式声明**，故意不给 envDefault。
	//
	// 给了默认值 "local" 之后，"忘了设 APP_PROJECT_ENV" 和 "这确实是本地开发机"
	// 在配置里长得一模一样，而密钥校验的松紧全系于此：默认成 local 意味着
	// 任何忘记设置的生产部署都会拿到本地环境的宽松待遇（JWT 密钥自动生成
	// → 每次重启把所有人踢下线，KYC 占位密钥不校验 → 实名证件用公开字符串加密）。
	// 留空时 validateSecrets 直接报错，让人去补这一行。
	Env string `env:"ENV"`
	// Version 当前版本号。在线更新据此判断有没有新版，
	// 授权回连也会上报它（好知道客户跑的是哪个版本）。
	// 发版时用 -ldflags 注入 buildinfo.Version，env 可覆盖。
	Version string `env:"VERSION" envDefault:""`
}

// ServerConfig HTTP 服务器配置
type ServerConfig struct {
	Host               string        `env:"HOST" envDefault:""`
	Port               int           `env:"PORT" envDefault:"8848"`
	MaxRequestBodySize int           `env:"MAX_REQUEST_BODY_SIZE" envDefault:"4194304"`
	ReadTimeout        time.Duration `env:"READ_TIMEOUT" envDefault:"30s"`
	WriteTimeout       time.Duration `env:"WRITE_TIMEOUT" envDefault:"30s"`
	IdleTimeout        time.Duration `env:"IDLE_TIMEOUT" envDefault:"60s"`
	SwaggerEnabled     bool          `env:"SWAGGER_ENABLED" envDefault:"false"`
}

// KitexConfig Kitex gRPC 服务器配置
type KitexConfig struct {
	Enabled bool   `env:"ENABLED" envDefault:"true"`
	Host    string `env:"HOST" envDefault:"0.0.0.0"`
	Port    int    `env:"PORT" envDefault:"8888"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	URL            string `env:"URL" envDefault:"postgres://backend:backend@localhost:5432/backend_template?sslmode=disable"`
	AutoMigrate    bool   `env:"AUTO_MIGRATE" envDefault:"false"`    // 是否在启动前自动执行数据库迁移
	EnsureDatabase bool   `env:"ENSURE_DATABASE" envDefault:"false"` // 是否自动创建数据库（如果不存在）
	// MaxConns 连接池上限。原先在 globals 里写死 10，稍有并发就全部请求排队等连接，
	// 而且没法按机器规格调。默认 20，按 CPU/内存和 PostgreSQL 的 max_connections 调整。
	// SuperuserURL 超级用户连接串，**只在首次启动准备数据库时用一次**：
	// 建库、建用户、补 public 模式的建表权限（PostgreSQL 15+ 起这一步免不了，
	// 而应用账号自己给不了自己权限）。用完程序会把这一行从配置文件里删掉，
	// 不让超级用户口令常驻在磁盘上。
	//
	// 进程以 root 运行时不需要配它：那种情况下直接用本机的 postgres 超级用户
	// （unix 套接字 + peer 认证）就够了。面板里运行用户是 www 时才需要这一行。
	SuperuserURL string `env:"SUPERUSER_URL" envDefault:""`

	MaxConns int `env:"MAX_CONNS" envDefault:"20"`
	// StatementTimeout 单条 SQL 的服务端超时（PostgreSQL statement_timeout）。
	//
	// 原先在 pkg/postgres 里硬编码 30s，没有任何调节余地：报表导出、对账扫描、
	// 大批量数据导入这类正常业务一旦超过 30s 就被数据库直接掐断，
	// 而现场唯一能做的就是改代码重新发版。
	// 0 表示不限制——不建议，一条漏索引的全表 JOIN 就能一直占着连接，
	// 几条并发就把整个连接池拖死，且数据库侧看不到任何终止信号。
	StatementTimeout time.Duration `env:"STATEMENT_TIMEOUT" envDefault:"30s"`
}

// ObservabilityConfig 可观测性配置
type ObservabilityConfig struct {
	Logging LoggingConfig `envPrefix:"LOGGING_"`
	Tracing TracingConfig `envPrefix:"TRACING_"`
	Metrics MetricsConfig `envPrefix:"METRICS_"`
	DBLog   DBLogConfig   `envPrefix:"DB_LOG_"`
	// OperationLog 管理端操作审计（operation_records），与 DBLog 分工见
	// pkg/middleware/operation_record.go 的包注释。
	OperationLog OperationLogConfig `envPrefix:"OPERATION_LOG_"`
}

// LoggingConfig 日志配置
type LoggingConfig struct {
	Level         string `env:"LEVEL" envDefault:"info"`
	FilePath      string `env:"FILE_PATH" envDefault:"./storage/logs/app.log"`
	MaxSize       int    `env:"MAX_SIZE" envDefault:"100"`        // 单个日志文件最大大小（MB）
	MaxBackups    int    `env:"MAX_BACKUPS" envDefault:"30"`      // 保留的旧日志文件数量
	MaxAge        int    `env:"MAX_AGE" envDefault:"7"`           // 保留日志文件的最大天数
	Compress      bool   `env:"COMPRESS" envDefault:"true"`       // 是否压缩旧日志文件
	EnableFile    bool   `env:"ENABLE_FILE" envDefault:"true"`    // 是否启用文件输出
	EnableConsole bool   `env:"ENABLE_CONSOLE" envDefault:"true"` // 是否启用控制台输出
}

// TracingConfig 链路追踪配置
type TracingConfig struct {
	Enabled     bool    `env:"ENABLED" envDefault:"false"`
	ServiceName string  `env:"SERVICE_NAME" envDefault:"backend_template"`
	Endpoint    string  `env:"ENDPOINT" envDefault:"localhost:4317"`
	SampleRate  float64 `env:"SAMPLE_RATE" envDefault:"1.0"`
}

// MetricsConfig 指标配置
type MetricsConfig struct {
	Enabled bool   `env:"ENABLED" envDefault:"false"`
	Path    string `env:"PATH" envDefault:"/metrics"`
	Port    int    `env:"PORT" envDefault:"9090"`
	// Host 指标端口绑定的地址，默认只绑回环。
	//
	// 原来是 fmt.Sprintf(":%d", port) —— 绑 0.0.0.0，任何能路由到这台机器的人
	// 都能匿名 GET /metrics。指标不是"无所谓的运维数据"：hertz_server_throughput
	// 带着完整的 path 标签（等于把全部接口路径和调用量摊开），Go collector 泄露
	// 版本与内存布局，业务计数器（如 billing_money_critical_failures_total）
	// 直接告诉外面"这套系统现在有多少笔钱出了问题"。
	//
	// 默认 127.0.0.1：本机 node_exporter/agent 抓取不受影响。
	// 容器里 Prometheus 在另一个容器时抓不到 —— 那种部署应当显式设成 0.0.0.0
	// 并同时配上 Username/Password，或者用 compose 网络 + 不发布该端口。
	Host string `env:"HOST" envDefault:"127.0.0.1"`
	// Username / Password 非空时，/metrics 需要 HTTP Basic Auth。
	// 绑到非回环地址却不配它，启动时会打一条 WARN。
	Username string `env:"USERNAME"`
	Password string `env:"PASSWORD"`
}

type DBLogConfig struct {
	Enabled       bool `env:"ENABLED" envDefault:"false"`
	MaskSensitive bool `env:"MASK_SENSITIVE" envDefault:"true"`
}

// OperationLogConfig 管理端操作审计配置。
//
// 默认开启（不同于 DBLog）：这是产品对外声称具备的审计能力，
// 而且只记管理员写操作，量级远小于全量请求日志。
type OperationLogConfig struct {
	Enabled       bool `env:"ENABLED" envDefault:"true"`
	MaskSensitive bool `env:"MASK_SENSITIVE" envDefault:"true"`
	// MaxParamsSize params 序列化后的字节上限，超过则整体丢弃只留标记。
	// 批量导入这类请求体可以到几十 MB，原样落库会把审计表撑爆。
	MaxParamsSize int `env:"MAX_PARAMS_SIZE" envDefault:"4096"`
}

// I18nConfig 国际化配置
type I18nConfig struct {
	// RootPath 磁盘上的文案目录。**留空 = 用编进二进制的那份**（pkg/i18n/locales），
	// 这是默认，也是绝大多数部署该有的样子。只有需要现场改文案时才指向一个目录；
	// 指了却读不到的语言会自动退回内嵌那份并打 Warn，不会让文案退化成裸 key。
	RootPath        string   `env:"ROOT_PATH" envDefault:""`
	DefaultLanguage string   `env:"DEFAULT_LANGUAGE" envDefault:"zh"`
	AcceptLanguages []string `env:"ACCEPT_LANGUAGES" envDefault:"zh,en" envSeparator:","`
	FormatBundle    string   `env:"FORMAT_BUNDLE" envDefault:"json"`
}

// SecurityConfig 安全配置
type SecurityConfig struct {
	CORS      CORSConfig      `envPrefix:"CORS_"`
	RequestID RequestIDConfig `envPrefix:"REQUEST_ID_"`
	Secure    SecureConfig    `envPrefix:"SECURE_"`
	JWT       JWTConfig       `envPrefix:"JWT_"`
	RateLimit RateLimitConfig `envPrefix:"RATE_LIMIT_"`
	RealKyc   RealKycConfig   `envPrefix:"REAL_KYC_"`
	Captcha   CaptchaConfig   `envPrefix:"CAPTCHA_"`
	// LegacySuperAdminRoleID 已停用：以前按这个角色编号认超管，现在只认角色编码 super_admin，填什么都不影响权限。
	// 留着这一项只为两件事：老配置文件里还写着它时不报「不认识的变量」；启动时查一眼这个编号
	// 是不是一个普通角色（以前被误当成超管），是就打告警，见 admin_role_service.WarnNumberedSuperAdmin。
	LegacySuperAdminRoleID int64 `env:"SUPER_ADMIN_ROLE_ID" envDefault:"8"`
	// TrustedProxyCIDRs 额外信任的前置代理网段（空格或逗号分隔，单个 IP 也可）。
	// 站点前面挂了 CDN/WAF 且不是走 Docker 版 nginx（如宝塔单文件部署）时，把 CDN 回源
	// 节点网段填这里，后端才会跳过这些对端去 X-Forwarded-For 里取真实客户端 IP；
	// 否则限流、审计、风控看到的全是 CDN 节点。回环与 RFC1918 私网默认信任。
	TrustedProxyCIDRs string `env:"TRUSTED_PROXY_CIDRS"`
}

// CaptchaConfig 图形验证码配置。
//
// 默认关闭：现有前端/联调脚本都还没带 captcha 字段，默认打开会当场把
// 登录和注册全部打挂。代码路径是完整的，上线前把这个开关打开即可。
type CaptchaConfig struct {
	// LoginEnabled 登录与注册是否强制校验图形验证码。
	// 限流只能压慢撞库速度，压不住带住宅代理池的慢速长跑；验证码才是那道门槛。
	LoginEnabled bool `env:"LOGIN_ENABLED" envDefault:"false"`
}

// RateLimitConfig 限流配置
type RateLimitConfig struct {
	Enabled bool `env:"ENABLED" envDefault:"false"`
	// 默认值按"一个办公室出口 IP 上几个人同时用后台"定：后台首页一次并发三十来个接口，
	// 10/s + 桶 20 会让登录后首屏一半请求 429（无头浏览器实测），用户看到的就是
	// "上一秒正常下一秒报错"。静态资源本来就不限流，这里只管 API。
	Rate  float64 `env:"RATE" envDefault:"60"`   // 每秒令牌填充速率
	Burst int     `env:"BURST" envDefault:"150"` // 令牌桶容量
}

// RealKycConfig 实名认证 KYC 加密配置
type RealKycConfig struct {
	Algorithm string `env:"ALGORITHM" envDefault:"AES-256-CFB"` // 加密算法: AES-256-CFB, SM4-CBC
	Key       string `env:"KEY" envDefault:""`                  // 加密密钥
	IV        string `env:"IV" envDefault:""`                   // 初始化向量
}

// CORSConfig 跨域配置
type CORSConfig struct {
	Enabled bool `env:"ENABLED" envDefault:"true"`
	// AllowOrigins 故意没有默认值：默认 "*" 配上 AllowCredentials=true 等于
	// 允许任意站点带着用户 Cookie 调用本 API。未配置时 server.go 会跳过注册 CORS
	// 中间件（即只允许同源），部署方必须显式列出前端域名。
	AllowOrigins     []string `env:"ALLOW_ORIGINS" envSeparator:","`
	AllowMethods     []string `env:"ALLOW_METHODS" envDefault:"*" envSeparator:","`
	AllowHeaders     []string `env:"ALLOW_HEADERS" envDefault:"*" envSeparator:","`
	ExposeHeaders    []string `env:"EXPOSE_HEADERS" envDefault:"Content-Length" envSeparator:","`
	AllowCredentials bool     `env:"ALLOW_CREDENTIALS" envDefault:"false"`
	MaxAge           int      `env:"MAX_AGE" envDefault:"43200"`
}

// RequestIDConfig 请求 ID 配置
type RequestIDConfig struct {
	Enabled bool `env:"ENABLED" envDefault:"true"`
}

// SecureConfig 安全中间件配置
type SecureConfig struct {
	Enabled bool `env:"ENABLED" envDefault:"true"`
}

// JWTConfig JWT 认证配置
type JWTConfig struct {
	// Secret / AdminSecret 故意没有 envDefault：内置默认值等于把签名密钥写进公开仓库，
	// 任何人都能伪造 token。必须由部署方通过环境变量提供；
	// 只有 APP_PROJECT_ENV=local 时会在启动阶段自动生成随机值（见 loader.validateSecrets）。
	Secret          string        `env:"SECRET"`
	AdminSecret     string        `env:"ADMIN_SECRET"`
	Issuer          string        `env:"ISSUER" envDefault:"backend-template"`
	AccessTokenTTL  time.Duration `env:"ACCESS_TOKEN_TTL" envDefault:"2h"`
	RefreshTokenTTL time.Duration `env:"REFRESH_TOKEN_TTL" envDefault:"168h"` // 7 days
}

type AlipayConfig struct {
	Enabled         bool   `env:"ENABLED" envDefault:"false"`
	GatewayURL      string `env:"GATEWAY_URL" envDefault:"https://openapi.alipay.com/gateway.do"`
	AppID           string `env:"APP_ID" envDefault:""`
	PrivateKey      string `env:"PRIVATE_KEY" envDefault:""`
	AlipayPublicKey string `env:"ALIPAY_PUBLIC_KEY" envDefault:""`
	Charset         string `env:"CHARSET" envDefault:"utf-8"`
	SignType        string `env:"SIGN_TYPE" envDefault:"RSA2"`
	AppAuthToken    string `env:"APP_AUTH_TOKEN" envDefault:""`
	// NotifyURL 支付异步回调地址（须公网可达，如 https://api.example.com/api/v1/payments/alipay/notify）
	NotifyURL string `env:"NOTIFY_URL" envDefault:""`
	// ReturnURL 支付完成后浏览器同步跳转地址
	ReturnURL string `env:"RETURN_URL" envDefault:""`
}

// CacheConfig 缓存配置
type CacheConfig struct {
	Driver string      `env:"DRIVER" envDefault:"memory"` // redis | memory
	Prefix string      `env:"PREFIX" envDefault:"bt:"`
	Redis  RedisConfig `envPrefix:"REDIS_"`
}

// RedisConfig Redis 连接配置
type RedisConfig struct {
	Addr     string `env:"ADDR" envDefault:"localhost:6379"`
	Password string `env:"PASSWORD" envDefault:""`
	DB       int    `env:"DB" envDefault:"0"`
}

// StorageConfig 文件存储配置
type StorageConfig struct {
	Driver string             `env:"DRIVER" envDefault:"local"` // local | oss
	Local  LocalStorageConfig `envPrefix:"LOCAL_"`
	OSS    OSSStorageConfig   `envPrefix:"OSS_"`
	// Template 模板包解压根目录。
	//
	// 刻意与 uploads **分开存放**：模板包里含可执行的 HTML/JS，而 uploads 是用户
	// 上传的普通附件。混在一起会让「用户上传的文件」有机会被当作模板资源提供出去，
	// 等于把任意文件上传升级成站点 XSS。分目录后可对两者施加不同的访问与备份策略。
	TemplateRoot string `env:"TEMPLATE_ROOT" envDefault:"./storage/templates"`
	// TemplateMaxSize 单个模板包解压后的总大小上限（字节），防 zip 炸弹。
	TemplateMaxSize int64 `env:"TEMPLATE_MAX_SIZE" envDefault:"52428800"` // 50MB
}

// LocalStorageConfig 本地存储配置
type LocalStorageConfig struct {
	RootPath string `env:"ROOT_PATH" envDefault:"./storage/uploads"`
	BaseURL  string `env:"BASE_URL" envDefault:"/uploads"`
}

// OSSStorageConfig 阿里云 OSS 存储配置
type OSSStorageConfig struct {
	Endpoint        string `env:"ENDPOINT" envDefault:""`
	Bucket          string `env:"BUCKET" envDefault:""`
	AccessKeyID     string `env:"ACCESS_KEY_ID" envDefault:""`
	AccessKeySecret string `env:"ACCESS_KEY_SECRET" envDefault:""`
	BaseURL         string `env:"BASE_URL" envDefault:""`
}

// MQConfig 消息队列配置
type MQConfig struct {
	Enabled bool   `env:"ENABLED" envDefault:"false"`
	Driver  string `env:"DRIVER" envDefault:"nats"` // nats
	URL     string `env:"URL" envDefault:"nats://localhost:4222"`
	Name    string `env:"NAME" envDefault:"backend-template"`
	// Replicas JetStream 流的副本数。默认 1（单节点，无冗余）。
	// 部署了 NATS 集群才调大（值不能超过集群节点数，否则建流直接失败）；
	// 保持 1 意味着承载该流的节点一挂，未消费的订单/账单事件全部不可用。
	Replicas int `env:"REPLICAS" envDefault:"1"`
}

// WechatPayConfig 微信支付 (APIv3 直连商户) 配置
type WechatPayConfig struct {
	Enabled bool `env:"ENABLED" envDefault:"false"`
	// MchID 商户号
	MchID string `env:"MCH_ID" envDefault:""`
	// CertSerialNo 商户 API 证书序列号
	CertSerialNo string `env:"CERT_SERIAL_NO" envDefault:""`
	// PrivateKey 商户 API 私钥 (PEM 文本)
	PrivateKey string `env:"PRIVATE_KEY" envDefault:""`
	// APIv3Key APIv3 密钥（回调解密）
	APIv3Key string `env:"APIV3_KEY" envDefault:""`
	// AppID 关联的公众号/应用 ID
	AppID string `env:"APP_ID" envDefault:""`
	// NotifyURL 支付异步回调地址（须公网 HTTPS）
	NotifyURL string `env:"NOTIFY_URL" envDefault:""`
}

// BillingConfig 计费引擎配置 (architecture.md §4 + 附录 B)
type BillingConfig struct {
	// JobsEnabled 是否注册计费定时任务（出账/扣费/欠费/提醒）
	JobsEnabled bool `env:"JOBS_ENABLED" envDefault:"true"`
	// MeteredMode 按量计费处理模式: invoice=出账扣费(默认) / realtime=实时扣费 (architecture §4.4)
	MeteredMode string `env:"METERED_MODE" envDefault:"invoice"`
	// InvoiceDueDays 账单生成后的付款期限（天）
	InvoiceDueDays int `env:"INVOICE_DUE_DAYS" envDefault:"7"`
	// GraceDays 欠费宽限期（天），超过后暂停服务 (architecture §4.7)
	GraceDays int `env:"GRACE_DAYS" envDefault:"3"`
	// RetainDays 暂停后的保留期（天），超过后终止服务 (architecture §4.7)
	RetainDays int `env:"RETAIN_DAYS" envDefault:"7"`
	// LowBalanceThreshold 余额不足预警阈值（元）
	LowBalanceThreshold string `env:"LOW_BALANCE_THRESHOLD" envDefault:"10.00"`
	// AlertEmail 平台内部预警收件邮箱（如客户流失风险汇总），留空则不发
	AlertEmail string `env:"ALERT_EMAIL" envDefault:""`
	// OrderExpire 新购订单未支付的有效期，超过后由 order_timeout 任务自动取消。
	//
	// 做成可配是因为这个值卡在两难中间，不同业务模式的合适值差很远：
	// 太短，用户切去银行 App 转账回来订单没了（还占着已核销的库存/优惠券引用）；
	// 太长，未支付订单长期挂着，价格变动、优惠券过期之后照原价成交。
	// 默认 2h：留足线下转账/对公汇款的往返时间，又不至于跨天。
	OrderExpire time.Duration `env:"ORDER_EXPIRE" envDefault:"2h"`
}

// ModuleConfig 业务模块启停开关
type ModuleConfig struct {
	Auth         ModuleSwitch `envPrefix:"AUTH_"`
	User         ModuleSwitch `envPrefix:"USER_"`
	UserReal     ModuleSwitch `envPrefix:"USER_REAL_"`
	Admin        ModuleSwitch `envPrefix:"ADMIN_"`
	Notification ModuleSwitch `envPrefix:"NOTIFICATION_"`
	OAuthServer  ModuleSwitch `envPrefix:"OAUTH_SERVER_"`
	DataTransfer ModuleSwitch `envPrefix:"DATA_TRANSFER_"`
	Common       ModuleSwitch `envPrefix:"COMMON_"`
	// Billing 计费域（商品/定价/订单/支付/资产/账单/用量/实例/租户等 12 个路由模块）
	Billing ModuleSwitch `envPrefix:"BILLING_"`
	// Interop 与外部业务系统互通：数据迁移向导（魔方财务 / 魔方业务系统备份导入）等。
	// 进货侧插件（zjmf / mofang_finance）不受此开关影响——它们是 provisioner 插件，各有各的启用位。
	Interop ModuleSwitch `envPrefix:"INTEROP_"`
	// Domain 域名业务（internal/app/domain_module.go）
	Domain ModuleSwitch `envPrefix:"DOMAIN_"`
	// Console 新控制台配套接口：全局搜索、产品线、跨实例操作记录、工单附件
	Console ModuleSwitch `envPrefix:"CONSOLE_"`
	// AccessKey 客户访问密钥：所有客户可自助创建开放 API 密钥
	AccessKey ModuleSwitch `envPrefix:"ACCESS_KEY_"`
	// InstanceTransfer 客户自助实例过户。站点开关 features.instance_transfer 可在后台临时关掉
	InstanceTransfer ModuleSwitch `envPrefix:"INSTANCE_TRANSFER_"`
	// Mail 企业邮箱（internal/app/mail_module.go）
	Mail ModuleSwitch `envPrefix:"MAIL_"`
	// Delivery 交付：接入点测试与定时探测、地域与可用区、镜像、开通任务（internal/app/delivery_module.go）
	Delivery ModuleSwitch `envPrefix:"DELIVERY_"`
	// Finance 财务：审批中心、对账（internal/app/finance_module.go）。关掉时原有审批接口按出厂 1 步放行
	Finance ModuleSwitch `envPrefix:"FINANCE_"`
}

// ModuleSwitch 单个模块的启停开关
type ModuleSwitch struct {
	Enabled bool `env:"ENABLED" envDefault:"true"`
}

// LicenseConfig 授权。
//
// PublicKey 有编译期默认值（见 pkg/license 的内置常量），env 只是为了
// 自建授权服务器时能换掉。生产交付的二进制里公钥已经写死，改 env 也
// 只能换成另一把公钥——伪造不了证书，因为私钥在签发方手里。
type LicenseConfig struct {
	// Enabled 是否启用授权校验。默认 false —— 开源/自用部署不该被授权挡住，
	// 商业交付版本在构建时置为 true。
	Enabled bool `env:"ENABLED" envDefault:"false"`
	// Product 产品标识，须与签发方一致
	Product string `env:"PRODUCT" envDefault:"smart"`
	// ServerURL 授权服务器地址
	ServerURL string `env:"SERVER_URL" envDefault:""`
	// PublicKey base64(32 字节 Ed25519 公钥)。留空则用编译期内置值。
	PublicKey string `env:"PUBLIC_KEY" envDefault:""`
	// Domain 本站域名，用于授权绑定校验。留空则不校验域名。
	Domain string `env:"DOMAIN" envDefault:""`
	// StatePath 证书缓存位置
	StatePath string `env:"STATE_PATH" envDefault:"storage/license.json"`
}

// UpdateConfig 在线更新。更新服务器与授权服务器是同一台，
// 地址复用 APP_LICENSE_SERVER_URL，这里只放更新特有的项。
type UpdateConfig struct {
	// Channel 更新通道。stable 之外可以开 beta 给愿意尝鲜的客户。
	Channel string `env:"CHANNEL" envDefault:"stable"`
	// WorkDir 升级包下载目录。装完即删，但下载中可能占几百 MB，
	// 所以要放在数据盘而不是可能很小的系统盘。
	WorkDir string `env:"WORK_DIR" envDefault:"storage/update"`
	// AutoRestart 二进制替换/回滚成功后进程自行退出，交给外层（docker 的
	// restart 策略、systemd 的 Restart=always）拉起新版本。
	// 默认关：裸机手工运行时进程退出就没了，只有在确认外层会拉起时才开。
	// docker-compose.prod.yml 里开着（restart: unless-stopped）。
	AutoRestart bool `env:"AUTO_RESTART" envDefault:"false"`
}
