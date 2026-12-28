package service_instance_service

// 渠道错误透传：服务层拿到渠道/上游的错误时只返回业务码，原话（魔方云的
// 「重装中不能执行该操作」、PVE 的 "VM is locked"）只进日志——操作者看到的永远是
// 「操作执行失败」。这里用 ctx 挂一个可写的槽：中间件放槽，服务层把渠道原话写进去，
// handler 回错时带上。不改任何函数签名。

import (
	"context"
	"regexp"
	"strings"
	"sync"
)

type channelErrKey struct{}

// ChannelErr 一次请求内最后一条渠道错误。
type ChannelErr struct {
	mu   sync.Mutex
	text string
}

// Text 渠道错误原话（可能为空）。
func (e *ChannelErr) Text() string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.text
}

// WithChannelErr 在 ctx 上挂一个错误槽，返回新 ctx 与槽。
func WithChannelErr(ctx context.Context) (context.Context, *ChannelErr) {
	h := &ChannelErr{}
	return context.WithValue(ctx, channelErrKey{}, h), h
}

// noteChannelErr 记录渠道错误原话（ctx 没挂槽时忽略）。
func noteChannelErr(ctx context.Context, err error) {
	if err == nil {
		return
	}
	h, _ := ctx.Value(channelErrKey{}).(*ChannelErr)
	if h == nil {
		return
	}
	msg := strings.TrimSpace(err.Error())
	// 去掉插件前缀里重复的 "mofang xxx failed: http 400 " 之类，保留 JSON 里的 error 字段更可读
	if i := strings.Index(msg, `{"error":"`); i >= 0 {
		rest := msg[i+len(`{"error":"`):]
		if j := strings.Index(rest, `"`); j > 0 {
			msg = rest[:j]
		}
	}
	h.mu.Lock()
	h.text = msg
	h.mu.Unlock()
}

var (
	urlRe  = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"'<>]+`)
	hostRe = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}(?::\d+)?\b`)
	ipRe   = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
	verbRe = regexp.MustCompile(`\b(Get|Post|Put|Delete|Patch) "[^"]*": `)
	// 插件报错的开头：渠道名（可能还带动作、接口路径）+ 冒号，如「mofang provision: 」「upstream POST /x: 」
	chanRe = regexp.MustCompile(`^(?:upstream|zjmf|mofang_finance|mofang|proxmox|pvecloud|pve)\b[^:：]{0,120}[:：]\s*`)
)

// TextFor 按调用方身份返回渠道原话：管理员看全文；终端用户看不到内部地址与 IP
// （渠道接入点多在内网，把它暴露给客户没有意义还多一个信息面）。
func (e *ChannelErr) TextFor(ctx context.Context) string {
	t := e.Text()
	if t == "" || IsAdminOps(ctx) {
		return t
	}
	return scrubChannelText(t)
}

// scrubChannelText 去掉渠道原话里的渠道名、请求动词、地址、域名和 IP（给终端用户看的版本）。
func scrubChannelText(t string) string {
	t = strings.ReplaceAll(t, `\/`, "/") // JSON 里转义过的网址
	t = chanRe.ReplaceAllString(t, "")
	t = verbRe.ReplaceAllString(t, "")
	t = urlRe.ReplaceAllString(t, "[渠道地址]")
	t = hostRe.ReplaceAllString(t, "[渠道地址]")
	t = ipRe.ReplaceAllString(t, "[内网地址]")
	return t
}

// NoteChannelErrForTest 测试用：往 ctx 槽里写一条渠道原话。
func NoteChannelErrForTest(ctx context.Context, text string) {
	noteChannelErr(ctx, errorsNew(text))
}

type strErr string

func (e strErr) Error() string { return string(e) }

func errorsNew(s string) error { return strErr(s) }
