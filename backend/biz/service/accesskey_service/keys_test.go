package accesskey_service

import (
	"context"
	"strconv"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/tenant_audit"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestNormalizeScopesAndIPs(t *testing.T) {
	if got, ok := NormalizeScopes([]string{"trade", "TRADE", " manage "}); !ok || len(got) != 3 || got[0] != "read" {
		t.Fatalf("scopes normalize: %v %v", got, ok)
	}
	if _, ok := NormalizeScopes([]string{"admin"}); ok {
		t.Fatal("unknown scope must be rejected")
	}
	ips, ok := NormalizeIPList([]string{"198.51.100.7", "198.51.100.9/24", "198.51.100.7", " "})
	if !ok || len(ips) != 2 || ips[0] != "198.51.100.0/24" {
		t.Fatalf("ip normalize: %v %v", ips, ok)
	}
	if _, ok := NormalizeIPList([]string{"198.51.100.300"}); ok {
		t.Fatal("bad ip must be rejected")
	}
	if !IPAllowed("198.51.100.20", ips) || IPAllowed("203.0.113.5", ips) || IPAllowed("not-an-ip", ips) {
		t.Fatal("ip whitelist matching wrong")
	}
	if !IPAllowed("203.0.113.5", nil) {
		t.Fatal("empty whitelist = no limit")
	}
}

func TestRequiredScopes(t *testing.T) {
	cases := map[string]string{
		"GET /api/open/v1/orders":                           "read",
		"POST /api/open/v1/pricing/calculate":               "read",
		"POST /api/open/v1/orders":                          "trade",
		"POST /api/open/v1/orders/:id/pay":                  "trade",
		"POST /api/open/v1/instances/:id/renew":             "trade",
		"DELETE /api/open/v1/instances/:id":                 "trade",
		"PUT /api/open/v1/instances/:id/auto-renew":         "trade",
		"POST /api/open/v1/instances/:id/power":             "manage",
		"DELETE /api/open/v1/instances/:id/snapshots/:name": "manage",
	}
	for k, want := range cases {
		var method, path string
		for i := range k {
			if k[i] == ' ' {
				method, path = k[:i], k[i+1:]
				break
			}
		}
		got := RequiredScopes(method, path)
		if len(got) != 1 || got[0] != want {
			t.Fatalf("%s: got %v want %s", k, got, want)
		}
	}
	// 没登记的写接口：同时要 manage + trade
	if got := RequiredScopes("POST", "/api/open/v1/instances/:id/console"); len(got) != 1 || got[0] != ScopeManage {
		t.Errorf("开控制台要「管理资源」: %v", got)
	}
	if got := RequiredScopes("POST", "/api/open/v1/instances/:id/something-new"); len(got) != 2 {
		t.Fatalf("unregistered write must require manage+trade, got %v", got)
	}
}

func TestAccessKeyCRUDAndIsolation(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()

	// 所有者建一把带交易权限 + 来源 IP 的密钥：secret 只在这里出现
	k, ret := Create(ctx, fx.owner(), CreateReq{Remark: "对账脚本", Scopes: []string{"manage", "trade"}, IpWhitelist: []string{"198.51.100.0/24"}})
	if ret != code.Success || k.Secret == "" || k.KeyId == "" {
		t.Fatalf("owner create: ret=%d %+v", ret, k)
	}
	if len(k.Scopes) != 3 || k.CreatedBy.Id != fx.owner1 || k.Source != SourceConsole {
		t.Fatalf("created view wrong: %+v", k.KeyView)
	}
	list, meta, ret := List(ctx, fx.owner())
	if ret != code.Success || len(list) != 1 || meta.Used != 1 || meta.Limit != MaxPerTenant(ctx) {
		t.Fatalf("owner list: ret=%d n=%d meta=%+v", ret, len(list), meta)
	}

	// 只读子账号：授交易权限被拒；只读可以建；列表只看得到自己的
	if _, ret := Create(ctx, fx.member(), CreateReq{Scopes: []string{"trade"}}); ret != code.AccessKeyScopeExceedsRole {
		t.Fatalf("readonly member granting trade: want %d got %d", code.AccessKeyScopeExceedsRole, ret)
	}
	if _, ret := Create(ctx, fx.member(), CreateReq{Scopes: []string{"manage"}}); ret != code.AccessKeyScopeExceedsRole {
		t.Fatalf("readonly member granting manage: want %d got %d", code.AccessKeyScopeExceedsRole, ret)
	}
	mk, ret := Create(ctx, fx.member(), CreateReq{Remark: "只读看板"})
	if ret != code.Success || len(mk.Scopes) != 1 || mk.Scopes[0] != ScopeRead {
		t.Fatalf("readonly member read key: ret=%d %+v", ret, mk)
	}
	mlist, _, _ := List(ctx, fx.member())
	if len(mlist) != 1 || mlist[0].Id != mk.Id {
		t.Fatalf("member must only see own key, got %d", len(mlist))
	}
	// 子账号动不了所有者的密钥（回不存在，不暴露存在性）
	if _, ret := SetEnabled(ctx, fx.member(), k.Id, false); ret != code.AccessKeyNotFound {
		t.Fatalf("member disabling owner's key: want %d got %d", code.AccessKeyNotFound, ret)
	}
	if ret := Delete(ctx, fx.member(), k.Id); ret != code.AccessKeyNotFound {
		t.Fatalf("member deleting owner's key: want %d got %d", code.AccessKeyNotFound, ret)
	}
	// 子账号给自己的密钥加 trade 也不行
	trade := []string{"trade"}
	if _, ret := Update(ctx, fx.member(), mk.Id, UpdateReq{Scopes: &trade}); ret != code.AccessKeyScopeExceedsRole {
		t.Fatalf("member upgrading own key: want %d got %d", code.AccessKeyScopeExceedsRole, ret)
	}
	// 管理员子账号也不能给只读成员建的密钥加 trade：运行时会被创建人角色截掉，改了等于没改
	if _, ret := Update(ctx, fx.admin(), mk.Id, UpdateReq{Scopes: &trade}); ret != code.AccessKeyScopeExceedsRole {
		t.Fatalf("admin upgrading readonly member's key: want %d got %d", code.AccessKeyScopeExceedsRole, ret)
	}

	// 别的客户：看不到、改不了、删不掉
	olist, _, _ := List(ctx, fx.other())
	if len(olist) != 0 {
		t.Fatalf("other tenant sees %d keys", len(olist))
	}
	remark := "hijack"
	if _, ret := Update(ctx, fx.other(), k.Id, UpdateReq{Remark: &remark}); ret != code.AccessKeyNotFound {
		t.Fatalf("other tenant update: want %d got %d", code.AccessKeyNotFound, ret)
	}
	if _, ret := ResetSecret(ctx, fx.other(), k.Id); ret != code.AccessKeyNotFound {
		t.Fatalf("other tenant reset: want %d got %d", code.AccessKeyNotFound, ret)
	}
	if ret := Delete(ctx, fx.other(), k.Id); ret != code.AccessKeyNotFound {
		t.Fatalf("other tenant delete: want %d got %d", code.AccessKeyNotFound, ret)
	}

	// 改 IP、停用、启用、重置
	ips := []string{"198.51.100.8", "bad"}
	if _, ret := Update(ctx, fx.owner(), k.Id, UpdateReq{IpWhitelist: &ips}); ret != code.AccessKeyIPInvalid {
		t.Fatalf("bad ip update: %d", ret)
	}
	ips = []string{"198.51.100.8"}
	if v, ret := Update(ctx, fx.owner(), k.Id, UpdateReq{IpWhitelist: &ips}); ret != code.Success || len(v.IpWhitelist) != 1 {
		t.Fatalf("ip update: %d %+v", ret, v)
	}
	if v, ret := SetEnabled(ctx, fx.owner(), k.Id, false); ret != code.Success || v.Status != StatusDisabled {
		t.Fatalf("disable: %d", ret)
	}
	if v, ret := SetEnabled(ctx, fx.owner(), k.Id, true); ret != code.Success || v.Status != StatusEnabled {
		t.Fatalf("enable: %d", ret)
	}
	r, ret := ResetSecret(ctx, fx.owner(), k.Id)
	if ret != code.Success || r.Secret == "" || r.Secret == k.Secret {
		t.Fatalf("reset secret: %d", ret)
	}

	// 平台停用后客户不能自己再打开
	if _, ret := AdminSetEnabled(ctx, AdminActor{AdminID: 1, Name: "ops"}, k.Id, false); ret != code.Success {
		t.Fatalf("admin disable: %d", ret)
	}
	if _, ret := SetEnabled(ctx, fx.owner(), k.Id, true); ret != code.AccessKeyDisabledByAdmin {
		t.Fatalf("enable after admin disable: want %d got %d", code.AccessKeyDisabledByAdmin, ret)
	}
	if _, ret := AdminSetEnabled(ctx, AdminActor{AdminID: 1, Name: "ops"}, k.Id, true); ret != code.Success {
		t.Fatalf("admin enable: %d", ret)
	}

	// 操作记录：创建、改 IP、停用、启用、重置、平台停用、平台启用都落在 T1 名下
	logs, total := tenant_audit.List(ctx, tenant_audit.Query{TenantID: fx.t1, Category: entity.AuditCategoryAccessKey, TargetID: k.Id})
	if total < 7 {
		t.Fatalf("audit logs for key: want >=7 got %d (%v)", total, logs)
	}
	if _, total, _ := Logs(ctx, fx.member(), 1, 50); total != 1 {
		t.Fatalf("member sees only own audit entries, got %d", total)
	}
	if _, total, _ := Logs(ctx, fx.other(), 1, 50); total != 0 {
		t.Fatalf("other tenant must see no audit entries, got %d", total)
	}

	// 删除
	if ret := Delete(ctx, fx.owner(), k.Id); ret != code.Success {
		t.Fatalf("delete: %d", ret)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM api_key_policies WHERE api_key_id = $1`, k.Id).Scan(&n)
	if n != 0 {
		t.Fatal("policy row must be deleted with key")
	}
}

func TestAccessKeyLimitAndResellerKeysReadOnly(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	prev := GetSettings(ctx)
	defer SaveSettings(ctx, prev)
	if ret := SaveSettings(ctx, Settings{MaxPerTenant: 2}); ret != code.Success {
		t.Fatalf("save settings: %d", ret)
	}
	if ret := SaveSettings(ctx, Settings{MaxPerTenant: 0}); ret != code.AccessKeySettingsInvalid {
		t.Fatalf("invalid settings must be rejected: %d", ret)
	}
	// 一把代理商老密钥（无策略行）也算进上限
	var legacyID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES ($1, $2, 'x', 'legacy') RETURNING id`,
		fx.t1, "ak_legacy_"+strconv.FormatInt(fx.t1, 10)).Scan(&legacyID); err != nil {
		t.Fatalf("legacy key: %v", err)
	}
	if _, ret := Create(ctx, fx.owner(), CreateReq{}); ret != code.Success {
		t.Fatalf("2nd key: %d", ret)
	}
	if _, ret := Create(ctx, fx.owner(), CreateReq{}); ret != code.AccessKeyLimitReached {
		t.Fatalf("3rd key over limit: want %d got %d", code.AccessKeyLimitReached, ret)
	}
	// 代理商密钥在这里只读：所有者看得到但改不了，子账号连看都看不到
	list, _, _ := List(ctx, fx.owner())
	found := false
	for _, v := range list {
		if v.Id == legacyID {
			found = true
			if v.Source != SourceReseller || v.Editable || len(v.Scopes) != 3 {
				t.Fatalf("legacy view wrong: %+v", v)
			}
		}
	}
	if !found {
		t.Fatal("owner must see reseller key")
	}
	if _, ret := SetEnabled(ctx, fx.owner(), legacyID, false); ret != code.AccessKeyResellerKeyLocked {
		t.Fatalf("legacy key locked: want %d got %d", code.AccessKeyResellerKeyLocked, ret)
	}
	if _, ret := SetEnabled(ctx, fx.member(), legacyID, false); ret != code.AccessKeyNotFound {
		t.Fatalf("member on legacy key: want %d got %d", code.AccessKeyNotFound, ret)
	}
}
