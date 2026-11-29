package rpc

import (
	"Printf/backend_template/pkg/kitex/hello"
	"context"
	"fmt"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// HelloServiceImpl 实现 HelloService 接口
type HelloServiceImpl struct{}

// NewHelloService 创建 HelloService 实现
func NewHelloService() *HelloServiceImpl {
	return &HelloServiceImpl{}
}

// SayHello 实现 SayHello 方法
func (s *HelloServiceImpl) SayHello(ctx context.Context, req *hello.HelloRequest) (*hello.HelloResponse, error) {
	hlog.CtxInfof(ctx, "收到 SayHello 请求: name=%s", req.GetName())

	resp := &hello.HelloResponse{
		Message:   fmt.Sprintf("Hello, %s!", req.GetName()),
		Timestamp: time.Now().Unix(),
	}

	return resp, nil
}
