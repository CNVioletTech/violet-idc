package service_instance_service

// #113 顺带：重装成功回写时不能把实例的 INS 编号覆盖成渠道 id（和开通回写同一个规矩）。
// 覆盖掉的话：之后传给渠道的实例编号从 INS 退回成实例名，采集也会按老写法「意外」对上。
// 老实例（identifier 本来就是渠道 id）照旧跟着新的渠道 id 走。主机行的外部 id 两种都要更新。
// 假渠道不连任何上游。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

const reinstFakeName = "fureinstident"

type reinstFake struct{ chanFake }

func (*reinstFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: reinstFakeName, Type: plugin.TypeProvisioner, Title: "重装测试", Version: "0"}
}
func (*reinstFake) WithConfig(cfg map[string]string) plugin.Plugin { return &reinstFake{} }
func (*reinstFake) ListOSImages(context.Context) ([]plugin.OSImage, error) {
	return []plugin.OSImage{{ID: "img-1", Name: "Debian 12"}}, nil
}
func (*reinstFake) Reinstall(_ context.Context, ref plugin.ResourceRef, _ string, _ plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	if reinstFakeErr != nil {
		return nil, reinstFakeErr
	}
	return &plugin.ProvisionResult{ExternalID: "new-" + ref.ExternalID, Status: "active",
		AccessInfo: map[string]any{plugin.AccessMainIP: "203.0.113.20"}}, nil
}

// reinstFakeErr 非空时重装报这个错。
var reinstFakeErr error

func init() { plugin.Register(&reinstFake{}) }

func TestReinstallKeepsINSIdentifier(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if err := globals.PluginManager.SetEnabled(ctx, reinstFakeName, true); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = globals.PluginManager.SetEnabled(context.Background(), reinstFakeName, false) }()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	f := &chanFixture{t: t, ctx: ctx}
	defer func() {
		for i := len(f.cleanup) - 1; i >= 0; i-- {
			f.cleanup[i]()
		}
	}()
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "furi-u-"+sfx)
	f.tenant = f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'furi') RETURNING id`, uid)
	f.cat = f.id(`INSERT INTO product_categories (name, code) VALUES ('furi', $1) RETURNING id`, "furi-cat-"+sfx)
	f.cleanup = append(f.cleanup, func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, f.cat)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, f.tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	pid := f.product(reinstFakeName, 0)

	inst := func(ident, ext string) int64 {
		id := f.id(`INSERT INTO service_instances (tenant_id, product_id, name, identifier, specs, status, billing_type)
			VALUES ($1, $2, $3, $4, '{}'::jsonb, 1, 'prepaid') RETURNING id`, f.tenant, pid, "furi-"+ext, ident)
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, endpoint_id, external_id, provision_status)
			VALUES ($1, $2, 0, $3, 'active')`, id, reinstFakeName, ext); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// 渠道说还没动过机器就报错的（规格不全）：实例回到运行中，不留失败标记；动手以后才失败的照旧挂着等人核对。
	for _, c := range []struct {
		ext        string
		err        error
		wantStatus int16
		wantFailed bool
	}{
		{"n1", fmt.Errorf("%w：规格缺 CPU/内存", plugin.ErrReinstallNotStarted), repo.ServiceInstanceStatusActive, false},
		{"n2", errors.New("原机器已销毁，克隆失败"), repo.ServiceInstanceStatusPending, true},
	} {
		id := inst("INS-"+c.ext+"-"+sfx[len(sfx)-8:], c.ext)
		reinstFakeErr = c.err
		_, ret := ReinstallVM(ctx, repo.NewServiceInstanceRepo().FindByID(ctx, id), "img-1")
		reinstFakeErr = nil
		var status int16
		var failed, marked bool
		if err := pool.QueryRow(ctx, `SELECT status, COALESCE(extra->>'reinstall_failed','') = 'true', COALESCE(extra,'{}'::jsonb) ? 'reinstalling_at'
			FROM service_instances WHERE id = $1`, id).Scan(&status, &failed, &marked); err != nil {
			t.Fatal(err)
		}
		if ret != code.VMPowerFailed || status != c.wantStatus || failed != c.wantFailed || marked {
			t.Errorf("%v：应报 %d、状态 %d、失败标记 %v、不留重装中标记，得到 %d / %d / %v / %v",
				c.err, code.VMPowerFailed, c.wantStatus, c.wantFailed, ret, status, failed, marked)
		}
	}

	insNo := "INS" + sfx[len(sfx)-15:]
	newer := inst(insNo, "e1") // 2.5.0.3 起的实例：identifier 是 INS 编号
	legacy := inst("e2", "e2") // 老实例：identifier 就是渠道 id

	for _, c := range []struct {
		id        int64
		wantIdent string
		wantExt   string
	}{{newer, insNo, "new-e1"}, {legacy, "new-e2", "new-e2"}} {
		si := repo.NewServiceInstanceRepo().FindByID(ctx, c.id)
		if si == nil {
			t.Fatalf("实例 %d 读不到", c.id)
		}
		if _, ret := ReinstallVM(ctx, si, "img-1"); ret != code.Success {
			t.Fatalf("实例 %d 重装失败：%d", c.id, ret)
		}
		var ident, ext string
		var status int16
		if err := pool.QueryRow(ctx, `SELECT si.identifier, si.status, h.external_id FROM service_instances si
			JOIN service_instance_hosts h ON h.service_instance_id = si.id WHERE si.id = $1`, c.id).Scan(&ident, &status, &ext); err != nil {
			t.Fatal(err)
		}
		t.Logf("实例 %d 重装后：identifier=%s 主机行外部id=%s status=%d", c.id, ident, ext, status)
		if ident != c.wantIdent || ext != c.wantExt || status != 1 {
			t.Errorf("实例 %d 重装后 identifier 应为 %q、主机行外部 id 应为 %q、运行中，得到 %q / %q / %d",
				c.id, c.wantIdent, c.wantExt, ident, ext, status)
		}
	}
}
