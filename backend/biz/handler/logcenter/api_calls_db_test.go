package logcenter

import (
	"context"
	"fmt"
	"sort"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// 调用日志的成功 / 失败筛选：早先落库的行里成功调用记的是模块成功码（60500），
// 原来按 biz_code = 0 筛，成功的调用全跑到「失败」页签里。
func TestApiCallsResultFilter(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool
	keyCode := fmt.Sprintf("ck_test_%d", time.Now().UnixNano())
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM api_call_logs WHERE key_code = $1`, keyCode) })
	for _, r := range []struct {
		status, biz int32
		path        string
	}{
		{200, 0, "/new-ok"}, {200, 60500, "/old-ok"}, {200, 10000, "/old-ok2"},
		{200, 400, "/biz-fail"}, {429, 0, "/rate-limited"},
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO api_call_logs
			(api_key_id, key_code, tenant_id, method, path, status_code, biz_code, duration_ms, client_ip, created_at)
			VALUES (1, $1, 0, 'PUT', $2, $3, $4, 1, '198.51.100.7', NOW())`, keyCode, r.path, r.status, r.biz); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	r.GET("/logs/api-calls", ApiCalls)

	fetch := func(result string) (paths []string, codes map[string]float64) {
		w := ut.PerformRequest(r, "GET", "/logs/api-calls?key_code="+keyCode+"&result="+result, nil)
		var resp struct {
			Data struct {
				List []map[string]any `json:"list"`
			} `json:"data"`
		}
		if err := sonic.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("bad body: %s", w.Body.String())
		}
		codes = map[string]float64{}
		for _, row := range resp.Data.List {
			p := row["path"].(string)
			paths = append(paths, p)
			codes[p] = row["biz_code"].(float64)
		}
		sort.Strings(paths)
		return
	}

	okPaths, okCodes := fetch("ok")
	if fmt.Sprint(okPaths) != "[/new-ok /old-ok /old-ok2]" {
		t.Fatalf("成功页签: %v", okPaths)
	}
	if okCodes["/old-ok"] != 0 || okCodes["/old-ok2"] != 0 {
		t.Fatalf("旧行的成功码应归一成 0: %v", okCodes)
	}
	errPaths, errCodes := fetch("error")
	if fmt.Sprint(errPaths) != "[/biz-fail /rate-limited]" {
		t.Fatalf("失败页签: %v", errPaths)
	}
	if errCodes["/biz-fail"] != 400 {
		t.Fatalf("失败码应原样: %v", errCodes)
	}
}
