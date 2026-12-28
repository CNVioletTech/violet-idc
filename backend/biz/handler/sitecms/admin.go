// 官网内容管理端接口：站点配置 / 轮播 / 解决方案 / 新闻 / 内容块 的增删改查。
//
// 这些表结构简单、字段随业务演进会频繁增删，所以走手写 SQL 而不是生成 repo：
// 生成器每次改字段都要重新生成一整套文件，对 CMS 这种「配置型」表反而更重。

package sitecms

import (
	"Printf/backend_template/biz/service/authsetting"
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// bindJSON 统一解析请求体
func bindJSON(c *app.RequestContext, dst any) error {
	if len(c.Request.Body()) == 0 {
		return fmt.Errorf("请求体为空")
	}
	return sonic.Unmarshal(c.Request.Body(), dst)
}

// paramID 取路径里的 :id。第二个返回值为 false 表示这不是一个合法的正整数 ID。
//
// 之前吞掉 ParseInt 的错误直接返回 0，调用方写的是 `if id := paramID(c); id > 0`，
// 于是 DELETE /banners/abc 走到 if 外面、什么都没删，却回了一个 Success ——
// 运营在后台点了删除、列表刷新后条目还在，也拿不到任何提示。
func paramID(c *app.RequestContext) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

/* ==================== 站点配置 ==================== */

// AdminListConfigs GET /v1/admin/site/configs
func AdminListConfigs(ctx context.Context, c *app.RequestContext) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, config_key, config_value, value_type, config_group, label, COALESCE(remark,''), sort
		FROM site_configs ORDER BY config_group ASC, sort ASC, id ASC`)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id          int64
			k, v, vt, g string
			label, rmk  string
			sort        int
		)
		if rows.Scan(&id, &k, &v, &vt, &g, &label, &rmk, &sort) != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "config_key": k, "config_value": v, "value_type": vt,
			"config_group": g, "label": label, "remark": rmk, "sort": sort,
		})
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AdminSaveConfigs PUT /v1/admin/site/configs
// 批量保存：body 为 {"items":[{"config_key":"site.name","config_value":"云帆科技"}...]}
// 用 upsert 而不是先删后插：避免中途失败把整份配置清空。
func AdminSaveConfigs(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Items []struct {
			ConfigKey   string `json:"config_key"`
			ConfigValue string `json:"config_value"`
			ValueType   string `json:"value_type"`
			ConfigGroup string `json:"config_group"`
			Label       string `json:"label"`
			Sort        int    `json:"sort"`
		} `json:"items"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 先整批校验、归一化，有一项不合法就整批拒绝：半截写进去的配置比不写更难排查。
	for i := range body.Items {
		v, err := normalizeConfigValue(body.Items[i].ConfigKey, body.Items[i].ConfigValue)
		if err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
		body.Items[i].ConfigValue = v
	}
	saved := 0
	for _, it := range body.Items {
		if strings.TrimSpace(it.ConfigKey) == "" {
			continue
		}
		vt := it.ValueType
		if vt == "" {
			vt = "text"
		}
		g := it.ConfigGroup
		if g == "" {
			g = "basic"
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO site_configs (config_key, config_value, value_type, config_group, label, sort, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, NOW(), NOW())
			ON CONFLICT (config_key) DO UPDATE SET
			  config_value = EXCLUDED.config_value,
			  value_type   = EXCLUDED.value_type,
			  config_group = EXCLUDED.config_group,
			  label        = CASE WHEN EXCLUDED.label = '' THEN site_configs.label ELSE EXCLUDED.label END,
			  sort         = EXCLUDED.sort,
			  updated_at   = NOW()`,
			it.ConfigKey, it.ConfigValue, vt, g, it.Label, it.Sort); err != nil {
			hlog.CtxErrorf(ctx, "sitecms: save config %s failed: %v", it.ConfigKey, err)
			continue
		}
		saved++
	}
	// 登录注册开关有 10s 读缓存，保存后立刻失效，运营点完保存马上生效
	authsetting.Invalidate()
	utils.Ok(ctx, c, code.Success, map[string]any{"saved": saved})
}

/* ==================== 轮播 ==================== */

type bannerBody struct {
	Label    string `json:"label"`
	Title    string `json:"title"`
	Describe string `json:"describe"`
	BtnText  string `json:"btn_text"`
	BtnLink  string `json:"btn_link"`
	Theme    string `json:"theme"`
	ImageUrl string `json:"image_url"`
	Sort     int    `json:"sort"`
	Status   int16  `json:"status"`
}

// AdminListBanners GET /v1/admin/site/banners（管理端返回全部，含停用）
func AdminListBanners(ctx context.Context, c *app.RequestContext) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, label, title, "describe", btn_text, btn_link, theme, COALESCE(image_url,''), sort, status
		FROM site_banners ORDER BY sort ASC, id ASC`)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id int64
			b  bannerBody
		)
		if rows.Scan(&id, &b.Label, &b.Title, &b.Describe, &b.BtnText, &b.BtnLink, &b.Theme, &b.ImageUrl, &b.Sort, &b.Status) != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "label": b.Label, "title": b.Title, "describe": b.Describe,
			"btn_text": b.BtnText, "btn_link": b.BtnLink, "theme": b.Theme,
			"image_url": b.ImageUrl, "sort": b.Sort, "status": b.Status,
		})
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AdminSaveBanner POST /v1/admin/site/banners（无 id 新增，有 id 更新）
func AdminSaveBanner(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Id int64 `json:"id"`
		bannerBody
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("标题不能为空"))
		return
	}
	// 轮播的按钮链接和背景图都会原样渲染到官网首屏，
	// javascript:/data: 之类的 scheme 进来就是公开站点上的 XSS。
	if !safeLink(body.BtnLink) {
		utils.BadRequest(ctx, c, fmt.Errorf("按钮链接只允许 http/https 或站内相对路径"))
		return
	}
	if !safeAssetURL(body.ImageUrl) {
		utils.BadRequest(ctx, c, fmt.Errorf("图片地址只允许 http/https 或站内相对路径"))
		return
	}
	if body.Theme == "" {
		// theme 列已从「配色」改作「首屏用哪张内置插画」，取值见
		// homepage/assets/site.js 的 ART 与前端的 BANNER_ARTS。
		// 旧的 blue/purple/cyan/dark 官网侧还有兼容映射，但后台下拉框只列新值，
		// 默认值再落 "blue" 会让编辑弹窗里那一项显示成空白。
		body.Theme = "console"
	}
	var err error
	if body.Id > 0 {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE site_banners SET label=$2, title=$3, "describe"=$4, btn_text=$5, btn_link=$6,
			  theme=$7, image_url=NULLIF($8,''), sort=$9, status=$10, updated_at=NOW()
			WHERE id=$1`,
			body.Id, body.Label, body.Title, body.Describe, body.BtnText, body.BtnLink,
			body.Theme, body.ImageUrl, body.Sort, body.Status)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `
			INSERT INTO site_banners (label,title,"describe",btn_text,btn_link,theme,image_url,sort,status,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),$8,$9,NOW(),NOW())`,
			body.Label, body.Title, body.Describe, body.BtnText, body.BtnLink,
			body.Theme, body.ImageUrl, body.Sort, body.Status)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: save banner failed: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteBanner DELETE /v1/admin/site/banners/:id
func AdminDeleteBanner(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_banners WHERE id=$1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

/* ==================== 解决方案 ==================== */

// AdminListSolutions GET /v1/admin/site/solutions
var reSolutionKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)

func AdminListSolutions(ctx context.Context, c *app.RequestContext) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, solution_key, name, title, description, COALESCE(points::text,'[]'), COALESCE(image_url,''), sort, status,
		       COALESCE((to_jsonb(s)->'advantages')::text,'[]'), COALESCE((to_jsonb(s)->'product_ids')::text,'[]'),
		       COALESCE((to_jsonb(s)->'pains')::text,'[]')
		FROM site_solutions s ORDER BY sort ASC, id ASC`)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id                                  int64
			k, n, t, d, pts, img, adv, pids, pn string
			sort                                int
			status                              int16
		)
		if rows.Scan(&id, &k, &n, &t, &d, &pts, &img, &sort, &status, &adv, &pids, &pn) != nil {
			continue
		}
		var points []string
		_ = sonic.UnmarshalString(pts, &points)
		advantages, productIDs := []solutionAdvantage{}, []int64{}
		_ = sonic.UnmarshalString(adv, &advantages)
		_ = sonic.UnmarshalString(pids, &productIDs)
		pains := []solutionAdvantage{}
		_ = sonic.UnmarshalString(pn, &pains)
		list = append(list, map[string]any{
			"advantages": advantages, "product_ids": productIDs, "pains": pains,
			"id": id, "solution_key": k, "name": n, "title": t, "description": d,
			"points": points, "image_url": img, "sort": sort, "status": status,
		})
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AdminSaveSolution POST /v1/admin/site/solutions
func AdminSaveSolution(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Id          int64    `json:"id"`
		SolutionKey string   `json:"solution_key"`
		Name        string   `json:"name"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Points      []string `json:"points"`
		ImageUrl    string   `json:"image_url"`
		Sort        int      `json:"sort"`
		Status      int16    `json:"status"`
		// 2.5.0.0：解决方案详情页的「方案优势」与「推荐配置」
		Advantages []solutionAdvantage `json:"advantages"`
		ProductIds []int64             `json:"product_ids"`
		Pains      []solutionAdvantage `json:"pains"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	body.SolutionKey = strings.TrimSpace(body.SolutionKey)
	// 标识会出现在地址里（/solution/<标识>.html），只收字母、数字、连字符和下划线
	if body.SolutionKey != "" && !reSolutionKey.MatchString(body.SolutionKey) {
		utils.BadRequest(ctx, c, fmt.Errorf("方案标识只能用字母、数字、连字符和下划线"))
		return
	}
	advs := []solutionAdvantage{}
	for _, a := range body.Advantages {
		a.Title, a.Desc = clip(a.Title, 16), clip(a.Desc, 120)
		if a.Title != "" {
			advs = append(advs, a)
		}
	}
	if len(advs) > 6 {
		utils.BadRequest(ctx, c, fmt.Errorf("方案优势最多 6 条"))
		return
	}
	pains := []solutionAdvantage{}
	for _, a := range body.Pains {
		a.Title, a.Desc = clip(a.Title, 16), clip(a.Desc, 120)
		if a.Title != "" {
			pains = append(pains, a)
		}
	}
	if len(pains) > 3 {
		utils.BadRequest(ctx, c, fmt.Errorf("业务痛点最多 3 条"))
		return
	}
	pids := []int64{}
	for _, id := range body.ProductIds {
		if id > 0 {
			pids = append(pids, id)
		}
	}
	if len(pids) > 3 {
		utils.BadRequest(ctx, c, fmt.Errorf("推荐商品最多 3 个"))
		return
	}
	if strings.TrimSpace(body.SolutionKey) == "" || strings.TrimSpace(body.Name) == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("方案标识与名称不能为空"))
		return
	}
	if body.Points == nil {
		body.Points = []string{}
	}
	pts, _ := sonic.MarshalString(body.Points)

	var err error
	if body.Id > 0 {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE site_solutions SET solution_key=$2, name=$3, title=$4, description=$5,
			  points=$6::jsonb, image_url=NULLIF($7,''), sort=$8, status=$9, updated_at=NOW()
			WHERE id=$1`,
			body.Id, body.SolutionKey, body.Name, body.Title, body.Description, pts, body.ImageUrl, body.Sort, body.Status)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `
			INSERT INTO site_solutions (solution_key,name,title,description,points,image_url,sort,status,created_at,updated_at)
			VALUES ($1,$2,$3,$4,$5::jsonb,NULLIF($6,''),$7,$8,NOW(),NOW())`,
			body.SolutionKey, body.Name, body.Title, body.Description, pts, body.ImageUrl, body.Sort, body.Status)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: save solution failed: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	// 新增的两列单独写：库还没迁移（列不存在）的环境里，上面的基本信息照样能保存，
	// 这里失败只提示去迁移，不把整次保存判成失败后又其实存进去了一半。
	advJSON, _ := sonic.MarshalString(advs)
	pidJSON, _ := sonic.MarshalString(pids)
	painJSON, _ := sonic.MarshalString(pains)
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE site_solutions SET advantages=$2::jsonb, product_ids=$3::jsonb, pains=$4::jsonb, updated_at=NOW() WHERE solution_key=$1`,
		body.SolutionKey, advJSON, pidJSON, painJSON); err != nil {
		hlog.CtxErrorf(ctx, "sitecms: save solution extras failed: %v", err)
		utils.BadRequest(ctx, c, fmt.Errorf("基本信息已保存，但「业务痛点 / 方案优势 / 推荐商品」没存上：数据库还没升级到 2.5，请先执行数据库迁移"))
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteSolution DELETE /v1/admin/site/solutions/:id
func AdminDeleteSolution(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_solutions WHERE id=$1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

/* ==================== 新闻资讯 ==================== */

// reArticleTime 发布时间只收「日期」或「日期 时:分[:秒]」两种写法，再按真实日历解析，
// 把 2026-02-30、25:00:00 这类非法日期时间直接拦在参数校验（400），不交给数据库报错。
var reArticleTime = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{2}:\d{2}(:\d{2})?)?$`)

func validArticleTime(s string) bool {
	if !reArticleTime.MatchString(s) {
		return false
	}
	var layout string
	switch len(s) {
	case 10:
		layout = "2006-01-02"
	case 16:
		layout = "2006-01-02 15:04"
	case 19:
		layout = "2006-01-02 15:04:05"
	default:
		return false
	}
	_, err := time.Parse(layout, s)
	return err == nil
}

// AdminListArticles GET /v1/admin/site/articles?page=&limit=
func AdminListArticles(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM site_articles`).Scan(&total); err != nil {
		hlog.CtxErrorf(ctx, "sitecms: count articles failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}

	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, category, title, summary, COALESCE(to_char(published_at,'YYYY-MM-DD'),''), views, pinned, status
		FROM site_articles ORDER BY pinned DESC, published_at DESC NULLS LAST, id DESC
		LIMIT $1 OFFSET $2`, limit, (page-1)*limit)
	if err != nil {
		// 查询失败回"成功但是空列表"，后台看到的是"一篇文章都没有"——
		// 运营会以为内容被删光了。库出问题就如实说库出问题。
		hlog.CtxErrorf(ctx, "sitecms: list articles failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id                    int64
			cat, title, sum, date string
			views                 int
			pinned                bool
			status                int16
		)
		if rows.Scan(&id, &cat, &title, &sum, &date, &views, &pinned, &status) != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "category": cat, "title": title, "summary": sum,
			"published_at": date, "views": views, "pinned": pinned, "status": status,
		})
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// AdminGetArticle GET /v1/admin/site/articles/:id
//
// 列表不带正文和封面（正文可能很长），发布时间也只给到日期。编辑弹窗要先从这里取全文：
// 拿列表行直接存，正文和封面就没了，发布时间会变成当天 0 点。
func AdminGetArticle(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	var (
		cat, title, sum, content, cover, at string
		views                               int
		pinned                              bool
		status                              int16
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT category, title, COALESCE(summary,''), COALESCE(content,''), COALESCE(cover_url,''),
		       COALESCE(to_char(published_at,'YYYY-MM-DD HH24:MI:SS'),''), views, pinned, status
		FROM site_articles WHERE id=$1`, id).
		Scan(&cat, &title, &sum, &content, &cover, &at, &views, &pinned, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		utils.Error(ctx, c, code.RecordNotFound)
		return
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "sitecms: get article failed: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"article": map[string]any{
		"id": id, "category": cat, "title": title, "summary": sum, "content": content,
		"cover_url": cover, "published_at": at, "views": views, "pinned": pinned, "status": status,
	}})
}

// AdminSaveArticle POST /v1/admin/site/articles（无 id 新增，有 id 更新）
//
// 更新时的几道兜底，管住没取全文就保存的旧页面（浏览器里缓存着的、别的客户端）：
//   - 正文：交上来是空的、库里原来有，就保留原文；真要清空得另带 clear_content=true。
//     只把字段做成「没传不动」不够，旧页面交上来的是带着的空串；
//   - 封面：没传或空串都不动（页面上没有封面的输入框，空的只可能是没取到）；
//   - 发布时间：只给了日期、又和库里是同一天，保留原来的时分秒；
//   - 编号不存在：回「不存在」，不回成功。
func AdminSaveArticle(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Id           int64  `json:"id"`
		Category     string `json:"category"`
		Title        string `json:"title"`
		Summary      string `json:"summary"`
		Content      string `json:"content"`
		ClearContent bool   `json:"clear_content"` // 明确要把正文清空
		CoverUrl     string `json:"cover_url"`
		PublishedAt  string `json:"published_at"` // YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS，空则不动（新增时用当前时间）
		Pinned       bool   `json:"pinned"`
		Status       int16  `json:"status"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if body.Id < 0 {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if strings.TrimSpace(body.Title) == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("标题不能为空"))
		return
	}
	if len(body.Content) > maxArticleContentLen {
		utils.BadRequest(ctx, c, fmt.Errorf("正文过长（上限 %d KB）", maxArticleContentLen>>10))
		return
	}
	if !safeAssetURL(body.CoverUrl) {
		utils.BadRequest(ctx, c, fmt.Errorf("封面地址只允许 http/https 或站内相对路径"))
		return
	}
	body.PublishedAt = strings.TrimSpace(body.PublishedAt)
	if body.PublishedAt != "" && !validArticleTime(body.PublishedAt) {
		utils.BadRequest(ctx, c, fmt.Errorf("发布时间格式或日期不对，应为合法的 2026-01-31 或 2026-01-31 08:30:00"))
		return
	}
	// 正文是富文本，会被官网详情页当 HTML 渲染 —— 存进去之前先把可执行内容摘掉
	body.Content = sanitizeHTML(body.Content)
	if body.Id > 0 {
		// 净化后只剩空白的也算空：整段都是被摘掉的标签时，存进去同样是把原文冲没了
		keepContent := strings.TrimSpace(body.Content) == "" && !body.ClearContent
		tag, err := globals.DB.Pool.Exec(ctx, `
			UPDATE site_articles SET category=$2, title=$3, summary=$4,
			  content=CASE WHEN $10 THEN content ELSE $5 END,
			  cover_url=COALESCE(NULLIF($6,''), cover_url),
			  published_at=CASE
			    WHEN $7 = '' THEN COALESCE(published_at, NOW())
			    WHEN length($7) = 10 AND published_at IS NOT NULL AND to_char(published_at,'YYYY-MM-DD') = $7 THEN published_at
			    ELSE $7::timestamptz END,
			  pinned=$8, status=$9, updated_at=NOW()
			WHERE id=$1`,
			body.Id, body.Category, body.Title, body.Summary, body.Content,
			body.CoverUrl, body.PublishedAt, body.Pinned, body.Status, keepContent)
		if err != nil {
			hlog.CtxErrorf(ctx, "sitecms: save article failed: %v", err)
			utils.Error(ctx, c, code.UpdateFailed)
			return
		}
		if tag.RowsAffected() == 0 {
			utils.Error(ctx, c, code.RecordNotFound)
			return
		}
		utils.Ok(ctx, c, code.Success, nil)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO site_articles (category,title,summary,content,cover_url,published_at,pinned,status,created_at,updated_at)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),COALESCE(NULLIF($6,'')::timestamptz, NOW()),$7,$8,NOW(),NOW())`,
		body.Category, body.Title, body.Summary, body.Content,
		body.CoverUrl, body.PublishedAt, body.Pinned, body.Status); err != nil {
		hlog.CtxErrorf(ctx, "sitecms: save article failed: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteArticle DELETE /v1/admin/site/articles/:id
func AdminDeleteArticle(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_articles WHERE id=$1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

/* ==================== 通用内容块 ==================== */

// AdminListBlocks GET /v1/admin/site/blocks?scope=
func AdminListBlocks(ctx context.Context, c *app.RequestContext) {
	scope := c.Query("scope")
	sql := `SELECT id, block_key, name, COALESCE(title,''), COALESCE(subtitle,''),
	          COALESCE(payload::text,'{}'), scope, sort, status FROM site_blocks`
	args := []any{}
	if scope != "" {
		sql += ` WHERE scope = $1`
		args = append(args, scope)
	}
	sql += ` ORDER BY scope ASC, sort ASC, id ASC`
	rows, err := globals.DB.Pool.Query(ctx, sql, args...)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id                                int64
			k, n, title, sub, payload, scopeV string
			sort                              int
			status                            int16
		)
		if rows.Scan(&id, &k, &n, &title, &sub, &payload, &scopeV, &sort, &status) != nil {
			continue
		}
		var p any
		_ = sonic.UnmarshalString(payload, &p)
		list = append(list, map[string]any{
			"id": id, "block_key": k, "name": n, "title": title, "subtitle": sub,
			"payload": p, "scope": scopeV, "sort": sort, "status": status,
		})
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AdminSaveBlock POST /v1/admin/site/blocks
func AdminSaveBlock(ctx context.Context, c *app.RequestContext) {
	var body struct {
		Id       int64  `json:"id"`
		BlockKey string `json:"block_key"`
		Name     string `json:"name"`
		Title    string `json:"title"`
		Subtitle string `json:"subtitle"`
		Payload  any    `json:"payload"`
		Scope    string `json:"scope"`
		Sort     int    `json:"sort"`
		Status   int16  `json:"status"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if strings.TrimSpace(body.BlockKey) == "" {
		utils.BadRequest(ctx, c, fmt.Errorf("板块键不能为空"))
		return
	}
	if body.Scope == "" {
		body.Scope = "home"
	}
	if body.Payload == nil {
		body.Payload = map[string]any{}
	}
	// 顶栏导航出现在官网每一页上，后端兜底校验（见 nav.go）；存的是规整后的结构
	if body.Scope == "home" && body.BlockKey == navBlockKey {
		nav, err := normalizeNavPayload(body.Payload)
		if err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
		body.Payload = nav
	}
	// 2.5.0.0 新增的官网内容块（机房节点、客户评价、资质……）：规整后再存，见 storefront_blocks.go
	if body.Scope == "home" {
		if norm, handled, err := normalizeStorefrontBlock(body.BlockKey, body.Payload); handled {
			if err != nil {
				utils.BadRequest(ctx, c, err)
				return
			}
			body.Payload = norm
		}
	}
	payload, _ := sonic.MarshalString(body.Payload)

	// 用 (scope, block_key) upsert：内容块是「某个页面域下按键取用」的。
	// 只按 block_key 唯一，等于假定同一个键在全站只会出现一次——
	// 但 home 和 user 两个页面域各有一块 "hero"/"faq" 是很自然的事，
	// 那时保存 user 的板块会直接把 home 的那块连 scope 一起改写掉。
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO site_blocks (block_key,name,title,subtitle,payload,scope,sort,status,created_at,updated_at)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),$5::jsonb,$6,$7,$8,NOW(),NOW())
		ON CONFLICT (scope, block_key) DO UPDATE SET
		  name=EXCLUDED.name, title=EXCLUDED.title, subtitle=EXCLUDED.subtitle,
		  payload=EXCLUDED.payload, scope=EXCLUDED.scope, sort=EXCLUDED.sort,
		  status=EXCLUDED.status, updated_at=NOW()`,
		body.BlockKey, body.Name, body.Title, body.Subtitle, payload, body.Scope, body.Sort, body.Status); err != nil {
		hlog.CtxErrorf(ctx, "sitecms: save block failed: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteBlock DELETE /v1/admin/site/blocks/:id
func AdminDeleteBlock(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的 id"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_blocks WHERE id=$1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
