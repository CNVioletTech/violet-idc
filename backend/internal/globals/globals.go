package globals

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/crypto"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/online"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/snowflake"
	"Printf/backend_template/pkg/storage"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

var (
	Cfg           *config.Config     // Cfg 全局 配置实例
	DB            *postgres.Postgres // DB  全局 PostgreSQL
	CacheClient   cache.Cache        // CacheClient 全局 缓存实例
	StorageClient storage.Storage    // StorageClient 全局 文件存储实例
	MQClient      mq.MessageQueue    // MQClient 全局 消息队列实例
	RealKycCipher crypto.Cipher      // RealKycCipher 实名认证 KYC 加解密
	OnlineTracker *online.Tracker    // OnlineTracker 在线用户追踪器
	CronScheduler *cron.Scheduler    // CronScheduler 定时任务调度器
	once          sync.Once
	initErr       error
)

// Resources 表示一组可注入的运行时资源。
type Resources struct {
	Cfg           *config.Config
	DB            *postgres.Postgres
	CacheClient   cache.Cache
	StorageClient storage.Storage
	MQClient      mq.MessageQueue
	RealKycCipher crypto.Cipher
	OnlineTracker *online.Tracker
	CronScheduler *cron.Scheduler
}

// BuildOptions 控制运行时资源构建阶段的配置覆写。
type BuildOptions struct {
	ConfigMutator func(*config.Config)
	// BeforeConnect 连库之前调用（配置已加载）。主程序用它先把数据库准备好
	// （库 / 用户不存在就建、补建表权限）——放在连库之后的话，库或用户不存在时
	// 连库这一步就失败退出了，准备工作永远轮不到执行。
	BeforeConnect func(*config.Config)
}

// Build 构建一组运行时资源，但不自动写回全局变量。
func Build() (*Resources, error) {
	return BuildWithOptions(BuildOptions{})
}

// BuildWithOptions 构建一组运行时资源，并允许在资源初始化前调整配置。
func BuildWithOptions(opts BuildOptions) (*Resources, error) {
	cfg, err := config.Load()
	if err != nil {
		hlog.Errorf("配置加载失败: %v", err)
		return nil, err
	}
	if opts.ConfigMutator != nil {
		opts.ConfigMutator(cfg)
	}
	if opts.BeforeConnect != nil {
		opts.BeforeConnect(cfg)
	}

	maxConns := cfg.Database.MaxConns
	if maxConns <= 0 {
		maxConns = 20
	}
	db, err := postgres.New(cfg.Database.URL,
		postgres.MaxPoolSize(maxConns),
		postgres.StatementTimeout(cfg.Database.StatementTimeout))
	if err != nil {
		hlog.Errorf("数据库连接失败: %v", err)
		return nil, err
	}

	resources := &Resources{
		Cfg:           cfg,
		DB:            db,
		OnlineTracker: online.NewTracker(30 * time.Minute),
		CronScheduler: cron.New(),
		MQClient:      mq.NewNoop(),
	}

	switch cfg.Cache.Driver {
	case "redis":
		resources.CacheClient, err = cache.NewRedis(
			cfg.Cache.Redis.Addr,
			cfg.Cache.Redis.Password,
			cfg.Cache.Redis.DB,
			cfg.Cache.Prefix,
		)
		if err != nil {
			db.Close()
			hlog.Errorf("Redis 缓存连接失败: %v", err)
			return nil, err
		}
		hlog.Info("Redis 缓存已启用")
	default:
		resources.CacheClient = cache.NewMemory(cfg.Cache.Prefix, 5*time.Minute)
		hlog.Info("内存缓存已启用")
	}

	switch cfg.Storage.Driver {
	case "oss":
		resources.StorageClient, err = storage.NewOSS(
			cfg.Storage.OSS.Endpoint,
			cfg.Storage.OSS.Bucket,
			cfg.Storage.OSS.AccessKeyID,
			cfg.Storage.OSS.AccessKeySecret,
			cfg.Storage.OSS.BaseURL,
		)
		if err != nil {
			if resources.CacheClient != nil {
				_ = resources.CacheClient.Close()
			}
			db.Close()
			hlog.Errorf("OSS 存储初始化失败: %v", err)
			return nil, err
		}
		hlog.Info("OSS 存储已启用")
	default:
		resources.StorageClient, err = storage.NewLocal(
			cfg.Storage.Local.RootPath,
			cfg.Storage.Local.BaseURL,
		)
		if err != nil {
			if resources.CacheClient != nil {
				_ = resources.CacheClient.Close()
			}
			db.Close()
			hlog.Errorf("本地存储初始化失败: %v", err)
			return nil, err
		}
		hlog.Info("本地文件存储已启用")
	}

	if cfg.MQ.Enabled {
		switch cfg.MQ.Driver {
		case "nats":
			// ReconnectWait / MaxReconnects 必须显式给：NewNats 只在 cfg==nil
			// 时才用 DefaultNatsConfig，这里传了结构体，零值就是**零值**——
			// MaxReconnects=0 在 nats.go 里的语义是"一次都不重连"，
			// 于是生产上第一次网络抖动就把连接永久关掉：进程还活着、健康检查还绿，
			// 但开通/出账/通知这些异步链路全部静默停摆（见 pkg/mq/nats.go 的
			// ClosedHandler 注释）。60 次 × 2s ≈ 2 分钟，与 DefaultNatsConfig 一致。
			// Replicas 不在这里兜底：NewNats 自己会把 <=0 归一成 1。
			natsCfg := mq.DefaultNatsConfig()
			if cfg.MQ.URL != "" {
				natsCfg.URL = cfg.MQ.URL
			}
			if cfg.MQ.Name != "" {
				natsCfg.Name = cfg.MQ.Name
			}
			natsCfg.Replicas = cfg.MQ.Replicas
			resources.MQClient, err = mq.NewNats(natsCfg)
			if err != nil {
				if resources.CacheClient != nil {
					_ = resources.CacheClient.Close()
				}
				db.Close()
				hlog.Errorf("NATS 初始化失败: %v", err)
				return nil, err
			}
			hlog.Info("NATS 消息队列已启用")
		default:
			hlog.Warnf("未知 MQ 驱动 %q，回退为 noop", cfg.MQ.Driver)
		}
	}

	if cfg.Security.RealKyc.Key != "" {
		resources.RealKycCipher, err = crypto.NewCipher(
			cfg.Security.RealKyc.Algorithm,
			cfg.Security.RealKyc.Key,
			cfg.Security.RealKyc.IV,
		)
		if err != nil {
			if resources.MQClient != nil {
				_ = resources.MQClient.Close()
			}
			if resources.CacheClient != nil {
				_ = resources.CacheClient.Close()
			}
			db.Close()
			hlog.Errorf("KYC 加密初始化失败: %v", err)
			return nil, err
		}
		hlog.Infof("KYC 加密已启用，算法: %s", cfg.Security.RealKyc.Algorithm)
	}

	snowflake.Init(1)
	hlog.Info("雪花 ID 生成器已初始化")

	resources.CronScheduler.Start()
	hlog.Info("定时任务调度器已启动")
	hlog.Info("服务器初始化成功")

	return resources, nil
}

// alert.Dedup 需要缓存，但 pkg/alert 不能 import 本包（会与 pkg/mq 成环，
// 见 pkg/alert/dedup.go 的 CacheProvider 注释）。这里注入一个取值函数而不是
// 实例：CacheClient 在 Adopt/Close 里会被重新赋值，直接传实例会拿到过期引用。
func init() {
	alert.CacheProvider = func() cache.Cache { return CacheClient }
}

// Adopt 将一组资源挂载到全局兼容层。
func Adopt(resources *Resources) {
	if resources == nil {
		return
	}
	Cfg = resources.Cfg
	DB = resources.DB
	CacheClient = resources.CacheClient
	StorageClient = resources.StorageClient
	MQClient = resources.MQClient
	RealKycCipher = resources.RealKycCipher
	OnlineTracker = resources.OnlineTracker
	CronScheduler = resources.CronScheduler
}

// Init 初始化全局变量。
func Init() error {
	once.Do(func() {
		resources, err := Build()
		if err != nil {
			initErr = err
			return
		}
		Adopt(resources)
	})
	return initErr
}

// Close 关闭全局资源
func Close() {
	if CronScheduler != nil {
		CronScheduler.Stop()
		hlog.Info("定时任务调度器已停止")
	}
	CronScheduler = nil
	if MQClient != nil {
		_ = MQClient.Close()
		hlog.Info("消息队列连接已关闭")
	}
	MQClient = nil
	if CacheClient != nil {
		_ = CacheClient.Close()
		hlog.Info("缓存连接已关闭")
	}
	CacheClient = nil
	if DB != nil {
		DB.Close()
		hlog.Info("数据库连接已关闭")
	}
	DB = nil
	StorageClient = nil
	RealKycCipher = nil
	OnlineTracker = nil
	Cfg = nil
	initErr = nil
	once = sync.Once{}
}
