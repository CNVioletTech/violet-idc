package user_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/user"
)

func TestUserService_ListUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user.ListUserReq{}
	resp, code := s.ListUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserService_GetUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user.GetUserReq{}
	resp, code := s.GetUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserService_CreateUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user.CreateUserReq{}
	resp, code := s.CreateUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserService_UpdateUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user.UpdateUserReq{}
	resp, code := s.UpdateUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestUserService_DeleteUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &user.DeleteUserReq{}
	resp, code := s.DeleteUser(ctx, c, req)
	_ = resp
	_ = code
}
