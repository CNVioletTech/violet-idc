package sitecms

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// 后台编辑新闻（cont-03 / weba3-01）：列表不带正文和封面，页面以前拿列表行直接存，
// 正文、封面每次都被清掉，发布时间也被改成当天 0 点。
// 这里连真库测「取单篇」和保存时的几道兜底。需要 APP_DATABASE_URL；连不上就跳过。

func articleDB(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
}

func articleCall(h app.HandlerFunc, method, pattern, url string, body []byte) *ut.ResponseRecorder {
	r := route.NewEngine(config.NewOptions(nil))
	r.Handle(method, pattern, h)
	return ut.PerformRequest(r, method, url, &ut.Body{Body: bytes.NewReader(body), Len: len(body)},
		ut.Header{Key: "Content-Type", Value: "application/json"})
}

// newArticle 造一篇有正文、有封面、发布时间带时分的文章
func newArticle(t *testing.T) (int64, string) {
	t.Helper()
	title := fmt.Sprintf("art_%d", time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(context.Background(), `
		INSERT INTO site_articles (category,title,summary,content,cover_url,published_at,pinned,status,created_at,updated_at)
		VALUES ('公告',$1,'摘要','<p>很长的正文</p>','/uploads/a.png','2026-12-01 15:30:00+08'::timestamptz,false,1,NOW(),NOW())
		RETURNING id`, title).Scan(&id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM site_articles WHERE id=$1`, id)
	})
	return id, title
}

type articleRow struct {
	Content, Cover, At string
	Pinned             bool
}

func readArticle(t *testing.T, id int64) articleRow {
	t.Helper()
	var a articleRow
	if err := globals.DB.Pool.QueryRow(context.Background(), `
		SELECT content, COALESCE(cover_url,''), pinned, to_char(published_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD HH24:MI')
		FROM site_articles WHERE id=$1`, id).Scan(&a.Content, &a.Cover, &a.Pinned, &a.At); err != nil {
		t.Fatal(err)
	}
	return a
}

func saveArticleJSON(t *testing.T, form map[string]any) (int, string) {
	t.Helper()
	b, _ := sonic.Marshal(form)
	w := articleCall(AdminSaveArticle, "POST", "/a", "/a", b)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
	return resp.Code, resp.Message
}

// pagePayload 老页面真实交上来的内容：空白表单（带 content:""）盖上列表行。列表行没有正文和封面
func pagePayload(t *testing.T, title string) map[string]any {
	t.Helper()
	w := articleCall(AdminListArticles, "GET", "/a", "/a?limit=100", nil)
	var resp struct {
		Data struct {
			List []map[string]any `json:"list"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	form := map[string]any{"category": "", "title": "", "summary": "", "content": "", "published_at": "", "pinned": false, "status": 1}
	found := false
	for _, r := range resp.Data.List {
		if r["title"] == title {
			found = true
			for k, v := range r {
				form[k] = v
			}
		}
	}
	if !found {
		t.Fatalf("列表里没找到这篇：%s", w.Body.String())
	}
	return form
}

// 取单篇：正文、封面、带时分的发布时间都要有
func TestAdminGetArticle_ReturnsBodyCoverAndTime(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	w := articleCall(AdminGetArticle, "GET", "/a/:id", fmt.Sprintf("/a/%d", id), nil)
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Article map[string]any `json:"article"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.Success {
		t.Fatalf("取单篇失败：%s", w.Body.String())
	}
	a := resp.Data.Article
	if a["title"] != title || a["content"] != "<p>很长的正文</p>" || a["cover_url"] != "/uploads/a.png" {
		t.Fatalf("正文或封面不对：%v", a)
	}
	if a["published_at"] != "2026-12-01 15:30:00" {
		t.Fatalf("发布时间要带时分秒，得到 %v", a["published_at"])
	}
}

// 取单篇：编号不存在要回「不存在」，不是成功加空内容
func TestAdminGetArticle_NotFound(t *testing.T) {
	articleDB(t)
	w := articleCall(AdminGetArticle, "GET", "/a/:id", "/a/987654321", nil)
	var resp struct {
		Code    int  `json:"code"`
		Success bool `json:"success"`
	}
	_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Success || resp.Code != code.RecordNotFound {
		t.Fatalf("应回记录不存在，得到 %s", w.Body.String())
	}
}

// 老页面只改置顶：交上来的正文是空串、封面没带。正文和封面都要留住，置顶要改成功
func TestAdminSaveArticle_EmptyContentKeepsBodyAndCover(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	form := pagePayload(t, title)
	form["pinned"] = true
	c, msg := saveArticleJSON(t, form)
	a := readArticle(t, id)
	if a.Content != "<p>很长的正文</p>" || a.Cover != "/uploads/a.png" {
		t.Fatalf("保存回 %d %s；正文=%q 封面=%q（原来都有）", c, msg, a.Content, a.Cover)
	}
	if !a.Pinned {
		t.Fatalf("置顶没改成功：%d %s", c, msg)
	}
}

// 封面带了空串也不动（页面上没有封面输入框，空串只可能是没取到）
func TestAdminSaveArticle_EmptyCoverKeepsCover(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	saveArticleJSON(t, map[string]any{"id": id, "category": "公告", "title": title, "summary": "摘要",
		"content": "<p>很长的正文</p>", "cover_url": "", "published_at": "2026-12-01", "pinned": false, "status": 1})
	if a := readArticle(t, id); a.Cover != "/uploads/a.png" {
		t.Fatalf("封面被清掉了：%q", a.Cover)
	}
}

// 真要清空正文：带上明确的标记才清
func TestAdminSaveArticle_ClearContentNeedsFlag(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	c, msg := saveArticleJSON(t, map[string]any{"id": id, "category": "公告", "title": title, "summary": "摘要",
		"content": "", "clear_content": true, "published_at": "2026-12-01", "pinned": false, "status": 1})
	if a := readArticle(t, id); a.Content != "" {
		t.Fatalf("带了清空标记应当清空：%d %s 正文=%q", c, msg, a.Content)
	}
}

// 同一天保存：原来的时分不能变成 00:00
func TestAdminSaveArticle_SameDayKeepsTime(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	form := pagePayload(t, title) // 列表给的发布时间只有日期
	saveArticleJSON(t, form)
	if a := readArticle(t, id); a.At != "2026-12-01 15:30" {
		t.Fatalf("发布时间从 15:30 变成了 %s", a.At)
	}
}

// 对照：带着正文、封面、新日期一起交，照常保存
func TestAdminSaveArticle_FullPayloadStillSaves(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	c, msg := saveArticleJSON(t, map[string]any{"id": id, "category": "公告", "title": title, "summary": "摘要",
		"content": "<p>新的正文</p>", "cover_url": "/uploads/b.png", "published_at": "2026-12-05", "pinned": true, "status": 1})
	a := readArticle(t, id)
	if a.Content != "<p>新的正文</p>" || a.Cover != "/uploads/b.png" || !a.Pinned || a.At != "2026-12-05 00:00" {
		t.Fatalf("对照应当照常保存：%d %s %+v", c, msg, a)
	}
	// 带时分的发布时间照存
	saveArticleJSON(t, map[string]any{"id": id, "category": "公告", "title": title, "summary": "摘要",
		"content": "<p>新的正文</p>", "published_at": "2026-12-05 09:15:00", "pinned": true, "status": 1})
	if a := readArticle(t, id); a.At != "2026-12-05 09:15" {
		t.Fatalf("带时分的发布时间没存上：%s", a.At)
	}
}

// 带的编号库里没有：回「不存在」，不能回成功，也不能偷偷新建一篇
func TestAdminSaveArticle_UnknownIDIsNotFound(t *testing.T) {
	articleDB(t)
	title := fmt.Sprintf("art_gone_%d", time.Now().UnixNano())
	c, msg := saveArticleJSON(t, map[string]any{"id": 987654321, "category": "公告", "title": title, "summary": "",
		"content": "正文", "published_at": "", "pinned": false, "status": 1})
	var n int
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM site_articles WHERE title=$1`, title).Scan(&n)
	if c != code.RecordNotFound || n != 0 {
		t.Fatalf("应回记录不存在且不新建：%d %s，新建了 %d 篇", c, msg, n)
	}
}

// 对照：不带编号是新增，正文、封面照常存进去
func TestAdminSaveArticle_CreateStillWorks(t *testing.T) {
	articleDB(t)
	title := fmt.Sprintf("art_new_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM site_articles WHERE title=$1`, title)
	})
	c, msg := saveArticleJSON(t, map[string]any{"category": "公告", "title": title, "summary": "",
		"content": "第一段", "cover_url": "/uploads/c.png", "published_at": "", "pinned": false, "status": 1})
	var content, cover string
	if err := globals.DB.Pool.QueryRow(context.Background(), `SELECT content, COALESCE(cover_url,'') FROM site_articles WHERE title=$1`, title).Scan(&content, &cover); err != nil {
		t.Fatalf("新增没存上：%d %s %v", c, msg, err)
	}
	if content != "第一段" || cover != "/uploads/c.png" {
		t.Fatalf("新增的正文或封面不对：%q %q", content, cover)
	}
}

// RV-06：负数 id 必须返回参数错误，绝不能静默走 INSERT 新建文章
func TestAdminSaveArticle_NegativeIDRejected(t *testing.T) {
	articleDB(t)
	title := fmt.Sprintf("art_neg_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM site_articles WHERE title=$1`, title)
	})
	b, _ := sonic.Marshal(map[string]any{
		"id": -5, "category": "公告", "title": title, "summary": "", "content": "正文",
		"published_at": "", "pinned": false, "status": 1,
	})
	w := articleCall(AdminSaveArticle, "POST", "/a", "/a", b)
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Success bool   `json:"success"`
	}
	_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
	var n int
	_ = globals.DB.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM site_articles WHERE title=$1`, title).Scan(&n)
	if resp.Success || resp.Code != 400 || n != 0 {
		t.Fatalf("负数 id 应回 code=400 且不插入：http=%d code=%d msg=%q inserted=%d", w.Code, resp.Code, resp.Message, n)
	}
}

// RV-06：合法正则但非法的日历日期/时间（如 2026-02-30、25:00:00）必须回 400 参数错误，而不是落库报错返回 10016
func TestAdminSaveArticle_InvalidCalendarDateRejected(t *testing.T) {
	articleDB(t)
	id, title := newArticle(t)
	for _, bad := range []string{"2026-02-30", "2026-13-01", "2026-01-31 25:00:00", "2026-04-31 10:00"} {
		b, _ := sonic.Marshal(map[string]any{
			"id": id, "category": "公告", "title": title, "summary": "摘要", "content": "<p>很长的正文</p>",
			"published_at": bad, "pinned": false, "status": 1,
		})
		w := articleCall(AdminSaveArticle, "POST", "/a", "/a", b)
		var resp struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Success bool   `json:"success"`
		}
		_ = sonic.Unmarshal(w.Body.Bytes(), &resp)
		if resp.Success || resp.Code != 400 {
			t.Fatalf("非法日期 %q 应回 code=400 参数错误：http=%d code=%d msg=%q", bad, w.Code, resp.Code, resp.Message)
		}
	}
	// 对照：合法闰年日期与 HH:MM 照常保存
	c, msg := saveArticleJSON(t, map[string]any{
		"id": id, "category": "公告", "title": title, "summary": "摘要", "content": "<p>很长的正文</p>",
		"published_at": "2024-02-29 08:45", "pinned": false, "status": 1,
	})
	if c != code.Success {
		t.Fatalf("合法闰年日期应成功：%d %s", c, msg)
	}
	if a := readArticle(t, id); a.At != "2024-02-29 08:45" {
		t.Fatalf("合法闰年日期未存对：%s", a.At)
	}
}
