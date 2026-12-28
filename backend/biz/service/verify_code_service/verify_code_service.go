// Package verify_code_service 邮件 / 短信验证码：发送限频、存储、核验。
//
// 存储在平台缓存（有 redis 就跨实例），键按 场景+渠道+目标 隔离——
// 注册场景发的码不能拿去登录。核验成功即销毁；错 5 次也销毁，逼着重新发。
// 实际投递走 notify_service.Dispatch，模板在后台「邮件模板 / 短信模板」里的
// 「验证码」事件下维护。
package verify_code_service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/contact"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Channel 投递渠道（与通知插件名一致）。
type Channel string

const (
	ChannelEmail Channel = "email"
	ChannelSMS   Channel = "sms"
)

// Scene 用途。不同用途的码互不通用。
type Scene string

const (
	SceneLogin    Scene = "login"
	SceneRegister Scene = "register"
	SceneBind     Scene = "bind"
	SceneReset    Scene = "reset"
	// SceneSetPassword 无密码账号（验证码 / 第三方注册）在个人中心设置登录密码。
	// 只由已登录接口使用，ParseScene 不认它：公开发码接口不该能发这个场景的码。
	SceneSetPassword Scene = "set_password"
	// SceneContact 客户在资料里改联系邮箱 / 手机。同样只由已登录接口使用，ParseScene 不认它；
	// 和 SceneBind 分开：绑定登录方式的码不能拿来改联系方式，反过来也不行。
	SceneContact Scene = "contact"
)

// EventVerifyCode 通知事件键（notify_service 目录里登记，后台可配模板）。
const EventVerifyCode = "account.verify_code"

// SceneLabel 用途的中文（进模板变量 {purpose}）。
func SceneLabel(s Scene) string {
	switch s {
	case SceneLogin:
		return "登录"
	case SceneRegister:
		return "注册"
	case SceneBind:
		return "绑定"
	case SceneReset:
		return "重置密码"
	case SceneSetPassword:
		return "设置密码"
	case SceneContact:
		return "联系方式"
	}
	return "验证"
}

// ParseChannel 解析渠道参数；也接受 "phone" 当作短信。
func ParseChannel(s string) (Channel, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "email", "mail":
		return ChannelEmail, true
	case "sms", "phone", "mobile":
		return ChannelSMS, true
	}
	return "", false
}

// ParseScene 解析用途参数。
func ParseScene(s string) (Scene, bool) {
	switch Scene(strings.ToLower(strings.TrimSpace(s))) {
	case SceneLogin, SceneRegister, SceneBind, SceneReset:
		return Scene(strings.ToLower(strings.TrimSpace(s))), true
	}
	return "", false
}

// NormalizeTarget 校验并归一化收件目标：邮箱转小写；手机号去空格/横线。
// 第二个返回值为对应的错误码（0 表示合法）。
func NormalizeTarget(ch Channel, target string) (string, int) {
	switch ch {
	case ChannelEmail:
		if v, ok := contact.NormalizeEmail(target); ok {
			return v, 0
		}
		return "", code.InvalidEmailFormat
	case ChannelSMS:
		if v, ok := contact.NormalizePhone(target); ok {
			return v, 0
		}
		return "", code.InvalidPhoneFormat
	}
	return "", code.InvalidRequest
}

// ChannelAvailable 该渠道的通知插件是否已启用。
func ChannelAvailable(ch Channel) bool {
	if globals.PluginManager == nil {
		return false
	}
	p, ok := plugin.Get(string(ch))
	if !ok || p.Manifest().Type != plugin.TypeNotification {
		return false
	}
	return globals.PluginManager.IsEnabled(string(ch))
}

// 缓存键
func codeKey(scene Scene, ch Channel, target string) string {
	return fmt.Sprintf("vcode:%s:%s:%s", scene, ch, target)
}
func intervalKey(ch Channel, target string) string { return fmt.Sprintf("vcode:iv:%s:%s", ch, target) }
func dailyKey(ch Channel, target string) string {
	return fmt.Sprintf("vcode:day:%s:%s:%s", ch, target, time.Now().Format("20060102"))
}
func tryKey(scene Scene, ch Channel, target string) string {
	return fmt.Sprintf("vcode:try:%s:%s:%s", scene, ch, target)
}
func ipKey(ip string) string {
	return fmt.Sprintf("vcode:ip:%s:%s", ip, time.Now().Format("2006010215"))
}

// 同一 IP 每小时最多发多少条（所有渠道合计）。验证码之外的第二道闸。
const ipHourlyLimit = 30

// maxTries 每个码最多试错次数。
const maxTries = 5

type stored struct {
	Code string `json:"c"`
	Exp  int64  `json:"e"` // unix 秒
}

func store() cache.Cache { return globals.CacheClient }

// SendRequest 发送入参。
type SendRequest struct {
	Channel  Channel
	Target   string // 已 NormalizeTarget
	Scene    Scene
	ClientIP string
	// RecipientName 收件人称呼，进模板变量 {tenant_name}。已知是哪个账号时
	// （登录 / 找回密码 / 绑定 / 设置密码）传昵称或用户名；注册与自动注册时还没有账号，留空用「用户」。
	RecipientName string
	// Vars 附加模板变量（可空）。
	Vars map[string]string
}

// recipientNameMax 称呼的最大字数。阿里云通知类模板单个变量有长度上限，
// 一个很长的昵称会让整条验证码短信被拒，截短比发不出去强。
const recipientNameMax = 20

// recipientName 模板里的称呼：空 → 「用户」；过长截断。
func recipientName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		// 发码时对方多半还不是租户，模板壳里的称呼给个通用词，别空着
		return "用户"
	}
	if r := []rune(name); len(r) > recipientNameMax {
		return string(r[:recipientNameMax])
	}
	return name
}

// Send 生成并投递验证码。返回业务码（code.VerifyCodeSent 为成功）。
func Send(ctx context.Context, req SendRequest) int {
	cs := store()
	if cs == nil {
		hlog.CtxErrorf(ctx, "verify_code: cache unavailable")
		return code.VerifyCodeSendFailed
	}
	if !ChannelAvailable(req.Channel) {
		return code.VerifyCodeChannelUnavailable
	}
	s := authsetting.Load(ctx)

	// 限频三道：同目标间隔、同目标日上限、同 IP 小时上限。
	// 间隔用 SetNX 抢占，抢不到就是太频繁；抢到了但后面发送失败要把它删掉，
	// 否则用户得白等一个间隔才能重试一次本来就没发出去的码。
	ok, err := cs.SetNX(ctx, intervalKey(req.Channel, req.Target), "1", s.CodeInterval)
	if err != nil {
		hlog.CtxErrorf(ctx, "verify_code: setnx: %v", err)
		return code.VerifyCodeSendFailed
	}
	if !ok {
		return code.VerifyCodeTooFrequent
	}
	releaseInterval := func() { _ = cs.Del(ctx, intervalKey(req.Channel, req.Target)) }

	if n, err := cs.Incr(ctx, dailyKey(req.Channel, req.Target)); err == nil {
		if n == 1 {
			_ = cs.Expire(ctx, dailyKey(req.Channel, req.Target), 24*time.Hour)
		}
		if n > int64(s.CodeDailyLimit) {
			releaseInterval()
			return code.VerifyCodeDailyLimit
		}
	}
	if req.ClientIP != "" {
		if n, err := cs.Incr(ctx, ipKey(req.ClientIP)); err == nil {
			if n == 1 {
				_ = cs.Expire(ctx, ipKey(req.ClientIP), time.Hour)
			}
			if n > ipHourlyLimit {
				releaseInterval()
				return code.VerifyCodeTooFrequent
			}
		}
	}

	codeStr, err := randomDigits(s.CodeLength)
	if err != nil {
		releaseInterval()
		return code.VerifyCodeSendFailed
	}
	exp := time.Now().Add(s.CodeTTL)
	raw, _ := sonic.Marshal(stored{Code: codeStr, Exp: exp.Unix()})
	_ = cs.Del(ctx, tryKey(req.Scene, req.Channel, req.Target))
	if err := cs.Set(ctx, codeKey(req.Scene, req.Channel, req.Target), string(raw), s.CodeTTL); err != nil {
		releaseInterval()
		return code.VerifyCodeSendFailed
	}

	ttlMin := strconv.Itoa(int(s.CodeTTL.Minutes()))
	purpose := SceneLabel(req.Scene)
	vars := map[string]string{
		"code": codeStr, "ttl_minutes": ttlMin, "purpose": purpose,
		"tenant_name": recipientName(req.RecipientName),
	}
	for k, v := range req.Vars {
		vars[k] = v
	}
	n := &notify_service.Notice{
		Event:     EventVerifyCode,
		Subject:   fmt.Sprintf("【%s】验证码：%s", purpose, codeStr),
		Content:   fmt.Sprintf("您的%s验证码为 %s，%s 分钟内有效。如非本人操作，请忽略本消息。", purpose, codeStr, ttlMin),
		Vars:      vars,
		Channels:  []string{string(req.Channel)},
		SkipNoRcp: true,
	}
	if req.Channel == ChannelEmail {
		n.ToEmail = req.Target
	} else {
		n.ToPhone = req.Target
	}
	if !notify_service.Dispatch(ctx, n) {
		_ = cs.Del(ctx, codeKey(req.Scene, req.Channel, req.Target))
		releaseInterval()
		return code.VerifyCodeSendFailed
	}
	return code.VerifyCodeSent
}

// Verify 核验。成功即销毁；错误累计到 maxTries 也销毁。
func Verify(ctx context.Context, scene Scene, ch Channel, target, input string) bool {
	cs := store()
	input = strings.TrimSpace(input)
	if cs == nil || input == "" || len(input) > 16 {
		return false
	}
	key := codeKey(scene, ch, target)
	raw, err := cs.Get(ctx, key)
	if err != nil || raw == "" {
		return false
	}
	var st stored
	if sonic.Unmarshal([]byte(raw), &st) != nil {
		_ = cs.Del(ctx, key)
		return false
	}
	remaining := time.Until(time.Unix(st.Exp, 0))
	if remaining <= 0 {
		_ = cs.Del(ctx, key, tryKey(scene, ch, target))
		return false
	}
	// 尝试次数用独立键 Incr 原子累加，而不是读出 stored 改 Tries 再写回：
	// 后者是 read-modify-write，并发打满同一个验证码时所有请求读到的都是同一个
	// 计数，5 次上限形同虚设——6 位数字码在有效期内就能被并发穷举掉。
	// 计数先加后比：不管这一次对不对都占一次名额，超限即作废验证码。
	tk := tryKey(scene, ch, target)
	n, err := cs.Incr(ctx, tk)
	if err != nil {
		hlog.CtxErrorf(ctx, "verify_code: incr tries: %v", err)
		return false
	}
	if n == 1 {
		_ = cs.Expire(ctx, tk, remaining)
	}
	if n > maxTries {
		_ = cs.Del(ctx, key, tk)
		return false
	}
	if subtle.ConstantTimeCompare([]byte(st.Code), []byte(input)) == 1 {
		_ = cs.Del(ctx, key, tk)
		return true
	}
	if n >= maxTries {
		_ = cs.Del(ctx, key, tk)
	}
	return false
}

func randomDigits(n int) (string, error) {
	if n < 4 || n > 8 {
		n = 6
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i := range b {
		out[i] = '0' + b[i]%10
	}
	return string(out), nil
}
