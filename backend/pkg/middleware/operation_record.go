package middleware

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/useragent"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// operation_records.status（与前端 operation-record/index.vue 的判定一致）
const (
	OperationStatusOK    = int16(0) // 正常
	OperationStatusError = int16(1) // 异常
)

// 各列的长度上限，取自 entity.OperationRecord 的 TableMeta。
// varchar(n) 的 n 数的是字符不是字节，所以截断按 rune 走。
const (
	moduleMaxLen        = 64
	descriptionMaxLen   = 255
	urlMaxLen           = 512
	requestMethodMaxLen = 16
	methodMaxLen        = 255
	osMaxLen            = 64
	deviceMaxLen        = 128
	browserMaxLen       = 64
	ipMaxLen            = 64
)

// writeMethods 只有写操作才留痕。
//
// GET 不记：管理端翻页、下拉框、轮询会把这张表撑成请求日志，既淹没真正的
// 变更记录，也让保留期形同虚设。需要全量请求报文时用 DBLog（写 log 表）。
var writeMethods = map[string]bool{
	"POST":   true,
	"PUT":    true,
	"PATCH":  true,
	"DELETE": true,
}

// versionSegRe 匹配路由里的版本段（v1 / v10 …）
var versionSegRe = regexp.MustCompile(`^v\d+$`)

// methodActions 把 HTTP 动词翻成人看的动作。
var methodActions = map[string]string{
	"POST":   "新增",
	"PUT":    "修改",
	"PATCH":  "修改",
	"DELETE": "删除",
}

// OperationRecord 管理端操作审计中间件，写 operation_records。
//
// 与 DBLog（写 log 表）的分工：DBLog 记全量请求/响应原始报文，面向排障，默认关闭；
// 这里只记管理员的写操作，面向审计追溯（谁在什么时候改了什么），默认开启。
//
// 三条取舍，都是为了不把审计表变成第二个敏感数据泄漏面：
//   - 只记写操作，GET 一律跳过
//   - params 走脱敏后再落库，并有长度上限
//   - result 只落状态码与业务码，不落响应体（响应体里有实名信息、密钥、令牌）
//
// 审计属于旁路：写失败只记 WARN，绝不影响本次请求的结果。
func OperationRecord() app.HandlerFunc {
	var recordRepo repo.OperationRecordRepo

	return func(ctx context.Context, c *app.RequestContext) {
		cfg := globals.Cfg
		if cfg == nil || !cfg.Observability.OperationLog.Enabled {
			c.Next(ctx)
			return
		}
		if !writeMethods[strings.ToUpper(string(c.Method()))] {
			c.Next(ctx)
			return
		}

		// 请求体必须在 Next 之前取：handler 绑定参数时会把它读掉。
		reqBody := c.Request.Body()
		if len(reqBody) == 0 {
			reqBody = c.GetRawData()
		}
		contentType := string(c.GetHeader("Content-Type"))
		started := time.Now()

		c.Next(ctx)

		// 管理员身份由 JWT 中间件在 Next 期间写入，只能在这之后取。
		// 取不到说明不是通过认证的管理端写操作（未登录、客户端接口、认证失败），
		// 不该记；user_id 上还有指向 admins(id) 的外键，写 0 会直接违反约束。
		adminID := utils.CurrentAdminID(c)
		if adminID == 0 {
			return
		}

		if recordRepo == nil {
			recordRepo = repo.NewOperationRecordRepo()
		}

		mask := cfg.Observability.OperationLog.MaskSensitive
		maxParams := cfg.Observability.OperationLog.MaxParamsSize

		route := getRoute(c)
		target := operationTarget(route)
		os, browser, device := useragent.Parse(string(c.GetHeader("User-Agent")))
		outcome := parseOutcome(c.Response.StatusCode(), c.Response.Body())

		record := &entity.OperationRecord{
			UserId:        adminID,
			Module:        clampText(operationModule(target), moduleMaxLen),
			Description:   clampText(operationDescription(string(c.Method()), target), descriptionMaxLen),
			Url:           zeronull.Text(clampText(sanitizeRequestURI(string(c.URI().RequestURI()), mask), urlMaxLen)),
			RequestMethod: zeronull.Text(clampText(strings.ToUpper(string(c.Method())), requestMethodMaxLen)),
			Method:        zeronull.Text(clampText(route, methodMaxLen)),
			Params:        zeronull.Text(buildParams(c, reqBody, contentType, mask, maxParams)),
			Result:        zeronull.Text(outcome.resultJSON),
			Error:         zeronull.Text(clampText(outcome.errMessage, maxParams)),
			SpendTime:     int(time.Since(started).Milliseconds()),
			Os:            zeronull.Text(clampText(os, osMaxLen)),
			Device:        zeronull.Text(clampText(device, deviceMaxLen)),
			Browser:       zeronull.Text(clampText(browser, browserMaxLen)),
			Ip:            zeronull.Text(clampText(c.ClientIP(), ipMaxLen)),
			Status:        outcome.status,
			TenantId:      currentTenantID(c),
		}

		if !recordRepo.Create(ctx, record) {
			hlog.CtxWarnf(ctx, "operation audit: write operation_records failed, admin=%d %s %s",
				adminID, record.RequestMethod, route)
		}
	}
}

// outcome 一次操作的成败判定。
type outcome struct {
	status     int16
	resultJSON string
	errMessage string
}

// parseOutcome 从响应里提取成败，但**不保留响应体**。
//
// 只取 code / success / message 三个字段：管理端响应体里有实名证件号、支付密钥、
// 新签发的令牌，原样落进审计表等于把它们复制一份给所有有日志查看权限的人。
//
// 判定同时看 HTTP 状态码和业务码：本项目业务错误一律 HTTP 200 + body.code 区分
// （见 CLAUDE.md），只看 HTTP 状态码会把所有业务失败都记成"正常"。
func parseOutcome(httpStatus int, body []byte) outcome {
	out := outcome{status: OperationStatusOK}
	if httpStatus < 200 || httpStatus >= 300 {
		out.status = OperationStatusError
	}

	var parsed struct {
		Code    *int64  `json:"code"`
		Success *bool   `json:"success"`
		Message *string `json:"message"`
	}
	if len(body) == 0 || sonic.Unmarshal(body, &parsed) != nil {
		out.resultJSON = marshalCompact(map[string]any{"httpStatus": httpStatus})
		return out
	}

	fields := map[string]any{"httpStatus": httpStatus}
	if parsed.Code != nil {
		fields["code"] = *parsed.Code
	}
	if parsed.Success != nil {
		fields["success"] = *parsed.Success
		if !*parsed.Success {
			out.status = OperationStatusError
		}
	}
	out.resultJSON = marshalCompact(fields)

	// message 只在失败时留，成功时它恒为"操作成功"，没有留存价值。
	if out.status == OperationStatusError && parsed.Message != nil {
		out.errMessage = sanitizeText(*parsed.Message)
	}
	return out
}

// buildParams 把请求参数脱敏后序列化。超过上限时整体丢弃并留下标记，
// 不做截断——截一半的 JSON 既解析不了，也可能把敏感字段的前半截留在库里。
func buildParams(c *app.RequestContext, body []byte, contentType string, mask bool, maxSize int) string {
	fields := make(map[string]any, 2)
	if q := queryToAny(c, mask); q != nil {
		fields["query"] = any(q)
	}
	if b := bodyToAny(body, contentType, mask); b != nil {
		fields["body"] = any(b)
	}
	if len(fields) == 0 {
		return ""
	}
	s := marshalCompact(fields)
	if maxSize > 0 && len(s) > maxSize {
		return marshalCompact(map[string]any{"omitted": "params too large", "size": len(s)})
	}
	return s
}

func marshalCompact(v any) string {
	b, err := sonic.Marshal(v)
	if err != nil {
		return ""
	}
	return sanitizeText(string(b))
}

// operationTarget 取路由里的业务段，去掉 api/v1/admin 这类前缀与 :id 之类的路径参数。
// "/api/v1/admin/orders/:id/cancel" → "orders/cancel"
//
// 前缀按位置逐个剥离（api → vN → admin，各至多一次、必须按序），而不是
// "只要还没遇到业务段就一直跳"：后者会把 /api/v1/admin/admin/roles 里第二个
// admin 也吃掉。路由树实际就是 /api → /v1 → /admin → 业务，位置剥离既精确，
// 将来真出现叫 api 的业务模块也不会被误伤。
func operationTarget(route string) string {
	segs := strings.Split(strings.Trim(strings.TrimSpace(route), "/"), "/")

	i := 0
	if i < len(segs) && segs[i] == "api" {
		i++
	}
	if i < len(segs) && versionSegRe.MatchString(segs[i]) {
		i++
	}
	if i < len(segs) && segs[i] == "admin" {
		i++
	}

	kept := make([]string, 0, len(segs)-i)
	for _, s := range segs[i:] {
		// 路径参数（:id）与通配符（*filepath）是变量，留下来会让同一个操作
		// 散成无数个不同的 module，索引和筛选都失去意义。
		if s == "" || strings.HasPrefix(s, ":") || strings.HasPrefix(s, "*") {
			continue
		}
		kept = append(kept, s)
	}
	if len(kept) == 0 {
		return "unknown"
	}
	return strings.Join(kept, "/")
}

// operationModule 取 target 的第一段作为模块名，对应表上的 idx_operation_records_module。
func operationModule(target string) string {
	if i := strings.IndexByte(target, '/'); i > 0 {
		return target[:i]
	}
	return target
}

// operationDescription 拼人可读的操作描述。
//
// 只按 HTTP 动词 + 路由推导，不维护中文词典：几百个路由的词典很快会和路由改动
// 脱节，而"删除 orders"这种描述已经够定位。需要更精确的文案时可以在这之上叠加
// 一层 route → 文案的覆盖表。
func operationDescription(method, target string) string {
	action, ok := methodActions[strings.ToUpper(strings.TrimSpace(method))]
	if !ok {
		action = strings.ToUpper(strings.TrimSpace(method))
	}
	if action == "" {
		return target
	}
	return action + " " + target
}

// currentTenantID 尽力取租户 ID。管理端接口通常没有租户上下文，取不到记 0
// （列是 NOT NULL DEFAULT 0）。
func currentTenantID(c *app.RequestContext) int64 {
	v, ok := c.Get("tenant_id")
	if !ok || v == nil {
		return 0
	}
	switch id := v.(type) {
	case int64:
		return id
	case int:
		return int64(id)
	case int32:
		return int64(id)
	case float64:
		return int64(id)
	}
	return 0
}

// sanitizeRequestURI 把 URL 上 query 里的敏感键剥掉再落库。
//
// params 列已经走了 isSensitiveKey 脱敏，但 url 列此前是整条 RequestURI 原样存的 ——
// 凡是把 token / 证件号 / 手机号放在 query 上的接口（回调、导出、搜索），
// 敏感值就从这一列漏了出去，脱敏形同虚设。
//
// 解析失败（不是合法 URL）时保守起见整条只留路径部分。
func sanitizeRequestURI(rawURI string, mask bool) string {
	if !mask || rawURI == "" {
		return rawURI
	}
	i := strings.IndexByte(rawURI, '?')
	if i < 0 {
		return rawURI
	}
	path, rawQuery := rawURI[:i], rawURI[i+1:]
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return path
	}
	for k := range values {
		if isSensitiveKey(k) {
			values[k] = []string{"***"}
		}
	}
	encoded := values.Encode()
	if encoded == "" {
		return path
	}
	return path + "?" + encoded
}

// sanitizeText 去掉会让 INSERT 整条失败的字节。
//
// params / error 的内容由请求方决定，含 0x00 或非法 UTF-8 时 PostgreSQL 会以
// invalid byte sequence for encoding "UTF8" 拒收整条记录——等于给了对方一个
// "让自己的操作不被审计"的开关。
func sanitizeText(s string) string {
	if s == "" {
		return ""
	}
	if strings.IndexByte(s, 0) >= 0 {
		s = strings.ReplaceAll(s, "\x00", "")
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	return s
}

// clampText 先净化再按字符截断到 varchar(n) 收得下的长度。
func clampText(s string, maxLen int) string {
	s = sanitizeText(s)
	if maxLen <= 0 || utf8.RuneCountInString(s) <= maxLen {
		return s
	}
	return string([]rune(s)[:maxLen])
}
