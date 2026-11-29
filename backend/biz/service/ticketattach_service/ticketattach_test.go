package ticketattach_service_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/textproto"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/service/ticket_service"
	tas "Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/storage"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// 最小的合法 PNG 头 + 填充
var pngBytes = append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0x0d, 'I', 'H', 'D', 'R'}, bytes.Repeat([]byte{1}, 64)...)

// fileHeader 构造一个 multipart 文件头（走真实的 multipart 解析，Open 出来的就是上传时那种文件）。
func fileHeader(t *testing.T, name string, body []byte) *multipart.FileHeader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	h.Set("Content-Type", "text/html") // 客户端声明的类型不可信，服务端自己判
	part, _ := w.CreatePart(h)
	_, _ = part.Write(body)
	_ = w.Close()
	form, err := multipart.NewReader(&buf, w.Boundary()).ReadForm(32 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return form.File["file"][0]
}

type taFixture struct {
	ownerA, memberA, ownerB int64
	ta, tb                  int64
	cleanup                 func()
}

func setup(t *testing.T) *taFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	// 附件写到临时目录，测试不往仓库里落文件
	prevStore := globals.StorageClient
	local, err := storage.NewLocal(t.TempDir(), "/uploads")
	if err != nil {
		t.Fatal(err)
	}
	globals.StorageClient = local
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	fx := &taFixture{}
	var undo []func()
	fx.cleanup = func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		globals.StorageClient = prevStore
	}
	user := func(tag string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
			fmt.Sprintf("ta_t_%s_%d", tag, ts)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id) })
		return id
	}
	tenant := func(owner int64) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'ta_t', 1, 1) RETURNING id`, owner).Scan(&id); err != nil {
			t.Fatal(err)
		}
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM ticket_attachments WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM ticket_replies WHERE ticket_id IN (SELECT id FROM tickets WHERE tenant_id = $1)`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tickets WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tenant_members WHERE tenant_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, id)
		})
		return id
	}
	fx.ownerA, fx.memberA, fx.ownerB = user("a"), user("m"), user("b")
	fx.ta, fx.tb = tenant(fx.ownerA), tenant(fx.ownerB)
	undo = append(undo, func() {
		_, _ = pool.Exec(ctx, `DELETE FROM ticket_attachments WHERE uploader_type = 'admin' AND uploader_id IN (987650001, 987650002)`)
	})
	if _, err := pool.Exec(ctx, `INSERT INTO tenant_members (tenant_id, user_id, role, created_by) VALUES ($1, $2, 'readonly', 0)`, fx.ta, fx.memberA); err != nil {
		t.Fatal(err)
	}
	return fx
}

func userCtx(uid, tid int64, role string) *app.RequestContext {
	c := app.NewContext(0)
	c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(uid), middleware.IdentityKeyUsername: "u" + strconv.FormatInt(uid, 10)})
	c.Set("tenant_id", tid)
	c.Set("tenant_role", role)
	return c
}

func adminCtx(adminID int64) *app.RequestContext {
	c := app.NewContext(0)
	c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyAdminID: float64(adminID)})
	return c
}

func ids(list ...int64) *string {
	b, _ := sonic.MarshalString(list)
	return &b
}

func TestUploadValidation(t *testing.T) {
	fx := setup(t)
	defer fx.cleanup()
	ctx := context.Background()
	up := tas.Uploader{Type: "user", ID: fx.ownerA, TenantID: fx.ta}

	m, ret := tas.Upload(ctx, up, fileHeader(t, "截图.png", pngBytes))
	if ret != code.Success || m.Kind != "image" || m.Mime != "image/png" || m.Name != "截图.png" {
		t.Fatalf("png upload: %d %+v", ret, m)
	}
	// 改扩展名的 HTML、可执行文件、超大文件都进不来
	if _, ret := tas.Upload(ctx, up, fileHeader(t, "x.png", []byte("<html><script>alert(1)</script></html>"))); ret != code.TicketAttachmentTypeInvalid {
		t.Fatalf("fake png: %d", ret)
	}
	if _, ret := tas.Upload(ctx, up, fileHeader(t, "x.exe", []byte("MZ...."))); ret != code.TicketAttachmentTypeInvalid {
		t.Fatalf("exe: %d", ret)
	}
	if _, ret := tas.Upload(ctx, up, fileHeader(t, "x.svg", []byte("<svg/>"))); ret != code.TicketAttachmentTypeInvalid {
		t.Fatalf("svg: %d", ret)
	}
	big := bytes.Repeat([]byte("a"), int(tas.CurrentPolicy(ctx).MaxSizeBytes)+1)
	if _, ret := tas.Upload(ctx, up, fileHeader(t, "big.txt", big)); ret != code.TicketAttachmentTooLarge {
		t.Fatalf("too large: %d", ret)
	}
	doc, ret := tas.Upload(ctx, up, fileHeader(t, "报价单.pdf", []byte("%PDF-1.4 ...")))
	if ret != code.Success || doc.Kind != "file" || doc.Mime != "application/pdf" {
		t.Fatalf("pdf: %d %+v", ret, doc)
	}
	// 文件不在公开目录
	var key string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT storage_key FROM ticket_attachments WHERE id = $1`, m.Id).Scan(&key)
	if !strings.HasPrefix(key, storage.PrivatePrefix+"tickets/") {
		t.Fatalf("storage key must be private: %s", key)
	}
}

func TestTicketAttachmentFlowAndPermissions(t *testing.T) {
	fx := setup(t)
	defer fx.cleanup()
	ctx := context.Background()
	svc := ticket_service.Get()
	upA := tas.Uploader{Type: "user", ID: fx.ownerA, TenantID: fx.ta}
	upB := tas.Uploader{Type: "user", ID: fx.ownerB, TenantID: fx.tb}

	img, _ := tas.Upload(ctx, upA, fileHeader(t, "a.png", pngBytes))
	doc, _ := tas.Upload(ctx, upA, fileHeader(t, "a.txt", []byte("hello")))
	bImg, _ := tas.Upload(ctx, upB, fileHeader(t, "b.png", pngBytes))

	// 用别人的附件 ID 建工单：整条失败
	if _, ret := svc.CreateTicket(ctx, userCtx(fx.ownerA, fx.ta, "owner"), &ticket.CreateTicketReq{
		Title: "带附件", Content: "看图", Attachments: ids(img.Id, bImg.Id)}); ret != code.TicketAttachmentInvalid {
		t.Fatalf("foreign attachment id: %d", ret)
	}
	created, ret := svc.CreateTicket(ctx, userCtx(fx.ownerA, fx.ta, "owner"), &ticket.CreateTicketReq{
		Title: "带附件", Content: "看图", Attachments: ids(img.Id)})
	if ret != code.TicketSuccess {
		t.Fatalf("create ticket: %d", ret)
	}
	// 同一个附件不能挂两次
	if _, ret := svc.CreateTicket(ctx, userCtx(fx.ownerA, fx.ta, "owner"), &ticket.CreateTicketReq{
		Title: "再挂一次", Content: "x", Attachments: ids(img.Id)}); ret != code.TicketAttachmentInvalid {
		t.Fatalf("reuse attachment: %d", ret)
	}
	if _, ret := svc.ReplyTicket(ctx, userCtx(fx.ownerA, fx.ta, "owner"), &ticket.ReplyTicketReq{Id: created.Id, Content: "补一个文档", Attachments: ids(doc.Id)}); ret != code.TicketSuccess {
		t.Fatalf("reply with attachment: %d", ret)
	}
	// 管理员回复带附件
	admUp := tas.Uploader{Type: "admin", ID: 987650001}
	admDoc, _ := tas.Upload(ctx, admUp, fileHeader(t, "处理说明.txt", []byte("done")))
	if _, ret := svc.AdminReplyTicket(ctx, adminCtx(987650001), &ticket.AdminReplyTicketReq{Id: created.Id, Content: "已处理", Attachments: ids(admDoc.Id)}); ret != code.TicketSuccess {
		t.Fatalf("admin reply: %d", ret)
	}
	// 另一个管理员拿这个 ID 挂不上
	if _, ret := svc.AdminReplyTicket(ctx, adminCtx(987650002), &ticket.AdminReplyTicketReq{Id: created.Id, Content: "x", Attachments: ids(admDoc.Id)}); ret != code.TicketAttachmentInvalid {
		t.Fatalf("other admin reusing: %d", ret)
	}

	detail, ret := svc.GetTicket(ctx, userCtx(fx.ownerA, fx.ta, "owner"), &ticket.GetTicketReq{Id: created.Id})
	if ret != code.TicketSuccess || !strings.Contains(detail.Ticket.Attachments, `"id":`+strconv.FormatInt(img.Id, 10)) {
		t.Fatalf("ticket body attachments: %d %q", ret, detail.Ticket.GetAttachments())
	}
	var replyHasDoc, replyHasAdm bool
	for _, r := range detail.Replies {
		replyHasDoc = replyHasDoc || strings.Contains(r.Attachments, `"id":`+strconv.FormatInt(doc.Id, 10))
		replyHasAdm = replyHasAdm || strings.Contains(r.Attachments, `"id":`+strconv.FormatInt(admDoc.Id, 10))
	}
	if !replyHasDoc || !replyHasAdm {
		t.Fatalf("reply attachments snapshot missing: %+v", detail.Replies)
	}

	// 下载权限
	owner := tas.UserViewer{TenantID: fx.ta, UserID: fx.ownerA, SeesWholeTenant: true}
	member := tas.UserViewer{TenantID: fx.ta, UserID: fx.memberA, SeesWholeTenant: false}
	other := tas.UserViewer{TenantID: fx.tb, UserID: fx.ownerB, SeesWholeTenant: true}
	if _, ret := tas.CheckUser(ctx, owner, img.Id); ret != code.Success {
		t.Fatalf("owner download: %d", ret)
	}
	if _, ret := tas.CheckUser(ctx, owner, admDoc.Id); ret != code.Success {
		t.Fatalf("owner downloads admin's attachment on own ticket: %d", ret)
	}
	if _, ret := tas.CheckUser(ctx, other, img.Id); ret != code.TicketAttachmentNotFound {
		t.Fatalf("other tenant download: %d", ret)
	}
	if _, ret := tas.CheckUser(ctx, member, img.Id); ret != code.TicketAttachmentNotFound {
		t.Fatalf("restricted member downloading owner's ticket attachment: %d", ret)
	}
	if _, ret := tas.CheckUser(ctx, owner, bImg.Id); ret != code.TicketAttachmentNotFound {
		t.Fatalf("owner downloading another tenant's pending upload: %d", ret)
	}
	if _, ret := tas.CheckUser(ctx, other, bImg.Id); ret != code.Success {
		t.Fatalf("uploader previews own pending upload: %d", ret)
	}
	if _, ret := tas.CheckAdmin(ctx, 987650002, img.Id); ret != code.Success {
		t.Fatalf("admin download bound: %d", ret)
	}
	if _, ret := tas.CheckAdmin(ctx, 987650002, bImg.Id); ret != code.TicketAttachmentNotFound {
		t.Fatalf("admin downloading a customer's pending upload: %d", ret)
	}
	a, _ := tas.CheckUser(ctx, owner, img.Id)
	r, ret := tas.Open(ctx, a)
	if ret != code.Success {
		t.Fatalf("open: %d", ret)
	}
	got, _ := io.ReadAll(r)
	_ = r.Close()
	if !bytes.Equal(got, pngBytes) {
		t.Fatal("content mismatch")
	}

	// 短链：能验、篡改不行、过期不行
	tok, _ := tas.SignLink(img.Id, time.Now())
	if id, err := tas.VerifyLink(tok, time.Now()); err != nil || id != img.Id {
		t.Fatalf("verify: %v %d", err, id)
	}
	if _, err := tas.VerifyLink(tok, time.Now().Add(tas.LinkTTL+time.Second)); err == nil {
		t.Fatal("expired link accepted")
	}
	forged, _ := tas.SignLink(bImg.Id, time.Now())
	if _, err := tas.VerifyLink(strings.SplitN(forged, ".", 2)[0]+"."+strings.SplitN(tok, ".", 2)[1], time.Now()); err == nil {
		t.Fatal("tampered link accepted")
	}

	// 7 天没挂上的清掉
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE ticket_attachments SET created_at = NOW() - INTERVAL '8 days' WHERE id = $1`, bImg.Id)
	if n := tas.CleanupPending(ctx); n < 1 {
		t.Fatalf("cleanup: %d", n)
	}
	if _, ret := tas.CheckUser(ctx, other, bImg.Id); ret != code.TicketAttachmentNotFound {
		t.Fatal("cleaned attachment still downloadable")
	}
	// 数量上限
	many := []int64{}
	for i := 0; i < tas.CurrentPolicy(ctx).MaxCount+1; i++ {
		m, _ := tas.Upload(ctx, upA, fileHeader(t, "n.txt", []byte("x")))
		many = append(many, m.Id)
	}
	if _, ret := tas.Claim(ctx, upA, many); ret != code.TicketAttachmentTooMany {
		t.Fatalf("too many: %d", ret)
	}
}

func TestParseIDs(t *testing.T) {
	cases := []struct {
		raw          string
		n            int
		isNew, valid bool
	}{
		{"", 0, false, true},
		{`[1,2,2]`, 2, true, true},
		{`[{"id":3}]`, 1, true, true},
		{`["4"]`, 1, true, true},
		{`[{"name":"a","url":"https://example.com/a.png"}]`, 0, false, true}, // 老格式交给老逻辑
		{`[0]`, 0, true, false},
		{`[true]`, 0, true, false},
	}
	for _, c := range cases {
		got, isNew, ok := tas.ParseIDs(c.raw)
		if len(got) != c.n || isNew != c.isNew || ok != c.valid {
			t.Fatalf("ParseIDs(%s) = %v %v %v", c.raw, got, isNew, ok)
		}
	}
}
