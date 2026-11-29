package observability

import (
	"context"

	"Printf/backend_template/internal/config"
	"github.com/hertz-contrib/obs-opentelemetry/provider"
)

var otelProvider provider.OtelProvider

// SetupTracing 配置分布式链路追踪
func SetupTracing(cfg *config.Config) error {
	if !cfg.Observability.Tracing.Enabled {
		return nil
	}

	p := provider.NewOpenTelemetryProvider(
		provider.WithServiceName(cfg.Observability.Tracing.ServiceName),
		provider.WithExportEndpoint(cfg.Observability.Tracing.Endpoint),
		provider.WithInsecure(),
	)

	otelProvider = p

	return nil
}

// ShutdownTracing 优雅地关闭链路追踪提供者
func ShutdownTracing(ctx context.Context) error {
	if otelProvider == nil {
		return nil
	}

	return otelProvider.Shutdown(ctx)
}
