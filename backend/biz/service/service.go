package service

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"context"
)

// BaseService 提供服务层的基础功能
type BaseService struct {
	cfg *config.Config
	db  *postgres.Postgres
}

// NewBaseService 创建基础服务实例
func NewBaseService() *BaseService {
	return &BaseService{
		cfg: globals.Cfg,
		db:  globals.DB,
	}
}

// GetConfig 获取配置
func (s *BaseService) GetConfig() *config.Config {
	return s.cfg
}

// GetDB 获取数据库连接
func (s *BaseService) GetDB() *postgres.Postgres {
	return s.db
}

// Context 提供上下文相关的辅助方法
type Context struct {
	ctx context.Context
}

// NewSrvCtx 创建服务上下文
func NewSrvCtx(ctx context.Context) *Context {
	return &Context{ctx: ctx}
}
