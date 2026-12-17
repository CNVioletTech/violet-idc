package reseller

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/handler/zjmfcompat"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ==================== 魔方 v10 对接（代理商把本平台配成它魔方的供应商） ====================

// supplierURL 对方魔方「供应商地址」：本站根 + /zjmf（按当前请求的 scheme/host 拼，经 CDN/反代也对）。
func supplierURL(c *app.RequestContext) string {
	scheme := strings.ToLower(strings.TrimSpace(string(c.GetHeader("X-Forwarded-Proto"))))
	if scheme == "" {
		scheme = strings.ToLower(string(c.URI().Scheme()))
		if scheme == "" {
			scheme = "http"
		}
	}
	host := string(c.Host())
	if fh := strings.TrimSpace(string(c.GetHeader("X-Forwarded-Host"))); fh != "" {
		host = fh
	}
	return scheme + "://" + host + "/zjmf"
}

func loadOwnKey(ctx context.Context, c *app.RequestContext) (id int64, keyID string, pub string, created string, username string, ok bool) {
	tid := tenantOf(ctx, c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ResellerUserIdentityMissing)
		return
	}
	id, _ = strconv.ParseInt(c.Param("id"), 10, 64)
	var createdAt *string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT ak.key_id, COALESCE(ak.zjmf_public_key, ''), to_char(ak.zjmf_key_created_at, 'YYYY-MM-DD HH24:MI:SS'), u.username
		  FROM api_keys ak JOIN tenants t ON t.id = ak.tenant_id JOIN users u ON u.id = t.user_id
		 WHERE ak.id = $1 AND ak.tenant_id = $2`, id, tid).Scan(&keyID, &pub, &createdAt, &username)
	if err != nil {
		utils.Error(ctx, c, code.ResellerApiKeyNotFound)
		return
	}
	if createdAt != nil {
		created = *createdAt
	}
	return id, keyID, pub, created, username, true
}

// ZjmfInfo GET /v1/reseller/api-keys/:id/zjmf
func ZjmfInfo(ctx context.Context, c *app.RequestContext) {
	_, keyID, pub, created, username, ok := loadOwnKey(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"supplier_url":   supplierURL(c),
		"username":       username,
		"key_id":         keyID,
		"has_keypair":    pub != "",
		"key_created_at": created,
		"public_key":     pub,
	})
}

// ZjmfKeypair POST /v1/reseller/api-keys/:id/zjmf-keypair
//
// 生成（或重新生成）RSA-4096 密钥对：公钥存 api_keys.zjmf_public_key，私钥只返回这一次，
// 由代理商填进它魔方的「供应商 → secret」。重新生成后旧私钥立即失效（回推用新公钥加密）。
func ZjmfKeypair(ctx context.Context, c *app.RequestContext) {
	id, keyID, _, _, username, ok := loadOwnKey(ctx, c)
	if !ok {
		return
	}
	priv, pub, err := zjmfcompat.GenerateKeypair()
	if err != nil {
		hlog.CtxErrorf(ctx, "zjmf keypair: %v", err)
		utils.Error(ctx, c, code.ResellerApplyFailed)
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE api_keys SET zjmf_public_key = $2, zjmf_key_created_at = NOW(), updated_at = NOW() WHERE id = $1`, id, pub); err != nil {
		hlog.CtxErrorf(ctx, "zjmf keypair save: %v", err)
		utils.Error(ctx, c, code.ResellerApplyFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"supplier_url": supplierURL(c),
		"username":     username,
		"key_id":       keyID,
		"private_key":  priv, // 仅此一次
		"public_key":   pub,
	})
}

// RotateApiKeySecret POST /v1/reseller/api-keys/:id/rotate-secret
//
// secret 只在创建时展示一次；丢了（或想换）就重置：旧 secret 立即失效，新的只返回这一次。
// 用它的对接（HMAC 开放 API、魔方供应商密码）都要同步改。
func RotateApiKeySecret(ctx context.Context, c *app.RequestContext) {
	id, keyID, _, _, username, ok := loadOwnKey(ctx, c)
	if !ok {
		return
	}
	secret := randomHex(32)
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE api_keys SET secret = $2, updated_at = NOW() WHERE id = $1`, id, secret); err != nil {
		hlog.CtxErrorf(ctx, "rotate api key secret: %v", err)
		utils.Error(ctx, c, code.ResellerApplyFailed)
		return
	}
	utils.Ok(ctx, c, code.ResellerSuccess, map[string]any{
		"key_id":       keyID,
		"secret":       secret, // 仅此一次
		"username":     username,
		"supplier_url": supplierURL(c),
	})
}
