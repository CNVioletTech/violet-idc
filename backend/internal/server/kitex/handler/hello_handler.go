package handler

import (
	hello "Printf/backend_template/pkg/kitex/hello"
	"context"
)

// HelloServiceImpl implements the last service interface defined in the IDL.
type HelloServiceImpl struct{}

// SayHello implements the HelloServiceImpl interface.
func (s *HelloServiceImpl) SayHello(ctx context.Context, req *hello.HelloRequest) (resp *hello.HelloResponse, err error) {
	// TODO: Your code here...
	return
}
