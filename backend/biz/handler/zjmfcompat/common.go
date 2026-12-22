// Package zjmfcompat 是「魔方业务管理系统 v10 上游协议」的兼容层：让别人的魔方（v10）
// 把本平台配置成供应商，直接从我们这进货转售，不需要在魔方那边装任何模块。
//
// 协议出处：docs/interop-zjmf-protocol.md（按 ZJMF-CBAP 源码逐条核过）。要点：
//
//   - 登录 POST {url}/api/v1/auth（表单 username/password）→ {status:200,data:{jwt}}；
//     username 是代理商在本平台的登录名，password 是该代理商 API 密钥的 secret
//   - 之后所有调用 Authorization: Bearer <jwt>，请求体一律 application/x-www-form-urlencoded
//     （PHP 方括号嵌套），HTTP 永远 200，成败看 JSON 里的 status（200/400/401）
//   - 魔方允许供应商地址带路径前缀，本层挂在 /zjmf 下：{url} = https://本站/zjmf
//
// 身份与计价复用开放供货 API 那一套：注入同样的伪 JWT claims + tenant_id + api_key_id，
// 代理折扣、余额支付、单日额度、调用日志全部沿用；本层只做协议翻译。
//
// 「主机 id」= 本平台的**订单 id**：魔方要求结算时就返回 host_ids，而本平台的实例要到
// 支付后才创建，所以以首购订单 id 作为下游眼中的主机 id，所有 host/{hid} 接口按订单反查实例。
package zjmfcompat

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	jwt "github.com/golang-jwt/jwt/v4"
	hertzI18n "github.com/hertz-contrib/i18n"
	hzjwt "github.com/hertz-contrib/jwt"
)

const (
	jwtTTL            = 2 * time.Hour // 与魔方下游的缓存时长一致
	jwtSubject        = "zjmf-supplier"
	ctxKeyIdent       = "zjmf_identity"
	defaultModuleName = "idcsmart_common" // 下游内置的「通用产品」reserver 模块
	defaultModuleVer  = "2.1.0"           // 10.4.6 自带版本；不高于它下游就不会来下载 zip
	cartTTL           = time.Hour
	cycleSeconds      = 86400
)

// identity 一次调用的身份（从 JWT 还原）。
type identity struct {
	APIKeyID int64
	KeyCode  string
	TenantID int64
	UserID   int64
	Username string
}

// ---- 响应信封 ----

func ok(c *app.RequestContext, data any) { okMsg(c, "ok", data) }

func okMsg(c *app.RequestContext, msg string, data any) {
	body := map[string]any{"status": 200, "msg": msg}
	if data != nil {
		body["data"] = data
	}
	dropServiceBody(c)
	c.JSON(200, body)
}

// dropServiceBody 兼容接口复用本平台的 service（PayOrder / CancelOrder），它们遇到要带数据回给前端的错误
// （如 60712「上一笔付款还在确认中」）会自己写回包并 Abort。这里回的是魔方格式，先把那段清掉，免得两段 JSON 拼在一起。
func dropServiceBody(c *app.RequestContext) {
	if c.IsAborted() {
		c.Response.ResetBody()
	}
}

// okRaw 顶层还要塞别的键（如 code:"Paid"）。
func okRaw(c *app.RequestContext, body map[string]any) {
	if _, has := body["status"]; !has {
		body["status"] = 200
	}
	if _, has := body["msg"]; !has {
		body["msg"] = "ok"
	}
	dropServiceBody(c)
	c.JSON(200, body)
}

func fail(c *app.RequestContext, msg string) { failStatus(c, 400, msg, nil) }

func failStatus(c *app.RequestContext, status int, msg string, data any) {
	body := map[string]any{"status": status, "msg": msg}
	if data != nil {
		body["data"] = data
	}
	dropServiceBody(c)
	c.JSON(200, body) // 魔方下游：HTTP 非 200 一律当网络异常，业务失败必须 HTTP 200 + status
}

// failCode 把本平台业务码翻成魔方风格的失败。
func failCode(ctx context.Context, c *app.RequestContext, code int) {
	fail(c, codeMessage(ctx, code))
}

func codeMessage(ctx context.Context, code int) string {
	defer func() { _ = recover() }()
	return hertzI18n.MustGetMessage(ctx, strconv.Itoa(code))
}

// ---- 表单解析（PHP http_build_query 的方括号嵌套）----

// form 把查询串与表单体合并成嵌套结构：a[b]=1&a[c][]=2 → {"a":{"b":"1","c":["2"]}}。
func form(c *app.RequestContext) map[string]any {
	out := map[string]any{}
	merge := func(values url.Values) {
		keys := make([]string, 0, len(values))
		for k := range values {
			keys = append(keys, k)
		}
		for _, k := range keys {
			vals := values[k]
			for _, v := range vals {
				setBracketKey(out, k, v)
			}
		}
	}
	if q := string(c.Request.QueryString()); q != "" {
		if values, err := url.ParseQuery(q); err == nil {
			merge(values)
		}
	}
	ct := strings.ToLower(string(c.Request.Header.ContentType()))
	body := c.Request.Body()
	if len(body) > 0 {
		if strings.Contains(ct, "json") {
			var m map[string]any
			if sonic.Unmarshal(body, &m) == nil {
				for k, v := range m {
					out[k] = v
				}
			}
		} else if values, err := url.ParseQuery(string(body)); err == nil {
			merge(values)
		}
	}
	return out
}

// setBracketKey 把 "a[b][c]" / "a[]" 这样的键写进嵌套 map。
func setBracketKey(out map[string]any, key, val string) {
	open := strings.IndexByte(key, '[')
	if open <= 0 || !strings.HasSuffix(key, "]") {
		out[key] = val
		return
	}
	head := key[:open]
	rest := key[open:]
	var parts []string
	for len(rest) > 0 {
		if rest[0] != '[' {
			break
		}
		close := strings.IndexByte(rest, ']')
		if close < 0 {
			break
		}
		parts = append(parts, rest[1:close])
		rest = rest[close+1:]
	}
	cur := out
	seg := head
	for i, p := range parts {
		last := i == len(parts)-1
		if p == "" { // a[] 追加
			arr, _ := cur[seg].([]any)
			cur[seg] = append(arr, val)
			return
		}
		if last {
			next, _ := cur[seg].(map[string]any)
			if next == nil {
				next = map[string]any{}
				cur[seg] = next
			}
			next[p] = val
			return
		}
		next, _ := cur[seg].(map[string]any)
		if next == nil {
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
		seg = p
	}
	out[head] = val
}

func str(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func num(m map[string]any, key string) int64 {
	s := str(m, key)
	n, _ := strconv.ParseInt(s, 10, 64)
	if n == 0 {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			n = int64(f)
		}
	}
	return n
}

func sub(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

// ---- JWT ----

func jwtSecret() []byte {
	if globals.Cfg != nil {
		return []byte(globals.Cfg.Security.JWT.Secret)
	}
	return nil
}

func issueJWT(id identity) (string, error) {
	secret := jwtSecret()
	if len(secret) == 0 {
		return "", errors.New("JWT secret 未配置")
	}
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": jwtSubject, "ak": id.APIKeyID, "kc": id.KeyCode, "tid": id.TenantID, "uid": id.UserID, "un": id.Username,
		"iat": now.Unix(), "exp": now.Add(jwtTTL).Unix(),
	})
	return tok.SignedString(secret)
}

func parseJWT(raw string) (*identity, error) {
	tok, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("bad alg")
		}
		return jwtSecret(), nil
	})
	if err != nil || !tok.Valid {
		return nil, errors.New("invalid token")
	}
	claims, _ := tok.Claims.(jwt.MapClaims)
	if claims["sub"] != jwtSubject {
		return nil, errors.New("not a supplier token")
	}
	f := func(k string) int64 {
		v, _ := claims[k].(float64)
		return int64(v)
	}
	kc, _ := claims["kc"].(string)
	un, _ := claims["un"].(string)
	id := &identity{APIKeyID: f("ak"), KeyCode: kc, TenantID: f("tid"), UserID: f("uid"), Username: un}
	if id.APIKeyID <= 0 || id.TenantID <= 0 {
		return nil, errors.New("incomplete token")
	}
	return id, nil
}

// Auth Bearer 鉴权；失败回 status 401（魔方下游据此重登一次）。
func Auth() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		h := string(c.GetHeader("Authorization"))
		if !strings.HasPrefix(h, "Bearer ") {
			failStatus(c, 401, "login_expired", nil)
			c.Abort()
			return
		}
		id, err := parseJWT(strings.TrimSpace(h[7:]))
		if err != nil {
			failStatus(c, 401, "login_expired", nil)
			c.Abort()
			return
		}
		// 密钥可能已被吊销 / 代理商被停用：每次都核一遍
		if !keyStillValid(ctx, id.APIKeyID, id.TenantID) {
			failStatus(c, 401, "api_key_revoked", nil)
			c.Abort()
			return
		}
		c.Set(ctxKeyIdent, id)
		// 与开放供货 API 完全一致的身份注入，下面的 service 不知道也不需要知道是谁在调
		// 必须是 hertz-contrib/jwt 的 MapClaims：utils.CurrentUserID 等按这个类型断言
		c.Set("JWT_PAYLOAD", hzjwt.MapClaims{middleware.IdentityKeyUserID: float64(id.UserID), middleware.IdentityKeyUsername: id.Username})
		c.Set("tenant_id", id.TenantID)
		c.Set(middleware.CtxKeyApiKeyID, id.APIKeyID)
		c.Set(middleware.CtxKeyApiKeyCode, id.KeyCode)
		c.Next(ctx)
	}
}

func ident(c *app.RequestContext) *identity {
	v, _ := c.Get(ctxKeyIdent)
	id, _ := v.(*identity)
	return id
}

func keyStillValid(ctx context.Context, apiKeyID, tenantID int64) bool {
	if globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var keyCode string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT ak.key_id FROM api_keys ak
		JOIN resellers r ON r.tenant_id = ak.tenant_id AND r.status = 2
		WHERE ak.id = $1 AND ak.tenant_id = $2 AND ak.status = 1`, apiKeyID, tenantID).Scan(&keyCode)
	return err == nil && !middleware.ApiKeyRestricted(ctx, apiKeyID, keyCode)
}

// ---- 周期 ----

// cycleZH 本平台周期 → 魔方中文周期名（下游按它显示、续费时原样传回）。
var cycleZH = map[string]string{
	"monthly": "月付", "quarterly": "季付", "semi_annually": "半年付", "semiannually": "半年付", "annually": "年付", "hourly": "小时",
	"biennially": "两年付", "triennially": "三年付", "onetime": "一次性", "free": "免费", "daily": "天",
}

// cycleFromZH 反向：月付 / 月 → monthly。
func cycleFromZH(s string) string {
	switch strings.TrimSpace(s) {
	case "月付", "月", "monthly":
		return "monthly"
	case "季付", "季", "quarterly":
		return "quarterly"
	case "半年付", "半年", "semiannually", "semi_annually":
		return "semi_annually"
	case "年付", "年", "annually":
		return "annually"
	case "小时", "hourly", "hour":
		return "hourly"
	case "两年付", "biennially":
		return "biennially"
	case "三年付", "triennially":
		return "triennially"
	}
	return ""
}

// cycleDuration 周期秒数（魔方 duration 字段）。
func cycleDuration(cycle string) int64 {
	switch cycle {
	case "hourly":
		return 3600
	case "daily":
		return cycleSeconds
	case "monthly":
		return 30 * cycleSeconds
	case "quarterly":
		return 90 * cycleSeconds
	case "semi_annually", "semiannually":
		return 180 * cycleSeconds
	case "annually":
		return 365 * cycleSeconds
	case "biennially":
		return 730 * cycleSeconds
	case "triennially":
		return 1095 * cycleSeconds
	}
	return 0
}

// cycleCode 本平台周期名 → CreateOrderReq.billing_cycle 的整型（pricing_service.cycleNames）。
func cycleCode(cycle string) int32 {
	switch cycle {
	case "monthly":
		return 1
	case "quarterly":
		return 2
	case "semi_annually", "semiannually":
		return 3
	case "annually":
		return 4
	case "hourly":
		return 5
	}
	return 0
}

func cycleFromCode(code int32) string {
	switch code {
	case 1:
		return "monthly"
	case 2:
		return "quarterly"
	case 3:
		return "semi_annually"
	case 4:
		return "annually"
	case 5:
		return "hourly"
	}
	return ""
}

// ---- 主机（订单）解析 ----

// orders.status（见 entity/order.entity.go）
const (
	orderUnpaid    int16 = 0
	orderPaid      int16 = 1
	orderCancelled int16 = 2
	orderRefunded  int16 = 3
	orderClosed    int16 = 4
)

// orderStatusWord 订单状态 → 魔方状态词。
func orderStatusWord(status int16) string {
	switch status {
	case orderUnpaid:
		return "Unpaid"
	case orderPaid:
		return "Paid"
	case orderCancelled:
		return "Cancelled"
	case orderRefunded:
		return "Refunded"
	case orderClosed:
		return "Closed"
	}
	return "Unpaid"
}

// hostRef 下游眼中的一台主机：首购订单 + （支付后才有的）实例。
type hostRef struct {
	OrderID     int64
	OrderStatus int16
	InstanceID  int64
	ProductID   int64
	// 实例字段（InstanceID>0 时有效）
	Name         string
	Status       int16
	BillingCycle string
	CurrentPrice string
	ExpiresAt    time.Time
	PurchasedAt  time.Time
	ProductName  string
	// 开通结果（service_instance_hosts.provision_status），实例 Pending 时区分「开通中」和「开通失败」
	ProvisionStatus string
}

// resolveHost 按订单 id 反查（必须属于当前租户）。
func resolveHost(ctx context.Context, tenantID, orderID int64) (*hostRef, error) {
	if orderID <= 0 {
		return nil, errors.New("host_not_found")
	}
	h := &hostRef{OrderID: orderID}
	var siID *int64
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT o.status, oi.service_instance_id, oi.product_id
		  FROM orders o JOIN order_items oi ON oi.order_id = o.id
		 WHERE o.id = $1 AND o.tenant_id = $2 AND o.type = 'new'
		 ORDER BY oi.id LIMIT 1`, orderID, tenantID).Scan(&h.OrderStatus, &siID, &h.ProductID)
	if err != nil {
		return nil, errors.New("host_not_found")
	}
	if siID != nil && *siID > 0 {
		h.InstanceID = *siID
		var expires, purchased, deleted *time.Time
		// 软删的实例也要能查到：下游眼里它是 Deleted，而不是「不存在」
		err = globals.DB.Pool.QueryRow(ctx, `
			SELECT si.name, si.status, COALESCE(si.billing_cycle, ''), si.current_price::text, si.expires_at, si.purchased_at, si.deleted_at, COALESCE(p.name, ''),
			       COALESCE(sh.provision_status, '')
			  FROM service_instances si
			  LEFT JOIN products p ON p.id = si.product_id
			  LEFT JOIN service_instance_hosts sh ON sh.service_instance_id = si.id
			 WHERE si.id = $1`, h.InstanceID).
			Scan(&h.Name, &h.Status, &h.BillingCycle, &h.CurrentPrice, &expires, &purchased, &deleted, &h.ProductName, &h.ProvisionStatus)
		if err != nil {
			hlog.CtxWarnf(ctx, "zjmfcompat: instance %d of order %d missing: %v", h.InstanceID, orderID, err)
			h.InstanceID = 0
		} else {
			if expires != nil {
				h.ExpiresAt = *expires
			}
			if purchased != nil {
				h.PurchasedAt = *purchased
			}
			if deleted != nil {
				h.Status = 4
			}
		}
	}
	return h, nil
}

// mfStatus 本平台实例状态 → 魔方主机状态词。
func (h *hostRef) mfStatus() string {
	if h.InstanceID == 0 {
		switch h.OrderStatus { // orders.status: 0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭
		case orderUnpaid:
			return "Unpaid"
		case orderPaid:
			return "Pending" // 付了但实例还没建出来（开通中）
		default:
			return "Cancelled"
		}
	}
	switch h.Status {
	case 0:
		if h.ProvisionStatus == "failed" {
			return "Failed"
		}
		return "Pending"
	case 1:
		return "Active"
	case 2, 3:
		return "Suspended"
	case 4:
		return "Deleted"
	}
	return "Pending"
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// hidParam 路径里的主机 id。
func hidParam(c *app.RequestContext) int64 {
	n, _ := strconv.ParseInt(c.Param("hid"), 10, 64)
	return n
}

// ---- 购物车（缓存）----

type cartItem struct {
	ProductID        int64          `json:"product_id"`
	Qty              int            `json:"qty"`
	ConfigOptions    map[string]any `json:"config_options"`
	SelfDefinedField map[string]any `json:"self_defined_field"`
}

func cartKey(apiKeyID int64) string { return "zjmf:cart:" + strconv.FormatInt(apiKeyID, 10) }

func saveCart(ctx context.Context, apiKeyID int64, item *cartItem) error {
	if globals.CacheClient == nil {
		return errors.New("cache unavailable")
	}
	raw, _ := sonic.Marshal(item)
	return globals.CacheClient.Set(ctx, cartKey(apiKeyID), string(raw), cartTTL)
}

func loadCart(ctx context.Context, apiKeyID int64) *cartItem {
	if globals.CacheClient == nil {
		return nil
	}
	raw, err := globals.CacheClient.Get(ctx, cartKey(apiKeyID))
	if err != nil || raw == "" {
		return nil
	}
	var item cartItem
	if sonic.Unmarshal([]byte(raw), &item) != nil {
		return nil
	}
	return &item
}

func clearCart(ctx context.Context, apiKeyID int64) {
	if globals.CacheClient != nil {
		_ = globals.CacheClient.Del(ctx, cartKey(apiKeyID))
	}
}

// moduleName / moduleVer 回给下游的 reserver 模块名与版本。
//
// 下游拿它决定用哪个模块承接、要不要下载 zip（本地版本 >= 我们报的就不下载，我们也没 zip 可给）。
// 不同大版本的魔方自带的模块版本不一样（10.4.6 是 2.1.0，10.7.x 的通用产品已到 4.x），
// 报低了新版下游可能判定「不支持以接口代理」，报高了老版下游会去下载不存在的 zip，
// 所以留成可配：APP_INTEROP_ZJMF_MODULE / APP_INTEROP_ZJMF_MODULE_VERSION。
func moduleName() string {
	if v := strings.TrimSpace(os.Getenv("APP_INTEROP_ZJMF_MODULE")); v != "" {
		return v
	}
	return defaultModuleName
}

func moduleVer() string {
	if v := strings.TrimSpace(os.Getenv("APP_INTEROP_ZJMF_MODULE_VERSION")); v != "" {
		return v
	}
	return defaultModuleVer
}

// OptionalAuth 带了有效 Bearer 就注入身份，没带也放行。
//
// 商品目录/详情魔方允许不带 token 调（加供应商时就是裸调），但下游 10.7.x 会带上 token 并要
// price_basis=agent（按代理价报价）。带了身份才能算出代理价，所以这里能认就认。
func OptionalAuth() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		h := string(c.GetHeader("Authorization"))
		if strings.HasPrefix(h, "Bearer ") {
			if id, err := parseJWT(strings.TrimSpace(h[7:])); err == nil && keyStillValid(ctx, id.APIKeyID, id.TenantID) {
				c.Set(ctxKeyIdent, id)
				c.Set("JWT_PAYLOAD", hzjwt.MapClaims{middleware.IdentityKeyUserID: float64(id.UserID), middleware.IdentityKeyUsername: id.Username})
				c.Set("tenant_id", id.TenantID)
				c.Set(middleware.CtxKeyApiKeyID, id.APIKeyID)
				c.Set(middleware.CtxKeyApiKeyCode, id.KeyCode)
			}
		}
		c.Next(ctx)
	}
}
