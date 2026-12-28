package ticket_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/service/ai_service"
	"Printf/backend_template/biz/service/search_service"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// 平台内部单（流失回访）只给后台看：客户这一侧的每个入口都当它不存在（#124 cont-02）。

type itFx struct {
	t        *testing.T
	ctx      context.Context
	uid, tid int64
	tag      string
}

func newIT(t *testing.T) *itFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	fx := &itFx{t: t, ctx: context.Background(), tag: fmt.Sprintf("itk%d", time.Now().UnixNano())}
	fx.uid = fx.id(`INSERT INTO users (username, password, status, email) VALUES ($1::text, '', 1, $1::text || '@example.com') RETURNING id`, fx.tag)
	fx.tid = fx.id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, fx.uid, fx.tag)
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM ticket_attachments WHERE tenant_id = $1`,
			`DELETE FROM ticket_replies WHERE ticket_id IN (SELECT id FROM tickets WHERE tenant_id = $1)`,
			`DELETE FROM tickets WHERE tenant_id = $1`,
			`DELETE FROM tenant_messages WHERE tenant_id = $1`,
			`DELETE FROM notification_logs WHERE tenant_id = $1`,
			`WITH t AS (DELETE FROM tenants WHERE id = $1 RETURNING user_id) DELETE FROM users WHERE id IN (SELECT user_id FROM t)`,
		} {
			if _, err := globals.DB.Pool.Exec(fx.ctx, q, fx.tid); err != nil {
				t.Logf("清理: %v", err)
			}
		}
	})
	return fx
}

func (fx *itFx) id(sql string, args ...any) (v int64) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, sql, args...).Scan(&v); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// c 客户自己（租户所有者）的请求。
func (fx *itFx) c() *app.RequestContext {
	c := app.NewContext(0)
	c.Set("JWT_PAYLOAD", jwt.MapClaims{middleware.IdentityKeyUserID: float64(fx.uid)})
	c.Set("tenant_id", fx.tid)
	c.Set("tenant_role", "owner")
	return c
}

// check 从客户这一侧把每个入口走一遍；visible 是这张单该不该看得见。
func (fx *itFx) check(name string, id int64, visible bool) {
	t, ctx, s := fx.t, fx.ctx, Get()
	t.Helper()
	want := func(what string, rc int) {
		t.Helper()
		if visible && rc != code.TicketSuccess {
			t.Errorf("%s：对照，%s 应该成功，code=%d", name, what, rc)
		}
		if !visible && rc != code.TicketNotFound {
			t.Errorf("%s：%s 应该回「工单不存在」，code=%d", name, what, rc)
		}
	}
	// 后台先回一句：客户该收到的收到，不该收到的收不到
	msgs := func() int64 {
		return fx.id(`SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1`, fx.tid)
	}
	before := msgs()
	var sent []live.Event
	old := live.Send
	live.Send = func(ev live.Event) { sent = append(sent, ev) }
	if _, rc := s.AdminReplyTicket(ctx, app.NewContext(0), &ticket.AdminReplyTicketReq{Id: id, Content: "内部沟通"}); rc != code.TicketSuccess {
		t.Fatalf("%s：后台回复 code=%d", name, rc)
	}
	live.Send = old
	if got := msgs() - before; (got == 1) != visible {
		t.Errorf("%s：后台回复后客户收到 %d 条站内信", name, got)
	}
	toTenant, toAdmin := 0, 0
	for _, ev := range sent {
		if ev.TenantID != 0 {
			toTenant++
		}
		toAdmin++
	}
	if (toTenant > 0) != visible {
		t.Errorf("%s：给客户页面发了 %d 个「工单变了」的信号", name, toTenant)
	}
	if toAdmin == 0 {
		t.Errorf("%s：后台页面没收到信号", name)
	}

	resp, _ := s.ListTicket(ctx, fx.c(), &ticket.ListTicketReq{Page: 1, Limit: 20})
	seen := false
	for _, x := range resp.List {
		seen = seen || x.Id == id
	}
	if seen != visible || (resp.Count > 0) != visible {
		t.Errorf("%s：客户列表里看得到=%v，总数 %d", name, seen, resp.Count)
	}
	groups, _ := search_service.SearchUser(ctx, search_service.UserQuery{TenantID: fx.tid, UserID: fx.uid, SeesWholeTenant: true, Keyword: fx.tag, Limit: 10}, []string{"ticket"})
	hits := 0
	for _, g := range groups {
		hits += len(g.Items)
	}
	if (hits > 0) != visible {
		t.Errorf("%s：客户全局搜索搜到 %d 条", name, hits)
	}
	att := fx.id(`INSERT INTO ticket_attachments (tenant_id, uploader_type, uploader_id, file_name, storage_key, size, mime, kind, status, ticket_id, reply_id)
		VALUES ($1, 'admin', 1, 'a.png', $2, 1, 'image/png', 'image', 1, $3, 0) RETURNING id`, fx.tid, fmt.Sprintf("private/tickets/%s-%d", fx.tag, id), id)
	_, rc := ticketattach_service.CheckUser(ctx, ticketattach_service.UserViewer{TenantID: fx.tid, UserID: fx.uid, SeesWholeTenant: true}, att)
	if (rc == code.Success) != visible {
		t.Errorf("%s：客户取附件 code=%d", name, rc)
	}
	if _, rc := ticketattach_service.CheckAdmin(ctx, 1, att); rc != code.Success {
		t.Errorf("%s：后台取附件 code=%d", name, rc)
	}
	got, rc := s.GetTicket(ctx, fx.c(), &ticket.GetTicketReq{Id: id})
	want("看详情", rc)
	if !visible && (got.Ticket != nil || len(got.Replies) > 0) {
		t.Errorf("%s：回了「不存在」却带着内容", name)
	}
	_, rc = s.ReplyTicket(ctx, fx.c(), &ticket.ReplyTicketReq{Id: id, Content: "我来回一句"})
	want("回复", rc)
	_, rc = s.CloseTicket(ctx, fx.c(), &ticket.CloseTicketReq{Id: id})
	want("关闭", rc)
	if !visible {
		if _, rc := s.AdminCloseTicket(ctx, app.NewContext(0), &ticket.CloseTicketReq{Id: id}); rc != code.TicketSuccess {
			t.Fatalf("%s：后台关闭 code=%d", name, rc)
		}
	}
	_, rc = s.RateTicket(ctx, fx.c(), &ticket.RateTicketReq{Id: id, Rating: 1})
	want("评分", rc)
	// 后台一直看得到
	if a, rc := s.AdminGetTicket(ctx, app.NewContext(0), &ticket.GetTicketReq{Id: id}); rc != code.TicketSuccess || a.Ticket == nil || len(a.Replies) == 0 {
		t.Errorf("%s：后台看详情 code=%d", name, rc)
	}
	// AI 助手拿历史工单当参考，内部单里的话不能变成给客户的建议回复
	found := false
	for _, h := range ai_service.SearchKnowledge(ctx, fx.tag, 20) {
		found = found || (h.Source == "ticket" && h.ID == id)
	}
	if found != visible {
		t.Errorf("%s：AI 助手检索到=%v", name, found)
	}
}

func TestInternalTicket_HiddenFromCustomer(t *testing.T) {
	t.Run("新建的回访单", func(t *testing.T) {
		fx := newIT(t)
		id, no, err := Get().CreateInternalTicket(fx.ctx, fx.tid, fx.uid, "客户流失风险回访 "+fx.tag, "请安排回访")
		if err != nil || id == 0 || no == "" {
			t.Fatalf("建内部单: %d %q %v", id, no, err)
		}
		fx.check("回访单", id, false)
	})
	t.Run("升级前建的回访单", func(t *testing.T) {
		fx := newIT(t)
		id := fx.id(`INSERT INTO tickets (ticket_no, tenant_id, user_id, title, content, priority, status, related_type) VALUES ($1, $2, $3, $1, '', 3, 2, 'health') RETURNING id`, fx.tag, fx.tid, fx.uid)
		fx.check("老的回访单", id, false)
	})
	t.Run("对照：客户自己提的单", func(t *testing.T) {
		fx := newIT(t)
		rt := "instance"
		resp, rc := Get().CreateTicket(fx.ctx, fx.c(), &ticket.CreateTicketReq{Title: "连不上 " + fx.tag, Content: "x", RelatedType: &rt})
		if rc != code.TicketSuccess {
			t.Fatal(rc)
		}
		fx.check("客户的单", resp.Id, true)
	})
	t.Run("客户自己写不出内部单", func(t *testing.T) {
		for _, rt := range []string{"health", "internal:health"} {
			fx := newIT(t)
			resp, rc := Get().CreateTicket(fx.ctx, fx.c(), &ticket.CreateTicketReq{Title: "连不上 " + fx.tag, Content: "x", RelatedType: &rt})
			if rc != code.TicketSuccess {
				t.Fatal(rc)
			}
			fx.check("带着 "+rt+" 提的单", resp.Id, true)
		}
	})
}
