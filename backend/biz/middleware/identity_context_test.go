package middleware_test

import (
	"testing"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/utils"

	"github.com/cloudwego/hertz/pkg/app"
)

// JWT 中间件挂进上下文的是 *AdminIdentity / *UserIdentity 结构体指针。
// 业务层曾直接断言成 int64，断言恒失败导致操作人全部记成 0 或兜底值，
// 审计追溯整体失效。这里把"结构体指针也能取到 ID"钉死。
func TestCurrentAdminID_FromIdentityStruct(t *testing.T) {
	c := app.NewContext(1)
	c.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: 8, Username: "admin"})

	if got := utils.CurrentAdminID(c); got != 8 {
		t.Fatalf("CurrentAdminID = %d, want 8", got)
	}
}

func TestCurrentUserID_FromIdentityStruct(t *testing.T) {
	c := app.NewContext(1)
	c.Set(middleware.IdentityKeyUserID, &middleware.UserIdentity{UserID: 278, Username: "ticket_test1"})

	if got := utils.CurrentUserID(c); got != 278 {
		t.Fatalf("CurrentUserID = %d, want 278", got)
	}
}

// 测试/内部调用会直接塞裸整数，这条路径不能因为支持结构体而失效
func TestCurrentAdminID_FromPlainNumbers(t *testing.T) {
	cases := []struct {
		name string
		val  any
		want int64
	}{
		{"int64", int64(5), 5},
		{"int", 6, 6},
		{"float64(JWT 声明反序列化后的形态)", float64(7), 7},
		{"未登录", nil, 0},
		{"类型不认识", "8", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := app.NewContext(1)
			if tc.val != nil {
				c.Set(middleware.IdentityKeyAdminID, tc.val)
			}
			if got := utils.CurrentAdminID(c); got != tc.want {
				t.Fatalf("CurrentAdminID = %d, want %d", got, tc.want)
			}
		})
	}
}
