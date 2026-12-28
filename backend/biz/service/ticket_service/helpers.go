package ticket_service

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

const timeLayout = "2006-01-02 15:04:05"

// identity 取当前用户与其租户（tenant_resolver 中间件已注入 tenant_id）。
func identity(ctx context.Context, c *app.RequestContext) (userID, tenantID int64, ok bool) {
	userID, uok := middleware.GetUserIDFromClaims(ctx, c)
	if !uok || userID <= 0 {
		return 0, 0, false
	}
	if v, exists := c.Get("tenant_id"); exists {
		switch t := v.(type) {
		case int64:
			tenantID = t
		case int:
			tenantID = int64(t)
		}
	}
	if tenantID <= 0 {
		if t := repo.NewTenantRepo().FindByUserId(ctx, userID); t != nil {
			tenantID = t.Id
		}
	}
	if tenantID <= 0 {
		return 0, 0, false
	}
	return userID, tenantID, true
}

// customerTicket 取客户自己能看的工单：要属于本租户，受限子账号还得是自己提的，
// 平台内部单一律当不存在。客户侧的详情、回复、关闭、评分都从这里取。
func (s *TicketService) customerTicket(ctx context.Context, c *app.RequestContext, id, tenantID, userID int64) *entity.Ticket {
	t := s.ticketRepo.FindByID(ctx, id)
	if t == nil || t.TenantId != tenantID || (!seesWholeTenant(c) && t.UserId != userID) || repo.IsInternalTicketType(t.RelatedType) {
		return nil
	}
	return t
}

// notifyChanged 「这张工单变了」。平台内部单只通知后台，不给客户页面发信号。
func notifyChanged(t *entity.Ticket) {
	tenantID := t.TenantId
	if repo.IsInternalTicketType(t.RelatedType) {
		tenantID = 0
	}
	live.Notify(live.ModuleTickets, tenantID, t.Id)
}

// seesWholeTenant 当前登录者能否看到本租户下所有人的工单。
//
// tenant_resolver 中间件在解析出租户的同时写入 c.Get("tenant_role")，
// 取值见 biz/middleware/tenant_resolver.go：owner（租户所有者本人）、
// admin、finance、readonly 四种。
//
//   - owner / admin：租户的管理者，本来就该看到整个租户的工单——
//     否则老板自己开的工单，子账号管理员接不了，客服那边也对不上人。
//   - finance / readonly：受限子账号，只能看自己提的单。工单正文里常带
//     订单金额、发票抬头甚至联系方式，同事之间不该互相可见。
//
// 没有 tenant_role（老的 token、或未经中间件的调用路径）按 owner 处理：
// 此时 identity() 是按 tenants.user_id 直查出来的，那就是所有者本人。
func seesWholeTenant(c *app.RequestContext) bool {
	if c == nil {
		return true
	}
	v, exists := c.Get("tenant_role")
	if !exists {
		return true
	}
	role, _ := v.(string)
	return role == "" || role == "owner" || role == "admin"
}

// genTicketNo 生成工单号：TK + base36(纳秒时间戳) 大写。
func genTicketNo() string {
	return "TK" + strings.ToUpper(strconv.FormatInt(time.Now().UnixNano(), 36))
}

func fmtT(t types.JsonTime) string {
	return t.ToTime().Format(timeLayout)
}

func fmtZT(t types.ZeroNullJsonTime) string {
	tt := time.Time(t)
	if tt.IsZero() {
		return ""
	}
	return tt.Format(timeLayout)
}

// enrichCtx 批量取分类/用户/管理员名称，避免逐条查询。
type enrichCtx struct {
	catNames   map[int64]string
	userNames  map[int64]string
	adminNames map[int64]string
}

func (s *TicketService) buildEnrich(ctx context.Context, tickets []entity.Ticket) *enrichCtx {
	e := &enrichCtx{
		catNames:   map[int64]string{},
		userNames:  map[int64]string{},
		adminNames: map[int64]string{},
	}
	userIDs := map[int64]bool{}
	for i := range tickets {
		t := &tickets[i]
		if t.CategoryId > 0 {
			e.catNames[t.CategoryId] = ""
		}
		if t.UserId > 0 {
			userIDs[t.UserId] = true
		}
		if t.AssignedAdminId > 0 {
			e.adminNames[t.AssignedAdminId] = ""
		}
	}
	// 分类（量小，全量取）
	if len(e.catNames) > 0 {
		if res := s.categoryRepo.FindList(ctx, &repo.TicketCategoryFindListReq{Page: 1, Limit: 500}); res != nil {
			for i := range res.List {
				c := &res.List[i]
				if _, need := e.catNames[c.Id]; need {
					e.catNames[c.Id] = c.Name
				}
			}
		}
	}
	// 用户
	if len(userIDs) > 0 {
		ids := make([]int64, 0, len(userIDs))
		for id := range userIDs {
			ids = append(ids, id)
		}
		for _, u := range repo.NewUserRepo().FindByIDs(ctx, ids) {
			name := string(u.Nickname)
			if name == "" {
				name = u.Username
			}
			e.userNames[u.Id] = name
		}
	}
	// 受理人：一次批量取。
	// 原来是「按 assigned_admin_id 去重后逐个 FindByID」，注释里的前提是
	// "受理人数量有限"，但去重上限就是这一页的行数 —— 工单按受理人分散时
	// 命中不了任何复用。实测 50 行 / 40 个不同受理人 = 40 条
	// `SELECT * FROM admins WHERE id = $1`，管理端工单列表 limit 能到 200。
	// FindAdminIdentities 与 FindByID 一样不过滤 admins.deleted：
	// 受理人离职后历史工单仍要显示是谁处理的。
	if len(e.adminNames) > 0 {
		ids := make([]int64, 0, len(e.adminNames))
		for id := range e.adminNames {
			ids = append(ids, id)
		}
		for id, a := range repo.FindAdminIdentities(ctx, ids) {
			name := a.Nickname
			if name == "" {
				name = a.Username
			}
			e.adminNames[id] = name
		}
	}
	return e
}

func toTicketInfo(t *entity.Ticket, e *enrichCtx, replyCount int32) *ticket.TicketInfo {
	info := &ticket.TicketInfo{
		Id:              t.Id,
		TicketNo:        t.TicketNo,
		TenantId:        t.TenantId,
		UserId:          t.UserId,
		CategoryId:      t.CategoryId,
		Title:           t.Title,
		Content:         t.Content,
		Priority:        int32(t.Priority),
		Status:          int32(t.Status),
		AssignedAdminId: t.AssignedAdminId,
		RelatedType:     t.RelatedType,
		RelatedId:       t.RelatedId,
		LastReplyAt:     fmtZT(t.LastReplyAt),
		ClosedAt:        fmtZT(t.ClosedAt),
		Rating:          int32(t.Rating),
		ReplyCount:      replyCount,
		CreatedAt:       fmtT(t.CreatedAt),
		UpdatedAt:       fmtT(t.UpdatedAt),
	}
	// 加前缀之前建的回访单，给后台页面也统一成带前缀的，页面只认一种写法
	if repo.IsInternalTicketType(t.RelatedType) && !strings.HasPrefix(t.RelatedType, repo.TicketInternalPrefix) {
		info.RelatedType = repo.TicketInternalPrefix + t.RelatedType
	}
	if e != nil {
		info.CategoryName = e.catNames[t.CategoryId]
		info.UserName = e.userNames[t.UserId]
		info.AssignedAdminName = e.adminNames[t.AssignedAdminId]
	}
	return info
}

func toReplyInfo(r *entity.TicketReply) *ticket.TicketReplyInfo {
	att := ""
	if r.Attachments != nil {
		if raw, err := sonic.Marshal(r.Attachments); err == nil {
			att = string(raw)
		}
	}
	return &ticket.TicketReplyInfo{
		Id:          r.Id,
		TicketId:    r.TicketId,
		ReplierType: int32(r.ReplierType),
		ReplierId:   r.ReplierId,
		ReplierName: r.ReplierName,
		Content:     r.Content,
		Attachments: att,
		CreatedAt:   fmtT(r.CreatedAt),
	}
}

// listReplies 取工单全部回复（时间正序）。
func (s *TicketService) listReplies(ctx context.Context, ticketID int64) []*ticket.TicketReplyInfo {
	res := s.replyRepo.FindList(ctx, &repo.TicketReplyFindListReq{Page: 1, Limit: 500, TicketId: &ticketID})
	if res == nil {
		return []*ticket.TicketReplyInfo{}
	}
	out := make([]*ticket.TicketReplyInfo, 0, len(res.List))
	// 生成的 FindList 按 id DESC，翻转为对话正序
	for i := len(res.List) - 1; i >= 0; i-- {
		out = append(out, toReplyInfo(&res.List[i]))
	}
	return out
}

// attachmentsToAny 前端传入的附件 JSON 字符串 → jsonb 可写值。
//
// 原来是"能解析成 JSON 就原样落库"：结构、条数、URL 全不管。两个后果——
//   - url 是**任意串**，落库后被工单详情页当链接渲染：填 `javascript:...`
//     就是一个存储型 XSS，填外站地址就是把工单页变成钓鱼跳板；
//   - 值可以是任意形状（一个巨大的嵌套对象、几千条数组），jsonb 列照单全收。
//
// 这里改成按契约校验：必须是数组，每项是 {name,url,size} 对象，
// url 只接受 http(s):// 或本站上传目录 /uploads/ 前缀。任何一项不合规
// 就整份丢弃（返回 nil = 不写附件），不做"挑出合规的存一半"——
// 用户看到附件少了会重传，看到附件存了但点不开只会以为系统坏了。
func attachmentsToAny(raw string) any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var list []map[string]any
	if err := sonic.Unmarshal([]byte(raw), &list); err != nil {
		return nil
	}
	if len(list) == 0 || len(list) > maxTicketAttachments {
		return nil
	}
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		name, _ := it["name"].(string)
		u, _ := it["url"].(string)
		name = strings.TrimSpace(name)
		u = strings.TrimSpace(u)
		if name == "" || len([]rune(name)) > 255 || !isAllowedAttachmentURL(u) {
			return nil
		}
		// size 允许缺省（老前端可能不传），但传了就必须是个非负数字
		size := 0.0
		if v, ok := it["size"]; ok && v != nil {
			f, isNum := v.(float64)
			if !isNum || f < 0 {
				return nil
			}
			size = f
		}
		out = append(out, map[string]any{"name": name, "url": u, "size": size})
	}
	return out
}

// maxTicketAttachments 单条工单/回复最多带几个附件。
const maxTicketAttachments = 20

// isAllowedAttachmentURL 附件地址白名单。
//
// 只放行两种形态：绝对 http(s) 地址（对象存储/CDN 回来的链接），
// 以及本站上传目录下的相对路径 /uploads/...。
// 其余一律拒绝——重点是挡掉 javascript:/data: 这类会在点击时执行的伪协议，
// 以及 //evil.com 这种省略协议、浏览器会当外站解析的写法。
func isAllowedAttachmentURL(u string) bool {
	if u == "" || len(u) > 1024 {
		return false
	}
	if strings.HasPrefix(u, "/uploads/") {
		// 不能有 .. 回溯：/uploads/../../etc 会跳出上传目录
		return !strings.Contains(u, "..")
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Host == "" {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}
