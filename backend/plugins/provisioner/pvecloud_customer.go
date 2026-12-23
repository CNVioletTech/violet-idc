package provisioner

// PVE Cloud：按客户归属开通 + SSO 免密进面板 + 控制台用的 JWT。
//
// pve-cloud 用 (externalSource, externalId) 绑定财务系统客户，本插件固定 externalSource="smart"，
// externalId=本站租户 ID：
//
//	GET  /api/v1/users/by-external?source=smart&id=<租户>   → 用户（404=没有）
//	POST /api/v1/users {username,password,role:user,email,phone,externalSource,externalId} → {userId}
//	POST /api/v1/integration/sso-token {userId|externalSource+externalId, redirect} → {ticket, loginPath, expiresIn}
//	POST /api/v1/auth/sso-exchange {ticket} → {token}（公开端点；票据 2 分钟一次性）
//
// 映射另存 provisioner_accounts（租户 × 插件 × 端点），端点用 base_url 去协议区分；pve-cloud 的
// 用户 id 是 UUID 字符串，所以这里不复用 mofang 那套 int 版的读写。
// 关闭「按客户归属」时全部实例开在接入点 default_user_id 指定的固定用户名下。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const pvecloudExternalSource = "smart"

func (p *pvecloudPlugin) perCustomer() bool {
	v := strings.TrimSpace(p.cfg()["per_customer"])
	if v == "" {
		return true // 默认开
	}
	return cfgBool(v)
}

func (p *pvecloudPlugin) endpointKey() string {
	b := strings.TrimSpace(p.cfg()["base_url"])
	b = strings.TrimPrefix(strings.TrimPrefix(b, "https://"), "http://")
	return strings.TrimRight(b, "/")
}

// panelURL 面板对外地址：配置优先，否则用 base_url。
func (p *pvecloudPlugin) panelURL() string {
	if v := strings.TrimSpace(p.cfg()["panel_url"]); v != "" {
		return strings.TrimRight(v, "/")
	}
	base, _ := p.baseURL()
	return base
}

// ownerUserID 实例该开在谁名下：按客户 → 查/建客户用户；否则固定用户。
func (p *pvecloudPlugin) ownerUserID(ctx context.Context, tenantID int64) (string, error) {
	if p.perCustomer() {
		if tenantID <= 0 {
			return "", errors.New("pvecloud: 按客户归属开通需要租户 ID")
		}
		return p.customerUserID(ctx, tenantID)
	}
	uid := strings.TrimSpace(p.cfg()["default_user_id"])
	if uid == "" {
		return "", errors.New("pvecloud: 未开启「按客户归属开通」时必须配置 default_user_id")
	}
	if err := pvecloudCheckID(uid); err != nil {
		return "", err
	}
	return uid, nil
}

// customerUserID 租户在当前 PVE Cloud 上的用户 id：本地映射 → by-external → 新建。
// 查/建失败直接报错，不退回固定用户（那样实例会"消失"在客户面板里）。
func (p *pvecloudPlugin) customerUserID(ctx context.Context, tenantID int64) (string, error) {
	if uid := lookupProvisionerAccountStr(ctx, tenantID, pvecloudName, p.endpointKey()); uid != "" {
		return uid, nil
	}
	u, err := p.externalUser(ctx, strconv.FormatInt(tenantID, 10))
	if err != nil {
		return "", err
	}
	if u.ID == "" {
		return p.createCustomerUser(ctx, tenantID)
	}
	saveProvisionerAccountStr(ctx, tenantID, pvecloudName, p.endpointKey(), u.ID, u.Username)
	return u.ID, nil
}

// createCustomerUser 给租户新建 PVE Cloud 用户并记下映射。
func (p *pvecloudPlugin) createCustomerUser(ctx context.Context, tenantID int64) (string, error) {
	contact, err := loadCustomerContact(ctx, tenantID)
	if err != nil {
		return "", err
	}
	username := upstreamUsername(contact, tenantID)
	uid, err := p.createUser(ctx, username, contact, strconv.FormatInt(tenantID, 10))
	if err != nil {
		return "", err
	}
	saveProvisionerAccountStr(ctx, tenantID, pvecloudName, p.endpointKey(), uid, username)
	return uid, nil
}

// pvUser GET /users/by-external。TenantID 是 PVE Cloud 自己的租户，实例的归属按它算。
type pvUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	TenantID string `json:"tenantId"`
}

// externalUser GET /users/by-external；404 视为不存在（ID 为空）。
func (p *pvecloudPlugin) externalUser(ctx context.Context, extID string) (pvUser, error) {
	var u pvUser
	q := url.Values{"source": {pvecloudExternalSource}, "id": {extID}}
	if err := p.get(ctx, "/api/v1/users/by-external?"+q.Encode(), &u); err != nil {
		if pvErrStatus(err) == http.StatusNotFound {
			return pvUser{}, nil
		}
		return pvUser{}, fmt.Errorf("pvecloud: 查询客户用户失败: %w", err)
	}
	return u, nil
}

// createUser POST /users；密码随机、不落库也不告诉客户（客户只走 SSO）。
func (p *pvecloudPlugin) createUser(ctx context.Context, username string, c *customerContact, extID string) (string, error) {
	pw, err := randomPassword()
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"username": username, "password": pw, "role": "user",
		"externalSource": pvecloudExternalSource, "externalId": extID,
	}
	if c != nil && c.Email != "" {
		body["email"] = c.Email
	}
	if c != nil && c.Phone != "" {
		body["phone"] = c.Phone
	}
	var cr struct {
		UserID string `json:"userId"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/users", body, "", &cr); err != nil {
		// 用户名撞车（运营手工建过、或上次建了没绑上）：再按外部身份找一次
		if u, ferr := p.externalUser(ctx, extID); ferr == nil && u.ID != "" {
			return u.ID, nil
		}
		return "", fmt.Errorf("pvecloud: 创建客户用户失败: %w", err)
	}
	if cr.UserID == "" {
		return "", errors.New("pvecloud: 创建客户用户后未拿到 userId")
	}
	return cr.UserID, nil
}

// ssoToken POST /integration/sso-token → (ticket, loginPath)。
func (p *pvecloudPlugin) ssoToken(ctx context.Context, body map[string]any) (ticket, loginPath string, err error) {
	var r struct {
		Ticket    string `json:"ticket"`
		LoginPath string `json:"loginPath"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/integration/sso-token", body, "", &r); err != nil {
		return "", "", fmt.Errorf("pvecloud: 获取免密票据失败: %w", err)
	}
	if r.Ticket == "" {
		return "", "", errors.New("pvecloud: 免密票据为空")
	}
	return r.Ticket, r.LoginPath, nil
}

// userJWT 用票据换一张归属用户的登录 token（控制台 WebSocket 只认它）。
func (p *pvecloudPlugin) userJWT(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	body := map[string]any{}
	if p.perCustomer() {
		tenantID, err := instanceTenantID(ctx, ref.InstanceID)
		if err != nil {
			return "", err
		}
		uid, err := p.customerUserID(ctx, tenantID)
		if err != nil {
			return "", err
		}
		body["userId"] = uid
	} else {
		uid, err := p.ownerUserID(ctx, 0)
		if err != nil {
			return "", err
		}
		body["userId"] = uid
	}
	ticket, _, err := p.ssoToken(ctx, body)
	if err != nil {
		return "", err
	}
	var ex struct {
		Token string `json:"token"`
	}
	if err := p.postInto(ctx, http.MethodPost, "/api/v1/auth/sso-exchange", map[string]any{"ticket": ticket}, "", &ex); err != nil {
		return "", fmt.Errorf("pvecloud: 票据换登录 token 失败: %w", err)
	}
	if ex.Token == "" {
		return "", errors.New("pvecloud: 登录 token 为空")
	}
	return ex.Token, nil
}

// panelLoginAction 自定义动作「打开 PVE Cloud 面板」：按租户外部身份签票据，拼面板地址。
func (p *pvecloudPlugin) panelLoginAction(ctx context.Context, ref plugin.ResourceRef) (*plugin.ActionResult, error) {
	if !p.perCustomer() {
		return nil, errors.New("插件未开启「按客户归属开通」")
	}
	tenantID, err := instanceTenantID(ctx, ref.InstanceID)
	if err != nil {
		return nil, err
	}
	// 先保证用户存在（老实例可能是映射还没写的）
	if _, err := p.customerUserID(ctx, tenantID); err != nil {
		return nil, err
	}
	_, loginPath, err := p.ssoToken(ctx, map[string]any{
		"externalSource": pvecloudExternalSource,
		"externalId":     strconv.FormatInt(tenantID, 10),
		"redirect":       "/instances/" + ref.ExternalID,
	})
	if err != nil {
		return nil, err
	}
	if loginPath == "" {
		return nil, errors.New("pvecloud: 未返回 loginPath")
	}
	base := p.panelURL()
	if base == "" {
		return nil, errors.New("pvecloud: 面板地址未配置")
	}
	return &plugin.ActionResult{
		Message: "已生成一次性登录链接（2 分钟内有效），正在打开 PVE Cloud 面板",
		OpenURL: base + "/" + strings.TrimLeft(loginPath, "/"),
		Secret:  true,
	}, nil
}

// ---- provisioner_accounts（字符串 uid 版）----

func lookupProvisionerAccountStr(ctx context.Context, tenantID int64, pluginName, endpointKey string) string {
	if globals.DB == nil || globals.DB.Pool == nil {
		return ""
	}
	var uid string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT external_uid FROM provisioner_accounts
		 WHERE tenant_id = $1 AND plugin = $2 AND endpoint_key = $3`, tenantID, pluginName, endpointKey).Scan(&uid); err != nil {
		return ""
	}
	return strings.TrimSpace(uid)
}

func saveProvisionerAccountStr(ctx context.Context, tenantID int64, pluginName, endpointKey, uid, username string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provisioner_accounts (tenant_id, plugin, endpoint_key, external_uid, external_username, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		ON CONFLICT (tenant_id, plugin, endpoint_key) DO UPDATE SET
		  external_uid = EXCLUDED.external_uid, external_username = EXCLUDED.external_username, updated_at = NOW()`,
		tenantID, pluginName, endpointKey, uid, username); err != nil {
		hlog.CtxWarnf(ctx, "pvecloud: 保存客户账号映射失败 tenant=%d uid=%s: %v", tenantID, uid, err)
	}
}
