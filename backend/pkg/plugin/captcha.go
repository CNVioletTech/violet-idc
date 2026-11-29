package plugin

import (
	"context"
	"errors"
)

// TypeCaptcha 人机验证（验证码）插件。
//
// 登录/注册/发送邮件短信验证码之前要先过一道人机验证。验证码本身不是业务，
// 谁来出题、怎么判题应当可换：自研的图形验证码开箱即用，极验 / Cloudflare
// Turnstile 这类专业平台按需接入。所以做成插件类型，后台在插件管理里启停与配置，
// 「登录注册设置」里再指定当前用哪一家。
const TypeCaptcha Type = "captcha"

// CaptchaMode 前端渲染方式。
type CaptchaMode string

const (
	// CaptchaModeChallenge 服务端出题（图片/算式/点选），前端展示题面并回传答案。
	// 自研验证码走这条：前端 GET 挑战 → 用户作答 → 随业务请求带 captcha_id + captcha_code。
	CaptchaModeChallenge CaptchaMode = "challenge"
	// CaptchaModeWidget 第三方小组件（极验/Turnstile）：前端加载厂商脚本，
	// 用户通过后得到一段 token，随业务请求带 captcha_token，服务端向厂商核验。
	CaptchaModeWidget CaptchaMode = "widget"
)

// CaptchaPlugin 人机验证插件接口。
type CaptchaPlugin interface {
	Plugin

	// ClientConfig 告诉前端怎么渲染：模式 + 公开参数（如极验的 captcha_id）。
	// 这里返回的东西会原样给到未登录的访客，绝不能放密钥。
	ClientConfig(ctx context.Context) CaptchaClientConfig

	// NewChallenge 出一道题（仅 CaptchaModeChallenge 需要实现）；
	// widget 类插件返回 ErrCaptchaNoChallenge。
	NewChallenge(ctx context.Context) (*CaptchaChallenge, error)

	// Verify 判题/核验。**必须一次性**：同一个 ID / token 第二次核验必须失败，
	// 否则验证码退化成一个可以无限复用的固定口令。
	Verify(ctx context.Context, in CaptchaInput) error
}

// CaptchaClientConfig 前端渲染所需的公开信息。
type CaptchaClientConfig struct {
	Provider string            `json:"provider"`         // 插件名
	Mode     CaptchaMode       `json:"mode"`             // challenge / widget
	Params   map[string]string `json:"params,omitempty"` // 公开参数（站点 key 等）
}

// CaptchaChallenge 一道题。
type CaptchaChallenge struct {
	ID string `json:"id"`
	// Kind 题型：text（看图输字符）/ math（算式）/ click（点选图形）。
	Kind string `json:"kind"`
	// Image 题面图片（data URI）。
	Image string `json:"image"`
	// Prompt 题干文案（点选题："请点击图中所有的 ★"；文本题可空）。
	Prompt string `json:"prompt,omitempty"`
	// Thumb 目标示例小图（点选题用，data URI，可空）。
	Thumb string `json:"thumb,omitempty"`
	// Width/Height 题面图片像素尺寸——点选题前端换算点击坐标时要用。
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// ExpiresIn 有效秒数。
	ExpiresIn int `json:"expires_in"`
}

// CaptchaInput 客户端提交的验证材料。
type CaptchaInput struct {
	// ID + Answer：challenge 模式。点选题的 Answer 形如 "x1,y1;x2,y2"（题面像素坐标）。
	ID     string
	Answer string
	// Token：widget 模式，厂商回传的一段凭据（极验是 JSON，Turnstile 是字符串）。
	Token string
	// ClientIP 提交方 IP（部分厂商核验接口可带）。
	ClientIP string
}

// ErrCaptchaNoChallenge widget 类插件不出题。
var ErrCaptchaNoChallenge = errors.New("captcha: 该验证方式不由服务端出题")

// ErrCaptchaFailed 核验未通过（统一给调用方翻成 code.CaptchaVerifyFailed）。
var ErrCaptchaFailed = errors.New("captcha: 验证失败")
