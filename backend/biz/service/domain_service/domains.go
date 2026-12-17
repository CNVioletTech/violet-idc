package domain_service

import (
	"context"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// loadDomain 取一个域名（tenantID=0 不限租户）。
func loadDomain(ctx context.Context, tenantID, id int64) (*entity.Domain, bool) {
	q := `SELECT * FROM domain_names WHERE id = $1`
	args := []any{id}
	if tenantID > 0 {
		q += ` AND tenant_id = $2`
		args = append(args, tenantID)
	}
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.Domain])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

// DomainView 域名（接口用）。
type DomainView struct {
	entity.Domain
	NameServers    []string `json:"name_servers"`
	RegistrarTitle string   `json:"registrar_title"`
	// DaysLeft 距到期天数（已过期为负）；未生效为 null
	DaysLeft *int `json:"days_left"`
	// Features 所在注册商支持的功能（前端据此显示 / 隐藏解析记录、过户、转移码、赎回）
	Features Features `json:"features"`
	// ContactOwner 持有人名称（模板已删除时为空）
	ContactOwner string `json:"contact_owner"`
	// BusyActions 正在处理中的操作（同类操作不能重复提交）
	BusyActions []string `json:"busy_actions"`
	// RenewPrice 续费价/年（后缀停售或注册商停用时为空）
	RenewPrice string `json:"renew_price,omitempty"`
	// RedeemPrice 赎回价（只在赎回期返回）
	RedeemPrice string `json:"redeem_price,omitempty"`
	TenantName  string `json:"tenant_name,omitempty"`
}

func domainViews(ctx context.Context, list []entity.Domain, withTenant bool) []DomainView {
	out := make([]DomainView, 0, len(list))
	if len(list) == 0 {
		return out
	}
	ids, cids, tids := []int64{}, []int64{}, []int64{}
	for _, d := range list {
		ids = append(ids, d.Id)
		tids = append(tids, d.TenantId)
		if d.ContactId > 0 {
			cids = append(cids, d.ContactId)
		}
	}
	owners := map[int64]string{}
	if len(cids) > 0 {
		if rows, err := globals.DB.Pool.Query(ctx, `SELECT id, owner FROM domain_contacts WHERE id = ANY($1)`, cids); err == nil {
			for rows.Next() {
				var id int64
				var o string
				if rows.Scan(&id, &o) == nil {
					owners[id] = o
				}
			}
			rows.Close()
		}
	}
	busy := map[int64][]string{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT DISTINCT domain_id, action FROM domain_tasks
		WHERE domain_id = ANY($1) AND status IN ('queued','running','polling','suspended')`, ids); err == nil {
		for rows.Next() {
			var id int64
			var a string
			if rows.Scan(&id, &a) == nil {
				busy[id] = append(busy[id], a)
			}
		}
		rows.Close()
	}
	var names map[int64]string
	if withTenant {
		names = tenantNames(ctx, tids)
	}
	s := LoadSettings(ctx)
	idx := suffixIndex(ctx, false)
	regs := map[string]*Registrar{}
	now := nowFn()
	for _, d := range list {
		v := DomainView{Domain: d, NameServers: toStrings(d.NameServers), RegistrarTitle: registrarTitle(d.Registrar),
			ContactOwner: owners[d.ContactId], BusyActions: busy[d.Id]}
		if v.BusyActions == nil {
			v.BusyActions = []string{}
		}
		if exp := time.Time(d.ExpiresAt); !exp.IsZero() {
			n := int(exp.Sub(now).Hours() / 24)
			if exp.Before(now) {
				n = -int(now.Sub(exp).Hours()/24) - 1
			}
			v.DaysLeft = &n
		}
		r, cached := regs[d.Registrar]
		if !cached {
			if rr, ok := registrarForExisting(ctx, d.Registrar); ok {
				r = rr
			}
			regs[d.Registrar] = r
		}
		v.Features = featuresOf(ctx, r)
		if row := idx[d.Suffix]; row != nil && r != nil {
			p := priced(row, s)
			v.RenewPrice = p.Renew
			if d.Status == entity.DomainStatusRedemption && v.Features.Redeem {
				v.RedeemPrice = p.Redeem
			}
		}
		if withTenant {
			v.TenantName = names[d.TenantId]
		}
		out = append(out, v)
	}
	return out
}

// DomainFilter 域名列表筛选。
type DomainFilter struct {
	TenantID     int64
	Keyword      string
	Status       string // 单个状态；"expiring" = 30 天内到期的有效域名
	ExpiringDays int    // >0：N 天内到期
	AutoRenew    *bool
	Registrar    string
	Suffix       string
	Page         int
	Limit        int
	OrderBy      string // expires_at（默认）/ created_at / name
	Admin        bool   // 管理端：带租户名
}

// ListDomains 域名列表（tenantID=0 管理端看全部客户）。失败的注册默认不列（订单里能看到）。
func ListDomains(ctx context.Context, f DomainFilter) ([]DomainView, int64) {
	page, limit := clampPage(f.Page, f.Limit)
	where := []string{}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	if f.TenantID > 0 {
		where = append(where, "tenant_id = "+arg(f.TenantID))
	}
	switch f.Status {
	case "":
		where = append(where, "status <> 'failed'")
	case "expiring":
		where = append(where, "status IN ('active','expired')", "expires_at <= NOW() + INTERVAL '30 days'")
	default:
		where = append(where, "status = "+arg(f.Status))
	}
	if f.ExpiringDays > 0 {
		where = append(where, "expires_at IS NOT NULL", "expires_at <= NOW() + make_interval(days => "+arg(f.ExpiringDays)+")")
	}
	if f.AutoRenew != nil {
		where = append(where, "auto_renew = "+arg(*f.AutoRenew))
	}
	if f.Registrar != "" {
		where = append(where, "registrar = "+arg(f.Registrar))
	}
	if f.Suffix != "" {
		if sfx, err := NormalizeSuffix(f.Suffix); err == nil {
			where = append(where, "suffix = "+arg(sfx))
		}
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		// 转义 \ % _：关键词里的通配符按字面匹配（全局搜索也走这里）
		esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(kw))
		p := arg("%" + esc + "%")
		where = append(where, "(name ILIKE "+p+` ESCAPE '\' OR unicode_name ILIKE `+p+` ESCAPE '\')`)
	}
	cond := "TRUE"
	if len(where) > 0 {
		cond = strings.Join(where, " AND ")
	}
	order := "expires_at ASC NULLS LAST, id DESC"
	switch f.OrderBy {
	case "created_at":
		order = "id DESC"
	case "name":
		order = "name ASC"
	}
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_names WHERE `+cond, args...).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_names WHERE `+cond+` ORDER BY `+order+
		` LIMIT `+itoa(limit)+` OFFSET `+itoa((page-1)*limit), args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "domain list: %v", err)
		return []DomainView{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.Domain])
	if err != nil {
		hlog.CtxWarnf(ctx, "domain list scan: %v", err)
		return []DomainView{}, total
	}
	return domainViews(ctx, list, f.Admin || f.TenantID == 0), total
}

// GetDomain 域名详情。
func GetDomain(ctx context.Context, tenantID, id int64) (*DomainView, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainNotFound)
	}
	v := domainViews(ctx, []entity.Domain{*d}, tenantID == 0)
	return &v[0], nil
}

// Overview 域名产品线总览（客户端首页卡片）。
type Overview struct {
	Total       int `json:"total"`
	Active      int `json:"active"`
	Expiring30  int `json:"expiring_30"` // 30 天内到期
	Expired     int `json:"expired"`
	Redemption  int `json:"redemption"`
	Pending     int `json:"pending"` // 注册 / 转入中
	AutoRenew   int `json:"auto_renew"`
	TasksActive int `json:"tasks_active"` // 处理中的上游操作
	Contacts    int `json:"contacts"`
	ContactsOK  int `json:"contacts_approved"` // 至少在一个注册商审核通过的模板
}

// GetOverview 总览数字。
func GetOverview(ctx context.Context, tenantID int64) Overview {
	var o Overview
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT
		COUNT(*) FILTER (WHERE status NOT IN ('failed','deleted')),
		COUNT(*) FILTER (WHERE status = 'active'),
		COUNT(*) FILTER (WHERE status IN ('active','expired') AND expires_at <= NOW() + INTERVAL '30 days'),
		COUNT(*) FILTER (WHERE status = 'expired'),
		COUNT(*) FILTER (WHERE status = 'redemption'),
		COUNT(*) FILTER (WHERE status IN ('pending','transferring')),
		COUNT(*) FILTER (WHERE auto_renew AND status IN ('active','expired'))
		FROM domain_names WHERE tenant_id = $1`, tenantID).Scan(&o.Total, &o.Active, &o.Expiring30, &o.Expired, &o.Redemption, &o.Pending, &o.AutoRenew)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_tasks WHERE tenant_id = $1 AND status IN ('queued','running','polling','suspended')`, tenantID).Scan(&o.TasksActive)
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*),
		COUNT(*) FILTER (WHERE EXISTS (SELECT 1 FROM domain_contact_registrars r WHERE r.contact_id = c.id AND r.status = 'approved'))
		FROM domain_contacts c WHERE c.tenant_id = $1 AND c.deleted_at IS NULL`, tenantID).Scan(&o.Contacts, &o.ContactsOK)
	return o
}

// SearchTenantDomains 按关键词查本客户的域名（给顶栏全局搜索接搜索源用）。
func SearchTenantDomains(ctx context.Context, tenantID int64, keyword string, limit int) []DomainView {
	if tenantID <= 0 || strings.TrimSpace(keyword) == "" {
		return []DomainView{}
	}
	if limit <= 0 || limit > 20 {
		limit = 10
	}
	list, _ := ListDomains(ctx, DomainFilter{TenantID: tenantID, Keyword: keyword, Limit: limit, OrderBy: "name"})
	return list
}

// BatchResult 批量操作里一个域名的结果。
type BatchResult struct {
	Id      int64  `json:"id"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Code    int    `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	TaskID  int64  `json:"task_id,omitempty"`
}

func liveStatus(st string) bool {
	return st == entity.DomainStatusActive || st == entity.DomainStatusExpired
}

// SetAutoRenew 批量开关自动续费。
func SetAutoRenew(ctx context.Context, tenantID int64, ids []int64, enabled bool) ([]BatchResult, *Err) {
	if len(ids) == 0 || len(ids) > 200 {
		return nil, failf(code.DomainInvalidRequest, "一次 1–200 个")
	}
	out := []BatchResult{}
	for _, id := range dedupIDs(ids) {
		d, ok := loadDomain(ctx, tenantID, id)
		if !ok {
			out = append(out, BatchResult{Id: id, Code: code.DomainNotFound, Message: "域名不存在"})
			continue
		}
		if d.Status == entity.DomainStatusFailed || d.Status == entity.DomainStatusDeleted {
			out = append(out, BatchResult{Id: id, Name: d.Name, Code: code.DomainStatusInvalid, Message: "域名已失效"})
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET auto_renew = $2, updated_at = NOW() WHERE id = $1`, id, enabled); err != nil {
			out = append(out, BatchResult{Id: id, Name: d.Name, Code: code.DomainSaveFailed, Message: err.Error()})
			continue
		}
		out = append(out, BatchResult{Id: id, Name: d.Name, OK: true})
	}
	return out, nil
}

func dedupIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// hasBusy 该域名有没有同类操作在处理中。
func hasBusy(ctx context.Context, domainID int64, actions ...string) bool {
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_tasks WHERE domain_id = $1 AND action = ANY($2)
		AND status IN ('queued','running','polling','suspended')`, domainID, actions).Scan(&n)
	return n > 0
}

// createTask 建一个不挂订单的任务（改 DNS、过户）。
func createTask(ctx context.Context, d *entity.Domain, action string, req map[string]any, actor Actor) (int64, error) {
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO domain_tasks (task_no, tenant_id, domain_id, registrar, action, name, status,
		request, next_run_at, actor_type, actor_id, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,'queued',$7::jsonb,NOW(),$8,$9,NOW(),NOW()) RETURNING id`,
		newTaskNo(), d.TenantId, d.Id, d.Registrar, action, d.Name, jsonStr(req), actor.Type, actor.ID).Scan(&id)
	return id, err
}

// SetNameServers 批量修改 DNS 服务器。mode=default 改回注册商默认 DNS；custom 时 nameServers 2–8 个。
func SetNameServers(ctx context.Context, tenantID int64, ids []int64, mode string, nameServers []string, actor Actor) ([]BatchResult, *Err) {
	if len(ids) == 0 || len(ids) > 200 {
		return nil, failf(code.DomainInvalidRequest, "一次 1–200 个")
	}
	mode = nonEmpty(strings.TrimSpace(mode), "custom")
	var ns []string
	switch mode {
	case "default":
		ns = []string{}
	case "custom":
		var good bool
		if ns, good = normalizeNameServers(nameServers); !good {
			return nil, fail(code.DomainNameServersInvalid)
		}
	default:
		return nil, fail(code.DomainNameServersInvalid)
	}
	out := []BatchResult{}
	for _, id := range dedupIDs(ids) {
		d, ok := loadDomain(ctx, tenantID, id)
		if !ok {
			out = append(out, BatchResult{Id: id, Code: code.DomainNotFound, Message: "域名不存在"})
			continue
		}
		res := BatchResult{Id: id, Name: d.Name}
		switch {
		case !liveStatus(d.Status):
			res.Code, res.Message = code.DomainStatusInvalid, "当前状态不能修改 DNS"
		case hasBusy(ctx, d.Id, entity.DomainActionNameServers):
			res.Code, res.Message = code.DomainTaskBusy, "已有修改 DNS 的操作在处理"
		default:
			if _, rok := registrarForExisting(ctx, d.Registrar); !rok {
				res.Code, res.Message = code.DomainRegistrarNotFound, "注册商暂不可用"
				break
			}
			tid, err := createTask(ctx, d, entity.DomainActionNameServers, map[string]any{"dns_mode": mode, "name_servers": ns}, actor)
			if err != nil {
				res.Code, res.Message = code.DomainSaveFailed, err.Error()
				break
			}
			res.OK, res.TaskID = true, tid
		}
		out = append(out, res)
	}
	KickTasks(ctx)
	return out, nil
}

// ChangeContact 过户：换持有人模板（新模板须在该注册商审核通过）。
func ChangeContact(ctx context.Context, tenantID, id, contactID int64, actor Actor) (int64, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return 0, fail(code.DomainNotFound)
	}
	if !liveStatus(d.Status) {
		return 0, fail(code.DomainStatusInvalid)
	}
	r, rok := registrarForExisting(ctx, d.Registrar)
	if !rok {
		return 0, fail(code.DomainRegistrarNotFound)
	}
	if !plugin.RegistrarSupports(ctx, r.P, "change_contact") {
		return 0, fail(code.DomainFeatureUnsupported)
	}
	if contactID == d.ContactId {
		return 0, failf(code.DomainInvalidRequest, "新模板与当前持有人相同")
	}
	if _, ok := loadContact(ctx, d.TenantId, contactID); !ok {
		return 0, fail(code.DomainContactNotFound)
	}
	if up, st := approvedUpstream(ctx, d.TenantId, contactID, d.Registrar); up == "" {
		return 0, failf(code.DomainContactNotApproved, "所选模板在「%s」的实名状态为%s", r.Title, contactStatusLabel(st))
	}
	if hasBusy(ctx, d.Id, entity.DomainActionChangeContact) {
		return 0, fail(code.DomainTaskBusy)
	}
	tid, err := createTask(ctx, d, entity.DomainActionChangeContact, map[string]any{"contact_id": contactID}, actor)
	if err != nil {
		return 0, failf(code.DomainSaveFailed, "%v", err)
	}
	KickTasks(ctx)
	return tid, nil
}

func transferOut(ctx context.Context, d *entity.Domain) (plugin.RegistrarTransferOut, *Err) {
	r, ok := registrarForExisting(ctx, d.Registrar)
	if !ok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	if !plugin.RegistrarSupports(ctx, r.P, "transfer_out") {
		return nil, fail(code.DomainFeatureUnsupported)
	}
	return r.P.(plugin.RegistrarTransferOut), nil
}

// SetLock 开关注册商锁（同步）。
func SetLock(ctx context.Context, tenantID, id int64, locked bool) *Err {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return fail(code.DomainNotFound)
	}
	if !liveStatus(d.Status) {
		return fail(code.DomainStatusInvalid)
	}
	tp, e := transferOut(ctx, d)
	if e != nil {
		return e
	}
	if err := tp.SetTransferLock(ctx, d.Name, locked); err != nil {
		return upstreamErr(err)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET locked = $2, updated_at = NOW() WHERE id = $1`, id, locked)
	return nil
}

// GetAuthCode 取转移码（同步，不落库）。域名须已解锁。
func GetAuthCode(ctx context.Context, tenantID, id int64) (string, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return "", fail(code.DomainNotFound)
	}
	if !liveStatus(d.Status) {
		return "", fail(code.DomainStatusInvalid)
	}
	tp, e := transferOut(ctx, d)
	if e != nil {
		return "", e
	}
	c, err := tp.AuthCode(ctx, d.Name)
	if err != nil {
		return "", upstreamErr(err)
	}
	return c, nil
}

func upstreamErr(err error) *Err {
	if errors.Is(err, plugin.ErrRegistrarUnsupported) {
		return fail(code.DomainFeatureUnsupported)
	}
	if c, _ := plugin.RegistrarErrorCode(err); c == plugin.RegErrUnsupported {
		return failf(code.DomainFeatureUnsupported, "%v", err)
	}
	return failf(code.DomainOperationFailed, "%v", err)
}

// ---------------------------------------------------------------- 解析记录

var (
	recordTypes = map[string]bool{"A": true, "AAAA": true, "CNAME": true, "MX": true, "TXT": true, "NS": true, "CAA": true, "SRV": true}
	hostLabelRe = regexp.MustCompile(`^(@|\*|(\*\.)?[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*)$`)
)

func dnsOf(ctx context.Context, d *entity.Domain) (plugin.RegistrarDNS, *Err) {
	r, ok := registrarForExisting(ctx, d.Registrar)
	if !ok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	if !plugin.RegistrarSupports(ctx, r.P, "dns") {
		return nil, fail(code.DomainFeatureUnsupported)
	}
	return r.P.(plugin.RegistrarDNS), nil
}

// validateRecord 解析记录基本校验（上游还会再校验一遍）。
func validateRecord(rec *plugin.DNSRecord) *Err {
	rec.Type = strings.ToUpper(strings.TrimSpace(rec.Type))
	rec.Host = strings.ToLower(strings.TrimSpace(rec.Host))
	rec.Value = strings.TrimSpace(rec.Value)
	if rec.Host == "" {
		rec.Host = "@"
	}
	if !recordTypes[rec.Type] {
		return failf(code.DomainRecordInvalid, "不支持的记录类型 %s", rec.Type)
	}
	if !hostLabelRe.MatchString(rec.Host) || len(rec.Host) > 200 {
		return failf(code.DomainRecordInvalid, "主机记录格式不正确")
	}
	if rec.Value == "" || len(rec.Value) > 1024 {
		return failf(code.DomainRecordInvalid, "记录值不能为空")
	}
	switch rec.Type {
	case "A":
		if ip := net.ParseIP(rec.Value); ip == nil || ip.To4() == nil {
			return failf(code.DomainRecordInvalid, "A 记录的值应为 IPv4 地址")
		}
	case "AAAA":
		if ip := net.ParseIP(rec.Value); ip == nil || ip.To4() != nil {
			return failf(code.DomainRecordInvalid, "AAAA 记录的值应为 IPv6 地址")
		}
	case "CNAME", "NS", "MX":
		if !ValidHostname(rec.Value) {
			return failf(code.DomainRecordInvalid, "%s 记录的值应为主机名", rec.Type)
		}
	}
	if rec.Type == "MX" && (rec.Priority < 0 || rec.Priority > 65535) {
		return failf(code.DomainRecordInvalid, "MX 优先级 0–65535")
	}
	if rec.TTL != 0 && (rec.TTL < 60 || rec.TTL > 86400) {
		return failf(code.DomainRecordInvalid, "TTL 60–86400 秒")
	}
	return nil
}

// ListRecords 解析记录。
func ListRecords(ctx context.Context, tenantID, id int64) ([]plugin.DNSRecord, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainNotFound)
	}
	dp, e := dnsOf(ctx, d)
	if e != nil {
		return nil, e
	}
	list, err := dp.ListRecords(ctx, d.Name)
	if err != nil {
		return nil, upstreamErr(err)
	}
	if list == nil {
		list = []plugin.DNSRecord{}
	}
	return list, nil
}

// AddRecord 加一条解析记录。
func AddRecord(ctx context.Context, tenantID, id int64, rec plugin.DNSRecord) (*plugin.DNSRecord, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainNotFound)
	}
	if !liveStatus(d.Status) {
		return nil, fail(code.DomainStatusInvalid)
	}
	if e := validateRecord(&rec); e != nil {
		return nil, e
	}
	dp, e := dnsOf(ctx, d)
	if e != nil {
		return nil, e
	}
	rec.ID = ""
	out, err := dp.AddRecord(ctx, d.Name, rec)
	if err != nil {
		return nil, upstreamErr(err)
	}
	return out, nil
}

// UpdateRecord 改一条解析记录。
func UpdateRecord(ctx context.Context, tenantID, id int64, rec plugin.DNSRecord) *Err {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return fail(code.DomainNotFound)
	}
	if !liveStatus(d.Status) {
		return fail(code.DomainStatusInvalid)
	}
	if strings.TrimSpace(rec.ID) == "" {
		return failf(code.DomainRecordInvalid, "缺少记录 id")
	}
	if e := validateRecord(&rec); e != nil {
		return e
	}
	dp, e := dnsOf(ctx, d)
	if e != nil {
		return e
	}
	if err := dp.UpdateRecord(ctx, d.Name, rec); err != nil {
		return upstreamErr(err)
	}
	return nil
}

// DeleteRecord 删一条解析记录。
func DeleteRecord(ctx context.Context, tenantID, id int64, recordID string) *Err {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return fail(code.DomainNotFound)
	}
	dp, e := dnsOf(ctx, d)
	if e != nil {
		return e
	}
	if err := dp.DeleteRecord(ctx, d.Name, strings.TrimSpace(recordID)); err != nil {
		return upstreamErr(err)
	}
	return nil
}

// ---------------------------------------------------------------- 同步

// SyncDomain 从上游拉一次域名状态（到期时间、DNS、锁定、是否赎回期）。
func SyncDomain(ctx context.Context, tenantID, id int64) (*DomainView, *Err) {
	d, ok := loadDomain(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainNotFound)
	}
	if d.Status == entity.DomainStatusPending || d.Status == entity.DomainStatusTransferring || d.Status == entity.DomainStatusFailed {
		return nil, failf(code.DomainStatusInvalid, "注册/转入还没完成，结果以任务为准")
	}
	r, rok := registrarForExisting(ctx, d.Registrar)
	if !rok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	info, err := r.P.Describe(ctx, d.Name)
	if err != nil {
		return nil, failf(code.DomainSyncFailed, "%v", err)
	}
	applyInfo(ctx, d, info)
	return GetDomain(ctx, tenantID, id)
}

// applyInfo 把上游信息写回本地。状态按到期时间与赎回标记推：上游说赎回期就是赎回期。
func applyInfo(ctx context.Context, d *entity.Domain, info *plugin.DomainInfo) {
	if info == nil {
		return
	}
	s := LoadSettings(ctx)
	exp := time.Time(d.ExpiresAt)
	if !info.ExpiresAt.IsZero() {
		exp = info.ExpiresAt
	}
	status := localStatus(d.Status, exp, info, s)
	locked := d.Locked
	if info.Locked != nil {
		locked = *info.Locked
	}
	ns := toStrings(d.NameServers)
	if len(info.NameServers) > 0 {
		ns = info.NameServers
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET status = $2, live = ($2 NOT IN ('failed','deleted')), expires_at = $3, locked = $4, name_servers = $5::jsonb,
		upstream_status = $6, registered_at = COALESCE(registered_at, $7), last_synced_at = NOW(), updated_at = NOW() WHERE id = $1`,
		d.Id, status, nullTime(exp), locked, jsonStr(nonNilStrings(ns)), upstreamStatus(info), nullTime(info.RegisteredAt)); err != nil {
		hlog.CtxWarnf(ctx, "domain sync %s: %v", d.Name, err)
	}
}

// localStatus 本地状态：上游给了赎回标记听上游的；否则按到期时间 + 宽限期 / 赎回期推算。
func localStatus(cur string, exp time.Time, info *plugin.DomainInfo, s Settings) string {
	if cur == entity.DomainStatusFailed || cur == entity.DomainStatusPending || cur == entity.DomainStatusTransferring {
		return cur
	}
	if info != nil {
		if strings.EqualFold(info.Status, "deleted") {
			return entity.DomainStatusDeleted
		}
		if info.Redemption {
			return entity.DomainStatusRedemption
		}
	}
	if exp.IsZero() {
		return cur
	}
	now := nowFn()
	switch {
	case !now.After(exp):
		return entity.DomainStatusActive
	case now.Before(exp.AddDate(0, 0, s.GraceDays)):
		return entity.DomainStatusExpired
	case now.Before(exp.AddDate(0, 0, s.GraceDays+s.RedemptionDays)):
		return entity.DomainStatusRedemption
	}
	return entity.DomainStatusDeleted
}
