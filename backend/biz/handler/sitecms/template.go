// 模板管理接口：按页面域（首页/用户页/后台/购物车/独立商店）管理模板包。
//
// ⚠️ 高危功能：模板包内含会被浏览器执行的 HTML/JS，启用后直接对公众提供。
// 上传接口必须挂管理员鉴权，且每次上传/启用都记 [TEMPLATE] 审计日志。
// 包体本身的校验与安全解压见 pkg/templatepkg（含 zip-slip、类型白名单、zip 炸弹防护）。

package sitecms

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/builtintpl"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/templatepkg"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// templateRoot 模板解压根目录（与业务上传目录隔离，见 config.StorageConfig 注释）
func templateRoot() string {
	if globals.Cfg != nil && globals.Cfg.Storage.TemplateRoot != "" {
		return globals.Cfg.Storage.TemplateRoot
	}
	return "./storage/templates"
}

// templateMaxSize 模板包上限：配置值与框架真能收下的请求体上限取小。
//
// 单看配置会宣称一个收不下的上限：Hertz 的 MaxRequestBodySize
// （APP_SERVER_MAX_REQUEST_BODY_SIZE，默认 4MiB）会在进 handler 之前把请求
// 挡掉，回一个裸的 413，前端只能显示 "Request failed with status code 413"。
// 与官网配图上传 siteImageMaxSize 同一套算法。
func templateMaxSize() int64 {
	limit := int64(50 << 20)
	if globals.Cfg != nil && globals.Cfg.Storage.TemplateMaxSize > 0 {
		limit = globals.Cfg.Storage.TemplateMaxSize
	}
	if globals.Cfg != nil && globals.Cfg.Server.MaxRequestBodySize > 0 {
		if body := int64(globals.Cfg.Server.MaxRequestBodySize) - multipartSlack; body < limit {
			limit = body
		}
	}
	if limit < 0 {
		limit = 0
	}
	return limit
}

type templateView struct {
	Id          int64  `json:"id"`
	TemplateKey string `json:"template_key"`
	Scope       string `json:"scope"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Author      string `json:"author"`
	Description string `json:"description"`
	PreviewUrl  string `json:"preview_url"`
	AssetPath   string `json:"asset_path"`
	EntryFile   string `json:"entry_file"`
	Source      string `json:"source"`
	Config      any    `json:"config"`
	IsActive    bool   `json:"is_active"`
	Status      int16  `json:"status"`
}

// activeTemplateOf 取某页面域当前启用的模板（供官网 bootstrap 使用）。
// 没有启用中的模板时返回 nil，前端回退到内置默认样式。
func activeTemplateOf(ctx context.Context, scope string) any {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	var (
		t   templateView
		cfg string
	)
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT template_key, scope, name, version, asset_path, entry_file,
		       COALESCE(config::text,'{}'), COALESCE(preview_url,'')
		FROM site_templates
		WHERE scope = $1 AND is_active = true AND status = 1`, scope).
		Scan(&t.TemplateKey, &t.Scope, &t.Name, &t.Version, &t.AssetPath, &t.EntryFile, &cfg, &t.PreviewUrl); err != nil {
		return nil
	}
	var c any
	_ = sonic.UnmarshalString(cfg, &c)
	return map[string]any{
		"key": t.TemplateKey, "scope": t.Scope, "name": t.Name,
		"version": t.Version, "asset_path": t.AssetPath,
		"entry_file": t.EntryFile, "config": c,
	}
}

// AdminListTemplates GET /v1/admin/site/templates?scope=
func AdminListTemplates(ctx context.Context, c *app.RequestContext) {
	scope := c.Query("scope")
	sql := `SELECT id, template_key, scope, name, version, COALESCE(author,''), COALESCE(description,''),
	          COALESCE(preview_url,''), asset_path, entry_file, source,
	          COALESCE(config::text,'{}'), is_active, status FROM site_templates`
	args := []any{}
	if scope != "" {
		sql += ` WHERE scope = $1`
		args = append(args, scope)
	}
	sql += ` ORDER BY scope ASC, is_active DESC, id DESC`

	rows, err := globals.DB.Pool.Query(ctx, sql, args...)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []templateView{}
	for rows.Next() {
		var (
			t   templateView
			cfg string
		)
		if rows.Scan(&t.Id, &t.TemplateKey, &t.Scope, &t.Name, &t.Version, &t.Author, &t.Description,
			&t.PreviewUrl, &t.AssetPath, &t.EntryFile, &t.Source, &cfg, &t.IsActive, &t.Status) != nil {
			continue
		}
		_ = sonic.UnmarshalString(cfg, &t.Config)
		list = append(list, t)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "scopes": []string{"home", "user", "admin", "cart", "shop"}})
}

// AdminUploadTemplate POST /v1/admin/site/templates/upload
// multipart 表单字段 file：模板 zip 包。
func AdminUploadTemplate(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)

	fh, err := c.FormFile("file")
	if err != nil {
		utils.BadRequest(ctx, c, fmt.Errorf("请选择模板包文件"))
		return
	}
	if fh.Size <= 0 || fh.Size > templateMaxSize() {
		utils.BadRequest(ctx, c, fmt.Errorf("模板包大小超出限制"))
		return
	}
	if !strings.HasSuffix(strings.ToLower(fh.Filename), ".zip") {
		utils.BadRequest(ctx, c, fmt.Errorf("模板包必须是 .zip 文件"))
		return
	}

	f, err := fh.Open()
	if err != nil {
		utils.BadRequest(ctx, c, fmt.Errorf("读取上传文件失败"))
		return
	}
	defer f.Close()
	// 用 ReadFull 而不是单次 Read：Read 允许"少读一点就返回"，
	// 大包在真实网络下几乎必然分多次到达，于是 buf 后半段是零值，
	// zip 目录读不出来——表现成"这个包有时候能传上去、有时候说不是合法 zip"。
	buf := make([]byte, fh.Size)
	if _, err := io.ReadFull(f, buf); err != nil {
		utils.BadRequest(ctx, c, fmt.Errorf("读取上传文件失败"))
		return
	}
	zr, err := zip.NewReader(bytes.NewReader(buf), int64(len(buf)))
	if err != nil {
		utils.BadRequest(ctx, c, fmt.Errorf("不是合法的 zip 包"))
		return
	}

	// 先只读校验：任一条不通过则整包拒绝，绝不做部分解压
	mf, root, err := templatepkg.Inspect(zr, templateMaxSize())
	if err != nil {
		hlog.CtxWarnf(ctx, "[TEMPLATE] 模板包校验未通过 admin=%d file=%s: %v", adminID, fh.Filename, err)
		utils.BadRequest(ctx, c, err)
		return
	}

	if !templatepkg.EffectiveScopes[mf.Scope] {
		hlog.CtxWarnf(ctx, "[TEMPLATE] 拒绝上传未开放页面域 admin=%d scope=%s key=%s", adminID, mf.Scope, mf.Key)
		utils.BadRequest(ctx, c, fmt.Errorf("模板包的页面域是「%s」，当前版本只有「独立商店」（scope=shop）的模板会生效，其余页面域暂未开放", mf.Scope))
		return
	}

	// 内置模板的 (scope,key) 是本进程独占的：允许上传同名包只会造成
	// "传上去生效了、重启又变回去" 的幽灵现象（见 builtintpl.IsBuiltin 注释）。
	if builtintpl.IsBuiltin(mf.Scope, mf.Key) {
		hlog.CtxWarnf(ctx, "[TEMPLATE] 拒绝覆盖内置模板 admin=%d scope=%s key=%s", adminID, mf.Scope, mf.Key)
		utils.BadRequest(ctx, c, fmt.Errorf("scope=%s key=%s 与内置模板冲突，请换一个 key", mf.Scope, mf.Key))
		return
	}

	// 解压到 <root>/<scope>/<key>
	assetPath := filepath.Join(mf.Scope, mf.Key)
	dest := filepath.Join(templateRoot(), assetPath)
	// 纵深防御：scope/key 已在 Inspect 里做过字符集校验，这里在**删目录/写盘之前**
	// 再用 filepath.Rel 复核一次 dest 确实落在 templateRoot 内。
	// 少了这一步，将来任何一处放宽 key 校验都会直接变成 RemoveAll 任意目录。
	if rel, err := filepath.Rel(templateRoot(), dest); err != nil ||
		rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		hlog.CtxErrorf(ctx, "[TEMPLATE] 目标目录越界 admin=%d scope=%s key=%s dest=%s", adminID, mf.Scope, mf.Key, dest)
		utils.BadRequest(ctx, c, fmt.Errorf("模板 scope/key 非法"))
		return
	}
	// 先解压到 <dest>.new，成功之后再原子换上去。
	//
	// 原来的顺序是"先 RemoveAll(dest) 再解压"：解压中途失败（zip 炸弹触顶、
	// 磁盘满、进程被杀）就把线上正在用的那套模板删掉了，站点当场失去样式，
	// 而且没有任何东西能把它变回来 —— 得重新找到原包再传一次。
	// 换成 .new + rename 之后，失败路径完全不碰 dest。
	staging := dest + ".new"
	backup := dest + ".old"
	_ = os.RemoveAll(staging)
	if err := templatepkg.Extract(zr, staging, root, templateMaxSize()); err != nil {
		hlog.CtxErrorf(ctx, "[TEMPLATE] 解压失败 admin=%d key=%s: %v", adminID, mf.Key, err)
		_ = os.RemoveAll(staging) // 失败不留半成品
		utils.BadRequest(ctx, c, err)
		return
	}
	_ = os.RemoveAll(backup)
	hadOld := false
	if _, err := os.Stat(dest); err == nil {
		if err := os.Rename(dest, backup); err != nil {
			hlog.CtxErrorf(ctx, "[TEMPLATE] 备份旧模板目录失败 %s: %v", dest, err)
			_ = os.RemoveAll(staging)
			utils.Error(ctx, c, code.SystemError)
			return
		}
		hadOld = true
	}
	if err := os.Rename(staging, dest); err != nil {
		hlog.CtxErrorf(ctx, "[TEMPLATE] 切换模板目录失败 %s: %v", dest, err)
		if hadOld {
			_ = os.Rename(backup, dest) // 换不上去就把旧的放回来
		}
		_ = os.RemoveAll(staging)
		utils.Error(ctx, c, code.SystemError)
		return
	}
	_ = os.RemoveAll(backup)

	cfgJSON, _ := sonic.MarshalString(map[string]any{"fields": mf.Config, "values": map[string]any{}})
	preview := ""
	if mf.Preview != "" {
		preview = "/templates/" + filepath.ToSlash(assetPath) + "/" + strings.TrimPrefix(mf.Preview, "/")
	}

	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO site_templates (template_key, scope, name, version, author, description,
		   preview_url, asset_path, entry_file, source, config, is_active, status, operator_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),$8,$9,'upload',$10::jsonb,false,1,$11,NOW(),NOW())
		ON CONFLICT (scope, template_key) DO UPDATE SET
		  name=EXCLUDED.name, version=EXCLUDED.version, author=EXCLUDED.author,
		  description=EXCLUDED.description, preview_url=EXCLUDED.preview_url,
		  asset_path=EXCLUDED.asset_path, entry_file=EXCLUDED.entry_file,
		  config=EXCLUDED.config, operator_id=EXCLUDED.operator_id, updated_at=NOW()`,
		mf.Key, mf.Scope, mf.Name, mf.Version, mf.Author, mf.Description,
		preview, filepath.ToSlash(assetPath), mf.Entry, cfgJSON, nullableAdmin(adminID)); err != nil {
		hlog.CtxErrorf(ctx, "[TEMPLATE] 落库失败 key=%s: %v", mf.Key, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}

	hlog.CtxInfof(ctx, "[TEMPLATE] 上传成功 admin=%d scope=%s key=%s version=%s", adminID, mf.Scope, mf.Key, mf.Version)
	utils.Ok(ctx, c, code.Success, map[string]any{
		"key": mf.Key, "scope": mf.Scope, "name": mf.Name, "version": mf.Version,
	})
}

func nullableAdmin(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// AdminActivateTemplate POST /v1/admin/site/templates/:id/activate
// 同一 scope 只能有一套启用模板：先把该 scope 全部置为未启用，再启用目标。
// 两步放在同一事务里，避免中途失败导致该域"一套都没启用"。
func AdminActivateTemplate(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的模板 id"))
		return
	}
	adminID := utils.CurrentAdminID(c)

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	defer tx.Rollback(ctx)

	var scope, key string
	if err := tx.QueryRow(ctx,
		`SELECT scope, template_key FROM site_templates WHERE id=$1 AND status=1 FOR UPDATE`, id).
		Scan(&scope, &key); err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE site_templates SET is_active=false, updated_at=NOW() WHERE scope=$1 AND is_active=true`, scope); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE site_templates SET is_active=true, operator_id=$2, updated_at=NOW() WHERE id=$1`,
		id, nullableAdmin(adminID)); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	hlog.CtxInfof(ctx, "[TEMPLATE] 启用模板 admin=%d scope=%s key=%s", adminID, scope, key)
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminSaveTemplateConfig PUT /v1/admin/site/templates/:id/config
// 保存模板可配置项的当前值（字段声明来自模板包 manifest，不可改）。
func AdminSaveTemplateConfig(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的模板 id"))
		return
	}
	var body struct {
		Values map[string]any `json:"values"`
	}
	if err := bindJSON(c, &body); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if body.Values == nil {
		body.Values = map[string]any{}
	}

	// 只保留 manifest 声明过的字段。
	//
	// 之前是把请求里的整个 values 对象原样 jsonb_set 进去：模板前端从
	// config.values 里取什么就渲染什么，等于任何能调这个接口的人都可以往
	// 模板配置里塞任意键值，再由模板 JS 读出来用（典型的就是塞一个图片/脚本
	// 地址）。白名单之外的键直接丢弃，url 类字段还要过一遍 scheme 校验。
	var fieldsJSON string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(config->'fields','[]')::text FROM site_templates WHERE id=$1`, id).
		Scan(&fieldsJSON); err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var fields []templatepkg.ConfigField
	_ = sonic.UnmarshalString(fieldsJSON, &fields)
	allowed := make(map[string]string, len(fields))
	for i := range fields {
		if fields[i].Key != "" {
			allowed[fields[i].Key] = strings.ToLower(strings.TrimSpace(fields[i].Type))
		}
	}
	clean := make(map[string]any, len(body.Values))
	for k, v := range body.Values {
		typ, declared := allowed[k]
		if !declared {
			hlog.CtxWarnf(ctx, "[TEMPLATE] 丢弃未声明的模板配置项 id=%d key=%s", id, k)
			continue
		}
		switch typ {
		case "image", "url", "link":
			str, _ := v.(string)
			if !safeAssetURL(str) {
				utils.BadRequest(ctx, c, fmt.Errorf("配置项 %s 的地址只允许 http/https 或站内相对路径", k))
				return
			}
		}
		clean[k] = v
	}
	vals, _ := sonic.MarshalString(clean)
	// 只覆盖 values 分支，保留 manifest 声明的 fields
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE site_templates
		SET config = jsonb_set(COALESCE(config,'{}'::jsonb), '{values}', $2::jsonb), updated_at = NOW()
		WHERE id = $1`, id, vals); err != nil {
		hlog.CtxErrorf(ctx, "[TEMPLATE] 保存模板配置失败 id=%d: %v", id, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminDeleteTemplate DELETE /v1/admin/site/templates/:id
// 内置模板与启用中的模板不可删：前者是最后的回退保障，后者删掉会让页面直接失去样式。
func AdminDeleteTemplate(ctx context.Context, c *app.RequestContext) {
	id, ok := paramID(c)
	if !ok {
		utils.BadRequest(ctx, c, fmt.Errorf("无效的模板 id"))
		return
	}
	var (
		source, assetPath string
		isActive          bool
	)
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT source, asset_path, is_active FROM site_templates WHERE id=$1`, id).
		Scan(&source, &assetPath, &isActive); err != nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if isActive {
		utils.BadRequest(ctx, c, fmt.Errorf("该模板正在启用中，请先切换到其它模板再删除"))
		return
	}
	if source == "builtin" {
		utils.BadRequest(ctx, c, fmt.Errorf("内置模板不可删除"))
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `DELETE FROM site_templates WHERE id=$1`, id); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	// 删除磁盘资源：assetPath 来自数据库、由上传流程写入，仍再做一次越界校验
	if assetPath != "" && !strings.Contains(assetPath, "..") {
		dir := filepath.Join(templateRoot(), filepath.FromSlash(assetPath))
		if rel, err := filepath.Rel(templateRoot(), dir); err == nil && !strings.HasPrefix(rel, "..") {
			_ = os.RemoveAll(dir)
		}
	}
	hlog.CtxInfof(ctx, "[TEMPLATE] 删除模板 admin=%d id=%d path=%s", utils.CurrentAdminID(c), id, assetPath)
	utils.Ok(ctx, c, code.Success, nil)
}

// PublicActiveTemplate GET /api/v1/site/template?scope=home
// 官网/用户页据此决定加载哪套模板资源。
func PublicActiveTemplate(ctx context.Context, c *app.RequestContext) {
	scope := c.Query("scope")
	if scope == "" {
		scope = "home"
	}
	if !templatepkg.ValidScopes[scope] {
		utils.BadRequest(ctx, c, fmt.Errorf("非法的 scope"))
		return
	}
	utils.Ok(ctx, c, code.Success, activeTemplateOf(ctx, scope))
}

// ShopEntry GET /shop[?id=商品id] 独立商店入口：302 到 shop 域启用模板的 entry
// （带 id 时到模板的 product.html?id=，模板约定的商品页）。
func ShopEntry(ctx context.Context, c *app.RequestContext) {
	// 默认落到控制台的公开商品目录 /console/market/catalog：那是登录后「云市场 › 商品目录」
	// 的同一个页面，只多一个轻量页头，未登录也能看。两套目录只维护一份。
	// 后台自己上传/启用了商店模板时才用模板（客户想要完全自定义的门店页）。
	id := strings.TrimSpace(c.Query("id"))
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		id = "" // 只认数字 id：原样拼进跳转地址的东西不能由访客随便给
	}
	var assetPath, entry string
	var ver int64
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT asset_path, entry_file, EXTRACT(EPOCH FROM updated_at)::bigint FROM site_templates
		WHERE scope = 'shop' AND is_active = true AND status = 1 AND source <> 'builtin'`).Scan(&assetPath, &entry, &ver)
	if err == nil && assetPath != "" {
		page := strings.TrimPrefix(entry, "/")
		if id != "" {
			if st, e := os.Stat(filepath.Join(templateRoot(), filepath.FromSlash(assetPath), "product.html")); e == nil && !st.IsDir() {
				page = "product.html?id=" + id
			}
		}
		c.Redirect(302, []byte(TemplateURL(assetPath, ver)+page))
		return
	}
	if id != "" {
		c.Redirect(302, []byte("/console/market/buy/"+id))
		return
	}
	c.Redirect(302, []byte("/console/market/catalog"))
}

// TemplateURL 模板目录的对外地址，路径里带版本号（模板行的 updated_at）：/templates/_v/<ver>/<asset_path>/。
//
// 同一个 key 反复上传，文件地址不变的话，浏览器 / CDN 会一直给第一次传的那份
// （/templates 以前连 Cache-Control 都没有，CDN 按扩展名能缓存很久）——客户改了几轮
// 都「前台还是官方的样式」。版本号放在路径里而不是查询串：模板页里 shop.css / product.html
// 这类相对引用会跟着带上它，一次上传换掉整套地址。/templates 路由会把 _v/<ver> 这一段剥掉。
func TemplateURL(assetPath string, ver int64) string {
	return "/templates/_v/" + strconv.FormatInt(ver, 10) + "/" + strings.Trim(assetPath, "/") + "/"
}
