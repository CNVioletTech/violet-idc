package realname_service

// 「实名认证 › 全部记录」（2.6.0.0，需求表 #12 第 3 条，商业版）：所有客户的实名状态，能按状态筛、能看信息。
//
// 和待审列表（audit.go ListPending）同一套打码：证件号一律掩码后出库，全量号只走带独立权限点、
// 写审计日志的两条调证接口（full_cert.go）。设置状态复用两版共用的 POST /admin/tenants/:id/real-name-status。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
)

// RecordChange 最近一次后台手工设置实名状态（tenant_real_name_logs 一行）。
type RecordChange struct {
	Id         int64  `json:"id"`
	TenantId   int64  `json:"tenant_id"`
	FromStatus int16  `json:"from_status"`
	ToStatus   int16  `json:"to_status"`
	Reason     string `json:"reason"`
	AdminId    int64  `json:"admin_id"`
	AdminName  string `json:"admin_name"`
	Source     string `json:"source"`
	Ip         string `json:"ip"`
	CreatedAt  string `json:"created_at"`
}

// RecordItem 全部记录的一行。
type RecordItem struct {
	TenantId       int64  `json:"tenant_id"`
	TenantName     string `json:"tenant_name"`
	TenantType     int16  `json:"tenant_type"` // 1个人 2企业
	UserId         int64  `json:"user_id"`
	Username       string `json:"username"`
	ContactPhone   string `json:"contact_phone"`
	ContactEmail   string `json:"contact_email"`
	CompanyName    string `json:"company_name"`
	RealNameStatus int16  `json:"real_name_status"`
	// RealNameInfo / Extra 提交的实名材料（JSON 原文，证件号已打码）；没有时为空串。
	RealNameInfo string `json:"real_name_info"`
	Extra        string `json:"extra"`
	UpdatedAt    string `json:"updated_at"`
	// Latest 最近一条核验流水（打码）；没有为 null。
	Latest *Verification `json:"latest"`
	// LastChange 最近一次后台手工设置；没有为 null。
	LastChange *RecordChange `json:"last_change"`
}

// RecordFilter 全部记录的筛选条件。
type RecordFilter struct {
	// Status -1 = 全部；0/1/2/3 只看这个状态
	Status     int
	Keyword    string
	TenantType int // 0 = 不限；1 个人 2 企业
	Page       int
	Limit      int
}

// RecordsResult 全部记录的结果：list + count 与普通分页同形，多一个各状态人数。
type RecordsResult struct {
	List  []RecordItem `json:"list"`
	Count int64        `json:"count"`
	// StatusCounts 各状态人数（"0".."3"），不受 Status 筛选影响、受关键词 / 类型影响
	StatusCounts map[string]int64 `json:"status_counts"`
}

// ListRecords 全部客户的实名状态。
func ListRecords(ctx context.Context, f RecordFilter) (*RecordsResult, error) {
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 20
	}
	out := &RecordsResult{List: []RecordItem{}, StatusCounts: map[string]int64{"0": 0, "1": 0, "2": 0, "3": 0}}

	// 公共条件：关键词（租户名 / 企业名 / 电话 / 邮箱 / 用户名，纯数字另按租户 ID 精确匹配）+ 类型
	kw := strings.TrimSpace(f.Keyword)
	var kwID int64
	if n, err := strconv.ParseInt(kw, 10, 64); err == nil && n > 0 {
		kwID = n
	}
	args := []any{kw, "%" + kw + "%", kwID, f.TenantType}
	where := `
		 WHERE t.deleted_at IS NULL
		   AND ($1 = '' OR t.name ILIKE $2 OR COALESCE(t.company_name,'') ILIKE $2
		        OR COALESCE(t.contact_phone,'') ILIKE $2 OR COALESCE(t.contact_email,'') ILIKE $2
		        OR COALESCE(u.username,'') ILIKE $2 OR t.id = $3)
		   AND ($4 = 0 OR t.type = $4)`
	from := ` FROM tenants t LEFT JOIN users u ON u.id = t.user_id`

	rows, err := globals.DB.Pool.Query(ctx, `SELECT t.real_name_status, COUNT(*)`+from+where+` GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st int16
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		out.StatusCounts[strconv.Itoa(int(st))] = n
		if f.Status < 0 {
			out.Count += n
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if f.Status >= 0 {
		out.Count = out.StatusCounts[strconv.Itoa(f.Status)]
	}
	if out.Count == 0 {
		return out, nil
	}

	args = append(args, f.Status, f.Limit, (f.Page-1)*f.Limit)
	rows, err = globals.DB.Pool.Query(ctx, `
		SELECT t.id, t.name, t.type, t.user_id, COALESCE(u.username,''),
		       COALESCE(t.contact_phone,''), COALESCE(t.contact_email,''), COALESCE(t.company_name,''),
		       t.real_name_status, COALESCE(t.real_name_info::text,''), COALESCE(t.extra::text,''),
		       to_char(t.updated_at, 'YYYY-MM-DD HH24:MI:SS')`+
		from+where+`
		   AND ($5 < 0 OR t.real_name_status = $5)
		 ORDER BY t.updated_at DESC, t.id DESC
		 LIMIT $6 OFFSET $7`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		// 时间一律在库里按会话时区格式化（与客户日志同一口径），同一行里几个时间不会差出时区
		var it RecordItem
		if err := rows.Scan(&it.TenantId, &it.TenantName, &it.TenantType, &it.UserId, &it.Username,
			&it.ContactPhone, &it.ContactEmail, &it.CompanyName,
			&it.RealNameStatus, &it.RealNameInfo, &it.Extra, &it.UpdatedAt); err != nil {
			return nil, err
		}
		// 与待审列表同一套打码：全量号只走调证接口
		it.RealNameInfo = MaskInfoJSON(it.RealNameInfo)
		it.Extra = MaskInfoJSON(it.Extra)
		out.List = append(out.List, it)
		ids = append(ids, it.TenantId)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	latest, err := latestVerifications(ctx, ids)
	if err != nil {
		return nil, err
	}
	changes, err := lastChanges(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out.List {
		out.List[i].Latest = latest[out.List[i].TenantId]
		out.List[i].LastChange = changes[out.List[i].TenantId]
	}
	return out, nil
}

// latestVerifications 一批租户各自最近一条核验流水（打码，带 has_full_cert）。
func latestVerifications(ctx context.Context, tenantIDs []int64) (map[int64]*Verification, error) {
	out := map[int64]*Verification{}
	if len(tenantIDs) == 0 {
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT ON (tenant_id) id, tenant_id, source, provider,
		       COALESCE(certify_id,''), COALESCE(cert_name,''), COALESCE(cert_no_mask,''),
		       status, COALESCE(reason,''), reviewed_by,
		       COALESCE(to_char(finished_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       COALESCE(to_char(created_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
		       (cert_no_enc IS NOT NULL AND octet_length(cert_no_enc) > 0)
		  FROM real_name_verifications
		 WHERE tenant_id = ANY($1)
		 ORDER BY tenant_id, id DESC`, tenantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Verification
		if err := rows.Scan(&v.Id, &v.TenantId, &v.Source, &v.Provider,
			&v.CertifyId, &v.CertName, &v.CertNoMask, &v.Status, &v.Reason,
			&v.ReviewedBy, &v.FinishedAt, &v.CreatedAt, &v.HasFullCert); err != nil {
			return nil, err
		}
		out[v.TenantId] = &v
	}
	return out, rows.Err()
}

// lastChanges 一批租户各自最近一次后台手工设置实名状态。
func lastChanges(ctx context.Context, tenantIDs []int64) (map[int64]*RecordChange, error) {
	out := map[int64]*RecordChange{}
	if len(tenantIDs) == 0 {
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT ON (tenant_id) id, tenant_id, from_status, to_status, reason,
		       admin_id, admin_name, source, ip, to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
		  FROM tenant_real_name_logs
		 WHERE tenant_id = ANY($1)
		 ORDER BY tenant_id, id DESC`, tenantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c RecordChange
		if err := rows.Scan(&c.Id, &c.TenantId, &c.FromStatus, &c.ToStatus, &c.Reason,
			&c.AdminId, &c.AdminName, &c.Source, &c.Ip, &c.CreatedAt); err != nil {
			return nil, err
		}
		out[c.TenantId] = &c
	}
	return out, rows.Err()
}
