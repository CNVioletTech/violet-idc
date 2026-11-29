package kitex

import (
	kitexHandler "Printf/backend_template/biz/rpc"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/kitex/hello/helloservice"
	"fmt"
	"net"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/kitex/pkg/rpcinfo"
	"github.com/cloudwego/kitex/server"
)

// Server 封装 Kitex gRPC 服务器
type Server struct {
	cfg    *config.Config
	server server.Server
	// runErr 把后台 goroutine 里的监听错误送回给调用方。
	// 容量 1 + 非阻塞写：没人接收也不会把 goroutine 永久卡住。
	runErr chan error
}

// New 创建新的 Kitex 服务器
func New(cfg *config.Config) (*Server, error) {
	// 创建服务地址
	addr, err := net.ResolveTCPAddr("tcp", fmt.Sprintf("%s:%d", cfg.Kitex.Host, cfg.Kitex.Port))
	if err != nil {
		return nil, fmt.Errorf("无法解析 Kitex address: %w", err)
	}

	// 创建服务处理器
	handler := kitexHandler.NewHelloService()

	// 创建 Kitex 服务器
	svr := helloservice.NewServer(
		handler,
		server.WithServiceAddr(addr),
		server.WithServerBasicInfo(&rpcinfo.EndpointBasicInfo{
			ServiceName: "HelloService",
		}),
	)

	return &Server{
		cfg:    cfg,
		server: svr,
		runErr: make(chan error, 1),
	}, nil
}

// Run 启动 Kitex 服务器
func (s *Server) Run() {
	if !s.cfg.Kitex.Enabled {
		hlog.Info("Kitex 服务器已禁用")
		return
	}

	hlog.Infof("Kitex gRPC 服务器正在 %s:%d 上启动", s.cfg.Kitex.Host, s.cfg.Kitex.Port)
	go func() {
		if err := s.server.Run(); err != nil {
			// 不在这里 hlog.Fatal：Fatal 会直接 os.Exit，
			// 把 HTTP 服务器的优雅关闭、连接池回收、正在跑的定时任务全部跳过，
			// 端口冲突这种小事就变成一次硬杀。错误交回给 Application 决定怎么死。
			select {
			case s.runErr <- err:
			default:
			}
		}
	}()
}

// RunErr 返回监听错误通道。正常运行期间不会有值；
// 服务器起不来或异常退出时收到一个错误，由 Application 决定是否终止进程。
// s 为 nil（未启用 kitex）时返回 nil channel —— select 上永远不会就绪。
func (s *Server) RunErr() <-chan error {
	if s == nil {
		return nil
	}
	return s.runErr
}

// Stop 停止 Kitex 服务器
func (s *Server) Stop() error {
	if s.server == nil {
		return nil
	}
	return s.server.Stop()
}
