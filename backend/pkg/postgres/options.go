package postgres

import (
	"time"
)

// Option 配置选项
type Option func(*Postgres)

// MaxPoolSize 设置最大连接池大小
func MaxPoolSize(size int) Option {
	return func(c *Postgres) {
		c.maxPoolSize = size
	}
}

// ConnAttempts 设置连接尝试次数
func ConnAttempts(attempts int) Option {
	return func(c *Postgres) {
		c.connAttempts = attempts
	}
}

// StatementTimeout 设置单条 SQL 的服务端超时（PostgreSQL statement_timeout）。
//
// <=0 表示不设置该运行参数，交给服务端/连接串自己的配置决定。
func StatementTimeout(d time.Duration) Option {
	return func(c *Postgres) {
		c.statementTimeout = d
	}
}

// ConnTimeout 设置连接超时时间
func ConnTimeout(timeout time.Duration) Option {
	return func(c *Postgres) {
		c.connTimeout = timeout
	}
}
