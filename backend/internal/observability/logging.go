package observability

import (
	"Printf/backend_template/internal/config"
	"io"
	"os"
	"path/filepath"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// SetupLogging 配置应用程序日志
func SetupLogging(cfg *config.Config) error {
	// 设置日志级别
	level := parseLogLevel(cfg.Observability.Logging.Level)
	hlog.SetLevel(level)

	// 如果启用文件输出，则配置文件日志
	if cfg.Observability.Logging.EnableFile {
		// 确保日志目录存在
		logDir := filepath.Dir(cfg.Observability.Logging.FilePath)
		if err := os.MkdirAll(logDir, 0755); err != nil {
			return err
		}

		// 配置 lumberjack 日志切割
		fileWriter := &lumberjack.Logger{
			Filename:   cfg.Observability.Logging.FilePath,
			MaxSize:    cfg.Observability.Logging.MaxSize,    // MB
			MaxBackups: cfg.Observability.Logging.MaxBackups, // 保留文件数
			MaxAge:     cfg.Observability.Logging.MaxAge,     // 天
			Compress:   cfg.Observability.Logging.Compress,   // 是否压缩
		}

		// 配置输出
		var writers []io.Writer
		if cfg.Observability.Logging.EnableFile {
			writers = append(writers, fileWriter)
		}
		if cfg.Observability.Logging.EnableConsole {
			writers = append(writers, os.Stdout)
		}

		// 创建多路输出
		multiWriter := io.MultiWriter(writers...)

		// 设置 hlog 输出
		hlog.SetOutput(multiWriter)

		hlog.Infof("日志配置已完成 - 级别: %s, 输出: %s (最大 %dMB, 保留 %d 个, %d 天)",
			cfg.Observability.Logging.Level,
			cfg.Observability.Logging.FilePath,
			cfg.Observability.Logging.MaxSize,
			cfg.Observability.Logging.MaxBackups,
			cfg.Observability.Logging.MaxAge,
		)
	} else if cfg.Observability.Logging.EnableConsole {
		// 仅控制台输出
		hlog.SetOutput(os.Stdout)
		hlog.Infof("日志配置已完成 - 级别: %s, 输出: 控制台", cfg.Observability.Logging.Level)
	}

	return nil
}

// parseLogLevel 从字符串解析日志级别
func parseLogLevel(level string) hlog.Level {
	switch level {
	case "trace":
		return hlog.LevelTrace
	case "debug":
		return hlog.LevelDebug
	case "info":
		return hlog.LevelInfo
	case "notice":
		return hlog.LevelNotice
	case "warn", "warning":
		return hlog.LevelWarn
	case "error":
		return hlog.LevelError
	case "fatal":
		return hlog.LevelFatal
	default:
		return hlog.LevelInfo
	}
}
