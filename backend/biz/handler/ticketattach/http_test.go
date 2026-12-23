package ticketattach

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/storage"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	"github.com/hertz-contrib/jwt"
)

var png = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R'}, bytes.Repeat([]byte{7}, 40)...)

// 用请求头冒充登录态（只在测试里）：X-T-User / X-T-Tenant / X-T-Admin / X-T-Role。
func fakeAuth() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		if v := string(c.GetHeader("X-T-User")); v != "" {
			uid, _ := strconv.ParseInt(v, 10, 64)
			tid, _ := strconv.ParseInt(string(c.GetHeader("X-T-Tenant")), 10, 64)
			c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(uid)})
			c.Set("tenant_id", tid)
			c.Set("tenant_role", "owner")
		}
		if v := string(c.GetHeader("X-T-Admin")); v != "" {
			aid, _ := strconv.ParseInt(v, 10, 64)
			role, _ := strconv.ParseInt(string(c.GetHeader("X-T-Role")), 10, 64)
			c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyAdminID: float64(aid)})
			c.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: aid, RoleID: role})
		}
		c.Next(ctx)
	}
}

func engine() *route.Engine {
	r := route.NewEngine(config.NewOptions(nil))
	u := r.Group("/api/v1", fakeAuth())
	u.POST("/ticket-attachments", Upload)
	u.GET("/ticket-attachments/policy", Policy)
	u.GET("/ticket-attachments/:id", Download)
	u.GET("/ticket-attachments/:id/link", Link)
	u.GET("/admin/ticket-attachments/:id", AdminDownload)
	r.GET("/api/v1/ticket-files/:token", File)
	return r
}

func TestDownloadOverHTTP(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	prev := globals.StorageClient
	local, _ := storage.NewLocal(t.TempDir(), "/uploads")
	globals.StorageClient = local
	defer func() { globals.StorageClient = prev }()
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	var uid, tid, uid2, tid2 int64
	_ = pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("tah_%d", ts)).Scan(&uid)
	_ = pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'tah', 1, 1) RETURNING id`, uid).Scan(&tid)
	_ = pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("tah2_%d", ts)).Scan(&uid2)
	_ = pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'tah2', 1, 1) RETURNING id`, uid2).Scan(&tid2)
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM ticket_attachments WHERE tenant_id IN ($1, $2)`, tid, tid2)
		_, _ = pool.Exec(ctx, `DELETE FROM tickets WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id IN ($1, $2)`, tid, tid2)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id IN ($1, $2)`, uid, uid2)
	}()
	r := engine()
	as := func(u, tn int64) []ut.Header {
		return []ut.Header{{Key: "X-T-User", Value: strconv.FormatInt(u, 10)}, {Key: "X-T-Tenant", Value: strconv.FormatInt(tn, 10)}}
	}

	// 上传
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "图 1.png")
	_, _ = fw.Write(png)
	_ = w.Close()
	hdr := append(as(uid, tid), ut.Header{Key: "Content-Type", Value: w.FormDataContentType()})
	resp := ut.PerformRequest(r, "POST", "/api/v1/ticket-attachments", &ut.Body{Body: bytes.NewReader(buf.Bytes()), Len: buf.Len()}, hdr...).Result()
	var up struct {
		Code int `json:"code"`
		Data struct {
			Id int64 `json:"id"`
		} `json:"data"`
	}
	_ = sonic.Unmarshal(resp.Body(), &up)
	if up.Data.Id <= 0 {
		t.Fatalf("upload: %s", resp.Body())
	}
	// 挂到 A 的工单上
	var tk int64
	_ = pool.QueryRow(ctx, `INSERT INTO tickets (ticket_no, tenant_id, user_id, title, content) VALUES ($1, $2, $3, 't', 'c') RETURNING id`, fmt.Sprintf("TKH%d", ts), tid, uid).Scan(&tk)
	_, _ = pool.Exec(ctx, `UPDATE ticket_attachments SET status = 1, ticket_id = $2 WHERE id = $1`, up.Data.Id, tk)
	idStr := strconv.FormatInt(up.Data.Id, 10)

	// 本人下载：原样字节 + 图片 inline + nosniff
	resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-attachments/"+idStr, nil, as(uid, tid)...).Result()
	if !bytes.Equal(resp.Body(), png) || string(resp.Header.ContentType()) != "image/png" ||
		!strings.HasPrefix(string(resp.Header.Peek("Content-Disposition")), "inline") ||
		string(resp.Header.Peek("X-Content-Type-Options")) != "nosniff" {
		t.Fatalf("owner download: ct=%s disp=%s len=%d", resp.Header.ContentType(), resp.Header.Peek("Content-Disposition"), len(resp.Body()))
	}
	// 别的客户：拿不到文件
	resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-attachments/"+idStr, nil, as(uid2, tid2)...).Result()
	if bytes.Equal(resp.Body(), png) || !strings.Contains(string(resp.Body()), "72704") {
		t.Fatalf("other tenant download: %s", resp.Body())
	}
	// 没有工单详情权限的管理员：拿不到
	resp = ut.PerformRequest(r, "GET", "/api/v1/admin/ticket-attachments/"+idStr, nil,
		ut.Header{Key: "X-T-Admin", Value: "987650003"}, ut.Header{Key: "X-T-Role", Value: "0"}).Result()
	if bytes.Equal(resp.Body(), png) {
		t.Fatal("admin without ticket permission downloaded the file")
	}
	// 超管：能拿
	var superRole int64
	if err := globals.DB.Pool.QueryRow(context.Background(), `INSERT INTO roles (code, name, deleted, tenant_id)
		VALUES ('super_admin', '附件测试超管', false, 0) RETURNING id`).Scan(&superRole); err != nil {
		t.Fatalf("seed super role: %v", err)
	}
	t.Cleanup(func() {
		middleware.InvalidateCachedAuthorities(superRole)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, superRole)
	})
	super := strconv.FormatInt(superRole, 10)
	resp = ut.PerformRequest(r, "GET", "/api/v1/admin/ticket-attachments/"+idStr, nil,
		ut.Header{Key: "X-T-Admin", Value: "987650003"}, ut.Header{Key: "X-T-Role", Value: super}).Result()
	if !bytes.Equal(resp.Body(), png) {
		t.Fatalf("super admin download: %s", resp.Body())
	}
	// 短链：不带登录态也能下；乱写的令牌不行
	resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-attachments/"+idStr+"/link", nil, as(uid, tid)...).Result()
	var lk struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	_ = sonic.Unmarshal(resp.Body(), &lk)
	if !strings.HasPrefix(lk.Data.URL, "/api/v1/ticket-files/") {
		t.Fatalf("link: %s", resp.Body())
	}
	if resp = ut.PerformRequest(r, "GET", lk.Data.URL, nil).Result(); !bytes.Equal(resp.Body(), png) {
		t.Fatalf("link download: %s", resp.Body())
	}
	if resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-files/AAAA.BBBB", nil).Result(); !strings.Contains(string(resp.Body()), "72707") {
		t.Fatalf("bogus token: %s", resp.Body())
	}
	// 别的客户拿不到短链
	resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-attachments/"+idStr+"/link", nil, as(uid2, tid2)...).Result()
	if strings.Contains(string(resp.Body()), "ticket-files") {
		t.Fatal("other tenant got a link")
	}
	// 静态路由 policy 与 :id 不冲突
	if resp = ut.PerformRequest(r, "GET", "/api/v1/ticket-attachments/policy", nil, as(uid, tid)...).Result(); !strings.Contains(string(resp.Body()), "max_size_bytes") {
		t.Fatalf("policy: %s", resp.Body())
	}
}
