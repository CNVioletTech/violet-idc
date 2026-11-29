package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// TestResourceRepo_Seed 为资源域 / 资源池 / 资源实例插入一组真实的种子数据，
// 校验各 Find/Count 接口可正常查询，并在最后清理插入的数据。
//
// 数据集:
//   - 2 个资源域: cn-east-1 (东部一区), cn-west-1 (西部一区)
//   - 4 个资源池: 每个资源域 2 个 (compute / storage)
//   - 6 个资源实例: 分布在 4 个资源池下
func TestResourceRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	suffix := time.Now().UnixNano()

	// 1) 先建一个 cloud_resource_type，因为 resource_pools.resource_type_id 是 NOT NULL FK。
	// 如果迁移已经预置 resource_type 我们也允许，所以这里独立创建可清理的副本。
	rtCode := fmt.Sprintf("seed_rt_%d", suffix)
	var rtID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO cloud_resource_types (code, name, provisioner_type, status)
		 VALUES ($1, $2, 'compute', 1) RETURNING id`,
		rtCode, "种子资源类型",
	).Scan(&rtID); err != nil {
		t.Skipf("skip: create cloud_resource_type failed: %v", err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID)
	}()

	// 2) 插入 2 个资源域 cn-east-1 / cn-west-1（带 suffix 防冲突）
	domainCodes := []string{
		fmt.Sprintf("cn-east-1-%d", suffix),
		fmt.Sprintf("cn-west-1-%d", suffix),
	}
	domainNames := []string{"华东一区(种子)", "华西一区(种子)"}
	domainIDs := make([]int64, 0, 2)
	for i, dc := range domainCodes {
		var did int64
		if err := globals.DB.Pool.QueryRow(ctx,
			`INSERT INTO resource_domains (code, name, type, country, status, sort_order)
			 VALUES ($1, $2, 'region', 'CN', 1, $3) RETURNING id`,
			dc, domainNames[i], i,
		).Scan(&did); err != nil {
			t.Fatalf("insert resource_domain %s failed: %v", dc, err)
		}
		domainIDs = append(domainIDs, did)
	}
	defer func() {
		for _, did := range domainIDs {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_domains WHERE id = $1`, did)
		}
	}()

	// 3) 每个域插入 2 个资源池 (compute, storage) — 共 4 个
	poolNames := []string{"compute-pool", "storage-pool"}
	poolIDs := make([]int64, 0, 4)
	for _, did := range domainIDs {
		for _, pn := range poolNames {
			var pid int64
			if err := globals.DB.Pool.QueryRow(ctx,
				`INSERT INTO resource_pools
				   (domain_id, resource_type_id, name, capacity_total, capacity_used, capacity_reserved, threshold_alert, status)
				 VALUES ($1, $2, $3, 100, 0, 0, 80, 1) RETURNING id`,
				did, rtID, fmt.Sprintf("%s-%d", pn, did),
			).Scan(&pid); err != nil {
				t.Fatalf("insert resource_pool failed: %v", err)
			}
			poolIDs = append(poolIDs, pid)
		}
	}
	defer func() {
		for _, pid := range poolIDs {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_pools WHERE id = $1`, pid)
		}
	}()

	// 4) 插入 6 个资源实例: 池 0/1 各 2 个, 池 2/3 各 1 个
	instanceLayout := []struct {
		poolIdx int
		count   int
	}{
		{0, 2},
		{1, 2},
		{2, 1},
		{3, 1},
	}
	instanceIDs := make([]int64, 0, 6)
	for _, layout := range instanceLayout {
		pid := poolIDs[layout.poolIdx]
		for j := 0; j < layout.count; j++ {
			var iid int64
			identifier := fmt.Sprintf("ri-%d-%d-%d", pid, j, suffix)
			if err := globals.DB.Pool.QueryRow(ctx,
				`INSERT INTO resource_instances (pool_id, identifier, status)
				 VALUES ($1, $2, 1) RETURNING id`,
				pid, identifier,
			).Scan(&iid); err != nil {
				t.Fatalf("insert resource_instance failed: %v", err)
			}
			instanceIDs = append(instanceIDs, iid)
		}
	}
	defer func() {
		for _, iid := range instanceIDs {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM resource_instances WHERE id = $1`, iid)
		}
	}()

	if got := len(instanceIDs); got != 6 {
		t.Fatalf("expected 6 instances, got %d", got)
	}

	// 5) 通过聚合 repo 校验
	r := NewResourceRepo()

	// 5.1 ListResourceDomain (status=1) 至少包含 2
	statusActive := int32(1)
	domResp := r.ListResourceDomain(ctx, &ListResourceDomainReq{Status: &statusActive})
	if domResp == nil || domResp.Count < 2 {
		t.Errorf("ListResourceDomain count expected >=2 got %v", domResp)
	}

	// 5.2 ListPublicResourceDomain
	pubResp := r.ListPublicResourceDomain(ctx, &ListPublicResourceDomainReq{})
	if pubResp == nil || pubResp.Count < 2 {
		t.Errorf("ListPublicResourceDomain count expected >=2 got %v", pubResp)
	}

	// 5.3 FindResourceDomainByCode
	if d := r.FindResourceDomainByCode(ctx, domainCodes[0]); d == nil {
		t.Errorf("FindResourceDomainByCode returned nil for %s", domainCodes[0])
	} else if d.Id != domainIDs[0] {
		t.Errorf("FindResourceDomainByCode id mismatch want=%d got=%d", domainIDs[0], d.Id)
	}

	// 5.4 ListResourcePool — 按 domain 过滤
	poolResp := r.ListResourcePool(ctx, &ListResourcePoolReq{
		Page:     1,
		Limit:    10,
		DomainId: &domainIDs[0],
	})
	if poolResp == nil {
		t.Fatalf("ListResourcePool nil")
	}
	if poolResp.Count != 2 {
		t.Errorf("ListResourcePool count expected 2 got %d", poolResp.Count)
	}
	for _, item := range poolResp.List {
		if item.AvailableCapacity != item.CapacityTotal-item.CapacityUsed {
			t.Errorf("AvailableCapacity calc wrong: total=%d used=%d available=%d",
				item.CapacityTotal, item.CapacityUsed, item.AvailableCapacity)
		}
	}

	// 5.5 CountResourcePoolByDomain
	if c := r.CountResourcePoolByDomain(ctx, domainIDs[0]); c != 2 {
		t.Errorf("CountResourcePoolByDomain expected 2 got %d", c)
	}

	// 5.6 ListResourceInstance — 按 pool 过滤
	insResp := r.ListResourceInstance(ctx, &ListResourceInstanceReq{
		Page:   1,
		Limit:  10,
		PoolId: poolIDs[0],
	})
	if insResp == nil || insResp.Count != 2 {
		t.Errorf("ListResourceInstance pool[0] count expected 2 got %v", insResp)
	}

	// 5.7 CountResourceInstanceByPool
	if c := r.CountResourceInstanceByPool(ctx, poolIDs[0]); c != 2 {
		t.Errorf("CountResourceInstanceByPool expected 2 got %d", c)
	}
	if c := r.CountResourceInstanceByPool(ctx, poolIDs[2]); c != 1 {
		t.Errorf("CountResourceInstanceByPool[2] expected 1 got %d", c)
	}

	// 5.8 FindResourcePoolByID
	if p := r.FindResourcePoolByID(ctx, poolIDs[0]); p == nil {
		t.Errorf("FindResourcePoolByID returned nil")
	}

	// 5.9 FindResourceInstanceByID
	if i := r.FindResourceInstanceByID(ctx, instanceIDs[0]); i == nil {
		t.Errorf("FindResourceInstanceByID returned nil")
	}
}
