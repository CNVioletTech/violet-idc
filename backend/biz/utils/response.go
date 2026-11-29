package utils

import (
	"context"
	"github.com/bytedance/sonic"
	"net/http"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/code"
	pkgcode "Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	hertzI18n "github.com/hertz-contrib/i18n"
)

type ApiResult struct {
	Code int `json:"code"`
	// Success 业务是否成功：前端据此判定，避免枚举各模块成功码
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
}

type PageResult struct {
	List  any   `json:"list"`
	Count int64 `json:"count"`
}

// Ok 通用成功响应
func Ok(ctx context.Context, c *app.RequestContext, code int, data any) {
	// service 层已经写过响应并 Abort（把网关/上游的原话回给前端）时不再追加：
	// Hertz 的 c.JSON 是 AppendBody，再写一次响应体就是两段 JSON 拼在一起，前端解析不了
	if c.IsAborted() && len(c.Response.Body()) > 0 {
		return
	}
	msg := hertzI18n.MustGetMessage(ctx, strconv.Itoa(code))
	if !pkgcode.IsSuccess(code) {
		msg = withDetail(ctx, msg)
	}
	c.JSON(200, ApiResult{
		Code:    code,
		Success: pkgcode.IsSuccess(code),
		Message: msg,
		Data:    data,
	})
}

// withDetail 失败文案后面接上调用链深处记下的具体原因（见 pkg/errdetail），
// 例：「所选配置组合不可用：CPU 为 4核 时，内存 只能选 4GB、8GB（当前选的是 2GB）」。
func withDetail(ctx context.Context, msg string) string {
	if d := errdetail.Get(ctx); d != "" {
		return msg + "：" + d
	}
	return msg
}

// OkMessage 通用成功响应，跳过 i18n 进行响应
func OkMessage(ctx context.Context, c *app.RequestContext, data any, message string) {
	c.JSON(200, ApiResult{
		Code:    0,
		Success: true,
		Message: message,
		Data:    data,
	})
}

// Error 通用错误响应
func Error(ctx context.Context, c *app.RequestContext, code int) {
	if c.IsAborted() && len(c.Response.Body()) > 0 {
		return
	}
	c.JSON(200, ApiResult{
		Code:    code,
		Message: withDetail(ctx, hertzI18n.MustGetMessage(ctx, strconv.Itoa(code))),
	})
}

// ErrorDetail 错误响应并附上具体原因（渠道/上游的原话）：
// message = i18n 文案 + "：" + detail，data.error = detail。
// 用户只看 message 就能知道"为什么"，前端零改动。
func ErrorDetail(ctx context.Context, c *app.RequestContext, code int, detail string) {
	msg := hertzI18n.MustGetMessage(ctx, strconv.Itoa(code))
	detail = strings.TrimSpace(detail)
	if detail != "" {
		if len(detail) > 300 {
			detail = detail[:300] + "…"
		}
		msg = msg + "：" + detail
	}
	c.JSON(200, ApiResult{
		Code:    code,
		Message: msg,
		Data:    map[string]any{"error": detail},
	})
}

// ErrorWithData 携带数据返回错误响应
func ErrorWithData(ctx context.Context, c *app.RequestContext, code int, data any) {
	c.JSON(200, ApiResult{
		Code:    code,
		Message: withDetail(ctx, hertzI18n.MustGetMessage(ctx, strconv.Itoa(code))),
		Data:    data,
	})
}

// SuccessPage 分页成功响应
func SuccessPage(ctx context.Context, c *app.RequestContext, code int, count int64, list any) {
	c.JSON(200, ApiResult{
		Code:    code,
		Success: pkgcode.IsSuccess(code),
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code)),
		Data: PageResult{
			List:  list,
			Count: count,
		},
	})
}

// Unauthorized 未授权
func Unauthorized(ctx context.Context, c *app.RequestContext, message ...string) {
	if len(message) > 0 {
		c.JSON(http.StatusUnauthorized, ApiResult{
			Code:    401,
			Message: message[0],
		})
		return
	}
	c.JSON(http.StatusUnauthorized, ApiResult{
		Code:    401,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.Unauthorized)),
	})
}

// Forbidden 无权限
func Forbidden(ctx context.Context, c *app.RequestContext) {
	c.JSON(200, ApiResult{
		Code:    403,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.ForbiddenAccess)),
	})
}

// NotFound 资源不存在
func NotFound(ctx context.Context, c *app.RequestContext) {
	c.JSON(200, ApiResult{
		Code:    404,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.NotFound)),
	})
}

// BadRequest 请求参数错误。附带校验详情，便于前端/联调定位是哪个字段。
func BadRequest(ctx context.Context, c *app.RequestContext, err error) {
	hlog.Errorf("BadRequest: %v", err)
	msg := hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.InvalidRequest))
	if err != nil {
		// 绑定错误的原文里带一段被截断的请求体快照（sonic 的 "at index N: ... ^ ..."），
		// 截断点落在多字节字符中间时整条消息就成了非法 UTF-8，前端显示一片乱码。
		// 只留第一行（错在哪个字段、什么类型不匹配），并强制转成合法 UTF-8。
		e := err.Error()
		if i := strings.IndexByte(e, '\n'); i > 0 {
			e = e[:i]
		}
		msg = msg + "：" + strings.ToValidUTF8(e, "")
	}
	c.JSON(200, ApiResult{
		Code:    400,
		Message: msg,
	})
}

// ServerError 服务器内部错误
func ServerError(ctx context.Context, c *app.RequestContext) {
	c.JSON(200, ApiResult{
		Code:    500,
		Message: hertzI18n.MustGetMessage(ctx, strconv.Itoa(code.InternalServerError)),
	})
}

// CreatedIDKey 创建类 service 成功后把新对象 id 放进请求上下文的键。
const CreatedIDKey = "created_id"

// SetCreatedID 由 service 在插入成功后调用（仓储的 Create 会把 RETURNING * 写回实体，id 就在实体上）。
func SetCreatedID(c *app.RequestContext, id int64) {
	if id > 0 {
		c.Set(CreatedIDKey, id)
	}
}

// WithCreatedID 把 SetCreatedID 记下的 id 并进响应 data。
//
// 创建类接口的 proto 响应体是通用的 CommonResp{code,msg}，没有 id 字段，
// 前端建完只能再查一遍列表才知道新对象是谁。这里不改 proto（hz 生成物），
// 在 handler 层把 {id} 合并进去：有 id 就返回 map，没有就原样返回 resp。
func WithCreatedID(c *app.RequestContext, resp any) any {
	v, ok := c.Get(CreatedIDKey)
	if !ok {
		return resp
	}
	id, _ := v.(int64)
	if id <= 0 {
		return resp
	}
	out := map[string]any{"id": id}
	if raw, err := sonic.Marshal(resp); err == nil {
		var m map[string]any
		if sonic.Unmarshal(raw, &m) == nil {
			for k, val := range m {
				if k != "id" {
					out[k] = val
				}
			}
		}
	}
	return out
}
