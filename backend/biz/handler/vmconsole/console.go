// Package vmconsole 控制台 WebSocket 代理端点：GET /api/v1/console/ws/:token。
//
// 不走 JWT：浏览器里的 noVNC 用一次性 token 连接（签发见 service_instance_service/console_proxy.go，
// 60s 有效、用一次即作废、随机 24 字节）。Origin 校验与站内 WebSocket 同一口径。
package vmconsole

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/ws"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	gws "github.com/gorilla/websocket"
	hws "github.com/hertz-contrib/websocket"
)

var upgrader = hws.HertzUpgrader{
	CheckOrigin:  ws.CheckOrigin,
	Subprotocols: []string{"binary"},
}

const (
	pumpIdle = 10 * time.Minute
	pingEach = 30 * time.Second
)

// WS 处理浏览器侧握手并双向转发。
func WS(ctx context.Context, c *app.RequestContext) {
	token := c.Param("token")
	// 先拨上游再升级：上游连不上时还能回一个正常的 HTTP 错误给页面看
	up, siID, ret := service_instance_service.ConsoleUpstream(ctx, token)
	if ret != code.Success {
		status := http.StatusBadGateway
		if ret == code.VMNotProvisioned {
			status = http.StatusForbidden
		}
		c.AbortWithStatus(status)
		return
	}
	err := upgrader.Upgrade(c, func(down *hws.Conn) {
		defer up.Close()
		defer down.Close()
		hlog.CtxInfof(ctx, "console proxy: session opened si=%d", siID)
		var once sync.Once
		done := make(chan struct{})
		closeAll := func() { once.Do(func() { close(done) }) }

		// 上游 → 浏览器
		go func() {
			defer closeAll()
			for {
				_ = up.SetReadDeadline(time.Now().Add(pumpIdle))
				mt, data, err := up.ReadMessage()
				if err != nil {
					return
				}
				_ = down.SetWriteDeadline(time.Now().Add(15 * time.Second))
				if err := down.WriteMessage(mt, data); err != nil {
					return
				}
			}
		}()
		// 浏览器 → 上游
		go func() {
			defer closeAll()
			for {
				_ = down.SetReadDeadline(time.Now().Add(pumpIdle))
				mt, data, err := down.ReadMessage()
				if err != nil {
					return
				}
				_ = up.SetWriteDeadline(time.Now().Add(15 * time.Second))
				if err := up.WriteMessage(mt, data); err != nil {
					return
				}
			}
		}()
		// 保活：部分 CDN/nginx 对静默连接 60s 就断
		ticker := time.NewTicker(pingEach)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				hlog.CtxInfof(ctx, "console proxy: session closed si=%d", siID)
				return
			case <-ticker.C:
				_ = down.WriteControl(hws.PingMessage, nil, time.Now().Add(5*time.Second))
				_ = up.WriteControl(gws.PingMessage, nil, time.Now().Add(5*time.Second))
			}
		}
	})
	if err != nil {
		up.Close()
		if err != io.EOF {
			hlog.CtxWarnf(ctx, "console proxy: upgrade failed si=%d: %v", siID, err)
		}
	}
}
