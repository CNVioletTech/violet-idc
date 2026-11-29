// Package captcha 自研图形验证码引擎。
//
// 题型：纯数字 / 纯字母 / 数字+字母 / 中文 / 算术题 / 点选图形（找出所有相同的图形）。
// 题面参数（题型、位数、尺寸、干扰）由后台在插件配置里调，见 plugins/captcha/smart.go。
//
// 答案落 Store：默认内存，多实例部署时由插件换成共享缓存（redis）。
// 核验一律一次性——Take 即删——同一个 ID 不可能被验证两次。
package captcha

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mojocn/base64Captcha"
)

// Kind 题型。
type Kind string

const (
	KindDigit   Kind = "digit"   // 纯数字
	KindAlpha   Kind = "alpha"   // 纯字母
	KindAlnum   Kind = "alnum"   // 数字 + 字母
	KindChinese Kind = "chinese" // 中文
	KindMath    Kind = "math"    // 算术题
	KindClick   Kind = "click"   // 点选相同图形
	KindMixed   Kind = "mixed"   // 每次随机一种
)

// AllKinds 可配置的具体题型（不含 mixed）。
var AllKinds = []Kind{KindDigit, KindAlpha, KindAlnum, KindChinese, KindMath, KindClick}

// Options 出题参数。零值字段取默认。
type Options struct {
	Kind          Kind
	Length        int  // 字符位数（文本类题型），4-8
	Width, Height int  // 题面尺寸
	Noise         int  // 干扰点数量
	ShowLine      bool // 干扰线
	CaseSensitive bool // 字母区分大小写（默认不区分）
	TTL           time.Duration
}

const (
	defaultLength = 4
	defaultWidth  = 240
	defaultHeight = 80
	defaultTTL    = 5 * time.Minute
	minTTL        = 30 * time.Second
	maxTTL        = 30 * time.Minute
)

func (o Options) normalized() Options {
	if o.Kind == "" {
		o.Kind = KindAlnum
	}
	if o.Length < 4 || o.Length > 8 {
		o.Length = defaultLength
	}
	if o.Width < 120 || o.Width > 600 {
		o.Width = defaultWidth
	}
	if o.Height < 40 || o.Height > 300 {
		o.Height = defaultHeight
	}
	if o.Noise < 0 || o.Noise > 200 {
		o.Noise = 0
	}
	if o.TTL < minTTL || o.TTL > maxTTL {
		o.TTL = defaultTTL
	}
	return o
}

// Challenge 一道题（字段含义见 plugin.CaptchaChallenge）。
type Challenge struct {
	ID        string
	Kind      string
	Image     string
	Prompt    string
	Thumb     string
	Width     int
	Height    int
	ExpiresIn int
}

// Engine 验证码引擎。
type Engine struct {
	opts  Options
	store Store
}

// New 创建引擎；store 为 nil 时用进程内内存存储。
func New(opts Options, store Store) *Engine {
	if store == nil {
		store = defaultMemoryStore
	}
	return &Engine{opts: opts.normalized(), store: store}
}

// Options 当前生效的参数（已归一化）。
func (e *Engine) Options() Options { return e.opts }

// Generate 出一道题并把答案存入 Store。
func (e *Engine) Generate(ctx context.Context) (*Challenge, error) {
	kind := e.opts.Kind
	if kind == KindMixed {
		kind = AllKinds[randInt(len(AllKinds))]
	}
	id, err := newID()
	if err != nil {
		return nil, err
	}
	ch := &Challenge{ID: id, Width: e.opts.Width, Height: e.opts.Height, ExpiresIn: int(e.opts.TTL.Seconds())}
	var answer string
	switch kind {
	case KindClick:
		img, thumb, prompt, ans, err := drawClick(e.opts.Width, e.opts.Height, e.opts.Noise)
		if err != nil {
			return nil, err
		}
		ch.Kind, ch.Image, ch.Thumb, ch.Prompt = "click", img, thumb, prompt
		answer = "click|" + ans
	case KindMath:
		d := base64Captcha.NewDriverMath(e.opts.Height, e.opts.Width, e.opts.Noise, lineOpt(e.opts.ShowLine), nil, nil, nil)
		_, q, a := d.GenerateIdQuestionAnswer()
		item, err := d.DrawCaptcha(q)
		if err != nil {
			return nil, err
		}
		ch.Kind, ch.Image, ch.Prompt = "math", item.EncodeB64string(), "请计算图中算式的结果"
		answer = "math|" + a
	default:
		var driver base64Captcha.Driver
		switch kind {
		case KindDigit:
			driver = base64Captcha.NewDriverDigit(e.opts.Height, e.opts.Width, e.opts.Length, 0.7, e.opts.Noise+40)
		case KindAlpha:
			driver = base64Captcha.NewDriverString(e.opts.Height, e.opts.Width, e.opts.Noise, lineOpt(e.opts.ShowLine),
				e.opts.Length, base64Captcha.TxtAlphabet, nil, nil, nil)
		case KindChinese:
			driver = base64Captcha.NewDriverChinese(e.opts.Height, e.opts.Width, e.opts.Noise, lineOpt(e.opts.ShowLine),
				e.opts.Length, base64Captcha.TxtChineseCharaters, nil, nil, []string{"wqy-microhei.ttc"})
		default: // alnum
			driver = base64Captcha.NewDriverString(e.opts.Height, e.opts.Width, e.opts.Noise, lineOpt(e.opts.ShowLine),
				e.opts.Length, base64Captcha.TxtNumbers+base64Captcha.TxtAlphabet, nil, nil, nil)
		}
		_, content, a := driver.GenerateIdQuestionAnswer()
		item, err := driver.DrawCaptcha(content)
		if err != nil {
			return nil, err
		}
		ch.Kind, ch.Image = "text", item.EncodeB64string()
		if kind == KindChinese {
			ch.Prompt = "请输入图中的汉字"
		} else {
			ch.Prompt = "请输入图中的字符"
		}
		answer = "text|" + a
	}
	if err := e.store.Set(ctx, id, answer, e.opts.TTL); err != nil {
		return nil, err
	}
	return ch, nil
}

// Verify 判题（一次性：无论对错，题目都会被消耗掉）。
func (e *Engine) Verify(ctx context.Context, id, answer string) bool {
	id = strings.TrimSpace(id)
	answer = strings.TrimSpace(answer)
	if id == "" || answer == "" || len(answer) > 512 {
		return false
	}
	stored, ok := e.store.Take(ctx, id)
	if !ok {
		return false
	}
	kind, want, _ := strings.Cut(stored, "|")
	switch kind {
	case "click":
		return verifyClick(want, answer)
	case "math":
		return strings.TrimSpace(want) == answer
	default:
		if e.opts.CaseSensitive {
			return want == answer
		}
		return strings.EqualFold(want, answer)
	}
}

func lineOpt(show bool) int {
	if show {
		return base64Captcha.OptionShowHollowLine | base64Captcha.OptionShowSlimeLine
	}
	return 0
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("captcha: rand: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// ErrStore 存储不可用。
var ErrStore = errors.New("captcha: store unavailable")

/* ---------------- 兼容旧调用（GET /api/v1/captcha） ---------------- */

var defaultEngine = New(Options{}, nil)

// GenerateResult 旧接口的返回结构。
type GenerateResult struct {
	ID    string `json:"id"`
	Image string `json:"image"`
}

// Generate 用默认参数出一道题（旧接口）。
func Generate() (*GenerateResult, error) {
	ch, err := defaultEngine.Generate(context.Background())
	if err != nil {
		return nil, err
	}
	return &GenerateResult{ID: ch.ID, Image: ch.Image}, nil
}

// Verify 旧接口判题。
func Verify(id, answer string) bool {
	return defaultEngine.Verify(context.Background(), id, answer)
}
