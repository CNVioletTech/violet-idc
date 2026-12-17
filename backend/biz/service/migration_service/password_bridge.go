package migration_service

// 登录桥：迁移来的客户第一次登录时，用旧系统的哈希算法校验，通过后由登录链路换成 bcrypt。
//
// 两代魔方（ThinkCMF cmf_password）：
//
//	zjmf        "###" + md5(md5(AUTHCODE + 密码))
//	zjmf_plain  md5(AUTHCODE + 密码)          （v10 里从 zkeys 迁入的账号）
//
// AUTHCODE 随每个用户存在 users.extra.legacy_password.authcode_enc（平台加密器加密），
// 没有加密器时退化为明文 authcode 字段。校验只发生在 bcrypt 不通过之后，且只对带旧哈希的账号。

import (
	"context"
	"crypto/md5" //nolint:gosec // 对方系统的算法就是 md5
	"encoding/base64"
	"encoding/hex"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/interop/migrate"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func init() { password.SetLegacyVerifier(verifyLegacyPassword) }

func md5hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec
	return hex.EncodeToString(sum[:])
}

// ZJMFHash 两代魔方的密码哈希（导出给测试与工具用）。
func ZJMFHash(authcode, plain string) string { return "###" + md5hex(md5hex(authcode+plain)) }

// ZJMFPlainHash zkeys 迁入账号的哈希。
func ZJMFPlainHash(authcode, plain string) string { return md5hex(authcode + plain) }

func verifyLegacyPassword(extra map[string]any, plain string) bool {
	lp, _ := extra["legacy_password"].(map[string]any)
	if lp == nil {
		return false
	}
	hash, _ := lp["hash"].(string)
	scheme, _ := lp["scheme"].(string)
	authcode, _ := lp["authcode"].(string)
	if enc, _ := lp["authcode_enc"].(string); enc != "" && globals.RealKycCipher != nil {
		if raw, err := base64.StdEncoding.DecodeString(enc); err == nil {
			if dec, err := globals.RealKycCipher.Decrypt(raw); err == nil {
				authcode = string(dec)
			}
		}
	}
	hash = strings.TrimSpace(hash)
	switch migrate.PasswordScheme(scheme) {
	case migrate.PasswordZJMF:
		if authcode == "" {
			return false
		}
		return strings.EqualFold(ZJMFHash(authcode, plain), hash)
	case migrate.PasswordZJMFPlain:
		if authcode == "" {
			return false
		}
		return strings.EqualFold(ZJMFPlainHash(authcode, plain), hash)
	case migrate.PasswordBcrypt:
		return password.CheckPassword(plain, hash)
	}
	return false
}

// UpgradeLegacyPassword 旧哈希校验通过后：写入 bcrypt、删掉旧哈希（只保留 legacy_upgraded_at 留痕）。
func UpgradeLegacyPassword(ctx context.Context, userID int64, plain string) {
	hash, err := password.HashPassword(plain)
	if err != nil || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE users
		SET password = $2,
		    extra = (COALESCE(extra, '{}'::jsonb) - 'legacy_password') || jsonb_build_object('legacy_upgraded_at', to_char(NOW(), 'YYYY-MM-DD HH24:MI:SS')),
		    updated_at = NOW()
		WHERE id = $1`, userID, hash); err != nil {
		hlog.CtxErrorf(ctx, "migration: 旧密码升级为 bcrypt 失败 user=%d: %v", userID, err)
	}
}
