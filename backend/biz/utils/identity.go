package utils

import "github.com/cloudwego/hertz/pkg/app"

// JWT 中间件往 RequestContext 里挂的是 *middleware.AdminIdentity / *middleware.UserIdentity
// 结构体指针，不是裸 int64。各处业务代码原本直接 `c.Get("admin_id").(int64)`，
// 断言必然失败，于是操作人恒为 0 或兜底值，审计追溯整体失效。
//
// biz/middleware 反过来依赖 biz/utils（不能在这里 import 它，会成环），
// 所以用行为接口而不是具体类型来取值；身份结构体各自实现下面的方法即可。
type adminIDCarrier interface{ GetAdminID() int64 }

type userIDCarrier interface{ GetUserID() int64 }

// CurrentAdminID 返回当前登录管理员 ID；取不到返回 0。
// 调用方需自行决定 0 是拒绝请求还是留空（比如日志中间件允许留空）。
func CurrentAdminID(c *app.RequestContext) int64 {
	return contextID(c, "admin_id")
}

// CurrentUserID 返回当前登录用户（客户）ID；取不到返回 0。
func CurrentUserID(c *app.RequestContext) int64 {
	return contextID(c, "user_id")
}

func contextID(c *app.RequestContext, key string) int64 {
	if c == nil {
		return 0
	}
	v, exists := c.Get(key)
	if !exists || v == nil {
		return 0
	}
	switch id := v.(type) {
	case adminIDCarrier:
		return id.GetAdminID()
	case userIDCarrier:
		return id.GetUserID()
	case int64:
		return id
	case int:
		return int64(id)
	case int32:
		return int64(id)
	// JWT 声明里的数字反序列化后是 float64，部分中间件会直接透传
	case float64:
		return int64(id)
	}
	return 0
}
