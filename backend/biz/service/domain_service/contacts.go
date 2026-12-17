package domain_service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 持有人信息模板与实名：
//   - 平台存一份持有人资料；对每个注册商各建一份上游模板、各自过实名（domain_contact_registrars）。
//   - 证件照只在提交时经过内存转交上游，**不落盘**；证件号只存掩码。
//   - 只有在某注册商审核通过（approved）的模板，才能用来在该注册商注册 / 转入 / 过户。
//   - 提交过实名的模板「持有人、类型、证件」锁定不能改（上游审的就是这些）；改联系方式不受影响。

// ContactInput 新建 / 修改模板的资料。
type ContactInput struct {
	Alias     string `json:"alias"`
	Type      string `json:"type"`
	Owner     string `json:"owner"`
	OwnerEn   string `json:"owner_en"`
	Contact   string `json:"contact"`
	ContactEn string `json:"contact_en"`
	Country   string `json:"country"`
	Province  string `json:"province"`
	City      string `json:"city"`
	Address   string `json:"address"`
	AddressEn string `json:"address_en"`
	Zip       string `json:"zip"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	IdType    string `json:"id_type"`
	IdNumber  string `json:"id_number"` // 只用来生成掩码；提交实名时要再填一次
}

// ContactRegView 模板在一个注册商的状态。
type ContactRegView struct {
	Registrar      string   `json:"registrar"`
	RegistrarTitle string   `json:"registrar_title"`
	Status         string   `json:"status"` // draft / pending / approved / rejected
	Reason         string   `json:"reason"`
	SubmittedAt    string   `json:"submitted_at,omitempty"`
	ReviewedAt     string   `json:"reviewed_at,omitempty"`
	NeedDocuments  bool     `json:"need_documents"` // 该注册商要交证件照
	DocumentKinds  []string `json:"document_kinds"` // 该类型持有人要交哪几种证件
}

// ContactView 模板（含各注册商状态与使用数）。
type ContactView struct {
	entity.DomainContact
	Registrars  []ContactRegView `json:"registrars"`
	DomainCount int              `json:"domain_count"`
	// Usable 至少在一个已启用的注册商审核通过
	Usable bool `json:"usable"`
	// TenantName 管理端列表用
	TenantName string `json:"tenant_name,omitempty"`
}

var (
	phoneRe   = regexp.MustCompile(`^\+?[0-9][0-9.\- ]{5,30}$`)
	countryRe = regexp.MustCompile(`^[A-Z]{2}$`)
	zipRe     = regexp.MustCompile(`^[0-9A-Za-z\- ]{0,16}$`)
)

func trimAll(in *ContactInput) {
	for _, p := range []*string{&in.Alias, &in.Type, &in.Owner, &in.OwnerEn, &in.Contact, &in.ContactEn,
		&in.Country, &in.Province, &in.City, &in.Address, &in.AddressEn, &in.Zip, &in.Phone, &in.Email, &in.IdType, &in.IdNumber} {
		*p = strings.TrimSpace(*p)
	}
	in.Country = strings.ToUpper(in.Country)
	if in.Country == "" {
		in.Country = "CN"
	}
	in.Type = strings.ToLower(in.Type)
}

func validateContact(in *ContactInput) *Err {
	trimAll(in)
	bad := func(msg string) *Err { return failf(code.DomainContactInvalid, "%s", msg) }
	if in.Type != plugin.ContactPersonal && in.Type != plugin.ContactEnterprise {
		return bad("持有人类型只能是个人或企业")
	}
	if in.Owner == "" || utf8.RuneCountInString(in.Owner) > 64 {
		return bad("请填写持有人（个人姓名或企业名称）")
	}
	if in.Type == plugin.ContactEnterprise && in.Contact == "" {
		return bad("企业模板请填写联系人")
	}
	if in.Contact == "" {
		in.Contact = in.Owner
	}
	if !countryRe.MatchString(in.Country) {
		return bad("国家请填两位代码，如 CN")
	}
	if in.Province == "" || in.City == "" || in.Address == "" {
		return bad("请填写省、市和详细地址")
	}
	if !phoneRe.MatchString(in.Phone) {
		return bad("电话格式不正确")
	}
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email {
		return bad("邮箱格式不正确")
	}
	if !zipRe.MatchString(in.Zip) {
		return bad("邮编格式不正确")
	}
	for _, f := range []string{in.Alias, in.OwnerEn, in.ContactEn, in.Province, in.City} {
		if utf8.RuneCountInString(f) > 64 {
			return bad("单项内容太长")
		}
	}
	if utf8.RuneCountInString(in.Address) > 120 || utf8.RuneCountInString(in.AddressEn) > 200 {
		return bad("地址太长")
	}
	if in.IdType == "" {
		if in.Type == plugin.ContactEnterprise {
			in.IdType = "business_license"
		} else {
			in.IdType = "id_card"
		}
	}
	if len(in.IdType) > 32 || len(in.IdNumber) > 64 {
		return bad("证件信息太长")
	}
	return nil
}

// maskID 证件号掩码：留前 3 后 4。
func maskID(id string) string {
	id = strings.TrimSpace(id)
	r := []rune(id)
	switch {
	case len(r) == 0:
		return ""
	case len(r) <= 7:
		return string(r[:1]) + strings.Repeat("*", len(r)-1)
	}
	return string(r[:3]) + strings.Repeat("*", len(r)-7) + string(r[len(r)-4:])
}

func loadContact(ctx context.Context, tenantID, id int64) (*entity.DomainContact, bool) {
	q := `SELECT * FROM domain_contacts WHERE id = $1 AND deleted_at IS NULL`
	args := []any{id}
	if tenantID > 0 {
		q += ` AND tenant_id = $2`
		args = append(args, tenantID)
	}
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainContact])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

func loadContactRegs(ctx context.Context, contactIDs []int64) map[int64][]entity.DomainContactRegistrar {
	out := map[int64][]entity.DomainContactRegistrar{}
	if len(contactIDs) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_contact_registrars WHERE contact_id = ANY($1) ORDER BY id`, contactIDs)
	if err != nil {
		return out
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainContactRegistrar])
	if err != nil {
		return out
	}
	for _, r := range list {
		out[r.ContactId] = append(out[r.ContactId], r)
	}
	return out
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

// contactViews 组装视图：已启用的注册商每个都给一行（没提交过的是 draft），
// 另外把提交过但插件已停用的注册商也列出来（状态如实给）。
func contactViews(ctx context.Context, list []entity.DomainContact) []ContactView {
	ids := make([]int64, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.Id)
	}
	regs := loadContactRegs(ctx, ids)
	counts := map[int64]int{}
	if len(ids) > 0 {
		if rows, err := globals.DB.Pool.Query(ctx, `SELECT contact_id, COUNT(*) FROM domain_names
			WHERE contact_id = ANY($1) AND status NOT IN ('failed','deleted') GROUP BY contact_id`, ids); err == nil {
			for rows.Next() {
				var id int64
				var n int
				if rows.Scan(&id, &n) == nil {
					counts[id] = n
				}
			}
			rows.Close()
		}
	}
	enabled := enabledRegistrars(ctx)
	out := make([]ContactView, 0, len(list))
	for _, c := range list {
		v := ContactView{DomainContact: c, Registrars: []ContactRegView{}, DomainCount: counts[c.Id]}
		have := map[string]entity.DomainContactRegistrar{}
		for _, r := range regs[c.Id] {
			have[r.Registrar] = r
		}
		seen := map[string]bool{}
		for _, r := range enabled {
			seen[r.Name] = true
			rv := ContactRegView{Registrar: r.Name, RegistrarTitle: r.Title, Status: entity.ContactRegDraft,
				NeedDocuments: r.Info.Features.ContactVerification, DocumentKinds: r.Info.DocumentKinds[c.Type]}
			if rv.DocumentKinds == nil {
				rv.DocumentKinds = []string{}
			}
			if row, ok := have[r.Name]; ok {
				rv.Status, rv.Reason = row.Status, row.Reason
				rv.SubmittedAt, rv.ReviewedAt = fmtTime(time.Time(row.SubmittedAt)), fmtTime(time.Time(row.ReviewedAt))
			}
			if rv.Status == entity.ContactRegApproved {
				v.Usable = true
			}
			v.Registrars = append(v.Registrars, rv)
		}
		for name, row := range have {
			if seen[name] {
				continue
			}
			v.Registrars = append(v.Registrars, ContactRegView{Registrar: name, RegistrarTitle: registrarTitle(name),
				Status: row.Status, Reason: row.Reason, SubmittedAt: fmtTime(time.Time(row.SubmittedAt)),
				ReviewedAt: fmtTime(time.Time(row.ReviewedAt)), DocumentKinds: []string{}})
		}
		out = append(out, v)
	}
	return out
}

// ListContacts 租户的全部模板。
func ListContacts(ctx context.Context, tenantID int64) []ContactView {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_contacts WHERE tenant_id = $1 AND deleted_at IS NULL ORDER BY id DESC`, tenantID)
	if err != nil {
		return []ContactView{}
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainContact])
	if err != nil {
		return []ContactView{}
	}
	return contactViews(ctx, list)
}

// GetContact 一个模板。
func GetContact(ctx context.Context, tenantID, id int64) (*ContactView, *Err) {
	c, ok := loadContact(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainContactNotFound)
	}
	v := contactViews(ctx, []entity.DomainContact{*c})
	return &v[0], nil
}

// CreateContact 新建模板。
func CreateContact(ctx context.Context, tenantID int64, in ContactInput) (*ContactView, *Err) {
	if e := validateContact(&in); e != nil {
		return nil, e
	}
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_contacts WHERE tenant_id = $1 AND deleted_at IS NULL`, tenantID).Scan(&n)
	if n >= 50 {
		return nil, failf(code.DomainContactInvalid, "模板最多 50 个")
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `INSERT INTO domain_contacts
		(tenant_id, alias, type, owner, owner_en, contact, contact_en, country, province, city, address, address_en,
		 zip, phone, email, id_type, id_number_masked, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,NOW(),NOW()) RETURNING id`,
		tenantID, in.Alias, in.Type, in.Owner, in.OwnerEn, in.Contact, in.ContactEn, in.Country, in.Province, in.City,
		in.Address, in.AddressEn, in.Zip, in.Phone, in.Email, in.IdType, maskID(in.IdNumber)).Scan(&id)
	if err != nil {
		return nil, failf(code.DomainSaveFailed, "%v", err)
	}
	return GetContact(ctx, tenantID, id)
}

// UpdateContact 修改模板。已锁定的模板改持有人 / 类型 / 证件会被拒绝。
func UpdateContact(ctx context.Context, tenantID, id int64, in ContactInput) (*ContactView, *Err) {
	cur, ok := loadContact(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainContactNotFound)
	}
	if e := validateContact(&in); e != nil {
		return nil, e
	}
	masked := cur.IdNumberMasked
	if in.IdNumber != "" {
		masked = maskID(in.IdNumber)
	}
	if cur.Locked {
		if in.Type != cur.Type || in.Owner != cur.Owner || in.IdType != cur.IdType || masked != cur.IdNumberMasked {
			return nil, fail(code.DomainContactLocked)
		}
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_contacts SET alias=$3, type=$4, owner=$5, owner_en=$6,
		contact=$7, contact_en=$8, country=$9, province=$10, city=$11, address=$12, address_en=$13, zip=$14, phone=$15,
		email=$16, id_type=$17, id_number_masked=$18, updated_at=NOW() WHERE id=$1 AND tenant_id=$2`,
		id, tenantID, in.Alias, in.Type, in.Owner, in.OwnerEn, in.Contact, in.ContactEn, in.Country, in.Province,
		in.City, in.Address, in.AddressEn, in.Zip, in.Phone, in.Email, in.IdType, masked); err != nil {
		return nil, failf(code.DomainSaveFailed, "%v", err)
	}
	return GetContact(ctx, tenantID, id)
}

// DeleteContact 删除模板（软删）。被有效域名用着的不能删。
func DeleteContact(ctx context.Context, tenantID, id int64) *Err {
	if _, ok := loadContact(ctx, tenantID, id); !ok {
		return fail(code.DomainContactNotFound)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_names WHERE contact_id = $1 AND status NOT IN ('failed','deleted')`, id).Scan(&n)
	if n > 0 {
		return failf(code.DomainContactInUse, "有 %d 个域名在用这个模板", n)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_contacts SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1 AND tenant_id = $2`, id, tenantID); err != nil {
		return failf(code.DomainSaveFailed, "%v", err)
	}
	return nil
}

// Document 一张证件照（接口层已解码）。
type Document struct {
	Kind     string
	Filename string
	MimeType string
	Data     []byte
}

const (
	maxDocBytes = 2 << 20 // 单张 2 MB
	maxDocs     = 4
)

var allowedDocKinds = map[string]bool{"id_front": true, "id_back": true, "license": true, "other": true}
var allowedMimes = map[string]bool{"image/jpeg": true, "image/png": true, "application/pdf": true}

// sniffMime 按文件头判断类型（不信前端给的 mime）。
func sniffMime(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png"
	case len(b) >= 5 && string(b[:5]) == "%PDF-":
		return "application/pdf"
	}
	return ""
}

// SubmitContactReq 提交实名。
type SubmitContactReq struct {
	Registrar string
	IdNumber  string // 证件号（必填，只转交上游，不落库）
	Documents []Document
}

// SubmitContact 把模板连同实名资料提交到一个注册商。证件照只在本函数内存里，返回后即丢弃。
func SubmitContact(ctx context.Context, tenantID, id int64, req SubmitContactReq) (*ContactView, *Err) {
	c, ok := loadContact(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainContactNotFound)
	}
	r, ok := registrar(ctx, req.Registrar)
	if !ok {
		return nil, fail(code.DomainRegistrarNotFound)
	}
	idNo := strings.TrimSpace(req.IdNumber)
	if idNo == "" {
		return nil, failf(code.DomainContactInvalid, "请填写证件号码")
	}
	if c.IdNumberMasked != "" && maskID(idNo) != c.IdNumberMasked {
		return nil, failf(code.DomainContactInvalid, "证件号码与模板里填的不一致")
	}
	if len(req.Documents) > maxDocs {
		return nil, failf(code.DomainDocumentInvalid, "证件照最多 %d 张", maxDocs)
	}
	docs := make([]plugin.ContactDocument, 0, len(req.Documents))
	kinds := map[string]bool{}
	for _, d := range req.Documents {
		if !allowedDocKinds[d.Kind] {
			return nil, failf(code.DomainDocumentInvalid, "证件类型 %q 不认识", d.Kind)
		}
		if len(d.Data) == 0 || len(d.Data) > maxDocBytes {
			return nil, failf(code.DomainDocumentInvalid, "单张证件照不能超过 2MB")
		}
		mt := sniffMime(d.Data)
		if !allowedMimes[mt] {
			return nil, failf(code.DomainDocumentInvalid, "证件照只支持 JPG、PNG、PDF")
		}
		kinds[d.Kind] = true
		docs = append(docs, plugin.ContactDocument{Kind: d.Kind, Filename: d.Filename, MimeType: mt, Data: d.Data})
	}
	if r.Info.Features.ContactVerification {
		need := r.Info.DocumentKinds[c.Type]
		for _, k := range need {
			if !kinds[k] {
				return nil, failf(code.DomainDocumentInvalid, "该注册商要求上传：%s", docKindLabels(need))
			}
		}
		if len(need) == 0 && len(docs) == 0 {
			return nil, failf(code.DomainDocumentInvalid, "请上传证件照")
		}
	}
	// 已有的上游模板编号：重新提交时带上（驳回后补资料）
	var upstreamID, curStatus string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT upstream_id, status FROM domain_contact_registrars WHERE contact_id = $1 AND registrar = $2`,
		id, req.Registrar).Scan(&upstreamID, &curStatus)
	if curStatus == entity.ContactRegPending {
		return nil, failf(code.DomainContactSubmitFailed, "该注册商正在审核，请等结果出来再提交")
	}
	if curStatus == entity.ContactRegApproved {
		return nil, failf(code.DomainContactSubmitFailed, "该注册商已审核通过，无需再提交")
	}
	res, err := r.P.SubmitContact(ctx, plugin.ContactSubmission{
		Ref: fmt.Sprintf("C%d", c.Id), UpstreamID: upstreamID, Documents: docs,
		Profile: plugin.ContactProfile{Type: c.Type, Owner: c.Owner, OwnerEn: c.OwnerEn, Contact: c.Contact,
			ContactEn: c.ContactEn, Country: c.Country, Province: c.Province, City: c.City, Address: c.Address,
			AddressEn: c.AddressEn, Zip: c.Zip, Phone: c.Phone, Email: c.Email, IDType: c.IdType, IDNumber: idNo},
	})
	// 证件照用完立刻清掉引用（Data 切片随 req 一起被回收；这里显式断开，防止后续代码误用）
	for i := range docs {
		docs[i].Data = nil
	}
	if err != nil {
		hlog.CtxWarnf(ctx, "domain contact submit: contact=%d registrar=%s: %v", id, req.Registrar, err)
		return nil, failf(code.DomainContactSubmitFailed, "%v", err)
	}
	if e := saveContactReg(ctx, c, req.Registrar, res, true); e != nil {
		return nil, e
	}
	// 提交过实名就锁定关键资料；顺手把掩码补上（老模板可能没填证件号）
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_contacts SET locked = true,
		id_number_masked = CASE WHEN id_number_masked = '' THEN $2 ELSE id_number_masked END, updated_at = NOW() WHERE id = $1`,
		id, maskID(idNo))
	return GetContact(ctx, tenantID, id)
}

func docKindLabels(kinds []string) string {
	labels := map[string]string{"id_front": "证件正面", "id_back": "证件反面", "license": "营业执照", "other": "其它材料"}
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		if l, ok := labels[k]; ok {
			out = append(out, l)
		} else {
			out = append(out, k)
		}
	}
	return strings.Join(out, "、")
}

// saveContactReg 写一个注册商的模板状态。
func saveContactReg(ctx context.Context, c *entity.DomainContact, registrarName string, res *plugin.ContactResult, submitted bool) *Err {
	st := mapContactStatus(res.Status)
	var reviewed any
	if st == entity.ContactRegApproved || st == entity.ContactRegRejected {
		reviewed = time.Now()
	}
	var prev string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status FROM domain_contact_registrars WHERE contact_id = $1 AND registrar = $2`,
		c.Id, registrarName).Scan(&prev)
	_, err := globals.DB.Pool.Exec(ctx, `INSERT INTO domain_contact_registrars
		(contact_id, tenant_id, registrar, upstream_id, status, reason, submitted_at, reviewed_at, checked_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, CASE WHEN $8 THEN NOW() END, $7, NOW(), NOW(), NOW())
		ON CONFLICT (contact_id, registrar) DO UPDATE SET upstream_id = EXCLUDED.upstream_id, status = EXCLUDED.status,
		    reason = EXCLUDED.reason,
		    submitted_at = CASE WHEN $8 THEN NOW() ELSE domain_contact_registrars.submitted_at END,
		    reviewed_at = COALESCE(EXCLUDED.reviewed_at, CASE WHEN $8 THEN NULL ELSE domain_contact_registrars.reviewed_at END),
		    checked_at = NOW(), updated_at = NOW()`,
		c.Id, c.TenantId, registrarName, res.UpstreamID, st, res.Reason, reviewed, submitted)
	if err != nil {
		return failf(code.DomainSaveFailed, "%v", err)
	}
	if prev != st && (st == entity.ContactRegApproved || st == entity.ContactRegRejected) {
		notifyContactReviewed(ctx, c, registrarName, st, res.Reason)
	}
	return nil
}

func mapContactStatus(s string) string {
	switch s {
	case plugin.ContactStatusApproved:
		return entity.ContactRegApproved
	case plugin.ContactStatusRejected:
		return entity.ContactRegRejected
	}
	return entity.ContactRegPending
}

// RefreshContact 立即向上游查一次审核中的模板（tenantID=0 表示管理端，不限租户）。
func RefreshContact(ctx context.Context, tenantID, id int64) (*ContactView, *Err) {
	c, ok := loadContact(ctx, tenantID, id)
	if !ok {
		return nil, fail(code.DomainContactNotFound)
	}
	var firstErr error
	for _, row := range loadContactRegs(ctx, []int64{id})[id] {
		if row.Status != entity.ContactRegPending || row.UpstreamId == "" {
			continue
		}
		if err := refreshContactReg(ctx, c, &row); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	v, e := GetContact(ctx, c.TenantId, id)
	if e != nil {
		return nil, e
	}
	if firstErr != nil {
		return v, failf(code.DomainOperationFailed, "%v", firstErr)
	}
	return v, nil
}

func refreshContactReg(ctx context.Context, c *entity.DomainContact, row *entity.DomainContactRegistrar) error {
	r, ok := registrar(ctx, row.Registrar)
	if !ok {
		return errors.New("注册商插件" + globals.PluginManager.OffReason(row.Registrar) + "：" + row.Registrar)
	}
	res, err := r.P.QueryContact(ctx, row.UpstreamId)
	if err != nil {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_contact_registrars SET checked_at = NOW(), updated_at = NOW() WHERE id = $1`, row.Id)
		return err
	}
	if res.UpstreamID == "" {
		res.UpstreamID = row.UpstreamId
	}
	if e := saveContactReg(ctx, c, row.Registrar, res, false); e != nil {
		return e
	}
	return nil
}

// PollPendingContacts 定时任务：查审核中的模板（每次最多 100 个，按最久没查的先查）。
func PollPendingContacts(ctx context.Context) int {
	if !dbReady() {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM domain_contact_registrars
		WHERE status = 'pending' AND upstream_id <> '' AND (checked_at IS NULL OR checked_at < NOW() - INTERVAL '4 minutes')
		ORDER BY checked_at NULLS FIRST LIMIT 100`)
	if err != nil {
		return 0
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainContactRegistrar])
	if err != nil {
		return 0
	}
	n := 0
	for i := range list {
		c, ok := loadContact(ctx, 0, list[i].ContactId)
		if !ok {
			continue
		}
		if err := refreshContactReg(ctx, c, &list[i]); err != nil {
			hlog.CtxWarnf(ctx, "domain contact poll: contact=%d registrar=%s: %v", c.Id, list[i].Registrar, err)
			continue
		}
		n++
	}
	return n
}

// approvedUpstream 模板在某注册商审核通过时返回上游编号。
func approvedUpstream(ctx context.Context, tenantID, contactID int64, registrarName string) (string, string) {
	var upstream, status string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT r.upstream_id, r.status FROM domain_contact_registrars r
		JOIN domain_contacts c ON c.id = r.contact_id AND c.deleted_at IS NULL
		WHERE r.contact_id = $1 AND r.registrar = $2 AND c.tenant_id = $3`, contactID, registrarName, tenantID).Scan(&upstream, &status)
	if err != nil {
		return "", entity.ContactRegDraft
	}
	if status != entity.ContactRegApproved {
		return "", status
	}
	return upstream, status
}

// hasApprovedContact 租户有没有在这些注册商**全部**审核通过的模板（有任意一个就行）。
func hasApprovedContact(ctx context.Context, tenantID int64, registrars []string) bool {
	if len(registrars) == 0 {
		return true
	}
	var n int
	err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_contacts c
		WHERE c.tenant_id = $1 AND c.deleted_at IS NULL
		  AND (SELECT COUNT(DISTINCT r.registrar) FROM domain_contact_registrars r
		       WHERE r.contact_id = c.id AND r.status = 'approved' AND r.registrar = ANY($2)) = $3`,
		tenantID, registrars, len(registrars)).Scan(&n)
	return err == nil && n > 0
}

// AdminContactFilter 管理端模板列表筛选。
type AdminContactFilter struct {
	TenantID  int64
	Keyword   string
	Registrar string
	Status    string // 某注册商的状态：draft / pending / approved / rejected
	Page      int
	Limit     int
}

// AdminListContacts 全部客户的模板（含各注册商审核状态）。
func AdminListContacts(ctx context.Context, f AdminContactFilter) ([]ContactView, int64) {
	page, limit := clampPage(f.Page, f.Limit)
	where := []string{"c.deleted_at IS NULL"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	if f.TenantID > 0 {
		where = append(where, "c.tenant_id = "+arg(f.TenantID))
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		p := arg("%" + kw + "%")
		where = append(where, "(c.owner ILIKE "+p+" OR c.alias ILIKE "+p+" OR c.email ILIKE "+p+" OR c.phone ILIKE "+p+")")
	}
	if f.Status != "" {
		if f.Status == entity.ContactRegDraft {
			sub := "SELECT 1 FROM domain_contact_registrars r WHERE r.contact_id = c.id"
			if f.Registrar != "" {
				sub += " AND r.registrar = " + arg(f.Registrar)
			}
			where = append(where, "NOT EXISTS ("+sub+")")
		} else {
			sub := "SELECT 1 FROM domain_contact_registrars r WHERE r.contact_id = c.id AND r.status = " + arg(f.Status)
			if f.Registrar != "" {
				sub += " AND r.registrar = " + arg(f.Registrar)
			}
			where = append(where, "EXISTS ("+sub+")")
		}
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_contacts c WHERE `+cond, args...).Scan(&total)
	rows, err := globals.DB.Pool.Query(ctx, `SELECT c.* FROM domain_contacts c WHERE `+cond+
		` ORDER BY c.id DESC LIMIT `+itoa(limit)+` OFFSET `+itoa((page-1)*limit), args...)
	if err != nil {
		return []ContactView{}, total
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainContact])
	if err != nil {
		return []ContactView{}, total
	}
	views := contactViews(ctx, list)
	names := tenantNames(ctx, func() []int64 {
		ids := make([]int64, 0, len(list))
		for _, c := range list {
			ids = append(ids, c.TenantId)
		}
		return ids
	}())
	for i := range views {
		views[i].TenantName = names[views[i].TenantId]
	}
	return views, total
}

// tenantNames 租户 id → 名称（管理端列表用）。
func tenantNames(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT id, COALESCE(name, '') FROM tenants WHERE id = ANY($1)`, ids)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n string
		if rows.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

func clampPage(page, limit int) (int, int) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if page > 100000 {
		page = 100000
	}
	return page, limit
}
