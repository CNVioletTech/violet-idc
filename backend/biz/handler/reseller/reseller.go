// Package reseller 分销代理接口：用户端申请/状态/API密钥 + 管理端审批/等级管理。
// 手写路由，见 internal/app/common_routes.go 注册。
package reseller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/oem_webhook"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func tenantOf(ctx context.Context, c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if t, isInt := v.(int64); isInt {
			return t
		}
	}
	return 0
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ==================== 用户端 ====================

// Apply POST /v1/reseller/apply 申请成为代理
func Apply(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	var exists int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM resellers WHERE tenant_id = $1 AND status IN (1,2)`, tid).Scan(&exists)
	if exists > 0 {
		utils.Error(ctx, c, code.ResellerAlreadyApplied)
		return
	}
	var b struct {
		CompanyName string `json:"company_name"`
		Contact     string `json:"contact"`
		Phone       string `json:"phone"`
		Description string `json:"description"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	info, _ := sonic.MarshalString(b)
	no := "RS" + strings.ToUpper(strconv.FormatInt(time.Now().UnixNano(), 36))
	// 曾被驳回的重新申请：更新原记录
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO resellers (reseller_no, tenant_id, status, company_info)
		VALUES ($1, $2, 1, $3::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE
		SET status = 1, company_info = EXCLUDED.company_info, reject_reason = '', updated_at = NOW()`,
		no, tid, info); err != nil {
		utils.Error(ctx, c, code.ResellerApplyFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// My GET /v1/reseller/my 我的代理状态
func My(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	out := map[string]any{"status": 0} // 0=未申请
	var status int16
	var no, reject string
	var levelID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT reseller_no, status, level_id, reject_reason FROM resellers WHERE tenant_id = $1`, tid).
		Scan(&no, &status, &levelID, &reject); err == nil {
		out["status"] = status
		out["reseller_no"] = no
		out["reject_reason"] = reject
		if status == 2 && levelID > 0 {
			var lname, discount string
			if err := globals.DB.Pool.QueryRow(ctx,
				`SELECT name, discount::text FROM reseller_levels WHERE id = $1`, levelID).Scan(&lname, &discount); err == nil {
				out["level_name"] = lname
				out["discount"] = discount
			}
		}
	}
	utils.Ok(ctx, c, code.ResellerSuccess, out)
}

// ==================== 用户端 API 密钥 ====================

// CreateApiKey POST /v1/reseller/api-keys （仅已通过代理；secret 仅此一次下发）
func CreateApiKey(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	var approved int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM resellers WHERE tenant_id = $1 AND status = 2`, tid).Scan(&approved)
	if approved == 0 {
		utils.Error(ctx, c, code.ResellerNotApproved)
		return
	}
	var cnt int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM api_keys WHERE tenant_id = $1 AND status = 1`, tid).Scan(&cnt)
	if cnt >= 5 {
		utils.Error(ctx, c, code.ResellerApiKeyLimit)
		return
	}
	var b struct {
		Name string `json:"name"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	keyID := "ak_" + randomHex(12)
	secret := randomHex(32)
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES ($1, $2, $3, $4)`,
		tid, keyID, secret, b.Name); err != nil {
		utils.Error(ctx, c, code.ResellerApplyFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"key_id": keyID,
		"secret": secret, // 仅创建时返回一次
	})
}

// ListApiKeys GET /v1/reseller/api-keys
func ListApiKeys(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	type row struct {
		Id         int64  `json:"id"`
		KeyId      string `json:"key_id"`
		Name       string `json:"name"`
		Status     int16  `json:"status"`
		LastUsedAt string `json:"last_used_at"`
		CreatedAt  string `json:"created_at"`
	}
	list := []row{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, key_id, name, status,
			COALESCE(to_char(last_used_at, 'YYYY-MM-DD HH24:MI:SS'), ''),
			to_char(created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM api_keys WHERE tenant_id = $1 ORDER BY id DESC`, tid)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r row
			if rows.Scan(&r.Id, &r.KeyId, &r.Name, &r.Status, &r.LastUsedAt, &r.CreatedAt) == nil {
				list = append(list, r)
			}
		}
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{"list": list})
}

// DeleteApiKey DELETE /v1/reseller/api-keys/:id
func DeleteApiKey(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM api_keys WHERE id = $1 AND tenant_id = $2`, id, tid)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.ResellerApiKeyNotFound)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// ==================== 管理端 ====================

// AdminList GET /v1/admin/resellers
func AdminList(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	where := "1=1"
	args := []any{}
	if st := c.Query("status"); len(st) > 0 {
		v, _ := strconv.Atoi(string(st))
		where += " AND r.status = $1"
		args = append(args, v)
	}
	var count int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM resellers r WHERE `+where, args...).Scan(&count)
	type row struct {
		Id          int64  `json:"id"`
		ResellerNo  string `json:"reseller_no"`
		TenantId    int64  `json:"tenant_id"`
		TenantName  string `json:"tenant_name"`
		LevelId     int64  `json:"level_id"`
		LevelName   string `json:"level_name"`
		Status      int16  `json:"status"`
		CompanyInfo string `json:"company_info"`
		Reject      string `json:"reject_reason"`
		CreatedAt   string `json:"created_at"`
	}
	list := []row{}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT r.id, r.reseller_no, r.tenant_id, COALESCE(t.name,''), r.level_id,
			COALESCE(rl.name,''), r.status, COALESCE(r.company_info::text,'{}'), r.reject_reason,
			to_char(r.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM resellers r
		LEFT JOIN tenants t ON t.id = r.tenant_id
		LEFT JOIN reseller_levels rl ON rl.id = r.level_id
		WHERE `+where+` ORDER BY r.id DESC LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r row
			if rows.Scan(&r.Id, &r.ResellerNo, &r.TenantId, &r.TenantName, &r.LevelId,
				&r.LevelName, &r.Status, &r.CompanyInfo, &r.Reject, &r.CreatedAt) == nil {
				list = append(list, r)
			}
		}
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{"list": list, "count": count})
}

// AdminApprove POST /v1/admin/resellers/:id/approve {level_id}
func AdminApprove(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		LevelId int64 `json:"level_id"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.LevelId <= 0 {
		utils.Error(ctx, c, code.ResellerLevelNotFound)
		return
	}
	var lv int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM reseller_levels WHERE id = $1 AND status = 1`, b.LevelId).Scan(&lv)
	if lv == 0 {
		utils.Error(ctx, c, code.ResellerLevelNotFound)
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE resellers SET status = 2, level_id = $2, approved_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND status IN (1,3,4)`, id, b.LevelId)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.ResellerNotFound)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// AdminReject POST /v1/admin/resellers/:id/reject {reason}
func AdminReject(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Reason string `json:"reason"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE resellers SET status = 3, reject_reason = $2, updated_at = NOW()
		WHERE id = $1 AND status = 1`, id, b.Reason)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.ResellerNotFound)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// AdminDisable POST /v1/admin/resellers/:id/disable
func AdminDisable(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	tag, err := globals.DB.Pool.Exec(ctx,
		`UPDATE resellers SET status = 4, updated_at = NOW() WHERE id = $1 AND status = 2`, id)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.ResellerNotFound)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// ==================== 管理端等级 ====================

// AdminListLevels GET /v1/admin/reseller-levels
func AdminListLevels(ctx context.Context, c *app.RequestContext) {
	type row struct {
		Id       int64  `json:"id"`
		Name     string `json:"name"`
		Discount string `json:"discount"`
		Remark   string `json:"remark"`
		Status   int16  `json:"status"`
	}
	list := []row{}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT id, name, discount::text, remark, status FROM reseller_levels ORDER BY discount, id`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var r row
			if rows.Scan(&r.Id, &r.Name, &r.Discount, &r.Remark, &r.Status) == nil {
				list = append(list, r)
			}
		}
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{"list": list})
}

// AdminSaveLevel POST /v1/admin/reseller-levels (id>0 更新)
func AdminSaveLevel(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Id       int64  `json:"id"`
		Name     string `json:"name"`
		Discount string `json:"discount"`
		Remark   string `json:"remark"`
		Status   int16  `json:"status"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.Name == "" || b.Discount == "" {
		utils.Error(ctx, c, code.ResellerLevelSaveFailed)
		return
	}
	if b.Status <= 0 {
		b.Status = 1
	}
	var err error
	if b.Id > 0 {
		_, err = globals.DB.Pool.Exec(ctx, `
			UPDATE reseller_levels SET name=$2, discount=$3::numeric, remark=$4, status=$5, updated_at=NOW() WHERE id=$1`,
			b.Id, b.Name, b.Discount, b.Remark, b.Status)
	} else {
		_, err = globals.DB.Pool.Exec(ctx, `
			INSERT INTO reseller_levels (name, discount, remark, status) VALUES ($1, $2::numeric, $3, $4)`,
			b.Name, b.Discount, b.Remark, b.Status)
	}
	if err != nil {
		utils.Error(ctx, c, code.ResellerLevelSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// AdminDeleteLevel DELETE /v1/admin/reseller-levels/:id
func AdminDeleteLevel(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var used int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM resellers WHERE level_id = $1 AND status = 2`, id).Scan(&used)
	if used > 0 {
		utils.Error(ctx, c, code.ResellerLevelSaveFailed) // 有代理在用不可删
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM reseller_levels WHERE id = $1`, id)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.ResellerLevelNotFound)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

var _ = middleware.GetUserIDFromClaims // 保留引用（tenant 由 resolver 注入）

// ==================== 用户端事件回调（Webhook） ====================
//
// 下游拿 API Key 进货之后要知道货到没到。没有回调就只能轮询
// /api/open/v1/instances，既慢又费两边的配额。

// CreateWebhook POST /v1/reseller/webhooks
// secret 仅创建时下发一次，与 API Key 的 secret 分开：泄露一个不牵连另一个。
func CreateWebhook(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	var approved int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM resellers WHERE tenant_id = $1 AND status = 2`, tid).Scan(&approved)
	if approved == 0 {
		utils.Error(ctx, c, code.ResellerNotApproved)
		return
	}
	var cnt int
	_ = globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM oem_webhooks WHERE tenant_id = $1`, tid).Scan(&cnt)
	if cnt >= 5 {
		utils.Error(ctx, c, code.ResellerApiKeyLimit)
		return
	}
	var b struct {
		Url    string `json:"url"`
		Events string `json:"events"`
		Remark string `json:"remark"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// 地址在写库时就校验，不是等投递时才发现：填错了要当场知道，
	// 而不是过一天翻投递记录才看到一堆 SSRF 拒绝。
	if err := oem_webhook.ValidateURL(b.Url); err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if b.Events == "" {
		b.Events = "*"
	}
	secret := randomHex(32)
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO oem_webhooks (tenant_id, url, secret, events, remark)
		 VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tid, b.Url, secret, b.Events, b.Remark).Scan(&id); err != nil {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"id":     id,
		"secret": secret, // 仅创建时返回一次
		"events": oem_webhook.AllEvents,
	})
}

// ListWebhooks GET /v1/reseller/webhooks
func ListWebhooks(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT w.id, w.url, w.events, w.enabled, w.remark,
		       to_char(w.created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(s.pending, 0), COALESCE(s.failed, 0), COALESCE(s.ok, 0)
		FROM oem_webhooks w
		LEFT JOIN LATERAL (
		    SELECT COUNT(*) FILTER (WHERE status = 0) pending,
		           COUNT(*) FILTER (WHERE status = 2) failed,
		           COUNT(*) FILTER (WHERE status = 1) ok
		    FROM oem_webhook_deliveries d WHERE d.webhook_id = w.id
		) s ON true
		WHERE w.tenant_id = $1 ORDER BY w.id DESC`, tid)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			id                    int64
			url, events, remark   string
			enabled               bool
			createdAt             string
			pending, failed, oken int64
		)
		if err := rows.Scan(&id, &url, &events, &enabled, &remark, &createdAt,
			&pending, &failed, &oken); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": id, "url": url, "events": events, "enabled": enabled,
			"remark": remark, "created_at": createdAt,
			"pending": pending, "failed": failed, "succeeded": oken,
		})
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"list": list, "count": len(list), "available_events": oem_webhook.AllEvents,
	})
}

// DeleteWebhook DELETE /v1/reseller/webhooks/:id
func DeleteWebhook(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	// 带 tenant_id 条件：不能靠猜 id 删掉别人的回调
	if _, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM oem_webhooks WHERE id = $1 AND tenant_id = $2`, id, tid); err != nil {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// ListWebhookDeliveries GET /v1/reseller/webhooks/:id/deliveries
// 下游自查「上游到底发没发」——不用为了这个来问客服。
func ListWebhookDeliveries(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT d.id, d.event, d.status, d.attempts, d.response_code, d.last_error,
		       to_char(d.created_at, 'YYYY-MM-DD HH24:MI:SS'),
		       COALESCE(to_char(d.delivered_at, 'YYYY-MM-DD HH24:MI:SS'), '')
		FROM oem_webhook_deliveries d
		JOIN oem_webhooks w ON w.id = d.webhook_id AND w.tenant_id = $2
		WHERE d.webhook_id = $1
		ORDER BY d.id DESC LIMIT 100`, id, tid)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			did                    int64
			event, lastErr         string
			status                 int16
			attempts, respCode     int32
			createdAt, deliveredAt string
		)
		if err := rows.Scan(&did, &event, &status, &attempts, &respCode, &lastErr,
			&createdAt, &deliveredAt); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": did, "event": event, "status": status, "attempts": attempts,
			"response_code": respCode, "last_error": lastErr,
			"created_at": createdAt, "delivered_at": deliveredAt,
		})
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{"list": list, "count": len(list)})
}

// UpdateApiKeyControls PUT /v1/reseller/api-keys/:id/controls
//
// 代理商自己给密钥收紧限制——比如给测试环境的 key 配一个很小的日额度。
// 只能收紧到自己愿意的范围内，平台侧的上限另有管理端接口。
func UpdateApiKeyControls(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		RateLimit        *int32   `json:"rate_limit"`
		ProductScope     *[]int64 `json:"product_scope"`
		MaxOrderAmount   *string  `json:"max_order_amount"`
		DailyAmountLimit *string  `json:"daily_amount_limit"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	sets := []string{}
	args := []any{id, tid}
	add := func(expr string, v any) {
		args = append(args, v)
		sets = append(sets, fmt.Sprintf("%s = $%d", expr, len(args)))
	}
	if b.RateLimit != nil {
		if *b.RateLimit < 0 {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		// 自助只能收紧：上限取「平台默认」与「平台已为这把 key 单独设的值」中的较大者。
		// 不设上限的话代理商自己一句 rate_limit=1e9 就把限流关了，300/分钟的承诺形同虚设。
		var current int32
		_ = globals.DB.Pool.QueryRow(ctx,
			`SELECT rate_limit FROM api_keys WHERE id = $1 AND tenant_id = $2`, id, tid).Scan(&current)
		ceiling := int32(middleware.DefaultOpenAPIRate)
		if current > ceiling {
			ceiling = current
		}
		if *b.RateLimit > ceiling {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		add("rate_limit", *b.RateLimit)
	}
	if b.ProductScope != nil {
		raw, _ := sonic.Marshal(*b.ProductScope)
		args = append(args, string(raw))
		sets = append(sets, fmt.Sprintf("product_scope = $%d::jsonb", len(args)))
	}
	if b.MaxOrderAmount != nil {
		if !validAmount(*b.MaxOrderAmount) {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		add("max_order_amount", *b.MaxOrderAmount)
	}
	if b.DailyAmountLimit != nil {
		if !validAmount(*b.DailyAmountLimit) {
			utils.Error(ctx, c, code.InvalidRequest)
			return
		}
		add("daily_amount_limit", *b.DailyAmountLimit)
	}
	if len(sets) == 0 {
		utils.Ok(ctx, c, code.ResellerSuccess, nil)
		return
	}
	// 带 tenant_id 条件：不能靠猜 id 改别人的密钥
	sql := fmt.Sprintf(
		`UPDATE api_keys SET %s, updated_at = NOW() WHERE id = $1 AND tenant_id = $2`,
		strings.Join(sets, ", "))
	if _, err := globals.DB.Pool.Exec(ctx, sql, args...); err != nil {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, nil)
}

// validAmount 金额必须是非负数值；负数会让"上限"变成永远拦截。
func validAmount(s string) bool {
	d, err := money.ParseStrict(s)
	return err == nil && !d.IsNegative()
}

// ListApiCallLogs GET /v1/reseller/api-keys/:id/logs
// 下游自查调用记录：调了哪个接口、上游回了什么码、耗时多久。
func ListApiCallLogs(ctx context.Context, c *app.RequestContext) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT l.id, l.method, l.path, l.status_code, l.biz_code, l.duration_ms, l.client_ip,
		       to_char(l.created_at, 'YYYY-MM-DD HH24:MI:SS')
		FROM api_call_logs l
		JOIN api_keys k ON k.id = l.api_key_id AND k.tenant_id = $2
		WHERE l.api_key_id = $1
		ORDER BY l.id DESC LIMIT 200`, id, tid)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var (
			lid                           int64
			method, path, clientIP, atStr string
			status, biz, dur              int32
		)
		if err := rows.Scan(&lid, &method, &path, &status, &biz, &dur, &clientIP, &atStr); err != nil {
			continue
		}
		list = append(list, map[string]any{
			"id": lid, "method": method, "path": path,
			"status_code": status, "biz_code": code.LoggedFailureCode(biz), "duration_ms": dur,
			"client_ip": clientIP, "created_at": atStr,
		})
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{"list": list, "count": len(list)})
}
