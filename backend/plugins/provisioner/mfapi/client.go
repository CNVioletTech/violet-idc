// Package mfapi 是魔方两代业务系统上游 API 的共用 HTTP 助手：
//
//   - 魔方业务管理系统 v10（ZJMF-CBAP）：登录 POST {base}/api/v1/auth → data.jwt
//   - 老魔方财务 3.x（"老财务"）：登录 POST {base}/zjmf_api_login → 顶层 jwt
//
// 之后的调用两者一致：Authorization: Bearer <jwt>，请求体一律
// application/x-www-form-urlencoded（PHP http_build_query 的方括号嵌套写法），
// HTTP 状态码必须是 200，成败只看 JSON 里的 status（200 成功；老财务的
// 支付类接口以 1001 表示成功）。JSON status 401/405 表示令牌失效，重登一次并重放。
//
// 这套约定不是我们定的，是魔方自己的下游代码（app/common.php idcsmart_api_curl /
// SupplierModel::apiAuth）写死的；我们做进货侧就得照它来。
package mfapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/httpx"
	"Printf/backend_template/pkg/netguard"

	"github.com/bytedance/sonic"
	"golang.org/x/sync/singleflight"
)

// Kind 上游代际。
type Kind string

const (
	KindV10     Kind = "v10"     // 魔方业务管理系统 v10
	KindFinance Kind = "finance" // 老魔方财务 3.x
)

const (
	// jwtTTL 与魔方下游缓存 JWT 的时长一致（SupplierModel::apiAuth 缓存 2 小时）。
	jwtTTL = 2 * time.Hour
	// DefaultTimeout 单次请求超时；魔方下游对普通接口用 30s、模块接口 60s。
	DefaultTimeout = 60 * time.Second
	// StatusFinancePaid 老财务支付类接口（/apply_credit 等）的成功码。
	StatusFinancePaid = 1001
)

// replayWindow：v10 上游有「同 IP 3 秒内相同请求体拒绝」中间件（RejectRepeatRequest），
// 客户端侧自己错开，避免重试被误判成重放。变量而非常量：测试里缩短。
var replayWindow = 3 * time.Second

// replayMargin 上游的 3 秒从它处理完请求算起，我们从发出算起，补一点网络与处理时延。
var replayMargin = 400 * time.Millisecond

// SetReplayWindowForTest 测试用：缩短防重放窗口（余量同时清零），返回旧窗口以便恢复。
func SetReplayWindowForTest(d time.Duration) time.Duration {
	old := replayWindow
	replayWindow = d
	if d == 0 {
		replayMargin = 0
	} else if d >= 3*time.Second {
		replayMargin = 400 * time.Millisecond
	}
	return old
}

// Client 一个上游接入点的客户端；每个接入点一份（自带 JWT 缓存），不得跨接入点共享。
type Client struct {
	Kind     Kind
	BaseURL  string
	Username string
	// Password：v10 是上游用户端「API」里创建的密钥 token；老财务是客户的 API 密码。
	Password string
	Timeout  time.Duration
	// Transport 测试注入；空则用默认。
	Transport http.RoundTripper

	mu     sync.Mutex
	jwt    string
	jwtExp time.Time
	sent   map[string]time.Time
	// loginSF 并发首次调用只登一次：登录请求体完全相同，第二个 goroutine 会撞上
	// 上游的 3 秒防重被拒（或干等 3.4 秒）。
	loginSF singleflight.Group
}

// Response 上游响应。Raw 是整个 JSON 对象——老财务会在顶层放 hostid / invoiceid /
// products / option 这类字段，不全在 data 里。
type Response struct {
	HTTPStatus int
	Status     int
	Msg        string
	Raw        map[string]any
	Body       []byte
}

// OK 业务成功（status == 200）。
func (r *Response) OK() bool { return r != nil && r.Status == 200 }

// Get 按路径取嵌套值，如 Get("data", "host", "status")。
func (r *Response) Get(path ...string) any {
	if r == nil {
		return nil
	}
	return Lookup(r.Raw, path...)
}

// Str 取字符串（数字也转成字符串）。
func (r *Response) Str(path ...string) string { return ToString(r.Get(path...)) }

// Int 取整数；非数字返回 0。
func (r *Response) Int(path ...string) int64 { return ToInt(r.Get(path...)) }

// Map 取对象；不是对象返回 nil。
// Bool 取布尔值；上游常用 1/"1"/true 表示真。
func (r *Response) Bool(path ...string) bool {
	switch v := r.Get(path...).(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != "" && v != "0" && v != "false"
	}
	return false
}

func (r *Response) Map(path ...string) map[string]any {
	m, _ := r.Get(path...).(map[string]any)
	return m
}

// List 取数组；不是数组返回 nil。
func (r *Response) List(path ...string) []any {
	l, _ := r.Get(path...).([]any)
	return l
}

// Error 把业务失败包装成 error（带上游原话，供渠道错误透传）。
func (r *Response) Error(what string) error {
	if r == nil {
		return fmt.Errorf("%s: 上游无响应", what)
	}
	msg := r.Msg
	if msg == "" {
		msg = "status=" + strconv.Itoa(r.Status)
	}
	return fmt.Errorf("%s: 上游返回 %s", what, msg)
}

func (c *Client) timeout() time.Duration {
	if c.Timeout > 0 {
		return c.Timeout
	}
	return DefaultTimeout
}

func (c *Client) httpClient() *http.Client {
	// 不跟随重定向：请求带着上游凭据，跟随 302 会把它们送到别处。
	// 默认传输层在拨号阶段拦内网地址（netguard.PluginTransport）；测试注入的 Transport 原样用
	cl := &http.Client{Timeout: c.timeout(), CheckRedirect: httpx.NoRedirect, Transport: netguard.PluginTransport()}
	if c.Transport != nil {
		cl.Transport = c.Transport
	}
	return cl
}

func (c *Client) base() (string, error) {
	b := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if b == "" {
		return "", errors.New("mfapi: 上游地址未配置")
	}
	if !strings.HasPrefix(b, "http://") && !strings.HasPrefix(b, "https://") {
		return "", fmt.Errorf("mfapi: 上游地址必须以 http:// 或 https:// 开头: %q", b)
	}
	return b, nil
}

// loginPath 两代系统的登录路径。
func (c *Client) loginPath() string {
	if c.Kind == KindFinance {
		return "zjmf_api_login"
	}
	return "api/v1/auth"
}

// Login 用账号 + 密钥换 JWT（强制刷新）。并发调用合并成一次真实登录。
func (c *Client) Login(ctx context.Context) error {
	if c.Username == "" || c.Password == "" {
		return errors.New("mfapi: 上游账号或密钥未配置")
	}
	_, err, _ := c.loginSF.Do("login", func() (any, error) {
		return nil, c.login(ctx)
	})
	return err
}

func (c *Client) login(ctx context.Context) error {
	resp, err := c.doRaw(ctx, http.MethodPost, c.loginPath(),
		map[string]any{"username": c.Username, "password": c.Password}, "")
	if err != nil {
		return fmt.Errorf("mfapi login: %w", err)
	}
	if !resp.OK() {
		return resp.Error("mfapi login")
	}
	jwt := resp.Str("data", "jwt")
	if jwt == "" {
		jwt = resp.Str("jwt") // 老财务：顶层 jwt
	}
	if jwt == "" {
		return fmt.Errorf("mfapi login: 上游未返回 jwt: %s", truncate(resp.Body))
	}
	c.mu.Lock()
	c.jwt, c.jwtExp = jwt, time.Now().Add(jwtTTL)
	c.mu.Unlock()
	return nil
}

func (c *Client) token(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.jwt != "" && time.Now().Before(c.jwtExp) {
		t := c.jwt
		c.mu.Unlock()
		return t, nil
	}
	c.mu.Unlock()
	if err := c.Login(ctx); err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jwt, nil
}

// Call 带鉴权调用；path 相对上游根（可带或不带前导 /）。
// form 为表单字段，嵌套 map/slice 自动展开成方括号写法；GET 时放进查询串。
// 只有传输失败 / HTTP 非 200 / 响应不是 JSON 对象才返回 error；业务失败看 Response.Status。
func (c *Client) Call(ctx context.Context, method, path string, form map[string]any) (*Response, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := c.doRaw(ctx, method, path, form, tok)
	if err != nil {
		return nil, err
	}
	if resp.Status == 401 || resp.Status == 405 {
		// 与魔方下游一致：令牌失效重登一次并重放，第二次仍 401 就是账号/密钥错
		if err := c.Login(ctx); err != nil {
			return nil, err
		}
		c.mu.Lock()
		tok = c.jwt
		c.mu.Unlock()
		if resp, err = c.doRaw(ctx, method, path, form, tok); err != nil {
			return nil, err
		}
		if resp.Status == 401 {
			return nil, fmt.Errorf("mfapi %s %s: 上游鉴权失败（账号或密钥错误）", method, path)
		}
	}
	if IsRepeatRejected(resp) {
		// 撞上上游的 3 秒防重（我们的等待与它的缓存起点有几十毫秒时差）：等一个窗口再发一次
		select {
		case <-time.After(replayWindow + replayMargin):
		case <-ctx.Done():
			return resp, nil
		}
		if again, err := c.doRaw(ctx, method, path, form, tok); err == nil {
			resp = again
		}
	}
	return resp, nil
}

// IsRepeatRejected 上游防重中间件的拒绝（RejectRepeatRequest：同 IP 3 秒内相同请求体）。
func IsRepeatRejected(r *Response) bool {
	if r == nil || r.Status != 400 {
		return false
	}
	msg := strings.ToLower(r.Msg)
	return strings.Contains(msg, "重复请求") || strings.Contains(msg, "repeat")
}

// CallNoAuth 无鉴权调用（商品目录这类公开接口）。
func (c *Client) CallNoAuth(ctx context.Context, method, path string, form map[string]any) (*Response, error) {
	return c.doRaw(ctx, method, path, form, "")
}

// CallText 带鉴权调用、原样返回响应体：老财务有几处客户端接口回的是 HTML 片段而不是 JSON
// （provision/custom/content?key=snapshot 里才有磁盘下拉）。响应体要是 JSON 且 status 是 401 / 405（令牌失效），
// 重登一次再发；HTTP 非 200 返回 error。
func (c *Client) CallText(ctx context.Context, method, path string, form map[string]any) ([]byte, error) {
	tok, err := c.token(ctx)
	if err != nil {
		return nil, err
	}
	data, err := c.send(ctx, method, path, form, tok)
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if sonic.Unmarshal(data, &raw) == nil && raw != nil {
		if st := ToInt(raw["status"]); st == 401 || st == 405 {
			if err := c.Login(ctx); err != nil {
				return nil, err
			}
			c.mu.Lock()
			tok = c.jwt
			c.mu.Unlock()
			return c.send(ctx, method, path, form, tok)
		}
	}
	return data, nil
}

func (c *Client) doRaw(ctx context.Context, method, path string, form map[string]any, bearer string) (*Response, error) {
	data, err := c.send(ctx, method, path, form, bearer)
	if err != nil {
		return nil, err
	}
	path = strings.TrimLeft(path, "/")
	var raw map[string]any
	if err := sonic.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil, fmt.Errorf("mfapi %s %s: 响应不是 JSON 对象: %s", method, path, truncate(data))
	}
	return &Response{
		HTTPStatus: http.StatusOK,
		Status:     int(ToInt(raw["status"])),
		Msg:        ToString(raw["msg"]),
		Raw:        raw,
		Body:       data,
	}, nil
}

// send 发一次请求，返回响应体（HTTP 非 200 返回 error）。
func (c *Client) send(ctx context.Context, method, path string, form map[string]any, bearer string) ([]byte, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}
	path = strings.TrimLeft(path, "/")
	values := EncodeForm(form)
	encoded := values.Encode()
	full := base + "/" + path
	var body io.Reader
	if method == http.MethodGet {
		if encoded != "" {
			if strings.Contains(full, "?") {
				full += "&" + encoded
			} else {
				full += "?" + encoded
			}
		}
	} else {
		body = strings.NewReader(encoded)
		c.waitReplayWindow(ctx, method+" "+path+" "+encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, full, body)
	if err != nil {
		return nil, err
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "smart-interop/1.0 (+mfapi)")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	hr, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("mfapi %s %s: %w", method, path, err)
	}
	defer hr.Body.Close()
	data, _ := httpx.ReadLimited(hr.Body, httpx.DefaultMaxRespBytes)
	if hr.StatusCode != http.StatusOK {
		// 魔方下游把非 200 一律当「网络异常」；我们把上游原话带出来便于排障
		return nil, fmt.Errorf("mfapi %s %s: http %d %s", method, path, hr.StatusCode, truncate(data))
	}
	return data, nil
}

// waitReplayWindow 同一请求体 3 秒内不重放（上游防重中间件会拒绝）。
func (c *Client) waitReplayWindow(ctx context.Context, key string) {
	sum := sha256.Sum256([]byte(key))
	k := hex.EncodeToString(sum[:16])
	c.mu.Lock()
	if c.sent == nil {
		c.sent = map[string]time.Time{}
	}
	now := time.Now()
	// 顺手清掉过期项，map 不会无限长
	for kk, t := range c.sent {
		if now.Sub(t) > replayWindow {
			delete(c.sent, kk)
		}
	}
	last, seen := c.sent[k]
	c.sent[k] = now
	c.mu.Unlock()
	if !seen {
		return
	}
	if wait := replayWindow + replayMargin - now.Sub(last); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
		}
		c.mu.Lock()
		c.sent[k] = time.Now()
		c.mu.Unlock()
	}
}

// EncodeForm 把嵌套的 map / slice 展开成 PHP http_build_query 的方括号写法：
//
//	{"config_options": {"cpu": 2}, "positions": [0]} → config_options[cpu]=2&positions[0]=0
//
// 键按字典序排列，同一请求体字节稳定（防重窗口按请求体判重）。
func EncodeForm(form map[string]any) url.Values {
	values := url.Values{}
	if len(form) == 0 {
		return values
	}
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch t := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(prefix+"["+k+"]", t[k])
			}
		case map[string]string:
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(prefix+"["+k+"]", t[k])
			}
		case []any:
			for i, it := range t {
				walk(prefix+"["+strconv.Itoa(i)+"]", it)
			}
		case []string:
			for i, it := range t {
				walk(prefix+"["+strconv.Itoa(i)+"]", it)
			}
		case nil:
			values.Set(prefix, "")
		default:
			values.Set(prefix, ToString(v))
		}
	}
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		walk(k, form[k])
	}
	return values
}

// Lookup 按路径取嵌套值；任一层不是对象即返回 nil。
func Lookup(m map[string]any, path ...string) any {
	var cur any = m
	for _, p := range path {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = obj[p]
		if !ok {
			return nil
		}
	}
	return cur
}

// ToString 任意标量转字符串；浮点整数不带小数点；bool 转 1/0（PHP 习惯）。
func ToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "1"
		}
		return "0"
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case float32:
		return ToString(float64(t))
	case int:
		return strconv.Itoa(t)
	case int32:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint, uint32, uint64:
		return fmt.Sprintf("%d", t)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// ToInt 任意标量转整数；数字字符串也认；失败返回 0。
func ToInt(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case float32:
		return int64(t)
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case int64:
		return t
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return 0
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return int64(f)
		}
	case bool:
		if t {
			return 1
		}
	}
	return 0
}

// ToFloat 任意标量转浮点；失败返回 0。
func ToFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	}
	return 0
}

func truncate(b []byte) string {
	const max = 300
	s := strings.TrimSpace(string(b))
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}
