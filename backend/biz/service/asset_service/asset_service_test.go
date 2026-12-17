package asset_service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// uniqTenantID 基于纳秒时间戳生成测试隔离ID
func uniqTenantID() int64 {
	return time.Now().UnixNano()/1000 + int64(time.Now().Nanosecond()%1000)
}

// seedUser 插入一条 users 记录用于满足外键
func seedUser(ctx context.Context, t *testing.T, suffix string) int64 {
	t.Helper()
	username := fmt.Sprintf("asset_test_%s_%d", suffix, time.Now().UnixNano())
	var id int64
	err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		 VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		username,
	).Scan(&id)
	if err != nil {
		t.Skipf("seed user failed: %v", err)
	}
	return id
}

// seedTenant 直接插入一条最小可用的 tenant 记录 (会先创建 user)
func seedTenant(ctx context.Context, t *testing.T, name string) (tenantID, userID int64) {
	t.Helper()
	userID = seedUser(ctx, t, name)
	err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		 VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`,
		userID, name,
	).Scan(&tenantID)
	if err != nil {
		t.Skipf("seed tenant failed: %v", err)
	}
	return tenantID, userID
}

// cleanupAsset 清理测试产生的账户/流水/租户/用户
func cleanupAsset(ctx context.Context, tenantID, userID int64, accountIDs ...int64) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	for _, id := range accountIDs {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_transactions WHERE account_id = $1", id)
	}
	// 提现写 transaction_records（tenant_id 有外键），不删就删不掉租户
	_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM transaction_records WHERE tenant_id = $1", tenantID)
	_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM asset_accounts WHERE tenant_id = $1", tenantID)
	_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM tenants WHERE id = $1", tenantID)
	_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM users WHERE id = $1", userID)
}

// seedAccount 直接通过 repo 创建一个资产账户
func seedAccount(ctx context.Context, t *testing.T, r repo.AssetRepo, tenantID int64, typ string, balance string) int64 {
	t.Helper()
	acc := &entity.AssetAccount{
		TenantId:       tenantID,
		Type:           typ,
		Currency:       "CNY",
		Name:           "test " + typ,
		Balance:        balance,
		FrozenAmount:   "0",
		TotalRecharged: "0",
		TotalConsumed:  "0",
		CreditLimit:    "0",
		Priority:       0,
		Status:         repo.AssetAccountStatusActive,
	}
	if !r.CreateAccount(ctx, acc) {
		t.Skipf("seed account failed")
	}
	// 重新查找新创建的账户 id (取该租户该类型最新一条)
	listResp := r.ListAssetAccount(ctx, &repo.ListAssetAccountReq{
		TenantId: &tenantID,
		Page:     1,
		Limit:    20,
	})
	if listResp == nil || len(listResp.List) == 0 {
		t.Skipf("seed account: list empty")
	}
	for _, a := range listResp.List {
		if a.Type == typ {
			return a.Id
		}
	}
	t.Skipf("seed account: not found")
	return 0
}

func TestAssetService_AdminListAssetAccount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	req := &asset.AdminListAssetAccountReq{TenantId: tenantID}
	resp, c0 := s.AdminListAssetAccount(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}
	if resp.Count < 1 {
		t.Fatalf("expected count >= 1, got %d", resp.Count)
	}
}

func TestAssetService_AdminAdjustAssetAccount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "100.0000")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	// 调账要求可追溯的操作人，模拟已登录管理员
	c.Set("admin_id", int64(1))

	// 加款
	req := &asset.AdminAdjustAssetAccountReq{Id: cashID, Amount: "50.0000", Reason: "test adjust"}
	resp, c0 := s.AdminAdjustAssetAccount(ctx, c, req)
	_ = resp
	if c0 != code.AdjustSuccess {
		t.Fatalf("expected AdjustSuccess, got %d", c0)
	}

	// 验证余额
	acc := s.assetRepo.GetAccountByID(ctx, cashID)
	if acc == nil {
		t.Fatalf("account missing after adjust")
	}
	// 100 + 50 = 150
	if acc.Balance != "150.0000" {
		t.Fatalf("balance after adjust = %q, want 150.0000", acc.Balance)
	}

	// 扣款
	req2 := &asset.AdminAdjustAssetAccountReq{Id: cashID, Amount: "-30.0000", Reason: "test deduct"}
	_, c1 := s.AdminAdjustAssetAccount(ctx, c, req2)
	if c1 != code.AdjustSuccess {
		t.Fatalf("expected AdjustSuccess for deduct, got %d", c1)
	}

	// 不足扣款
	req3 := &asset.AdminAdjustAssetAccountReq{Id: cashID, Amount: "-9999.0000", Reason: "test overdraft"}
	_, c2 := s.AdminAdjustAssetAccount(ctx, c, req3)
	if c2 == code.AdjustSuccess {
		t.Fatalf("expected failure on overdraft, got success")
	}
}

func TestAssetService_AdminFreezeAssetAccount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	req := &asset.AdminFreezeAssetAccountReq{Id: cashID}
	_, c0 := s.AdminFreezeAssetAccount(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}

	acc := s.assetRepo.GetAccountByID(ctx, cashID)
	if acc.Status != repo.AssetAccountStatusFrozen {
		t.Fatalf("status after freeze = %d, want frozen", acc.Status)
	}

	// 幂等 - 再次冻结仍成功
	_, c1 := s.AdminFreezeAssetAccount(ctx, c, req)
	if c1 != code.AssetSuccess {
		t.Fatalf("freeze idempotency failed, got %d", c1)
	}
}

func TestAssetService_AdminUnfreezeAssetAccount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	// 先冻结
	if !s.assetRepo.AdminFreezeAssetAccount(ctx, cashID) {
		t.Fatalf("setup freeze failed")
	}

	// 解冻
	req := &asset.AdminUnfreezeAssetAccountReq{Id: cashID}
	_, c0 := s.AdminUnfreezeAssetAccount(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}

	acc := s.assetRepo.GetAccountByID(ctx, cashID)
	if acc.Status != repo.AssetAccountStatusActive {
		t.Fatalf("status after unfreeze = %d, want active", acc.Status)
	}
}

func TestAssetService_AdminListAssetTransaction(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	// 先做一次充值产生流水
	if !s.assetRepo.Recharge(ctx, &repo.RechargeAggregateReq{AccountId: cashID, Amount: "100.0000"}) {
		t.Fatalf("recharge to seed transaction failed")
	}

	req := &asset.AdminListAssetTransactionReq{Id: cashID, Page: 1, Limit: 10}
	resp, c0 := s.AdminListAssetTransaction(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}
	if resp.Count < 1 {
		t.Fatalf("expected at least 1 transaction, got %d", resp.Count)
	}
}

func TestAssetService_ListAssetAccount(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	c.Set("tenant_id", tenantID)
	req := &asset.ListAssetAccountReq{}
	resp, c0 := s.ListAssetAccount(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}
	if resp.Count < 1 {
		t.Fatalf("expected count >= 1, got %d", resp.Count)
	}
}

func TestAssetService_ListAssetTransaction(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	if !s.assetRepo.Recharge(ctx, &repo.RechargeAggregateReq{AccountId: cashID, Amount: "10.0000"}) {
		t.Fatalf("recharge to seed transaction failed")
	}

	// 用户端接口的归属以上下文租户为准，测试必须模拟 tenant_resolver 注入，
	// 否则拿到的是"没有租户身份"的请求，会被当成越权拒掉
	c.Set("tenant_id", tenantID)

	req := &asset.ListAssetTransactionReq{Id: cashID, Page: 1, Limit: 10}
	resp, c0 := s.ListAssetTransaction(ctx, c, req)
	if c0 != code.AssetSuccess {
		t.Fatalf("expected AssetSuccess, got %d", c0)
	}
	if resp.Count < 1 {
		t.Fatalf("expected at least 1 tx, got %d", resp.Count)
	}

	// 越权回归：换一个租户身份再查同一个账户，必须拿不到流水。
	// 路径上的 :id 是账户 ID 不是身份，少了这条断言，归属校验被删掉也不会有测试报警
	other := app.NewContext(1)
	other.Set("tenant_id", tenantID+1)
	if _, c1 := s.ListAssetTransaction(ctx, other, req); c1 != code.AssetAccountNotFound {
		t.Fatalf("cross-tenant read should be denied, got %d", c1)
	}

	// 完全没有租户身份时同样拒绝，不能退化成"只按账户 ID 查"
	if _, c2 := s.ListAssetTransaction(ctx, app.NewContext(1), req); c2 != code.AssetAccountNotFound {
		t.Fatalf("missing tenant identity should be denied, got %d", c2)
	}
}

func TestAssetService_Recharge(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tenantID, userID := seedTenant(ctx, t, fmt.Sprintf("test_tenant_%d", time.Now().UnixNano()))
	cashID := seedAccount(ctx, t, s.assetRepo, tenantID, "cash", "0")
	defer cleanupAsset(ctx, tenantID, userID, cashID)

	c.Set("tenant_id", tenantID)
	// 两步式充值（阶段 6 起）：创建 pending payment + 支付链接，入账由网关回调驱动。
	// 走一个进程内的假支付插件。以前用的是没有插件的 bank 通道、靠「没插件也建单、回占位链接」那条路，
	// 2.6.3.0 起支付方式用不了直接拒（复查 verify-01），这里顺带锁住「不建单」。
	method := useFakeRechargePlugin(t, ctx)
	if _, rc := s.Recharge(ctx, c, &asset.RechargeReq{Amount: "200.0000", PayMethod: "bank"}); rc != code.UnsupportedPayMethod {
		t.Fatalf("没有 bank 这个支付插件，充值应回「不支持的支付方式」(%d)，得到 %d", code.UnsupportedPayMethod, rc)
	}
	var none int
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM payments WHERE tenant_id = $1`, tenantID).Scan(&none)
	if none != 0 {
		t.Fatalf("支付方式用不了时不该建待支付单，建了 %d 张", none)
	}
	req := &asset.RechargeReq{Amount: "200.0000", PayMethod: method}
	resp, c0 := s.Recharge(ctx, c, req)
	if c0 != code.RechargeSuccess {
		t.Fatalf("expected RechargeSuccess, got %d", c0)
	}
	if resp.OrderNo == "" || resp.PayUrl != "https://pay.example.com/recharge" {
		t.Fatalf("order_no / pay_url 不对：%+v", resp)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM payments WHERE payment_no = $1", resp.OrderNo)
	}()

	// 支付前不入账
	acc := s.assetRepo.GetAccountByID(ctx, cashID)
	if money.Cmp(acc.Balance, "0") != 0 {
		t.Fatalf("balance before callback = %q, want 0", acc.Balance)
	}
	// pending payment 已创建并关联账户
	var payStatus int16
	var relatedID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT status, related_id FROM payments WHERE payment_no = $1`, resp.OrderNo).
		Scan(&payStatus, &relatedID); err != nil {
		t.Fatalf("pending payment not found: %v", err)
	}
	if payStatus != 0 || relatedID != cashID {
		t.Fatalf("pending payment = (status=%d, related_id=%d), want (0, %d)", payStatus, relatedID, cashID)
	}

	// 金额非法测试
	req2 := &asset.RechargeReq{Amount: "0", PayMethod: method}
	_, c1 := s.Recharge(ctx, c, req2)
	if c1 == code.RechargeSuccess {
		t.Fatalf("expected invalid amount to fail")
	}
}

// fakeRechargePay 进程内的假支付插件（不是外部插件，不需要回调地址）。
type fakeRechargePay struct{ name string }

func (p *fakeRechargePay) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: p.name, Type: plugin.TypePayment, Title: "test recharge"}
}
func (p *fakeRechargePay) CreatePayment(context.Context, plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	return &plugin.PaymentResult{PayURL: "https://pay.example.com/recharge"}, nil
}
func (p *fakeRechargePay) VerifyCallback(context.Context, plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("unused")
}
func (p *fakeRechargePay) Refund(context.Context, plugin.RefundRequest) (string, error) {
	return "", errors.New("unused")
}
func (p *fakeRechargePay) Query(context.Context, string) (*plugin.PaymentQueryResult, error) {
	return nil, errors.New("unused")
}

type memPluginStore map[string]plugin.State

func (m memPluginStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m memPluginStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// useFakeRechargePlugin 注册并启用一个假支付插件，插件启停放在进程内（不写测试库的 plugins 表）。返回注册名。
func useFakeRechargePlugin(t *testing.T, ctx context.Context) string {
	t.Helper()
	const name = "t_asset_rcg"
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memPluginStore{})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })
	if !plugin.Replace(&fakeRechargePay{name: name}) {
		t.Fatalf("register fake plugin %s failed", name)
	}
	t.Cleanup(func() { plugin.Unregister(name) })
	if err := pm.SetEnabled(ctx, name, true); err != nil {
		t.Fatal(err)
	}
	return name
}
