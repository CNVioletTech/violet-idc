package middleware

import (
	"context"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ApiCallLog 记录开放 API 的每次调用。
//
// 此前只在 api_keys 上更新一个 last_used_at。下游说「我调了但没生效」时，
// 那个字段什么都证明不了；平台侧也看不到谁在调、调多少。
//
// 写入走缓冲 + 批量落库：调用日志是排查用的辅料，不能因为它多一次同步
// 数据库往返、更不能因为它写失败就让下游的下单请求失败。
// 缓冲满了直接丢并计数——丢日志远比阻塞请求可接受。
func ApiCallLog() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		c.Next(ctx)

		keyID, _ := c.Get(CtxKeyApiKeyID)
		id, _ := keyID.(int64)
		if id == 0 {
			return // 鉴权没过，不是一次有效调用
		}
		code, _ := c.Get(CtxKeyApiKeyCode)
		keyCode, _ := code.(string)
		tid, _ := c.Get("tenant_id")
		tenantID, _ := tid.(int64)

		enqueueCallLog(callLogEntry{
			apiKeyID:   id,
			keyCode:    keyCode,
			tenantID:   tenantID,
			method:     string(c.Method()),
			path:       string(c.Path()),
			statusCode: int32(c.Response.StatusCode()),
			bizCode:    parseBizCode(c.Response.Body()),
			durationMs: int32(time.Since(start).Milliseconds()),
			clientIP:   c.ClientIP(),
		})
	}
}

// parseBizCode 从响应体里取业务码，**成功一律记 0**。
// 业务错误一律 HTTP 200 + body.code，只记 HTTP 状态码等于看不出成败。
//
// 调用日志的约定是「业务码 0 = 成功」：后台日志中心的成功 / 失败筛选、前端的红绿标记
// 都按这个判断。成败以 body.success 为准（utils.BodyOutcome），各模块自己的成功码
// （服务实例 60500 等）原先原样落库，成功的调用在日志里全成了失败。
//
// 兼容魔方接口（zjmfcompat）的 {status, msg}：没有 code / success、status 不是 200 的，
// 记 status 作业务码——它的业务失败也是 HTTP 200，不记就全成了成功。
func parseBizCode(body []byte) int32 {
	if len(body) == 0 || len(body) > 1<<20 {
		return 0
	}
	o := utils.BodyOutcome(body)
	if !o.Parsed {
		return 0
	}
	if o.Code == 0 {
		var z struct {
			Code    any   `json:"code"`
			Success *bool `json:"success"`
			Status  int32 `json:"status"`
		}
		if sonic.Unmarshal(body, &z) == nil && z.Code == nil && z.Success == nil && z.Status != 0 && z.Status != 200 {
			return z.Status
		}
	}
	switch {
	case o.OK:
		return 0
	case o.Code == 0:
		return -1 // success:false 却没有业务码：记 -1，不能落成 0 被当成成功
	default:
		return int32(o.Code)
	}
}

type callLogEntry struct {
	apiKeyID   int64
	keyCode    string
	tenantID   int64
	method     string
	path       string
	statusCode int32
	bizCode    int32
	durationMs int32
	clientIP   string
}

const callLogBuffer = 2048

var (
	callLogCh     chan callLogEntry
	callLogOnce   sync.Once
	callLogDropMu sync.Mutex
	callLogDrops  int64
)

func enqueueCallLog(e callLogEntry) {
	callLogOnce.Do(startCallLogWriter)
	select {
	case callLogCh <- e:
	default:
		// 缓冲满：丢弃并计数。日志是辅料，不能反过来拖垮主链路。
		callLogDropMu.Lock()
		callLogDrops++
		n := callLogDrops
		callLogDropMu.Unlock()
		if n%1000 == 1 {
			hlog.Warnf("[OPENAPI] 调用日志缓冲已满，累计丢弃 %d 条", n)
		}
	}
}

// startCallLogWriter 起一个后台写入协程：攒批或到点就落库。
func startCallLogWriter() {
	callLogCh = make(chan callLogEntry, callLogBuffer)
	go func() {
		batch := make([]callLogEntry, 0, 128)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case e := <-callLogCh:
				batch = append(batch, e)
				if len(batch) >= 128 {
					flushCallLogs(batch)
					batch = batch[:0]
				}
			case <-ticker.C:
				if len(batch) > 0 {
					flushCallLogs(batch)
					batch = batch[:0]
				}
			}
		}
	}()
}

func flushCallLogs(batch []callLogEntry) {
	if globals.DB == nil || globals.DB.Pool == nil || len(batch) == 0 {
		return
	}
	var sb strings.Builder
	sb.WriteString(`INSERT INTO api_call_logs
		(api_key_id, key_code, tenant_id, method, path, status_code, biz_code, duration_ms, client_ip, created_at) VALUES `)
	args := make([]any, 0, len(batch)*9)
	for i, e := range batch {
		if i > 0 {
			sb.WriteString(",")
		}
		n := i * 9
		sb.WriteString("($")
		for j := 1; j <= 9; j++ {
			if j > 1 {
				sb.WriteString(",$")
			}
			sb.WriteString(itoa(n + j))
		}
		sb.WriteString(",NOW())")
		args = append(args, e.apiKeyID, e.keyCode, e.tenantID, e.method, e.path,
			e.statusCode, e.bizCode, e.durationMs, e.clientIP)
	}
	if _, err := globals.DB.Pool.Exec(context.Background(), sb.String(), args...); err != nil {
		hlog.Warnf("[OPENAPI] 调用日志落库失败（丢弃 %d 条）: %v", len(batch), err)
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	buf := [8]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
