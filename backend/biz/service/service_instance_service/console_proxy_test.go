package service_instance_service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	gws "github.com/gorilla/websocket"
)

// TestConsoleTicketRoundTrip 签票 → 一次性消费 → 拨上游（带认证头 + 子协议）→ 帧回环。
func TestConsoleTicketRoundTrip(t *testing.T) {
	prev := globals.CacheClient
	globals.CacheClient = cache.NewMemory("test", time.Minute)
	t.Cleanup(func() { globals.CacheClient = prev })

	var gotAuth, gotProto string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotProto = r.Header.Get("Sec-WebSocket-Protocol")
		if r.URL.Query().Get("vncticket") != "T1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		upg := gws.Upgrader{Subprotocols: []string{"binary"}, CheckOrigin: func(*http.Request) bool { return true }}
		c, err := upg.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			mt, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			_ = c.WriteMessage(mt, append([]byte("echo:"), data...))
		}
	}))
	defer up.Close()

	si := &entity.ServiceInstance{Id: 42, Name: "vm-42-ORDER20260831"}
	target := &plugin.ConsoleTarget{
		URL:          "ws" + strings.TrimPrefix(up.URL, "http") + "/vncwebsocket?port=5901&vncticket=T1",
		Header:       http.Header{"Authorization": {"PVEAPIToken=a!b=c"}},
		Subprotocols: []string{"binary"},
		Password:     "T1",
		Title:        "VM 105",
	}
	page, err := issueConsoleTicket(context.Background(), si, target)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if !strings.HasPrefix(page, ConsolePagePath+"?") {
		t.Fatalf("page url = %q", page)
	}
	q, _ := url.ParseQuery(strings.TrimPrefix(page, ConsolePagePath+"?"))
	token := q.Get("token")
	if len(token) != 48 || q.Get("password") != "T1" || q.Get("name") != "VM 105" {
		t.Fatalf("query = %v", q)
	}

	conn, siID, ret := ConsoleUpstream(context.Background(), token)
	if ret != code.Success {
		t.Fatalf("ConsoleUpstream ret=%d", ret)
	}
	defer conn.Close()
	if siID != 42 {
		t.Fatalf("siID = %d", siID)
	}
	if gotAuth != "PVEAPIToken=a!b=c" || gotProto != "binary" {
		t.Fatalf("上游没收到认证头/子协议: auth=%q proto=%q", gotAuth, gotProto)
	}
	if err := conn.WriteMessage(gws.BinaryMessage, []byte("RFB")); err != nil {
		t.Fatalf("write: %v", err)
	}
	mt, data, err := conn.ReadMessage()
	if err != nil || mt != gws.BinaryMessage || string(data) != "echo:RFB" {
		t.Fatalf("read: mt=%d data=%q err=%v", mt, data, err)
	}

	// 一次性：同一 token 第二次拒绝
	if _, _, ret := ConsoleUpstream(context.Background(), token); ret == code.Success {
		t.Fatal("票据应一次性")
	}
	// 非法 token 形态直接拒绝
	if _, _, ret := ConsoleUpstream(context.Background(), "../etc/passwd"); ret == code.Success {
		t.Fatal("非法 token 应拒绝")
	}
}
