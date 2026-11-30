// Package captcha 人机验证插件：自研图形验证码（开箱即用）+ 极验 + Cloudflare Turnstile。
// 各插件在 init() 里 plugin.Register 自注册；被 blank import 触发即可。
package captcha

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/captcha"
	"Printf/backend_template/pkg/plugin"
)

// SmartName 自研验证码插件名。找不到任何已启用的验证码插件时兜底用它。
const SmartName = "smart_captcha"

// smartPlugin 自研图形验证码。
//
// 题型/位数/尺寸/干扰全部由后台配置；答案存共享缓存（有 redis 就跨实例可用），
// 没有缓存时退回进程内存。
type smartPlugin struct{}

func (smartPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        SmartName,
		Type:        plugin.TypeCaptcha,
		Title:       "紫薇 IDC 图形验证码",
		Version:     "1.0.0",
		Description: "内置图形验证码：数字 / 字母 / 中文 / 算术题 / 点选相同图形，无需第三方账号",
		ConfigSchema: []plugin.ConfigField{
			{Key: "kind", Label: "题型", Type: plugin.FieldSelect, Default: string(captcha.KindAlnum), Options: []plugin.Option{
				{Label: "纯数字", Value: string(captcha.KindDigit)},
				{Label: "纯字母", Value: string(captcha.KindAlpha)},
				{Label: "数字 + 字母", Value: string(captcha.KindAlnum)},
				{Label: "中文汉字", Value: string(captcha.KindChinese)},
				{Label: "算术题", Value: string(captcha.KindMath)},
				{Label: "点选相同图形", Value: string(captcha.KindClick)},
				{Label: "随机混合", Value: string(captcha.KindMixed)},
			}},
			{Key: "length", Label: "字符位数", Type: plugin.FieldNumber, Default: "4", Help: "文本类题型的字符数，4-8 位；算术题与点选题不适用"},
			{Key: "width", Label: "图片宽度(px)", Type: plugin.FieldNumber, Default: "240", Help: "120-600；点选题建议 320 以上"},
			{Key: "height", Label: "图片高度(px)", Type: plugin.FieldNumber, Default: "80", Help: "40-300；点选题建议 160 以上"},
			{Key: "noise", Label: "干扰点数量", Type: plugin.FieldNumber, Default: "0", Help: "0-200"},
			{Key: "show_line", Label: "显示干扰线", Type: plugin.FieldSwitch, Default: "false"},
			{Key: "case_sensitive", Label: "字母区分大小写", Type: plugin.FieldSwitch, Default: "false"},
			{Key: "ttl_seconds", Label: "有效期(秒)", Type: plugin.FieldNumber, Default: "300", Help: "30-1800"},
		},
	}
}

func (smartPlugin) cfg() map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config(SmartName)
}

func atoi(s string, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return def
	}
	return n
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// engine 按当前配置组一个引擎；引擎本身无状态，答案存储是共享的。
func (p smartPlugin) engine() *captcha.Engine {
	c := p.cfg()
	opts := captcha.Options{
		Kind:          captcha.Kind(strings.TrimSpace(c["kind"])),
		Length:        atoi(c["length"], 4),
		Width:         atoi(c["width"], 240),
		Height:        atoi(c["height"], 80),
		Noise:         atoi(c["noise"], 0),
		ShowLine:      isTrue(c["show_line"]),
		CaseSensitive: isTrue(c["case_sensitive"]),
		TTL:           time.Duration(atoi(c["ttl_seconds"], 300)) * time.Second,
	}
	var store captcha.Store
	if globals.CacheClient != nil {
		store = cacheStore{c: globals.CacheClient}
	}
	return captcha.New(opts, store)
}

func (smartPlugin) ClientConfig(context.Context) plugin.CaptchaClientConfig {
	return plugin.CaptchaClientConfig{Provider: SmartName, Mode: plugin.CaptchaModeChallenge}
}

func (p smartPlugin) NewChallenge(ctx context.Context) (*plugin.CaptchaChallenge, error) {
	ch, err := p.engine().Generate(ctx)
	if err != nil {
		return nil, err
	}
	return &plugin.CaptchaChallenge{
		ID: ch.ID, Kind: ch.Kind, Image: ch.Image, Prompt: ch.Prompt, Thumb: ch.Thumb,
		Width: ch.Width, Height: ch.Height, ExpiresIn: ch.ExpiresIn,
	}, nil
}

func (p smartPlugin) Verify(ctx context.Context, in plugin.CaptchaInput) error {
	if !p.engine().Verify(ctx, in.ID, in.Answer) {
		return plugin.ErrCaptchaFailed
	}
	return nil
}

// cacheStore 把平台缓存适配成验证码答案存储。
type cacheStore struct{ c cache.Cache }

const cachePrefix = "captcha:ans:"

func (s cacheStore) Set(ctx context.Context, id, answer string, ttl time.Duration) error {
	return s.c.Set(ctx, cachePrefix+id, answer, ttl)
}

func (s cacheStore) Take(ctx context.Context, id string) (string, bool) {
	key := cachePrefix + id
	v, err := s.c.Get(ctx, key)
	if err != nil || v == "" {
		return "", false
	}
	_ = s.c.Del(ctx, key)
	return v, true
}

func init() { plugin.Register(smartPlugin{}) }
