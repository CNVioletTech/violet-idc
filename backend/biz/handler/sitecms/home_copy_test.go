package sitecms

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/storefront"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// home_copy：官网固定文字。保存时规整，读出来转视图模型；没配 = 出厂样子。

func TestNormalizeHomeCopy(t *testing.T) {
	out, handled, err := normalizeStorefrontBlock(blockHomeCopy, anyJSON(t, `{
		"products_sub":"  服务器托管、增值业务，下单后专人对接  ",
		"products_hero":"共 {n} 款在售，下单后工作人员与你联系",
		"console_hidden":true,
		"console_points":" 远程开关机 \n\n带外管理\r\n",
		"step4_title":"人工开通很久很久很久很久",
		"step4_desc":"工作人员开通后短信通知你",
		"lead_placeholder":"比如：需要托管几台服务器",
		"多余字段":1}`))
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	b := out.(homeCopyBlock)
	if b.ProductsSub != "服务器托管、增值业务，下单后专人对接" || !b.ConsoleHidden || b.StepsHidden {
		t.Fatalf("规整结果不对: %+v", b)
	}
	if b.ConsolePoints != "远程开关机\n带外管理" {
		t.Errorf("要点应去空行、去首尾空白: %q", b.ConsolePoints)
	}
	if []rune(b.Step4Title)[0] != '人' || len([]rune(b.Step4Title)) != 10 {
		t.Errorf("步骤标题应截到 10 字: %q", b.Step4Title)
	}
	// 存进库的是完整对象：没填的字段也在（后台读回来好回填表单）
	raw, _ := sonic.MarshalString(b)
	for _, k := range []string{`"console_title":""`, `"steps_hidden":false`, `"step1_desc":""`} {
		if !strings.Contains(raw, k) {
			t.Errorf("存库 JSON 缺 %s: %s", k, raw)
		}
	}
}

func TestNormalizeHomeCopyTooManyPoints(t *testing.T) {
	_, handled, err := normalizeStorefrontBlock(blockHomeCopy, map[string]any{
		"console_points": "1\n2\n3\n4\n5\n6\n7\n8\n9",
	})
	if !handled || err == nil || !strings.Contains(err.Error(), "最多 8 行") {
		t.Fatalf("超过 8 行要报错: handled=%v err=%v", handled, err)
	}
	if _, _, err := normalizeStorefrontBlock(blockHomeCopy, anyJSON(t, `[1,2]`)); err == nil {
		t.Fatal("payload 不是对象要报错")
	}
}

func TestSfExtrasHomeCopy(t *testing.T) {
	ctx := context.Background()
	// 没配：零值 = 出厂
	var sh storefront.Shell
	sfExtras(ctx, map[string]blockRaw{}, &sh, &storefront.Home{})
	if sh.Copy.ConsoleHidden || sh.Copy.ConsoleTitleText() != "买完之后，在控制台里全都自己来" {
		t.Fatalf("没配时应是出厂样子: %+v", sh.Copy)
	}
	// 配了
	sh = storefront.Shell{}
	sfExtras(ctx, map[string]blockRaw{blockHomeCopy: {Payload: `{"steps_hidden":true,"console_points":"远程开关机\n带外管理","step2_title":"挑机柜","lead_placeholder":"写下你的需求"}`}}, &sh, &storefront.Home{})
	c := sh.Copy
	if !c.StepsHidden || c.ConsoleHidden || len(c.ConsoleItems()) != 2 || c.StepItems()[1].Title != "挑机柜" ||
		c.StepItems()[0].Title != "注册账号" || c.LeadPlaceholderText() != "写下你的需求" {
		t.Fatalf("视图模型不对: %+v", c)
	}
	// 格式坏了：当没配
	sh = storefront.Shell{}
	sfExtras(ctx, map[string]blockRaw{blockHomeCopy: {Payload: `[`}}, &sh, &storefront.Home{})
	if sh.Copy.StepsHidden || sh.Copy.LeadPlaceholderText() != storefront.DefaultLeadPlaceholder {
		t.Fatalf("格式坏了应按出厂: %+v", sh.Copy)
	}
}

// 真库：经后台保存接口存 home_copy，再渲染首页、产品列表、关于我们。数据库不可用时跳过。
func TestHomeCopySaveAndRender_Live(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		t.Skip("skip: db unavailable")
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var had int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM site_blocks WHERE scope = 'home' AND block_key = $1`, blockHomeCopy).Scan(&had)
	if had > 0 {
		t.Skip("skip: 库里已经配了 home_copy，不动它")
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM site_blocks WHERE scope = 'home' AND block_key = $1`, blockHomeCopy)
		invalidateStorefront()
	})
	page := func(h func(context.Context, *app.RequestContext), uri string) string {
		c := app.NewContext(0)
		c.Request.SetRequestURI(uri)
		h(ctx, c)
		return string(c.Response.Body())
	}

	// 没配：出厂样子
	invalidateStorefront()
	if home := page(PageHome, "/"); !strings.Contains(home, "四步上云") || !strings.Contains(home, "买完之后，在控制台里全都自己来") {
		t.Fatal("没配 home_copy 时首页应和以前一样")
	}
	if about := page(PageAbout, "/about.html"); !strings.Contains(about, `placeholder="`+storefront.DefaultLeadPlaceholder+`"`) {
		t.Fatal("关于我们留言框应是中性的出厂占位")
	}

	c := app.NewContext(0)
	c.Request.SetBody([]byte(`{"block_key":"home_copy","name":"官网固定文案","scope":"home","status":1,"payload":{
		"products_hero":"共 {n} 款在售，下单后工作人员与你联系","console_hidden":true,
		"steps_title":"  四步上架  ","step4_title":"人工开通","step4_desc":"工作人员开通后短信通知你",
		"lead_placeholder":"比如：需要托管几台服务器"}}`))
	AdminSaveBlock(ctx, c)
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	_ = sonic.Unmarshal(c.Response.Body(), &resp)
	if !resp.Success {
		t.Fatalf("保存失败: %s", c.Response.Body())
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT payload->>'steps_title' FROM site_blocks WHERE scope = 'home' AND block_key = $1`, blockHomeCopy).Scan(&stored); err != nil || stored != "四步上架" {
		t.Fatalf("存库前应规整（去空白）: %q %v", stored, err)
	}

	invalidateStorefront() // 线上由后台写接口的中间件统一失效
	home := page(PageHome, "/")
	for _, want := range []string{"<h2>四步上架</h2>", "<b>人工开通</b><span>工作人员开通后短信通知你</span>"} {
		if !strings.Contains(home, want) {
			t.Errorf("首页缺少 %q", want)
		}
	}
	if strings.Contains(home, `class="console"`) {
		t.Error("关掉后首页不该再有控制台能力区")
	}
	if list := page(PageProducts, "/products.html"); !strings.Contains(list, "款在售，下单后工作人员与你联系") || strings.Contains(list, "系统自动开通") {
		t.Error("产品列表页头没按配置换掉")
	}
	if about := page(PageAbout, "/about.html"); !strings.Contains(about, `placeholder="比如：需要托管几台服务器"`) {
		t.Error("留言框占位没按配置显示")
	}
}
