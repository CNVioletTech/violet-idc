package realname_service

// 管理端「查看完整证件信息」——调证通道。
//
// ============ 为什么要有这条通道 ============
//
// 老板原话：「如果用户触及到法律问题，需要配合公安调证」。国内 IDC 按《网络安全法》
// 有留存用户真实身份信息、并在公安机关依法调取时予以协助的义务。只存掩码时
// 调证请求来了平台交不出东西，这条通道就是那个交付口。
//
// ============ 为什么每次查看都必须写审计日志 ============
//
// 这条日志的价值是**双向**的，两个方向都是平台自己的利益：
//
//	对外：公安调证时能拿出「谁在什么时候、按什么流程调取了哪条记录」的完整链条，
//	      证明平台是依法配合而不是随意翻客户资料。
//	对内：员工倒卖客户身份信息时，能把每一次调取指认到具体的操作员账号和时间。
//	      没有日志，平台既没法定位内鬼，也**无法自证清白**——出了泄露事件，
//	      "不是我们内部流出的"这句话就变成一句没有证据的辩解。
//
// 所以写日志失败 = 拒绝返回全量号（见 FullCert 里的顺序）：没有留痕的调取
// 恰好就是上面这两个场景里最要命的那种，宁可这次查不到，也不能留一次无痕调取。
//
// ============ 为什么用 operation_records 而不是新建一张审计表 ============
//
// 选现有的操作日志机制，理由：
//  1. 字段已经够用且语义对得上：user_id(→admins 有外键) = 谁、created_at = 何时、
//     module/description/params/url = 查了哪个租户/核验单、ip/browser = 从哪查的。
//     新建表要重造一遍同样的列，没有一列是 operation_records 装不下的。
//  2. **管理端已经有「系统管理 → 操作日志」页**（/system/operation-records，
//     后端 admin_operation_record_service 有列表/详情/删除）。调证时能直接按
//     module='realname' 筛出来导出；新建表要连带做一套查询页，否则日志写了没人看得到。
//  3. 保留策略、备份、脱敏口径跟着操作日志走一份，不用维护第二套。
//
// 唯一要小心的点：params 里**绝不能写全量证件号**——审计日志本身会被更多人看到
// （操作日志页的权限比 realname:view_full 宽），把号写进日志等于绕过整套权限设计。
// 所以 params 只记核验单 id / 租户 id，description 记动作。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// AuditModuleRealName 审计日志的 module 取值，调证时按它筛。
const AuditModuleRealName = "realname"

// ErrVerificationNotFound 核验单不存在。
var ErrVerificationNotFound = errors.New("realname: 核验单不存在")

// ErrFullCertUnavailable 该核验单没有留存全量证件号。
//
// 两种情况会撞上：本功能上线**之前**建的历史记录（当时只存掩码，
// 按老板要求不回填假数据），以及人工审批路径的流水（用户传的是 JSON 材料，
// 压根没走过证件号这条路）。这两种都不是错误，要给管理员一句能看懂的解释，
// 而不是笼统的"查询失败"让他反复重试。
var ErrFullCertUnavailable = errors.New("realname: 该核验单未留存全量证件号")

// FullCertView 完整证件信息。**只经由 AdminFullCert 返回，绝不出现在任何用户端接口。**
type FullCertView struct {
	VerificationId int64  `json:"verification_id"`
	TenantId       int64  `json:"tenant_id"`
	TenantName     string `json:"tenant_name,omitempty"`
	Provider       string `json:"provider"`
	Source         int16  `json:"source"`
	Status         int16  `json:"status"`
	CertName       string `json:"cert_name,omitempty"`
	// CertNo 全量证件号明文。
	CertNo     string `json:"cert_no"`
	CertNoMask string `json:"cert_no_mask,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	// AuditLogId 本次查看写下的审计日志 id，回给前端是为了让"这次查看已留痕"
	// 变成界面上看得见的事实，而不是一句口头承诺。
	AuditLogId int64 `json:"audit_log_id"`
}

// AuditContext 审计要素，由 handler 从请求上下文里取好传进来。
// service 不 import hertz 的身份中间件（会成环），也不该自己去解 JWT。
type AuditContext struct {
	// AdminId 操作员 id（utils.CurrentAdminID）。为 0 时 FullCert 直接拒绝：
	// 记不下"是谁"的调取没有审计价值。
	AdminId int64
	// AdminName 操作员用户名，冗余存一份——admins 行以后被删/改名了，
	// 日志里还留着当时的账号名。
	AdminName string
	Ip        string
	Url       string
	Method    string
	UserAgent string
}

// AdminFullCert 解密并返回某条核验单的完整证件号，同时落一条审计日志。
//
// 顺序是**先写审计日志、再返回明文**，且写失败就整体失败。
// 反过来（先返回再异步补日志）会留下"看了但没记上"的窗口，
// 而这条日志存在的全部意义就是不能有那种窗口。
func AdminFullCert(ctx context.Context, verificationID int64, ac AuditContext) (*FullCertView, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("realname: 数据库未初始化")
	}
	if verificationID <= 0 {
		return nil, ErrVerificationNotFound
	}
	if ac.AdminId <= 0 {
		// 挂了 AdminJWTAuth 正常取得到；取不到说明路由挂错了中间件，
		// 这时候放行等于放出一次无法归属的调取
		hlog.CtxErrorf(ctx, "realname: 调证请求没有操作员身份，拒绝, verification_id=%d", verificationID)
		return nil, ErrVerificationNotFound
	}

	var (
		v        FullCertView
		enc      []byte
		certName *string
		mask     *string
		tname    *string
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT rnv.id, rnv.tenant_id, t.name, rnv.provider, rnv.source, rnv.status,
		       rnv.cert_name, rnv.cert_no_mask, rnv.cert_no_enc,
		       to_char(rnv.created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(to_char(rnv.finished_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		  FROM real_name_verifications rnv
		  LEFT JOIN tenants t ON t.id = rnv.tenant_id AND t.deleted_at IS NULL
		 WHERE rnv.id = $1`, verificationID).Scan(
		&v.VerificationId, &v.TenantId, &tname, &v.Provider, &v.Source, &v.Status,
		&certName, &mask, &enc, &v.CreatedAt, &v.FinishedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrVerificationNotFound
		}
		return nil, err
	}
	if tname != nil {
		v.TenantName = *tname
	}
	if certName != nil {
		v.CertName = *certName
	}
	if mask != nil {
		v.CertNoMask = *mask
	}
	if len(enc) == 0 {
		return nil, ErrFullCertUnavailable
	}
	if globals.RealKycCipher == nil {
		return nil, ErrCipherUnavailable
	}
	plain, err := globals.RealKycCipher.Decrypt(enc)
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: 证件号解密失败, verification_id=%d: %v", verificationID, err)
		return nil, ErrCipherUnavailable
	}

	// 先留痕，再给明文。写不进去就不给。
	logID, err := writeFullCertAudit(ctx, verificationID, v.TenantId, ac)
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: 调证审计日志写入失败，拒绝返回全量证件号, "+
			"verification_id=%d admin_id=%d: %v", verificationID, ac.AdminId, err)
		return nil, fmt.Errorf("审计日志写入失败，本次查看已取消: %w", err)
	}

	v.CertNo = string(plain)
	v.AuditLogId = logID
	hlog.CtxWarnf(ctx, "realname: 管理员 %d(%s) 查看了核验单 %d(租户 %d) 的完整证件信息, audit_log_id=%d",
		ac.AdminId, ac.AdminName, verificationID, v.TenantId, logID)
	return &v, nil
}

// writeFullCertAudit 落一条操作日志。
//
// params 只放定位信息，**不放证件号**：操作日志页的可见范围比 realname:view_full 宽，
// 把号写进去等于给权限设计开后门。
func writeFullCertAudit(ctx context.Context, verificationID, tenantID int64, ac AuditContext) (int64, error) {
	return WriteCertViewAudit(ctx, ac, "realname_service.AdminFullCert",
		fmt.Sprintf("查看完整证件信息（核验单 %d / 租户 %d）", verificationID, tenantID),
		fmt.Sprintf(`{"verification_id":%d,"tenant_id":%d}`, verificationID, tenantID),
		tenantID)
}

// WriteCertViewAudit 「管理员查看了实名证件明文」这类调取的统一审计写入口，
// 返回落下的日志 id。
//
// 导出是为了让**本包之外**的同类读取点（如 admin_real_service 解密 real.r_kyc）
// 复用同一套字段口径：同一个 module='realname'，调证时一次筛全；params 只放定位
// 信息，绝不写明文（操作日志页的可见范围比调证权限宽）。各处自己拼 SQL 的话，
// module/params 口径迟早走偏，调证时就漏掉一批。
//
// method 传调用点的函数名，desc/params 由调用方按自己的主键拼。
func WriteCertViewAudit(ctx context.Context, ac AuditContext, method, desc, params string, tenantID int64) (int64, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, errors.New("realname: 数据库未初始化")
	}
	comments := fmt.Sprintf("操作员 %s(id=%d)；依据：配合公安调证 / 内部合规留痕", ac.AdminName, ac.AdminId)

	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO operation_records
		    (user_id, module, description, url, request_method, method,
		     params, comments, browser, ip, status, tenant_id, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 0, $11, NOW(), NOW())
		RETURNING id`,
		ac.AdminId, AuditModuleRealName, desc, trunc(ac.Url, 512), trunc(ac.Method, 16),
		trunc(method, 64), params, comments,
		trunc(ac.UserAgent, 64), trunc(ac.Ip, 64), tenantID).Scan(&id)
	return id, err
}

// trunc 按列宽截断，避免 22001（value too long）把审计写挂——
// 日志写不进去会直接导致调证被拒，不能因为 UA 太长这种小事触发。
//
// 按 rune 而不是按字节切：URL/描述里会有中文，按字节切会把一个 UTF-8 字符
// 劈成两半，尾巴上留个非法字节。上限按 rune 数算比列的字节宽度更保守，
// 不会写超（一个 rune ≥ 1 字节），正是这里想要的方向。
func trunc(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// AdminListVerifications 某个租户的全部核验流水（**只含掩码**）。
//
// 存在的理由：调证入口需要先能找到核验单 id。已有的 ListPending 只列
// real_name_status=2（审核中）的租户，而调证要查的基本都是已实名的老租户，
// 那条路根本够不着。本接口不含任何敏感明文，走普通管理员权限即可。
func AdminListVerifications(ctx context.Context, tenantID int64) ([]Verification, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("realname: 数据库未初始化")
	}
	list := []Verification{}
	if tenantID <= 0 {
		return list, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, source, provider,
		       COALESCE(certify_id,''), COALESCE(cert_name,''), COALESCE(cert_no_mask,''),
		       status, COALESCE(reason,''), reviewed_by, finished_at, created_at,
		       (cert_no_enc IS NOT NULL AND octet_length(cert_no_enc) > 0)
		  FROM real_name_verifications
		 WHERE tenant_id = $1
		 ORDER BY id DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			v          Verification
			finishedAt *time.Time
			createdAt  *time.Time
		)
		if err := rows.Scan(&v.Id, &v.TenantId, &v.Source, &v.Provider,
			&v.CertifyId, &v.CertName, &v.CertNoMask, &v.Status, &v.Reason,
			&v.ReviewedBy, &finishedAt, &createdAt, &v.HasFullCert); err != nil {
			return nil, err
		}
		v.FinishedAt = fmtTime(finishedAt)
		v.CreatedAt = fmtTime(createdAt)
		list = append(list, v)
	}
	return list, rows.Err()
}

// PendingFullView 待审租户的**全量**实名材料（<key>_enc 已解密还原到 <key>）。
//
// 和 FullCertView 是同一条调证通道的两端：FullCertView 走渠道核验流水
// （real_name_verifications.cert_no_enc），本视图走人工提交材料
// （tenants.real_name_info / extra 里的 <key>_enc）。两条路径存的都是
// 居民身份证号，所以保护等级、审计口径完全一致——**先留痕，写不进去就不给**。
type PendingFullView struct {
	TenantId   int64  `json:"tenant_id"`
	TenantName string `json:"tenant_name,omitempty"`
	// RealNameInfo / Extra 是解密还原后的 JSON 原文，含全量证件号。
	RealNameInfo string `json:"real_name_info,omitempty"`
	Extra        string `json:"extra,omitempty"`
	// AuditLogId 本次查看写下的审计日志 id，同 FullCertView.AuditLogId。
	AuditLogId int64 `json:"audit_log_id"`
}

// AdminPendingFull 解密某租户人工提交材料里的全量证件号，并落一条审计日志。
//
// 权限点与待审列表（pending）**独立**：能看待审列表 ≠ 能看客户身份证号，
// 见 handler AdminPendingFull 的注释。
func AdminPendingFull(ctx context.Context, tenantID int64, ac AuditContext) (*PendingFullView, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, errors.New("realname: 数据库未初始化")
	}
	if tenantID <= 0 {
		return nil, ErrVerificationNotFound
	}
	if ac.AdminId <= 0 {
		// 同 AdminFullCert：记不下"是谁"的调取没有审计价值，直接拒
		hlog.CtxErrorf(ctx, "realname: 调证请求没有操作员身份，拒绝, tenant_id=%d", tenantID)
		return nil, ErrVerificationNotFound
	}

	var (
		v       PendingFullView
		rawInfo string
		rawEx   string
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, name, COALESCE(real_name_info::text,''), COALESCE(extra::text,'')
		  FROM tenants WHERE id = $1 AND deleted_at IS NULL`, tenantID).Scan(
		&v.TenantId, &v.TenantName, &rawInfo, &rawEx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrVerificationNotFound
		}
		return nil, err
	}

	info, okInfo, err := RevealInfoJSON(rawInfo)
	if err != nil {
		return nil, err
	}
	ex, okEx, err := RevealInfoJSON(rawEx)
	if err != nil {
		return nil, err
	}
	if !okInfo && !okEx {
		// 本功能上线前提交的历史材料只有明文/掩码、没有 _enc 密文；
		// 这不是错误，要给管理员一句能看懂的解释（掩码版走待审列表就能看）
		return nil, ErrFullCertUnavailable
	}

	// 先留痕，再给明文。写不进去就不给。
	logID, err := writePendingFullAudit(ctx, tenantID, ac)
	if err != nil {
		hlog.CtxErrorf(ctx, "realname: 调证审计日志写入失败，拒绝返回全量实名材料, "+
			"tenant_id=%d admin_id=%d: %v", tenantID, ac.AdminId, err)
		return nil, fmt.Errorf("审计日志写入失败，本次查看已取消: %w", err)
	}

	v.RealNameInfo = info
	v.Extra = ex
	v.AuditLogId = logID
	hlog.CtxWarnf(ctx, "realname: 管理员 %d(%s) 查看了租户 %d 的全量实名材料, audit_log_id=%d",
		ac.AdminId, ac.AdminName, tenantID, logID)
	return &v, nil
}

// writePendingFullAudit 落一条操作日志，字段口径与 writeFullCertAudit 完全一致。
// params 同样只放定位信息，**不放证件号**。
func writePendingFullAudit(ctx context.Context, tenantID int64, ac AuditContext) (int64, error) {
	return WriteCertViewAudit(ctx, ac, "realname_service.AdminPendingFull",
		fmt.Sprintf("查看待审实名材料全量证件信息（租户 %d）", tenantID),
		fmt.Sprintf(`{"tenant_id":%d}`, tenantID), tenantID)
}
