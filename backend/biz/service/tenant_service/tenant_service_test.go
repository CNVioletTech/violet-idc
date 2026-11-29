package tenant_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/tenant"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/hertz-contrib/jwt"
)

// seedUserAndTenant 直接 INSERT 一条 users + tenants 用于测试,
// 返回 (userID, tenantID, cleanup).
func seedUserAndTenant(t *testing.T, ctx context.Context) (int64, int64, func()) {
	t.Helper()

	suffix := time.Now().UnixNano()
	username := fmt.Sprintf("ts_user_%d", suffix)
	tenantName := fmt.Sprintf("ts_tenant_%d", suffix)

	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		username, "hash:disabled",
	).Scan(&userID); err != nil {
		t.Fatalf("insert user failed: %v", err)
	}

	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		// 清理 user
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
		t.Fatalf("insert tenant failed: %v", err)
	}

	cleanup := func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	}
	return userID, tenantID, cleanup
}

// ctxWithUserID 在请求上下文塞入 jwt claims 让 middleware.GetUserIDFromClaims 能取到
func ctxWithUserID(c *app.RequestContext, userID int64) {
	claims := jwt.MapClaims{
		middleware.IdentityKeyUserID:    float64(userID),
		middleware.IdentityKeyUsername:  "test",
		middleware.IdentityKeyNickname:  "test",
		middleware.IdentityKeyTokenType: middleware.TokenTypeUser,
	}
	c.Set("JWT_PAYLOAD", claims)
}

// ============= Admin =============

func TestTenantService_AdminListTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	_, _, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	s := Get()
	req := &tenant.AdminListTenantReq{Page: 1, Limit: 10}
	resp, status := s.AdminListTenant(ctx, c, req)
	if status != code.TenantSuccess {
		t.Fatalf("AdminListTenant code = %d want %d", status, code.TenantSuccess)
	}
	if resp == nil {
		t.Fatal("AdminListTenant resp nil")
	}
	if resp.Count < 1 {
		t.Errorf("expect count >= 1 got %d", resp.Count)
	}
}

func TestTenantService_AdminGetTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	_, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	s := Get()
	req := &tenant.AdminGetTenantReq{Id: tenantID}
	resp, status := s.AdminGetTenant(ctx, c, req)
	if status != code.TenantSuccess {
		t.Fatalf("AdminGetTenant code = %d want %d", status, code.TenantSuccess)
	}
	if resp == nil || resp.Id != tenantID {
		t.Fatalf("AdminGetTenant resp invalid: %+v", resp)
	}

	// not found case
	notFoundResp, notFoundCode := s.AdminGetTenant(ctx, c, &tenant.AdminGetTenantReq{Id: -1})
	if notFoundCode != code.TenantNotFound {
		t.Errorf("expect TenantNotFound got %d (resp=%v)", notFoundCode, notFoundResp)
	}
}

func TestTenantService_AdminUpdateTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	_, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	s := Get()
	newName := "updated_name"
	newPhone := "13900000000"
	req := &tenant.AdminUpdateTenantReq{
		Id:           tenantID,
		Name:         &newName,
		ContactPhone: &newPhone,
	}
	_, status := s.AdminUpdateTenant(ctx, c, req)
	if status != code.TenantSuccess {
		t.Fatalf("AdminUpdateTenant code = %d want %d", status, code.TenantSuccess)
	}

	// 校验已写入
	got := s.tenantRepo.FindByID(ctx, tenantID)
	if got == nil || got.Name != newName {
		t.Errorf("expect name=%s got=%+v", newName, got)
	}

	// not found case
	_, nfCode := s.AdminUpdateTenant(ctx, c, &tenant.AdminUpdateTenantReq{Id: -1, Name: &newName})
	if nfCode != code.TenantNotFound {
		t.Errorf("expect TenantNotFound got %d", nfCode)
	}
}

func TestTenantService_AdminFreezeTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	_, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	s := Get()
	_, status := s.AdminFreezeTenant(ctx, c, &tenant.AdminFreezeTenantReq{Id: tenantID})
	if status != code.TenantSuccess {
		t.Fatalf("AdminFreezeTenant code = %d want %d", status, code.TenantSuccess)
	}
	got := s.tenantRepo.FindByID(ctx, tenantID)
	if got == nil || got.Status != tenantStatusFrozen {
		t.Errorf("expect status=%d got=%+v", tenantStatusFrozen, got)
	}

	// 幂等
	_, status2 := s.AdminFreezeTenant(ctx, c, &tenant.AdminFreezeTenantReq{Id: tenantID})
	if status2 != code.TenantSuccess {
		t.Errorf("freeze twice should be success, got %d", status2)
	}

	// 不存在
	_, nfCode := s.AdminFreezeTenant(ctx, c, &tenant.AdminFreezeTenantReq{Id: -1})
	if nfCode != code.TenantNotFound {
		t.Errorf("expect TenantNotFound got %d", nfCode)
	}
}

func TestTenantService_AdminUnfreezeTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	_, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	s := Get()

	// 先冻结再解冻
	_, _ = s.AdminFreezeTenant(ctx, c, &tenant.AdminFreezeTenantReq{Id: tenantID})

	_, status := s.AdminUnfreezeTenant(ctx, c, &tenant.AdminUnfreezeTenantReq{Id: tenantID})
	if status != code.TenantSuccess {
		t.Fatalf("AdminUnfreezeTenant code = %d want %d", status, code.TenantSuccess)
	}
	got := s.tenantRepo.FindByID(ctx, tenantID)
	if got == nil || got.Status != tenantStatusActive {
		t.Errorf("expect status=%d got=%+v", tenantStatusActive, got)
	}

	// not found
	_, nfCode := s.AdminUnfreezeTenant(ctx, c, &tenant.AdminUnfreezeTenantReq{Id: -1})
	if nfCode != code.TenantNotFound {
		t.Errorf("expect TenantNotFound got %d", nfCode)
	}
}

// ============= User =============

func TestTenantService_GetMyTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	userID, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	ctxWithUserID(c, userID)

	s := Get()
	resp, status := s.GetMyTenant(ctx, c, &tenant.GetMyTenantReq{})
	if status != code.TenantSuccess {
		t.Fatalf("GetMyTenant code = %d want %d", status, code.TenantSuccess)
	}
	if resp == nil || resp.Id != tenantID {
		t.Errorf("expect tenant id=%d got=%+v", tenantID, resp)
	}

	// 没有 user_id -> identity 缺失
	c2 := app.NewContext(1)
	_, missingCode := s.GetMyTenant(ctx, c2, &tenant.GetMyTenantReq{})
	if missingCode != code.TenantUserIdentityMissing {
		t.Errorf("expect TenantUserIdentityMissing got %d", missingCode)
	}
}

func TestTenantService_UpdateMyTenant(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	userID, tenantID, cleanup := seedUserAndTenant(t, ctx)
	defer cleanup()

	c := app.NewContext(1)
	ctxWithUserID(c, userID)

	s := Get()
	newName := "my_new_name"
	_, status := s.UpdateMyTenant(ctx, c, &tenant.UpdateMyTenantReq{Name: &newName})
	if status != code.TenantSuccess {
		t.Fatalf("UpdateMyTenant code = %d want %d", status, code.TenantSuccess)
	}
	got := s.tenantRepo.FindByID(ctx, tenantID)
	if got == nil || got.Name != newName {
		t.Errorf("expect name=%s got=%+v", newName, got)
	}

	// 缺失身份
	c2 := app.NewContext(1)
	_, miss := s.UpdateMyTenant(ctx, c2, &tenant.UpdateMyTenantReq{Name: &newName})
	if miss != code.TenantUserIdentityMissing {
		t.Errorf("expect TenantUserIdentityMissing got %d", miss)
	}
}
