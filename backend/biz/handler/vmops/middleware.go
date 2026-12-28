package vmops

// 路由组级中间件：
//   - AdminOps   标记管理端调用（ctx 打标 → ownedInstance 不校验租户、boundPlugin 放宽状态）
//   - ActionLog  把每一次运维动词落 instance_action_logs（用户端 / 管理端两组都挂）
//
// 日志放中间件而不是每个 handler：32 个动词一个都不会漏，新加的路由自动带上。

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// AdminOps 标记本路由组为管理端调用。
func AdminOps() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		c.Next(service_instance_service.WithAdminOps(ctx))
	}
}

// loggedReads 只读接口里也要留痕的：看密码、开控制台、面板直达、下载证书。
var loggedReads = map[string]bool{"credentials": true, "console": true, "panel-url": true, "download": true}

// createNouns POST 到这些集合资源 = 新建。
var createNouns = map[string]bool{"snapshots": true, "backups": true, "firewall": true, "ips": true}

// ActionLog 记录实例运维动词。actorType 为 entity.ActorAdmin / entity.ActorUser。
func ActionLog(actorType string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Set(actorTypeCtxKey, actorType)
		action := actionName(c)
		var params map[string]any
		if action != "" && len(c.Request.Body()) > 0 {
			_ = sonic.Unmarshal(c.Request.Body(), &params)
		}
		// 渠道错误槽：服务层写原话，handler 回错时带上（见 respondErr）
		ctx, slot := service_instance_service.WithChannelErr(ctx)
		c.Set(channelErrCtxKey, slot)
		c.Next(ctx)
		if action == "" {
			return
		}
		id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
		if id <= 0 {
			return
		}
		if action == "power" {
			if a, _ := params["action"].(string); a != "" {
				action = "power." + a
			}
		}
		if strings.HasPrefix(action, "actions") {
			if k := c.Param("key"); k != "" {
				action = "actions." + k
			}
		}
		ok, errMsg := responseOutcome(c.Response.StatusCode(), string(c.Response.Header.ContentType()), c.Response.Body())
		tenantID := int64(0)
		if si := repo.NewServiceInstanceRepo().FindByID(ctx, id); si != nil {
			tenantID = si.TenantId
		}
		service_instance_service.RecordAction(ctx, id, tenantID, actorOf(c, actorType), action, params, ok, errMsg, time.Since(start), 0)
	}
}

// actionName 由路由模板推动作名："资源.动词"。返回空串表示不记。
//
//	POST   /:id/power                    → power（再由 body.action 细化）
//	POST   /:id/snapshots                → snapshots.create
//	DELETE /:id/snapshots/:name          → snapshots.delete
//	POST   /:id/snapshots/:name/rollback → snapshots.rollback
//	GET    /:id/credentials              → credentials.read
//	GET    /:id/snapshots                → （不记）
func actionName(c *app.RequestContext) string {
	full := c.FullPath()
	idx := strings.Index(full, "/:id")
	if idx < 0 {
		return ""
	}
	rest := strings.Trim(full[idx+len("/:id"):], "/")
	segs := []string{}
	for _, s := range strings.Split(rest, "/") {
		if s == "" || strings.HasPrefix(s, ":") {
			continue
		}
		segs = append(segs, s)
	}
	method := strings.ToUpper(string(c.Method()))
	base := strings.Join(segs, ".")
	last := ""
	if len(segs) > 0 {
		last = segs[len(segs)-1]
	}
	switch method {
	case "GET":
		if loggedReads[last] {
			return base + ".read"
		}
		return ""
	case "DELETE":
		if base == "" {
			return "instance.delete"
		}
		return base + ".delete"
	case "PUT", "PATCH":
		if base == "" {
			return "instance.update"
		}
		return base + ".update"
	default: // POST
		if base == "" {
			return "instance.post"
		}
		if createNouns[last] {
			return base + ".create"
		}
		// 开放接口开控制台是 POST（要「管理资源」范围），记成和网站同一个动作
		if base == "console" {
			return "console.read"
		}
		return base
	}
}

// responseOutcome 判断这次动作成没成功，失败时带上文案。
//
// 成败以响应体的 success 为准（见 utils.BodyOutcome）：开放 API 改自动续费回的是
// 服务实例模块自己的成功码 60500，原先按 code == 10000 判断，成功的调用全记成了「失败」。
// 证书下载这类 2xx 回文件（不是 JSON）的也算成功，原先记成 "unparsable response"。
func responseOutcome(status int, contentType string, body []byte) (ok bool, errMsg string) {
	if len(body) == 0 {
		return false, "empty response"
	}
	o := utils.BodyOutcome(body)
	if !o.Parsed {
		if status >= 200 && status < 300 && !strings.Contains(contentType, "json") {
			return true, ""
		}
		return false, "unparsable response"
	}
	if o.OK && status >= 200 && status < 300 {
		return true, ""
	}
	if o.Message != "" {
		return false, o.Message
	}
	return false, "code " + strconv.Itoa(o.Code)
}

type adminNameCarrier interface{ GetAdminName() string }

// actorOf 取当前操作人。
func actorOf(c *app.RequestContext, actorType string) service_instance_service.LogActor {
	a := service_instance_service.LogActor{Type: actorType, IP: c.ClientIP()}
	switch actorType {
	case "admin":
		a.ID = utils.CurrentAdminID(c)
		if v, ok := c.Get("admin_id"); ok {
			if n, ok := v.(adminNameCarrier); ok {
				a.Name = n.GetAdminName()
			}
		}
	default:
		a.ID = utils.CurrentUserID(c)
		if v, ok := c.Get("username"); ok {
			a.Name, _ = v.(string)
		}
	}
	return a
}

const (
	channelErrCtxKey = "vm_channel_err"
	actorTypeCtxKey  = "vm_actor_type"
)

// logActorType 这次请求按哪种操作人记（ActionLog 挂路由时定的）。
func logActorType(c *app.RequestContext) string {
	v, _ := c.Get(actorTypeCtxKey)
	s, _ := v.(string)
	return s
}

// respondErr 回错：有渠道原话就附上（message = 文案 + "：" + 原话，data.error = 原话）。
func respondErr(ctx context.Context, c *app.RequestContext, ret int) {
	if v, ok := c.Get(channelErrCtxKey); ok {
		if slot, ok := v.(*service_instance_service.ChannelErr); ok && slot.TextFor(ctx) != "" {
			utils.ErrorDetail(ctx, c, ret, slot.TextFor(ctx))
			return
		}
	}
	utils.Error(ctx, c, ret)
}
