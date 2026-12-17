package realname_service

// 「实名认证 › 全部记录」（2.6.0.0，商业版）：按状态 / 关键词 / 类型筛，证件号打码，带最近核验和最近手工设置。
// 需要真实 PostgreSQL，连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

func TestListRecords(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	kw := fmt.Sprintf("rnrec%d", time.Now().UnixNano())
	mk := func(name string, typ, status int16, info string) int64 {
		var uid, tid int64
		if err := pool.QueryRow(ctx, `INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, kw+"-"+name).Scan(&uid); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, real_name_status, real_name_info) VALUES ($1, $2, $3, $4, $5::jsonb) RETURNING id`,
			uid, kw+"-"+name, typ, status, info).Scan(&tid); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			bg := context.Background()
			_, _ = pool.Exec(bg, `DELETE FROM tenant_real_name_logs WHERE tenant_id = $1`, tid)
			_, _ = pool.Exec(bg, `DELETE FROM real_name_verifications WHERE tenant_id = $1`, tid)
			_, _ = pool.Exec(bg, `DELETE FROM tenants WHERE id = $1`, tid)
			_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, uid)
		})
		return tid
	}
	a := mk("a", 1, 1, `{"name":"张三","id_card":"110101199001011234"}`)
	b := mk("b", 2, 0, `{}`)
	c := mk("c", 1, 2, `{}`)
	_ = c
	if _, err := pool.Exec(ctx, `INSERT INTO tenant_real_name_logs (tenant_id, from_status, to_status, reason, admin_id, admin_name)
		VALUES ($1, 0, 1, '旧原因', 1, 'admin'), ($1, 2, 1, '线下核对', 1, 'admin')`, a); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO real_name_verifications (tenant_id, source, provider, status, cert_name, cert_no_mask)
		VALUES ($1, 2, 'manual', 2, '张三', '1101**********1234')`, a); err != nil {
		t.Fatal(err)
	}

	all, err := ListRecords(ctx, RecordFilter{Status: -1, Keyword: kw})
	if err != nil {
		t.Fatal(err)
	}
	if all.Count != 3 || len(all.List) != 3 {
		t.Fatalf("关键词应命中 3 个租户: count=%d len=%d", all.Count, len(all.List))
	}
	if all.StatusCounts["0"] != 1 || all.StatusCounts["1"] != 1 || all.StatusCounts["2"] != 1 || all.StatusCounts["3"] != 0 {
		t.Fatalf("各状态人数不对: %+v", all.StatusCounts)
	}
	var ra *RecordItem
	for i := range all.List {
		if all.List[i].TenantId == a {
			ra = &all.List[i]
		}
	}
	if ra == nil {
		t.Fatal("没找到 a")
	}
	if strings.Contains(ra.RealNameInfo, "110101199001011234") || !strings.Contains(ra.RealNameInfo, "张三") {
		t.Fatalf("证件号应打码、其余保留: %s", ra.RealNameInfo)
	}
	if ra.Username != kw+"-a" || ra.UserId <= 0 || ra.TenantType != 1 || ra.RealNameStatus != 1 || ra.UpdatedAt == "" {
		t.Fatalf("行字段不对: %+v", ra)
	}
	if ra.LastChange == nil || ra.LastChange.Reason != "线下核对" || ra.LastChange.FromStatus != 2 {
		t.Fatalf("最近一次手工设置应是后写的那条: %+v", ra.LastChange)
	}
	if ra.Latest == nil || ra.Latest.CertNoMask != "1101**********1234" || ra.Latest.HasFullCert {
		t.Fatalf("最近核验流水不对: %+v", ra.Latest)
	}

	// 按状态筛：人数不受状态筛选影响
	only0, err := ListRecords(ctx, RecordFilter{Status: 0, Keyword: kw})
	if err != nil || only0.Count != 1 || len(only0.List) != 1 || only0.List[0].TenantId != b || only0.StatusCounts["1"] != 1 {
		t.Fatalf("只看未实名不对: %+v %v", only0, err)
	}
	if only0.List[0].LastChange != nil || only0.List[0].Latest != nil {
		t.Fatalf("没有记录的租户应为 null: %+v", only0.List[0])
	}
	// 按类型筛
	ent, err := ListRecords(ctx, RecordFilter{Status: -1, Keyword: kw, TenantType: 2})
	if err != nil || ent.Count != 1 || ent.List[0].TenantId != b {
		t.Fatalf("只看企业不对: %+v %v", ent, err)
	}
	// 按租户 ID 精确找
	byID, err := ListRecords(ctx, RecordFilter{Status: -1, Keyword: fmt.Sprint(a)})
	found := false
	for _, it := range byID.List {
		found = found || it.TenantId == a
	}
	if err != nil || !found {
		t.Fatalf("按租户 ID 应找得到: %v", err)
	}
	// 分页
	p2, err := ListRecords(ctx, RecordFilter{Status: -1, Keyword: kw, Page: 2, Limit: 2})
	if err != nil || p2.Count != 3 || len(p2.List) != 1 {
		t.Fatalf("分页不对: %+v %v", p2, err)
	}
	// 没命中
	none, err := ListRecords(ctx, RecordFilter{Status: -1, Keyword: kw + "-nobody"})
	if err != nil || none.Count != 0 || none.List == nil || len(none.List) != 0 {
		t.Fatalf("没命中应是空列表（不是 null）: %+v %v", none, err)
	}
}
