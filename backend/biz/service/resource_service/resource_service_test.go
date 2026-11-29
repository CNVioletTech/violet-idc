package resource_service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/resource"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// TestMain 把工作目录调整到仓库根，使 godotenv 能找到 .env。
func TestMain(m *testing.M) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

// resetSvc 清空单例方便测试间复用 Service.
func resetSvc(t *testing.T) {
	t.Helper()
	// 不重置 once，单例本身复用 globals.DB，没问题
}

// TestResourceService_DomainCRUD: 创建 → 查询 → 更新 → 删除资源域全链路。
func TestResourceService_DomainCRUD(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	resetSvc(t)

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	suffix := time.Now().UnixNano()
	dCode := fmt.Sprintf("svc-east-%d", suffix)

	// 1) Create
	createReq := &resource.CreateResourceDomainReq{
		Name: "服务测试-华东",
		Code: dCode,
	}
	if _, c1 := s.CreateResourceDomain(ctx, c, createReq); c1 != code.ResourceSuccess {
		t.Fatalf("CreateResourceDomain expected ResourceSuccess got %d", c1)
	}

	// 找回创建的资源域
	created := s.resourceRepo.FindResourceDomainByCode(ctx, dCode)
	if created == nil {
		t.Fatalf("created domain not found by code %s", dCode)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_domains WHERE id = $1`, created.Id)
	}()

	// 1.b) 重复 code 应被拒绝
	if _, c1 := s.CreateResourceDomain(ctx, c, createReq); c1 != code.ResourceDomainCodeExists {
		t.Errorf("duplicate code expected ResourceDomainCodeExists got %d", c1)
	}

	// 2) List 应包含此项
	listResp, c2 := s.ListResourceDomain(ctx, c, &resource.ListResourceDomainReq{})
	if c2 != code.ResourceSuccess {
		t.Errorf("ListResourceDomain expected success got %d", c2)
	}
	if listResp == nil || listResp.Count < 1 {
		t.Errorf("ListResourceDomain count expected >=1, got %v", listResp)
	}

	// 3) Update
	newName := "服务测试-华东-改"
	updateReq := &resource.UpdateResourceDomainReq{
		Id:   created.Id,
		Name: &newName,
	}
	if _, c3 := s.UpdateResourceDomain(ctx, c, updateReq); c3 != code.ResourceSuccess {
		t.Errorf("UpdateResourceDomain expected success got %d", c3)
	}
	if got := s.resourceRepo.FindResourceDomainByID(ctx, created.Id); got == nil || got.Name != newName {
		t.Errorf("update did not take effect, got=%v", got)
	}

	// 3.b) 不存在的 ID
	if _, c3 := s.UpdateResourceDomain(ctx, c, &resource.UpdateResourceDomainReq{Id: 9999999999}); c3 != code.ResourceDomainNotFound {
		t.Errorf("update non-existent expected ResourceDomainNotFound got %d", c3)
	}

	// 4) Delete
	if _, c4 := s.DeleteResourceDomain(ctx, c, &resource.DeleteResourceDomainReq{Id: created.Id}); c4 != code.ResourceSuccess {
		t.Errorf("DeleteResourceDomain expected success got %d", c4)
	}
	// 软删除后再查应该为 nil
	if got := s.resourceRepo.FindResourceDomainByID(ctx, created.Id); got != nil {
		t.Errorf("after delete still findable: %v", got)
	}
}

// TestResourceService_PoolAndInstance: 在已有 domain 下创建 pool / instance / 校验级联约束。
func TestResourceService_PoolAndInstance(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	suffix := time.Now().UnixNano()

	// 资源类型 (FK 必需)
	rtCode := fmt.Sprintf("svc_rt_%d", suffix)
	var rtID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, status)
		 VALUES ($1, $2, 'compute', 1) RETURNING id`,
		rtCode, "测试资源类型",
	).Scan(&rtID); err != nil {
		t.Skipf("skip: create cloud_resource_type failed: %v", err)
	}
	defer func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id=$1`, rtID) }()

	// 1) 先建 domain
	dCode := fmt.Sprintf("svc-pool-domain-%d", suffix)
	if _, cc := s.CreateResourceDomain(ctx, c, &resource.CreateResourceDomainReq{Name: "池测试域", Code: dCode}); cc != code.ResourceSuccess {
		t.Fatalf("CreateResourceDomain failed: %d", cc)
	}
	domain := s.resourceRepo.FindResourceDomainByCode(ctx, dCode)
	if domain == nil {
		t.Fatalf("domain not found")
	}
	defer func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_domains WHERE id=$1`, domain.Id) }()

	// 2) 池创建走 service (会缺 resource_type_id, 不强制；由 NOT NULL 约束触发失败)
	// 这里直接 SQL 注入一个 pool 让我们能测试 instance 流程
	var poolID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO resource_pools (domain_id, resource_type_id, name, capacity_total, capacity_used, capacity_reserved, threshold_alert, status)
		 VALUES ($1, $2, $3, 10, 0, 0, 80, 1) RETURNING id`,
		domain.Id, rtID, "test-pool",
	).Scan(&poolID); err != nil {
		t.Fatalf("seed pool failed: %v", err)
	}
	defer func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_pools WHERE id=$1`, poolID) }()

	// 3) Service: 创建 ResourceInstance
	instanceName := fmt.Sprintf("ins-%d", suffix)
	if _, cc := s.CreateResourceInstance(ctx, c, &resource.CreateResourceInstanceReq{
		PoolId: poolID,
		Name:   instanceName,
	}); cc != code.ResourceSuccess {
		t.Fatalf("CreateResourceInstance failed: %d", cc)
	}

	// 找出新建实例
	insResp := s.resourceRepo.ListResourceInstance(ctx, &repo.ListResourceInstanceReq{
		PoolId: poolID,
		Page:   1,
		Limit:  10,
	})
	if insResp.Count != 1 {
		t.Errorf("expected 1 instance got %d", insResp.Count)
	}
	insID := insResp.List[0].Id
	defer func() { _, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_instances WHERE id=$1`, insID) }()

	// 4) ListResourceInstance via service
	listResp, cc := s.ListResourceInstance(ctx, c, &resource.ListResourceInstanceReq{
		PoolId: poolID,
		Page:   1,
		Limit:  10,
	})
	if cc != code.ResourceSuccess {
		t.Errorf("ListResourceInstance code=%d", cc)
	}
	if listResp == nil || listResp.Count != 1 {
		t.Errorf("ListResourceInstance count expected 1 got %v", listResp)
	}

	// 5) 删 domain 应被资源池阻挡
	if _, cc := s.DeleteResourceDomain(ctx, c, &resource.DeleteResourceDomainReq{Id: domain.Id}); cc != code.ResourceDomainHasPools {
		t.Errorf("DeleteResourceDomain with pools expected ResourceDomainHasPools got %d", cc)
	}

	// 6) 删 pool 应被资源实例阻挡
	if _, cc := s.DeleteResourcePool(ctx, c, &resource.DeleteResourcePoolReq{Id: poolID}); cc != code.ResourcePoolHasInstances {
		t.Errorf("DeleteResourcePool with instances expected ResourcePoolHasInstances got %d", cc)
	}

	// 7) Delete instance
	if _, cc := s.DeleteResourceInstance(ctx, c, &resource.DeleteResourceInstanceReq{Id: insID}); cc != code.ResourceSuccess {
		t.Errorf("DeleteResourceInstance code=%d", cc)
	}
}

// TestResourceService_ListPublicResourceDomain: 用户端只看到 active 域.
func TestResourceService_ListPublicResourceDomain(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	suffix := time.Now().UnixNano()
	dCodeActive := fmt.Sprintf("svc-pub-active-%d", suffix)
	dCodeRetired := fmt.Sprintf("svc-pub-retired-%d", suffix)

	statusActive := int32(1)
	statusRetired := int32(3)
	if _, cc := s.CreateResourceDomain(ctx, c, &resource.CreateResourceDomainReq{
		Name:   "active-domain",
		Code:   dCodeActive,
		Status: &statusActive,
	}); cc != code.ResourceSuccess {
		t.Fatalf("create active failed: %d", cc)
	}
	if _, cc := s.CreateResourceDomain(ctx, c, &resource.CreateResourceDomainReq{
		Name:   "retired-domain",
		Code:   dCodeRetired,
		Status: &statusRetired,
	}); cc != code.ResourceSuccess {
		t.Fatalf("create retired failed: %d", cc)
	}
	dActive := s.resourceRepo.FindResourceDomainByCode(ctx, dCodeActive)
	dRetired := s.resourceRepo.FindResourceDomainByCode(ctx, dCodeRetired)
	defer func() {
		if dActive != nil {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_domains WHERE id=$1`, dActive.Id)
		}
		if dRetired != nil {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_domains WHERE id=$1`, dRetired.Id)
		}
	}()

	resp, cc := s.ListPublicResourceDomain(ctx, c, &resource.ListPublicResourceDomainReq{})
	if cc != code.ResourceSuccess {
		t.Fatalf("ListPublicResourceDomain code=%d", cc)
	}
	// 校验 active 在公共列表里, retired 不在
	foundActive := false
	foundRetired := false
	for _, d := range resp.List {
		if d.Code == dCodeActive {
			foundActive = true
		}
		if d.Code == dCodeRetired {
			foundRetired = true
		}
	}
	if !foundActive {
		t.Errorf("expected active domain in public list")
	}
	if foundRetired {
		t.Errorf("retired domain leaked into public list")
	}
}
