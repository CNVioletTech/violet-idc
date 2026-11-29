package app

import (
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/app/server"
)

// HTTPModule 定义可插拔的 HTTP 模块。
type HTTPModule interface {
	Name() string
	Enabled(cfg *config.Config) bool
	RegisterHTTP(r *server.Hertz)
}

type httpModule struct {
	name     string
	enabled  func(cfg *config.Config) bool
	register func(r *server.Hertz)
}

// NewHTTPModule 创建一个函数式 HTTP 模块。
func NewHTTPModule(name string, enabled func(cfg *config.Config) bool, register func(r *server.Hertz)) HTTPModule {
	return &httpModule{
		name:     name,
		enabled:  enabled,
		register: register,
	}
}

func (m *httpModule) Name() string {
	return m.name
}

func (m *httpModule) Enabled(cfg *config.Config) bool {
	if m.enabled == nil {
		return true
	}
	return m.enabled(cfg)
}

func (m *httpModule) RegisterHTTP(r *server.Hertz) {
	if m.register != nil {
		m.register(r)
	}
}
