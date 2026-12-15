// Package notifytpl 管理端：邮件模板 / 短信模板 / 发送设置。
// 手写路由，见 internal/app/common_routes.go 注册；数据在 notify_templates /
// notify_event_settings，消费方是 notify_service.Dispatch。
package notifytpl

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Catalog GET /v1/admin/notify/catalog 事件目录（分类 + 事件 + 可用变量）
func Catalog(ctx context.Context, c *app.RequestContext) {
	cats, evs := notify_service.Catalog()
	utils.Ok(ctx, c, code.Success, map[string]any{"categories": cats, "events": evs})
}

// ==================== 模板 ====================

// ListTemplates GET /v1/admin/notify/templates?channel=email|sms&category=&keyword=
// 模板不分页：按渠道拉全量，页面按分类分组展示（魔方同款）。
func ListTemplates(ctx context.Context, c *app.RequestContext) {
	channel := strings.TrimSpace(c.Query("channel"))
	if channel != "" && !notify_service.HasTemplates(channel) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	kw := "%" + strings.TrimSpace(c.Query("keyword")) + "%"
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, channel, category, event, name, subject, content, template_code,
		       enabled, is_system, created_at, updated_at
		  FROM notify_templates
		 WHERE ($1 = '' OR channel = $1)
		   AND ($2 = '' OR category = $2)
		   AND ($3 = '%%' OR name ILIKE $3 OR subject ILIKE $3 OR event ILIKE $3)
		 ORDER BY is_system DESC, id ASC`,
		channel, strings.TrimSpace(c.Query("category")), kw)
	if err != nil {
		hlog.CtxErrorf(ctx, "notifytpl: list failed: %v", err)
		utils.Error(ctx, c, code.SystemError)
		return
	}
	defer rows.Close()
	list := []entity.NotifyTemplate{}
	for rows.Next() {
		var t entity.NotifyTemplate
		var ca, ua time.Time
		if err := rows.Scan(&t.Id, &t.Channel, &t.Category, &t.Event, &t.Name, &t.Subject, &t.Content,
			&t.TemplateCode, &t.Enabled, &t.IsSystem, &ca, &ua); err != nil {
			continue
		}
		t.CreatedAt, t.UpdatedAt = types.JsonTime(ca), types.JsonTime(ua)
		list = append(list, t)
	}
	utils.SuccessPage(ctx, c, code.Success, int64(len(list)), list)
}

// templateBody 新建/更新请求体。
type templateBody struct {
	Channel      string `json:"channel"`
	Category     string `json:"category"`
	Event        string `json:"event"`
	Name         string `json:"name"`
	Subject      string `json:"subject"`
	Content      string `json:"content"`
	TemplateCode string `json:"template_code"`
	Enabled      *bool  `json:"enabled"`
}

func (b *templateBody) normalize() {
	b.Channel = strings.TrimSpace(b.Channel)
	b.Category = strings.TrimSpace(b.Category)
	b.Event = strings.TrimSpace(b.Event)
	b.Name = strings.TrimSpace(b.Name)
	b.Subject = strings.TrimSpace(b.Subject)
	b.TemplateCode = strings.TrimSpace(b.TemplateCode)
}

// CreateTemplate POST /v1/admin/notify/templates
func CreateTemplate(ctx context.Context, c *app.RequestContext) {
	var b templateBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.normalize()
	if !notify_service.HasTemplates(b.Channel) || b.Name == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if b.Event != "" && !notify_service.IsKnownEvent(b.Event) {
		utils.ErrorDetail(ctx, c, code.InvalidRequest, "未知事件 "+b.Event)
		return
	}
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO notify_templates (channel, category, event, name, subject, content, template_code, enabled, is_system)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, false) RETURNING id`,
		b.Channel, b.Category, b.Event, b.Name, b.Subject, b.Content, b.TemplateCode, enabled).Scan(&id); err != nil {
		hlog.CtxErrorf(ctx, "notifytpl: create failed: %v", err)
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"id": id})
}

// UpdateTemplate PUT /v1/admin/notify/templates/:id
// 系统模板：渠道/事件/分类锁死，只能改名称、主题、正文、模板码、启用。
func UpdateTemplate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	var b templateBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.normalize()
	var isSystem bool
	var channel string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT is_system, channel FROM notify_templates WHERE id = $1`, id).Scan(&isSystem, &channel); err != nil {
		utils.Error(ctx, c, code.RecordNotFound)
		return
	}
	if b.Name == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	enabled := true
	if b.Enabled != nil {
		enabled = *b.Enabled
	}
	var err error
	if isSystem {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE notify_templates
			   SET name = $2, subject = $3, content = $4, template_code = $5, enabled = $6, updated_at = NOW()
			 WHERE id = $1`, id, b.Name, b.Subject, b.Content, b.TemplateCode, enabled)
	} else {
		if b.Event != "" && !notify_service.IsKnownEvent(b.Event) {
			utils.ErrorDetail(ctx, c, code.InvalidRequest, "未知事件 "+b.Event)
			return
		}
		if b.Channel == "" {
			b.Channel = channel
		}
		if !notify_service.HasTemplates(b.Channel) {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE notify_templates
			   SET channel = $2, category = $3, event = $4, name = $5, subject = $6, content = $7,
			       template_code = $8, enabled = $9, updated_at = NOW()
			 WHERE id = $1`, id, b.Channel, b.Category, b.Event, b.Name, b.Subject, b.Content, b.TemplateCode, enabled)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "notifytpl: update %d failed: %v", id, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ToggleTemplate PUT /v1/admin/notify/templates/:id/enabled  {"enabled":bool}
// 列表页的开关单独一个接口：不用回传整条正文。
func ToggleTemplate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Enabled bool `json:"enabled"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE notify_templates SET enabled = $2, updated_at = NOW() WHERE id = $1`, id, b.Enabled)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DeleteTemplate DELETE /v1/admin/notify/templates/:id  系统模板不可删；绑定了它的发送设置回落到缺省。
func DeleteTemplate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM notify_templates WHERE id = $1 AND NOT is_system`, id)
	if err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	if tag.RowsAffected() == 0 {
		utils.ErrorDetail(ctx, c, code.DeleteFailed, "系统内置模板不可删除")
		return
	}
	_, _ = globals.DB.Pool.Exec(ctx,
		`UPDATE notify_event_settings SET template_id = 0, updated_at = NOW() WHERE template_id = $1`, id)
	utils.Ok(ctx, c, code.Success, nil)
}

// TestTemplate POST /v1/admin/notify/templates/:id/test
// 用示例变量渲染后发到**当前管理员自己**的邮箱/手机号（admins 表），不接受请求体里的收件人——
// 否则这个接口就是一个能往任意号码发短信的开放口子。60 秒一次。
func TestTemplate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	adminID := utils.CurrentAdminID(c)
	if !claimTestSlot(ctx, adminID) {
		utils.Error(ctx, c, code.RateLimitExceeded)
		return
	}
	var channel, event string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT channel, event FROM notify_templates WHERE id = $1`, id).Scan(&channel, &event); err != nil {
		utils.Error(ctx, c, code.RecordNotFound)
		return
	}
	adm := repo.NewAdminRepo().FindByID(ctx, adminID)
	if adm == nil {
		utils.Error(ctx, c, code.RecordNotFound)
		return
	}
	email, phone := strings.TrimSpace(string(adm.Email)), strings.TrimSpace(string(adm.Phone))
	if (channel == notify_service.ChannelEmail && email == "") || (channel == notify_service.ChannelSMS && phone == "") {
		utils.ErrorDetail(ctx, c, code.InvalidRequest, "当前管理员未填写邮箱/手机号，请先在管理员资料中补全")
		return
	}
	res, err := notify_service.SendTemplateTest(ctx, id, channel, event, email, phone)
	if err != nil {
		detail := err.Error()
		if res.DefaultTemplateCode != "" {
			// 放在最前面：失败原因往往很长，管理员先得知道测的是哪个阿里云模板
			detail = "本次使用的是插件默认模板码 " + res.DefaultTemplateCode + "；" + detail
		}
		// 不走 ErrorDetail：它把原因截到 300 字节，短信渠道的中文说明（带阿里云错误码、
		// RequestId、自动重试结果）经常超出，截掉的恰好是最有用的后半句
		errdetail.Set(ctx, detail)
		utils.ErrorWithData(ctx, c, code.SystemError, map[string]any{
			"error": detail, "default_template_code": res.DefaultTemplateCode,
		})
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"delivered": true, "to": map[string]string{"email": email, "phone": phone},
		"default_template_code": res.DefaultTemplateCode,
	})
}

const testInterval = 60 * time.Second

// claimTestSlot 每个管理员 60 秒一次；缓存不可用 fail-closed（与 opsjob.TestNotify 同一理由）。
func claimTestSlot(ctx context.Context, adminID int64) bool {
	if adminID <= 0 || globals.CacheClient == nil {
		hlog.CtxErrorf(ctx, "notifytpl: 测试发送限流不可用（admin=%d），拒绝", adminID)
		return false
	}
	ok, err := globals.CacheClient.SetNX(ctx, "notifytpl:test:"+strconv.FormatInt(adminID, 10), "1", testInterval)
	if err != nil {
		hlog.CtxErrorf(ctx, "notifytpl: 限流写入失败 admin=%d: %v", adminID, err)
		return false
	}
	return ok
}

// ==================== 发送设置 ====================

// settingRow 发送设置一行（含目录信息，前端直接渲染）。
type settingRow struct {
	Event      string `json:"event"`
	Channel    string `json:"channel"`
	TemplateId int64  `json:"template_id"`
	Enabled    bool   `json:"enabled"`
	// Configured 库里有没有这一行（没有 = 缺省：系统模板；启用与否看 notify_service.DefaultEnabled，
	// 目前只有「自动续费扣款失败」的短信缺省关）
	Configured bool `json:"configured"`
}

// ListSettings GET /v1/admin/notify/settings?channel=email|sms
// 返回目录里每个事件一行；库里没配过的按缺省值给出。
func ListSettings(ctx context.Context, c *app.RequestContext) {
	channel := strings.TrimSpace(c.Query("channel"))
	if !notify_service.HasTemplates(channel) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	saved := map[string]settingRow{}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT event, template_id, enabled FROM notify_event_settings WHERE channel = $1`, channel)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r settingRow
			if rows.Scan(&r.Event, &r.TemplateId, &r.Enabled) == nil {
				r.Configured = true
				saved[r.Event] = r
			}
		}
	}
	_, evs := notify_service.Catalog()
	list := make([]settingRow, 0, len(evs))
	for _, e := range evs {
		if e.Ops && channel == notify_service.ChannelSMS {
			continue
		}
		r, ok := saved[e.Key]
		if !ok {
			r = settingRow{Event: e.Key, Enabled: notify_service.DefaultEnabled(e.Key, channel)}
		}
		r.Channel = channel
		list = append(list, r)
	}
	utils.SuccessPage(ctx, c, code.Success, int64(len(list)), list)
}

// SaveSettings PUT /v1/admin/notify/settings  {"items":[{event,channel,template_id,enabled}]}
func SaveSettings(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Items []struct {
			Event      string `json:"event"`
			Channel    string `json:"channel"`
			TemplateId int64  `json:"template_id"`
			Enabled    bool   `json:"enabled"`
		} `json:"items"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, it := range b.Items {
		ev, ch := strings.TrimSpace(it.Event), strings.TrimSpace(it.Channel)
		if !notify_service.IsKnownEvent(ev) || !notify_service.HasTemplates(ch) {
			utils.ErrorDetail(ctx, c, code.InvalidRequest, "非法事件/渠道 "+ev+"/"+ch)
			return
		}
		if it.TemplateId < 0 {
			it.TemplateId = 0
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO notify_event_settings (event, channel, template_id, enabled, updated_at)
			VALUES ($1, $2, $3, $4, NOW())
			ON CONFLICT (event, channel) DO UPDATE
			   SET template_id = EXCLUDED.template_id, enabled = EXCLUDED.enabled, updated_at = NOW()`,
			ev, ch, it.TemplateId, it.Enabled); err != nil {
			hlog.CtxErrorf(ctx, "notifytpl: save setting %s/%s failed: %v", ev, ch, err)
			utils.Error(ctx, c, code.UpdateFailed)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
