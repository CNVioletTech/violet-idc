// 这个文件用外部测试包 middleware_test：auth_service 依赖 biz/middleware 签发令牌，
// 写在 package middleware 里会形成导入环。
package middleware_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/auth_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// TestRegister_NewUserIsActive 防根因回归。
//
// 生成的 UserRepoImpl.Create 用固定列清单 INSERT，status 一定会被列进去；
// 建号时不显式赋值就是 Go 零值 0，数据库上 `status smallint NOT NULL DEFAULT 1`
// 的默认值因此永远不生效 —— 每个自助注册的客户都落成 status=0。
// 这条测试直接查库看落地值，不看代码里写没写，改坏了必定红。
func TestRegister_NewUserIsActive(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)

	// Register 末尾要签发令牌，AuthMiddleware 没初始化会直接返回 ErrGenerateToken
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt middleware: %v", err)
	}

	ctx := context.Background()
	username := fmt.Sprintf("reg_status_test_%d", time.Now().UnixNano())
	// 测试上下文没有真实 ClientIP（落成 0.0.0.0），风控按"同 IP 24h 注册数"计数，
	// 反复跑全量测试会把这个 IP 的配额耗尽（code=68002）。前后都清掉这个 IP 的事件，
	// 避免共享开发库里的历史累积让测试变成环境态失败。
	cleanRisk := func() {
		_, _ = globals.DB.Pool.Exec(context.Background(),
			"DELETE FROM risk_events WHERE kind = 'register' AND ip IN ('', '0.0.0.0', '::')")
	}
	cleanRisk()
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), "DELETE FROM users WHERE username = $1", username)
		cleanRisk()
	})

	svc := auth_service.New(auth_service.Options{})
	_, ret := svc.Register(ctx, app.NewContext(0), &auth.RegisterReq{
		Username: username,
		Password: "Qp#4tN8!hXe2",
	})
	if ret != code.Success {
		t.Fatalf("注册失败: code=%d", ret)
	}

	var status int16
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT status FROM users WHERE username = $1", username).Scan(&status); err != nil {
		t.Fatalf("read status: %v", err)
	}
	if status != repo.UserStatusActive {
		t.Fatalf("新注册用户的 status 应为 %d(正常), 实际 %d", repo.UserStatusActive, status)
	}
}
