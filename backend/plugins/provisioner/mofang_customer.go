package provisioner

// 按客户归属开通：每个本站租户在魔方云对应一个用户，实例开在其名下，
// 客户可从实例页一键登录魔方云客户端面板（{站点}/user/?token=）。
//
// 魔方云接口（APIDOC「用户管理」）：
//
//	GET  v1/user?search=          按用户名/邮箱搜索
//	POST v1/user                  {username,password,phone,email,real_name,state,remark}
//	POST v1/user/:id/login        → {token}，客户端面板 URL 带 token= 即免密登录
//	POST v1/clouds                client=用户ID
//
// 映射落 provisioner_accounts（租户 × 插件 × 端点），端点用 base_url 区分：
// 同一插件接了两套魔方云时各自一个账号。密码随机生成、不落库也不告诉客户，
// 客户只走一键登录（用户决策 2026-09-02）。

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

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const mfPluginName = "mofang"

// perCustomer 插件是否开启「按客户归属开通」。
func (p *mofangPlugin) perCustomer() bool {
	switch strings.ToLower(strings.TrimSpace(p.cfg()["per_customer"])) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// endpointKey 区分多套上游：base_url 去协议、去尾斜杠。
func (p *mofangPlugin) endpointKey() string {
	b := strings.TrimSpace(p.cfg()["base_url"])
	b = strings.TrimPrefix(strings.TrimPrefix(b, "https://"), "http://")
	return strings.TrimRight(b, "/")
}

// panelURL 客户端面板地址：配置优先，否则按 base_url 的 origin 推导 /user/。
func (p *mofangPlugin) panelURL() string {
	if v := strings.TrimSpace(p.cfg()["customer_panel_url"]); v != "" {
		return v
	}
	u, err := url.Parse(strings.TrimSpace(p.cfg()["base_url"]))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/user/"
}

// customerClientID 返回该租户在当前魔方云上的用户 ID；未开启按客户归属时返回 0。
func (p *mofangPlugin) customerClientID(ctx context.Context, tenantID int64) (int, error) {
	if !p.perCustomer() || tenantID <= 0 {
		return 0, nil
	}
	if uid := lookupProvisionerAccount(ctx, tenantID, mfPluginName, p.endpointKey()); uid > 0 {
		return uid, nil
	}
	contact, err := loadCustomerContact(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	username := upstreamUsername(contact, tenantID)

	// 先按用户名找（可能是上次建了但映射没写成功，或运营手工建过）
	uid, err := p.findUpstreamUser(ctx, username)
	if err != nil {
		return 0, err
	}
	if uid == 0 {
		uid, err = p.createUpstreamUser(ctx, username, contact, tenantID)
		if err != nil {
			return 0, err
		}
	}
	saveProvisionerAccount(ctx, tenantID, mfPluginName, p.endpointKey(), uid, username)
	return uid, nil
}

// findUpstreamUser 按用户名精确匹配（search 是模糊的，结果里再比一遍）。
func (p *mofangPlugin) findUpstreamUser(ctx context.Context, username string) (int, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/user?per_page=50&search="+url.QueryEscape(username), nil)
	if err != nil {
		return 0, fmt.Errorf("mofang: 查询用户失败: %w", err)
	}
	if status < 200 || status >= 300 {
		hlog.CtxWarnf(ctx, "mofang v1/user search: http %d %s", status, truncate(data))
		return 0, fmt.Errorf("mofang: 查询用户返回 http %d", status)
	}
	for _, it := range extractList(data) {
		if strings.EqualFold(anyToStr(it["username"]), username) || (strings.Contains(username, "@") && strings.EqualFold(anyToStr(it["email"]), username)) {
			if id, _ := strconv.Atoi(anyToStr(it["id"])); id > 0 {
				return id, nil
			}
		}
	}
	return 0, nil
}

func (p *mofangPlugin) createUpstreamUser(ctx context.Context, username string, c *customerContact, tenantID int64) (int, error) {
	pw, err := randomPassword()
	if err != nil {
		return 0, err
	}
	body := map[string]any{
		"username": username, "password": pw, "state": 1,
		"remark": fmt.Sprintf("紫薇 IDC 业务管理系统租户 #%d", tenantID),
	}
	if c.Email != "" {
		body["email"] = c.Email
	}
	if c.Phone != "" {
		body["phone"] = c.Phone
	}
	if c.TenantName != "" {
		body["real_name"] = c.TenantName
	}
	data, status, err := p.httpDo(ctx, http.MethodPost, "v1/user", body)
	if err != nil {
		return 0, fmt.Errorf("mofang: 创建用户失败: %w", err)
	}
	if status < 200 || status >= 300 {
		hlog.CtxWarnf(ctx, "mofang v1/user create: http %d %s", status, truncate(data))
		return 0, fmt.Errorf("mofang: 创建用户返回 http %d", status)
	}
	var resp struct {
		ID   any `json:"id"`
		Data struct {
			ID any `json:"id"`
		} `json:"data"`
	}
	_ = sonic.Unmarshal(data, &resp)
	id, _ := strconv.Atoi(anyToStr(resp.ID))
	if id == 0 {
		id, _ = strconv.Atoi(anyToStr(resp.Data.ID))
	}
	if id == 0 {
		// 接口没回 id 的版本：再查一次
		if id, err = p.findUpstreamUser(ctx, username); err != nil {
			return 0, err
		}
	}
	if id == 0 {
		return 0, fmt.Errorf("mofang: 创建用户后未拿到用户 ID: %s", truncate(data))
	}
	return id, nil
}

// panelLoginAction 一键登录客户端面板：取该实例所属租户的魔方云用户，换 token，拼面板地址。
func (p *mofangPlugin) panelLoginAction(ctx context.Context, ref plugin.ResourceRef) (*plugin.ActionResult, error) {
	if !p.perCustomer() {
		return nil, errors.New("插件未开启「按客户归属开通」")
	}
	tenantID, err := instanceTenantID(ctx, ref.InstanceID)
	if err != nil {
		return nil, err
	}
	uid, err := p.customerClientID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if uid <= 0 {
		return nil, errors.New("未找到该客户对应的魔方云用户")
	}
	data, status, err := p.httpDo(ctx, http.MethodPost, fmt.Sprintf("v1/user/%d/login", uid), map[string]any{"id": uid})
	if err != nil {
		return nil, fmt.Errorf("mofang: 获取登录凭证失败: %w", err)
	}
	if status < 200 || status >= 300 {
		hlog.CtxWarnf(ctx, "mofang v1/user/%d/login: http %d %s", uid, status, truncate(data))
		return nil, fmt.Errorf("mofang: 获取登录凭证返回 http %d", status)
	}
	var resp struct {
		Token string `json:"token"`
		Data  struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = sonic.Unmarshal(data, &resp)
	tok := firstNonBlank(resp.Token, resp.Data.Token)
	if tok == "" {
		var raw string
		if sonic.Unmarshal(data, &raw) == nil {
			tok = raw
		}
	}
	if tok == "" {
		return nil, fmt.Errorf("mofang: 登录凭证为空: %s", truncate(data))
	}
	base := p.panelURL()
	if base == "" {
		return nil, errors.New("mofang: 客户面板地址未配置且无法从接口地址推导")
	}
	sep := "?"
	if strings.Contains(base, "?") {
		sep = "&"
	}
	return &plugin.ActionResult{
		Message: "已生成一次性登录链接，正在打开魔方云面板",
		OpenURL: base + sep + "token=" + url.QueryEscape(tok),
		Secret:  true,
	}, nil
}

// ---- provisioner_accounts 映射 ----

func lookupProvisionerAccount(ctx context.Context, tenantID int64, pluginName, endpointKey string) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	var uid string
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT external_uid FROM provisioner_accounts
		 WHERE tenant_id = $1 AND plugin = $2 AND endpoint_key = $3`, tenantID, pluginName, endpointKey).Scan(&uid); err != nil {
		return 0
	}
	n, _ := strconv.Atoi(uid)
	return n
}

func saveProvisionerAccount(ctx context.Context, tenantID int64, pluginName, endpointKey string, uid int, username string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO provisioner_accounts (tenant_id, plugin, endpoint_key, external_uid, external_username, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW(), NOW())
		ON CONFLICT (tenant_id, plugin, endpoint_key) DO UPDATE SET
		  external_uid = EXCLUDED.external_uid, external_username = EXCLUDED.external_username, updated_at = NOW()`,
		tenantID, pluginName, endpointKey, strconv.Itoa(uid), username); err != nil {
		hlog.CtxWarnf(ctx, "mofang: 保存客户账号映射失败 tenant=%d uid=%d: %v", tenantID, uid, err)
	}
}
