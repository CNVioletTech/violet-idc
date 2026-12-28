// Package ticketattach_service 工单附件。
//
// 格式（由本包定）：
//   - 上传：POST multipart，单个文件，图片（jpg/jpeg/png/gif/webp）或常见文档
//     （pdf/doc/docx/xls/xlsx/ppt/pptx/txt/csv/zip/rar），大小与数量上限后台可配；
//   - 新建工单 / 回复时，attachments 字段传附件 ID 数组的 JSON 串，如 "[12,13]"；
//   - 读工单时，TicketInfo.attachments（正文）与 TicketReplyInfo.attachments（每条回复）
//     是附件对象数组的 JSON 串：[{"id":12,"name":"截图.png","size":20480,"mime":"image/png","kind":"image"}]；
//   - 下载不给公开地址：带登录态的下载接口，或现签的 5 分钟短链（给 <img> 预览用）。
//
// 存储复用 globals.StorageClient（本地 / OSS），键放在 private/tickets/ 下；
// 本地存储的 /uploads 静态服务对 private/ 一律 404，OSS 桶里的对象经签名 GET 读回。
package ticketattach_service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/cron"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/storage"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// 配置键（config 表，后台「系统配置」页可改）。
const (
	SettingMaxMB    = "ticket.attachment_max_mb"
	SettingMaxCount = "ticket.attachment_max_count"
	defaultMaxMB    = 3
	defaultMaxCount = 5
	maxMaxMB        = 100
	maxMaxCount     = 20
	// multipartOverhead 请求体上限里要给 multipart 包装留的余量。
	multipartOverhead = 64 << 10
	// maxPendingPerDay 同一个人 24 小时内最多攒多少个还没挂到工单上的附件（防止把存储当网盘刷）。
	maxPendingPerDay = 60
	// pendingTTL 上传后多久还没挂到工单上就清掉。
	pendingTTL = 7 * 24 * time.Hour
	// LinkTTL 下载短链有效期。
	LinkTTL = 5 * time.Minute
)

func init() {
	configrows.Rows = append(configrows.Rows,
		configrows.Row{Key: SettingMaxMB, Value: strconv.Itoa(defaultMaxMB), Title: "工单附件大小上限(MB)",
			Desc: "单个附件最大多少 MB；不能超过服务器请求体上限", Group: "工单"},
		configrows.Row{Key: SettingMaxCount, Value: strconv.Itoa(defaultMaxCount), Title: "工单附件数量上限",
			Desc: "新建工单或一条回复最多带几个附件，1-20", Group: "工单"},
	)
}

// Uploader 上传 / 绑定附件的人。
type Uploader struct {
	Type     string // user / admin
	ID       int64
	TenantID int64 // 仅 user
}

// Meta 一个附件对外的样子（工单详情里展示、上传接口返回）。
type Meta struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
	Kind string `json:"kind"` // image / file
}

// Policy 当前生效的限制（前端上传前先校验一遍）。
type Policy struct {
	MaxSizeBytes int64    `json:"max_size_bytes"`
	MaxSizeMB    int      `json:"max_size_mb"`
	MaxCount     int      `json:"max_count"`
	ImageExts    []string `json:"image_exts"`
	DocExts      []string `json:"doc_exts"`
}

func cfgInt(ctx context.Context, key string, def, lo, hi int) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, key)))
	if err != nil || n < lo || n > hi {
		return def
	}
	return n
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, strings.TrimPrefix(k, "."))
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// CurrentPolicy 生效的限制：配置值，再被服务器请求体上限压一道（超了请求根本进不来）。
func CurrentPolicy(ctx context.Context) Policy {
	mb := cfgInt(ctx, SettingMaxMB, defaultMaxMB, 1, maxMaxMB)
	max := int64(mb) << 20
	if globals.Cfg != nil && globals.Cfg.Server.MaxRequestBodySize > 0 {
		if lim := int64(globals.Cfg.Server.MaxRequestBodySize) - multipartOverhead; lim > 0 && lim < max {
			max = lim
		}
	}
	return Policy{
		MaxSizeBytes: max, MaxSizeMB: mb,
		MaxCount:  cfgInt(ctx, SettingMaxCount, defaultMaxCount, 1, maxMaxCount),
		ImageExts: sortedKeys(storage.AllowedImageTypes), DocExts: sortedKeys(storage.AllowedDocTypes),
	}
}

// Settings 后台可调设置。
type Settings struct {
	MaxSizeMB int `json:"max_size_mb"`
	MaxCount  int `json:"max_count"`
}

// SaveSettings 写设置。
func SaveSettings(ctx context.Context, s Settings) int {
	if s.MaxSizeMB < 1 || s.MaxSizeMB > maxMaxMB || s.MaxCount < 1 || s.MaxCount > maxMaxCount {
		return code.TicketAttachmentSettingsInvalid
	}
	for _, kv := range [][2]string{{SettingMaxMB, strconv.Itoa(s.MaxSizeMB)}, {SettingMaxCount, strconv.Itoa(s.MaxCount)}} {
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO config (key, value, description, title, user_visible, config_group, type, sort_order)
			VALUES ($1, $2, '', $1, false, '工单', 'text', 0)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, deleted_at = NULL, updated_at = NOW()`, kv[0], kv[1]); err != nil {
			hlog.CtxErrorf(ctx, "ticket attachment: save settings: %v", err)
			return code.TicketAttachmentUploadFailed
		}
	}
	return code.Success
}

// ==================== 上传 ====================

func cleanName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		ext := filepath.Ext(name)
		name = string(r[:200-utf8.RuneCountInString(ext)]) + ext
	}
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	return name
}

// Upload 收一个附件（还没挂到工单上）。
func Upload(ctx context.Context, up Uploader, fh *multipart.FileHeader) (*Meta, int) {
	if up.ID <= 0 || (up.Type == "user" && up.TenantID <= 0) || (up.Type != "user" && up.Type != "admin") {
		return nil, code.TicketAttachmentIdentityMissing
	}
	if fh == nil {
		return nil, code.TicketAttachmentMissing
	}
	pol := CurrentPolicy(ctx)
	if fh.Size <= 0 {
		return nil, code.TicketAttachmentMissing
	}
	if fh.Size > pol.MaxSizeBytes {
		return nil, code.TicketAttachmentTooLarge
	}
	name := cleanName(fh.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	if !storage.IsAllowedType(name, storage.AllowedImageTypes, storage.AllowedDocTypes) {
		return nil, code.TicketAttachmentTypeInvalid
	}
	if globals.StorageClient == nil {
		return nil, code.TicketAttachmentUploadFailed
	}
	var pending int
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM ticket_attachments
		 WHERE uploader_type = $1 AND uploader_id = $2 AND status = 0 AND created_at > NOW() - INTERVAL '1 day'`,
		up.Type, up.ID).Scan(&pending)
	if pending >= maxPendingPerDay {
		return nil, code.TicketAttachmentTooMany
	}

	src, err := fh.Open()
	if err != nil {
		return nil, code.TicketAttachmentUploadFailed
	}
	defer src.Close()
	kind, mime := "file", storage.DocMimeByExt[ext]
	if storage.AllowedImageTypes[ext] {
		// 图片按魔数认真实类型：改个扩展名的 HTML 进不来
		head := make([]byte, storage.ImageHeadLen)
		n, rErr := io.ReadFull(src, head)
		if rErr != nil && rErr != io.ErrUnexpectedEOF && rErr != io.EOF {
			return nil, code.TicketAttachmentUploadFailed
		}
		sniffed := storage.SniffImageExt(head[:n])
		if sniffed == "" {
			return nil, code.TicketAttachmentTypeInvalid
		}
		if !storage.MatchesExt(sniffed, ext) {
			ext = sniffed
			name = strings.TrimSuffix(name, filepath.Ext(name)) + ext
		}
		kind, mime = "image", storage.ImageMimeByExt[ext]
		seeker, ok := src.(io.Seeker)
		if !ok {
			return nil, code.TicketAttachmentUploadFailed
		}
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return nil, code.TicketAttachmentUploadFailed
		}
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	now := time.Now()
	key := fmt.Sprintf("%stickets/%d/%02d/%02d/%s%s", storage.PrivatePrefix, now.Year(), now.Month(), now.Day(), uuid.New().String(), ext)
	info, err := globals.StorageClient.Upload(ctx, key, src, fh.Size, mime)
	if err != nil {
		hlog.CtxErrorf(ctx, "ticket attachment: store: %v", err)
		return nil, code.TicketAttachmentUploadFailed
	}
	size := fh.Size
	if info != nil && info.Size > 0 {
		size = info.Size
	}
	m := &Meta{Name: name, Size: size, Mime: mime, Kind: kind}
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO ticket_attachments (tenant_id, uploader_type, uploader_id, file_name, storage_key, size, mime, kind, status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 0, NOW()) RETURNING id`,
		up.TenantID, up.Type, up.ID, name, key, size, mime, kind).Scan(&m.Id); err != nil {
		hlog.CtxErrorf(ctx, "ticket attachment: insert: %v", err)
		_ = globals.StorageClient.Delete(ctx, key)
		return nil, code.TicketAttachmentUploadFailed
	}
	return m, code.Success
}

// ==================== 绑定（新建工单 / 回复时） ====================

// ParseIDs 解析 attachments 字段。
//
// 返回 isNew=false 表示不是本包的格式（空串，或老的 [{name,url,size}] 写法），
// 调用方按原逻辑处理；isNew=true 时 ok=false 表示格式不对。
func ParseIDs(raw string) (ids []int64, isNew bool, ok bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false, true
	}
	var list []any
	if err := sonic.UnmarshalString(raw, &list); err != nil {
		return nil, false, true // 不是数组：交给老逻辑（它会丢弃）
	}
	if len(list) == 0 {
		return nil, true, true
	}
	seen := map[int64]bool{}
	for _, it := range list {
		var id int64
		switch v := it.(type) {
		case float64:
			id = int64(v)
		case string:
			id, _ = strconv.ParseInt(v, 10, 64)
		case map[string]any:
			if _, hasURL := v["url"]; hasURL {
				if _, hasID := v["id"]; !hasID {
					return nil, false, true // 老格式
				}
			}
			if f, isNum := v["id"].(float64); isNum {
				id = int64(f)
			}
		default:
			return nil, true, false
		}
		if id <= 0 {
			return nil, true, false
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, true, true
}

// Claim 校验这批附件能不能挂：数量不超限、都存在、都还没挂过、都是这个人上传的。
// 只读不改；真正挂上去用 Bind。
func Claim(ctx context.Context, up Uploader, ids []int64) ([]Meta, int) {
	if len(ids) == 0 {
		return []Meta{}, code.Success
	}
	if len(ids) > CurrentPolicy(ctx).MaxCount {
		return nil, code.TicketAttachmentTooMany
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, file_name, size, mime, kind FROM ticket_attachments
		 WHERE id = ANY($1) AND status = 0 AND uploader_type = $2 AND uploader_id = $3
		   AND ($2 <> 'user' OR tenant_id = $4)`, ids, up.Type, up.ID, up.TenantID)
	if err != nil {
		hlog.CtxWarnf(ctx, "ticket attachment: claim: %v", err)
		return nil, code.TicketAttachmentInvalid
	}
	defer rows.Close()
	byID := map[int64]Meta{}
	for rows.Next() {
		var m Meta
		if rows.Scan(&m.Id, &m.Name, &m.Size, &m.Mime, &m.Kind) == nil {
			byID[m.Id] = m
		}
	}
	out := make([]Meta, 0, len(ids))
	for _, id := range ids {
		m, ok := byID[id]
		if !ok {
			return nil, code.TicketAttachmentInvalid
		}
		out = append(out, m)
	}
	return out, code.Success
}

// Bind 把已 Claim 过的附件挂到工单正文（replyID=0）或某条回复上。
func Bind(ctx context.Context, up Uploader, ticketID, tenantID, replyID int64, ids []int64) int {
	if len(ids) == 0 {
		return code.Success
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE ticket_attachments
		   SET status = 1, ticket_id = $2, reply_id = $3, tenant_id = $4, bound_at = NOW()
		 WHERE id = ANY($1) AND status = 0 AND uploader_type = $5 AND uploader_id = $6`,
		ids, ticketID, replyID, tenantID, up.Type, up.ID)
	if err != nil {
		hlog.CtxErrorf(ctx, "ticket attachment: bind ticket=%d reply=%d: %v", ticketID, replyID, err)
		return code.TicketAttachmentInvalid
	}
	if int(tag.RowsAffected()) != len(ids) {
		// 只可能是同一批附件被并发挂到了两处：记一笔，已挂上的保持不动
		hlog.CtxWarnf(ctx, "ticket attachment: bind ticket=%d reply=%d: want %d bound %d", ticketID, replyID, len(ids), tag.RowsAffected())
	}
	return code.Success
}

// Snapshot 回复行 attachments 列里存的展示快照。
func Snapshot(metas []Meta) any {
	if len(metas) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(metas))
	for _, m := range metas {
		out = append(out, map[string]any{"id": m.Id, "name": m.Name, "size": m.Size, "mime": m.Mime, "kind": m.Kind})
	}
	return out
}

// ForTicket 一张工单的全部附件，按回复分组（0 = 正文）。
func ForTicket(ctx context.Context, ticketID int64) map[int64][]Meta {
	out := map[int64][]Meta{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, reply_id, file_name, size, mime, kind FROM ticket_attachments
		 WHERE ticket_id = $1 AND status = 1 ORDER BY id`, ticketID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m Meta
		var reply int64
		if rows.Scan(&m.Id, &reply, &m.Name, &m.Size, &m.Mime, &m.Kind) == nil {
			out[reply] = append(out[reply], m)
		}
	}
	return out
}

// JSON 附件列表 → 前端约定的 JSON 串（空 = ""）。
func JSON(metas []Meta) string {
	if len(metas) == 0 {
		return ""
	}
	s, err := sonic.MarshalString(metas)
	if err != nil {
		return ""
	}
	return s
}

// ==================== 下载 ====================

// UserViewer 客户侧查看人。
type UserViewer struct {
	TenantID        int64
	UserID          int64
	SeesWholeTenant bool // 所有者 / 管理员子账号；受限子账号只能看自己提的工单
}

func load(ctx context.Context, id int64) (*entity.TicketAttachment, error) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM ticket_attachments WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	row, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.TicketAttachment])
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// CheckUser 客户能不能看这个附件：
//   - 已挂到工单上：工单属于本租户、不是平台内部单，受限子账号还得是自己提的；
//   - 还没挂上：只有上传人自己（上传后、提交前预览）。
//
// 看不了一律回"不存在"，不暴露附件 ID 是否有效。
func CheckUser(ctx context.Context, v UserViewer, id int64) (*entity.TicketAttachment, int) {
	if v.TenantID <= 0 || v.UserID <= 0 {
		return nil, code.TicketAttachmentIdentityMissing
	}
	a, err := load(ctx, id)
	if err != nil {
		return nil, code.TicketAttachmentNotFound
	}
	if a.Status != entity.TicketAttachmentBound {
		if a.UploaderType == "user" && a.UploaderId == v.UserID && a.TenantId == v.TenantID {
			return a, code.Success
		}
		return nil, code.TicketAttachmentNotFound
	}
	var tenantID, ownerID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id, user_id FROM tickets WHERE id = $1 AND deleted_at IS NULL AND `+repo.CustomerTicketSQL("related_type"),
		a.TicketId).Scan(&tenantID, &ownerID); err != nil {
		return nil, code.TicketAttachmentNotFound
	}
	if tenantID != v.TenantID || (!v.SeesWholeTenant && ownerID != v.UserID) {
		return nil, code.TicketAttachmentNotFound
	}
	return a, code.Success
}

// CheckAdmin 管理员能不能看（接口权限点由 handler 先卡）：已挂上的看工单在不在；
// 还没挂上的只有上传的那位管理员自己能看。
func CheckAdmin(ctx context.Context, adminID, id int64) (*entity.TicketAttachment, int) {
	a, err := load(ctx, id)
	if err != nil {
		return nil, code.TicketAttachmentNotFound
	}
	if a.Status != entity.TicketAttachmentBound {
		if a.UploaderType == "admin" && a.UploaderId == adminID {
			return a, code.Success
		}
		return nil, code.TicketAttachmentNotFound
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM tickets WHERE id = $1 AND deleted_at IS NULL`, a.TicketId).Scan(&n); err != nil {
		return nil, code.TicketAttachmentNotFound
	}
	return a, code.Success
}

// Open 从存储读出附件内容。调用方负责 Close。
func Open(ctx context.Context, a *entity.TicketAttachment) (io.ReadCloser, int) {
	op, ok := globals.StorageClient.(storage.Opener)
	if !ok || op == nil {
		return nil, code.TicketAttachmentReadFailed
	}
	r, err := op.Open(ctx, a.StorageKey)
	if err != nil {
		hlog.CtxWarnf(ctx, "ticket attachment: open id=%d: %v", a.Id, err)
		return nil, code.TicketAttachmentReadFailed
	}
	return r, code.Success
}

// ==================== 下载短链 ====================

// 短链令牌：base64url( id(8) | exp(8) ) + "." + base64url( HMAC-SHA256(key, 前半段) )。
// 签发前已经按调用人做过权限校验；令牌只证明"5 分钟内有人有权看这个附件"，
// 泄露的影响窗口就是这 5 分钟。密钥从用户 JWT 密钥派生，换 JWT 密钥即全部作废。
func linkKey() []byte {
	secret := ""
	if globals.Cfg != nil {
		secret = globals.Cfg.Security.JWT.Secret
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("smart.ticket-attachment-link.v1"))
	return mac.Sum(nil)
}

// SignLink 签一个短链令牌。
func SignLink(id int64, now time.Time) (token string, expiresAt time.Time) {
	expiresAt = now.Add(LinkTTL)
	var buf [16]byte
	binary.BigEndian.PutUint64(buf[:8], uint64(id))
	binary.BigEndian.PutUint64(buf[8:], uint64(expiresAt.Unix()))
	payload := base64.RawURLEncoding.EncodeToString(buf[:])
	mac := hmac.New(sha256.New, linkKey())
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), expiresAt
}

// ErrLinkInvalid 令牌不对或已过期。
var ErrLinkInvalid = errors.New("invalid or expired link")

// VerifyLink 验短链令牌，返回附件 ID。
func VerifyLink(token string, now time.Time) (int64, error) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok {
		return 0, ErrLinkInvalid
	}
	mac := hmac.New(sha256.New, linkKey())
	mac.Write([]byte(payload))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(want, got) {
		return 0, ErrLinkInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || len(raw) != 16 {
		return 0, ErrLinkInvalid
	}
	id := int64(binary.BigEndian.Uint64(raw[:8]))
	exp := int64(binary.BigEndian.Uint64(raw[8:]))
	if id <= 0 || now.Unix() > exp {
		return 0, ErrLinkInvalid
	}
	return id, nil
}

// LoadByID 短链下载用：令牌验过之后按 ID 取。
func LoadByID(ctx context.Context, id int64) (*entity.TicketAttachment, int) {
	a, err := load(ctx, id)
	if err != nil {
		return nil, code.TicketAttachmentNotFound
	}
	return a, code.Success
}

// ==================== 清理 ====================

// CleanupPending 删掉上传 7 天还没挂到工单上的附件（库记录 + 存储文件）。返回清理条数。
func CleanupPending(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		DELETE FROM ticket_attachments
		 WHERE id IN (SELECT id FROM ticket_attachments WHERE status = 0 AND created_at < $1 LIMIT 500)
		RETURNING storage_key`, time.Now().Add(-pendingTTL))
	if err != nil {
		hlog.CtxWarnf(ctx, "ticket attachment: cleanup: %v", err)
		return 0
	}
	var keys []string
	for rows.Next() {
		var k string
		if rows.Scan(&k) == nil {
			keys = append(keys, k)
		}
	}
	rows.Close()
	if globals.StorageClient != nil {
		for _, k := range keys {
			if err := globals.StorageClient.Delete(ctx, k); err != nil {
				hlog.CtxWarnf(ctx, "ticket attachment: cleanup delete %s: %v", k, err)
			}
		}
	}
	return len(keys)
}

// RegisterJobs 把附件清理挂到应用调度器上（随应用统一启停）。
//
//	ticket_attachment_cleanup  每 6 小时  删掉上传 7 天还没挂到工单上的附件（库记录 + 存储文件）
//
// 多副本同时跑也安全：DELETE ... RETURNING 各自删到的是不同的行，存储删除是幂等的。
func RegisterJobs(s *cron.Scheduler) []string {
	if s == nil {
		return nil
	}
	const name = "ticket_attachment_cleanup"
	if err := s.AddJob(name, "0 30 */6 * * *", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if n := CleanupPending(ctx); n > 0 {
			hlog.CtxInfof(ctx, "%s: removed %d", name, n)
		}
	}); err != nil {
		hlog.Errorf("ticket attachment jobs: register %s: %v", name, err)
		return nil
	}
	return []string{name}
}
