package app

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/crypto"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/online"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/storage"
)

// Runtime 聚合应用运行时依赖，供新代码显式注入使用。
type Runtime struct {
	Config        *config.Config
	DB            *postgres.Postgres
	Cache         cache.Cache
	Storage       storage.Storage
	MQ            mq.MessageQueue
	RealKycCipher crypto.Cipher
	OnlineTracker *online.Tracker
	CronScheduler *cron.Scheduler
}

// RuntimeOptions 控制运行时构建选项。
type RuntimeOptions struct {
	ConfigMutator func(*config.Config)
	// BeforeConnect 连库之前调用，见 globals.BuildOptions.BeforeConnect。
	BeforeConnect func(*config.Config)
}

// NewRuntime 初始化运行时资源，并同步到 globals 兼容层。
func NewRuntime() (*Runtime, error) {
	return NewRuntimeWithOptions(RuntimeOptions{})
}

// NewRuntimeWithOptions 初始化运行时资源，并支持在资源构建前调整配置。
func NewRuntimeWithOptions(opts RuntimeOptions) (*Runtime, error) {
	resources, err := globals.BuildWithOptions(globals.BuildOptions{
		ConfigMutator: opts.ConfigMutator,
		BeforeConnect: opts.BeforeConnect,
	})
	if err != nil {
		return nil, err
	}

	globals.Adopt(resources)

	return &Runtime{
		Config:        resources.Cfg,
		DB:            resources.DB,
		Cache:         resources.CacheClient,
		Storage:       resources.StorageClient,
		MQ:            resources.MQClient,
		RealKycCipher: resources.RealKycCipher,
		OnlineTracker: resources.OnlineTracker,
		CronScheduler: resources.CronScheduler,
	}, nil
}

// Close 释放运行时资源。
func (r *Runtime) Close() {
	globals.Close()
}
