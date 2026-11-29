package utils

import (
	"testing"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestWithCreatedID(t *testing.T) {
	type resp struct {
		Code int32  `json:"code"`
		Msg  string `json:"msg"`
	}
	c := app.NewContext(0)
	if got := WithCreatedID(c, &resp{Code: 0}); got.(*resp) == nil {
		t.Fatal("没有 id 时应原样返回")
	}
	SetCreatedID(c, 0)
	if _, ok := c.Get(CreatedIDKey); ok {
		t.Fatal("id<=0 不应写入")
	}
	SetCreatedID(c, 42)
	m, ok := WithCreatedID(c, &resp{Code: 0, Msg: "ok"}).(map[string]any)
	if !ok || m["id"] != int64(42) || m["msg"] != "ok" {
		t.Fatalf("应合并 id 与原响应字段: %#v", m)
	}
}
