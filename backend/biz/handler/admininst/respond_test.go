package admininst

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// 回归：respondErr 的兜底曾被批量替换成调用自身（线上 stack overflow）。
func TestRespondErrNoSlotFallsBackToPlainError(t *testing.T) {
	c := app.NewContext(0)
	respondErr(context.Background(), c, code.VMOpFailed)
	if c.Response.StatusCode() != 200 || !strings.Contains(string(c.Response.Body()), "68208") {
		t.Fatalf("unexpected response: %d %s", c.Response.StatusCode(), c.Response.Body())
	}
}

func TestRespondErrWithChannelText(t *testing.T) {
	c := app.NewContext(0)
	ctx, slot := service_instance_service.WithChannelErr(context.Background())
	c.Set("vm_channel_err", slot)
	ctx = service_instance_service.WithAdminOps(ctx)
	service_instance_service.NoteChannelErrForTest(ctx, "重装中不能执行该操作")
	respondErr(ctx, c, code.VMOpFailed)
	if body := string(c.Response.Body()); !strings.Contains(body, "重装中不能执行该操作") {
		t.Fatalf("channel text missing: %s", body)
	}
}
