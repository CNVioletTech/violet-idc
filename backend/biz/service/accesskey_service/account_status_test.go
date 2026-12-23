package accesskey_service

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// authz-05：创建密钥的子账号被禁用 / 锁定 / 注销后，他建的密钥不能再用；同租户别人建的不受影响。
// 租户所有者被禁用，则整个租户的密钥都不能用。重新启用后恢复。
func TestAccessKeyFollowsAccountStatus(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	r := openEngine()
	const ip = "198.51.100.40"
	mk := func(a Actor) *SecretView {
		t.Helper()
		k, ret := Create(ctx, a, CreateReq{Scopes: []string{"manage", "trade"}})
		if ret != code.Success {
			t.Fatalf("create: %d", ret)
		}
		return k
	}
	byAdmin, byOwner := mk(fx.admin()), mk(fx.owner())
	set := func(uid int64, what string) {
		t.Helper()
		if _, err := globals.DB.Pool.Exec(ctx, `UPDATE users SET `+what+` WHERE id = $1`, uid); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when string, k *SecretView, usable bool) {
		t.Helper()
		got, msg := call(r, k.KeyId, k.Secret, "GET", "/api/open/v1/orders", "", "", ip)
		if want := map[bool]int{true: 200, false: 401}[usable]; got != want {
			t.Errorf("%s：开放接口 HTTP %d %s，应为 %d", when, got, msg, want)
		}
	}
	supply := func(when string, k *SecretView, usable bool) {
		t.Helper()
		if RestrictedForSupply(ctx, k.Id) == usable {
			t.Errorf("%s：当供货口令用应为 %v", when, usable)
		}
	}
	check("都正常", byAdmin, true)
	for _, st := range []string{"status = 3", "status = 4", "status = 1, deleted_at = NOW()"} {
		set(fx.admin1, st)
		check("创建人 "+st, byAdmin, false)
		supply("创建人 "+st, byAdmin, false)
		check("创建人 "+st+"，所有者自己的密钥", byOwner, true)
		supply("创建人 "+st+"，所有者自己的密钥", byOwner, true)
		set(fx.admin1, "status = 1, deleted_at = NULL")
	}
	for _, st := range []string{"status = 1", "status = 0", "status = 2"} {
		set(fx.admin1, st)
		check("创建人 "+st, byAdmin, true)
		supply("创建人 "+st, byAdmin, true)
	}
	set(fx.owner1, "status = 3")
	check("所有者被禁用", byAdmin, false)
	check("所有者被禁用", byOwner, false)
	set(fx.owner1, "status = 1")
	check("所有者重新启用", byOwner, true)

	set(fx.admin1, "status = 3")
	if _, msg := call(r, byAdmin.KeyId, byAdmin.Secret, "GET", "/api/open/v1/orders", "", "", ip); !strings.Contains(msg, DenyCreatorDisabled) {
		t.Errorf("应说明是创建人的账号被停了: %s", msg)
	}
}
