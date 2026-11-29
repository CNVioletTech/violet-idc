package vmops

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// 冒烟 6.2-1：开放 API 改自动续费回 {"code":60500,"success":true}，功能生效了，
// 客户侧操作记录却是红色「失败」。走真实的 ActionLog 中间件 + 克隆库验证落库结果。
func TestActionLogRecordsModuleSuccessAsOK(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool

	var siID int64
	if err := pool.QueryRow(ctx, `SELECT id FROM service_instances WHERE deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&siID); err != nil {
		t.Skipf("skip: 库里没有服务实例: %v", err)
	}
	since := time.Now().Add(-time.Second)
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM instance_action_logs WHERE service_instance_id = $1
			AND actor_type = 'openapi' AND actor_name = 'action-log-test' AND created_at >= $2`, siID, since)
	})

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath:         root,
		AcceptLanguage:   []language.Tag{language.Chinese, language.English},
		DefaultLanguage:  language.Chinese,
		FormatBundleFile: "json",
		UnmarshalFunc:    sonic.Unmarshal,
		Loader:           hertzI18n.LoaderFunc(loader),
	})))
	r.Use(func(ctx context.Context, c *app.RequestContext) {
		c.Set("username", "action-log-test")
		c.Next(ctx)
	})
	g := r.Group("/api/open/v1/instances", ActionLog(entity.ActorOpenAPI))
	g.PUT("/:id/auto-renew", func(ctx context.Context, c *app.RequestContext) {
		if c.Query("fail") != "" {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		utils.Ok(ctx, c, code.ServiceInstanceSuccess, nil)
	})

	last := func() (result, errText string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT result, COALESCE(error, '') FROM instance_action_logs
			WHERE service_instance_id = $1 AND actor_type = 'openapi' AND actor_name = 'action-log-test'
			  AND action = 'auto-renew.update' AND created_at >= $2
			ORDER BY id DESC LIMIT 1`, siID, since).Scan(&result, &errText); err != nil {
			t.Fatalf("没找到刚写的操作记录: %v", err)
		}
		return
	}
	path := "/api/open/v1/instances/" + itoa64(siID) + "/auto-renew"
	w := ut.PerformRequest(r, "PUT", path, &ut.Body{Body: bytesReader(`{"auto_renew":1}`), Len: -1},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	if w.Code != 200 {
		t.Fatalf("HTTP %d", w.Code)
	}
	var resp map[string]any
	_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
	if resp["code"] != float64(code.ServiceInstanceSuccess) || resp["success"] != true {
		t.Fatalf("响应不是 60500 成功: %s", w.Body.String())
	}
	if res, e := last(); res != "ok" || e != "" {
		t.Fatalf("60500 成功应记 ok，得到 result=%q error=%q", res, e)
	}

	ut.PerformRequest(r, "PUT", path+"?fail=1", &ut.Body{Body: bytesReader(`{"auto_renew":1}`), Len: -1},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	if res, e := last(); res != "fail" || e == "" {
		t.Fatalf("业务失败应记 fail 并带文案，得到 result=%q error=%q", res, e)
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

func bytesReader(s string) *strings.Reader { return strings.NewReader(s) }
