package vmops

// 2.6.1 G2：host-briefs 每项多 cpu / memory_mb / disk_gb（取值同 /:id/host 的 raw 同名字段），拿不到就不出字段（不回 0）；
// 别的返回不变，开通渠道的内部字段（resource_type_name、provisioner_type、插件名）照旧不给客户端。
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestHostBriefsSpecs(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	tenantID, full := noteFixture(t, 1)
	var pid int64
	if err := pool.QueryRow(ctx, `SELECT product_id FROM service_instances WHERE id = $1`, full).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	more := func() int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type)
			VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid') RETURNING id`, tenantID, pid).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, id)
			_, _ = pool.Exec(context.Background(), `DELETE FROM service_instances WHERE id = $1`, id)
		})
		return id
	}
	emptyRaw, oddRaw, noHost := more(), more(), more()
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, full)
	})
	host := func(id int64, raw string) {
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, external_id, main_ip, os_name, power_status, provision_status, raw)
			VALUES ($1, 'mofang_finance', 'ext', '203.0.113.9', 'Debian 12', 'on', 'active', $2::jsonb)`, id, raw); err != nil {
			t.Fatal(err)
		}
	}
	host(full, `{"cpu": 2, "memory_mb": 4096, "disk_gb": 40, "specs": {"CPU": "2核"}}`)
	host(emptyRaw, `{}`)
	host(oddRaw, `{"cpu": 0, "memory_mb": "abc", "disk_gb": "60"}`)

	r := noteEngine()
	r.Group("/api/v1/service-instances").GET("/host-briefs", HostBriefs)
	w := ut.PerformRequest(r, "GET", fmt.Sprintf("/api/v1/service-instances/host-briefs?ids=%d,%d,%d,%d", full, emptyRaw, oddRaw, noHost), nil,
		ut.Header{Key: "X-T", Value: fmt.Sprint(tenantID)})
	var resp struct {
		Code int `json:"code"`
		Data struct {
			List []map[string]any `json:"list"`
		} `json:"data"`
	}
	if err := sonic.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Code != code.Success || len(resp.Data.List) != 4 {
		t.Fatalf("host-briefs 响应不对: %s", w.Body.String())
	}
	by := map[int64]map[string]any{}
	for _, it := range resp.Data.List {
		by[int64(it["service_instance_id"].(float64))] = it
	}
	f := by[full]
	if f["cpu"] != float64(2) || f["memory_mb"] != float64(4096) || f["disk_gb"] != float64(40) {
		t.Fatalf("有规格的应带 cpu / memory_mb / disk_gb: %v", f)
	}
	if f["main_ip"] != "203.0.113.9" || f["os_name"] != "Debian 12" || f["power_status"] != "on" {
		t.Fatalf("原有字段不该变: %v", f)
	}
	for name, id := range map[string]int64{"raw 为空": emptyRaw, "没有主机行": noHost} {
		for _, k := range []string{"cpu", "memory_mb", "disk_gb"} {
			if _, has := by[id][k]; has {
				t.Fatalf("%s：拿不到 %s 就不该出这个字段（不回 0）: %v", name, k, by[id])
			}
		}
	}
	o := by[oddRaw]
	if _, has := o["cpu"]; has {
		t.Fatalf("cpu=0 不出: %v", o)
	}
	if _, has := o["memory_mb"]; has {
		t.Fatalf("memory_mb 不是数字不出: %v", o)
	}
	if o["disk_gb"] != float64(60) {
		t.Fatalf("字符串数字照认: %v", o)
	}
	body := w.Body.String()
	for _, k := range []string{"resource_type", "provisioner", "endpoint", "mofang_finance", "specs", "raw"} {
		if strings.Contains(body, k) {
			t.Fatalf("host-briefs 不该带出内部字段 %q: %s", k, body)
		}
	}
}
