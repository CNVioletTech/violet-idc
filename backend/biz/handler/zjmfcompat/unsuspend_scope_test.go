package zjmfcompat

// 下游对接系统只能恢复它自己暂停的机器：平台停的（管理员封停、欠费、流量超额）、没记原因的老暂停、已过期的，
// 都要在平台这边处理完才会恢复。三个入口（module/unsuspend、unsuspend、老财务 provision/default）同一口径。
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/cloudwego/hertz/pkg/app"
)

const refusedMsg = "cannot_unsuspend_from_upstream"

type siState struct {
	Status        int16
	Billing, Code string
}

func (s *supplierFx) state(si int64) siState {
	s.f.T.Helper()
	var st siState
	if err := globals.DB.Pool.QueryRow(s.f.Ctx, `SELECT status, COALESCE(billing_status, ''), COALESCE(extra->$2->>'code', '')
		FROM service_instances WHERE id = $1`, si, suspendreason.ExtraKey).Scan(&st.Status, &st.Billing, &st.Code); err != nil {
		s.f.T.Fatal(err)
	}
	return st
}

func marker(c string) string {
	return fmt.Sprintf(`{%q: %s}`, suspendreason.ExtraKey, suspendreason.JSON(c, ""))
}

// 三个入口各自怎么发暂停 / 解除暂停。
var suspendEntries = []struct {
	name string
	do   func(s *supplierFx, tok string, host int64, verb string) supplierResp
}{
	{"module 路径", func(s *supplierFx, tok string, host int64, verb string) supplierResp {
		return s.call("POST", fmt.Sprintf("/console/v1/host/%d/module/%s", host, verb), tok, map[string]string{"suspend_reason": "客户没续费"})
	}},
	{"短路径", func(s *supplierFx, tok string, host int64, verb string) supplierResp {
		return s.call("POST", fmt.Sprintf("/console/v1/host/%d/%s", host, verb), tok, nil)
	}},
	{"老财务", func(s *supplierFx, tok string, host int64, verb string) supplierResp {
		return s.call("POST", "/provision/default", tok, map[string]string{"id": fmt.Sprint(host), "func": verb, "is_api": "1"})
	}},
}

func TestDownstreamUnsuspend_PlatformSuspensionRefused(t *testing.T) {
	s := newSupplier(t, "unsref")
	tok := s.token()
	cases := []struct {
		name    string
		status  int
		billing string
		extra   string
	}{
		{"管理员封停", 2, "normal", marker(suspendreason.CodeAdmin)},
		{"欠费停机", 2, "grace_period", marker(suspendreason.CodeOverdue)},
		{"流量超额停机", 2, "normal", marker(suspendreason.CodeTraffic)},
		{"迁移来的暂停", 2, "normal", marker(suspendreason.CodeMigrated)},
		{"没记原因的老暂停", 2, "normal", `{}`},
		{"下游自己停的、但已经欠费", 2, "overdue", marker(suspendreason.CodeDownstream)},
		{"下游自己停的、宽限期已过", 2, "grace_period", marker(suspendreason.CodeDownstream)},
		{"已过期", 3, "normal", `{}`},
	}
	for _, c := range cases {
		for _, e := range suspendEntries {
			t.Run(c.name+"/"+e.name, func(t *testing.T) {
				host, si := s.host(c.status, c.billing, c.extra)
				before := s.state(si)
				r := e.do(s, tok, host, "unsuspend")
				after := s.state(si)
				t.Logf("%s；%+v → %+v", r, before, after)
				if r.Status != 400 || r.Msg != refusedMsg {
					t.Errorf("应拒绝并回 %s，得到 %s", refusedMsg, r)
				}
				if after != before {
					t.Errorf("状态不该变：%+v → %+v", before, after)
				}
			})
		}
	}
}

// 对照：下游自己停的照常能自己恢复（三个入口），已经运行中的再调一次照旧回成功；别的代理商的机器碰不到。
func TestDownstreamUnsuspend_OwnSuspensionStillWorks(t *testing.T) {
	s := newSupplier(t, "unsown")
	other := newSupplierOn(t, s.f, "unsoth")
	tok := s.token()
	for _, e := range suspendEntries {
		t.Run(e.name, func(t *testing.T) {
			host, si := s.host(1, "normal", `{}`)
			if r := e.do(s, tok, host, "suspend"); r.Status != 200 {
				t.Fatalf("暂停 %s", r)
			}
			if st := s.state(si); st.Status != 2 || st.Code != suspendreason.CodeDownstream {
				t.Fatalf("暂停后 %+v", st)
			}
			if r := e.do(s, tok, host, "suspend"); r.Status != 200 {
				t.Errorf("重复暂停应照旧回成功 %s", r)
			}
			if r := e.do(s, tok, host, "unsuspend"); r.Status != 200 {
				t.Errorf("自己停的应能自己恢复 %s", r)
			}
			if st := s.state(si); st.Status != 1 || st.Code != "" {
				t.Errorf("恢复后应运行中、标记清掉，得到 %+v", st)
			}
			if r := e.do(s, tok, host, "unsuspend"); r.Status != 200 {
				t.Errorf("已经运行中的再调应回成功 %s", r)
			}
			oh, osi := other.host(2, "normal", marker(suspendreason.CodeDownstream))
			if r := e.do(s, tok, oh, "unsuspend"); r.Msg != "host_not_found" || other.state(osi).Status != 2 {
				t.Errorf("别的代理商的机器不该碰得到 %s %+v", r, other.state(osi))
			}
		})
	}
}

// 代理商先把机器停掉、管理员再封停：封停要盖掉下游的标记，下游就解不开了。
func TestDownstreamUnsuspend_AdminBanCoversDownstreamMarker(t *testing.T) {
	s := newSupplier(t, "unspre")
	tok := s.token()
	host, si := s.host(1, "normal", `{}`)
	if r := suspendEntries[0].do(s, tok, host, "suspend"); r.Status != 200 {
		t.Fatalf("下游暂停 %s", r)
	}
	reason, customer := "对外攻击", "违规封停"
	_, rc := service_instance_service.Get().AdminSuspendServiceInstance(s.f.Ctx, app.NewContext(0),
		&service_instance.AdminActionServiceInstanceReq{Id: si, Reason: &reason, CustomerReason: &customer})
	st := s.state(si)
	t.Logf("管理员封停 rc=%d → %+v", rc, st)
	if rc != code.Success || st.Status != 2 || st.Code != suspendreason.CodeAdmin {
		t.Errorf("封停应成功并把标记换成管理员的，得到 rc=%d %+v", rc, st)
	}
	info, _ := service_instance_service.Get().AdminGetServiceInstance(s.f.Ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si})
	if info.GetSuspendReason() != customer || info.GetRemark() != reason {
		t.Errorf("给客户看的说明、内部备注应是这次封停填的，得到 %q / %q", info.GetSuspendReason(), info.GetRemark())
	}
	for _, e := range suspendEntries {
		if r := e.do(s, tok, host, "unsuspend"); r.Msg != refusedMsg || s.state(si).Status != 2 {
			t.Errorf("%s：封停后下游不该解得开 %s", e.name, r)
		}
	}
	// 已经封停的再封一次照旧回「已经是暂停」；管理员自己恢复照常
	if _, rc := service_instance_service.Get().AdminSuspendServiceInstance(s.f.Ctx, app.NewContext(0),
		&service_instance.AdminActionServiceInstanceReq{Id: si, Reason: &reason}); rc != code.ServiceInstanceSuspended {
		t.Errorf("重复封停应回 %d，得到 %d", code.ServiceInstanceSuspended, rc)
	}
	if _, rc := service_instance_service.Get().AdminUnsuspendServiceInstance(s.f.Ctx, app.NewContext(0),
		&service_instance.AdminActionServiceInstanceReq{Id: si}); rc != code.Success || s.state(si).Status != 1 {
		t.Errorf("管理员恢复应照常，rc=%d %+v", rc, s.state(si))
	}
}

// 下游的暂停只对运行中的机器生效：已过期的（本来就停着）回成功但什么都不改，还是停着，
// 过期期间留着的管理员封停标记也不能被盖掉；请求和管理员封停撞在一起时，后写的下游暂停不能盖掉封停。
func TestDownstreamSuspend_OnlyRunning(t *testing.T) {
	s := newSupplier(t, "susrun")
	tok := s.token()
	for name, extra := range map[string]string{"普通过期": `{}`, "封停期间过期": marker(suspendreason.CodeAdmin)} {
		host, si := s.host(3, "normal", extra)
		before := s.state(si)
		r := suspendEntries[0].do(s, tok, host, "suspend")
		if r.Status != 200 || s.state(si) != before {
			t.Errorf("%s：暂停应回成功、什么都不改，得到 %s %+v → %+v", name, r, before, s.state(si))
		}
		if r := suspendEntries[0].do(s, tok, host, "unsuspend"); r.Msg != refusedMsg || s.state(si).Status != 3 {
			t.Errorf("%s：不该被拉回运行中 %s %+v", name, r, s.state(si))
		}
	}
	// 读到的还是运行中、写库前管理员刚封停
	_, si := s.host(2, "normal", marker(suspendreason.CodeAdmin))
	_ = suspendHost(s.f.Ctx, app.NewContext(0), &hostRef{InstanceID: si, Status: 1}, "下游暂停", "")
	if st := s.state(si); st.Code != suspendreason.CodeAdmin {
		t.Errorf("下游暂停不该盖掉管理员封停的标记，得到 %+v", st)
	}
	// 读到的是下游自己停的、写库前管理员刚封停
	if rc := unsuspendHost(s.f.Ctx, app.NewContext(0), &hostRef{InstanceID: si, Status: 2}); rc == code.Success || s.state(si).Status != 2 {
		t.Errorf("条件要写在更新里：rc=%d %+v", rc, s.state(si))
	}
}

// 机器过户给别人以后，订单还在原代理商名下，它的对接系统（比如那边的客户到期没续）不能再停、再恢复这台机器。
func TestDownstreamSuspend_TransferredMachineRefused(t *testing.T) {
	s := newSupplier(t, "untran")
	other := newSupplierOn(t, s.f, "untrnew")
	tok := s.token()
	for _, e := range suspendEntries {
		for _, c := range []struct {
			verb   string
			status int
			extra  string
		}{
			{"suspend", 1, `{}`},
			{"suspend", 2, marker(suspendreason.CodeDownstream)},
			{"unsuspend", 2, marker(suspendreason.CodeDownstream)},
			{"unsuspend", 1, `{}`},
		} {
			t.Run(fmt.Sprintf("%s/%s/%d", e.name, c.verb, c.status), func(t *testing.T) {
				host, si := s.host(c.status, "normal", c.extra)
				s.f.Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, other.Tenant)
				before := s.state(si)
				if r := e.do(s, tok, host, c.verb); r.Status != 400 {
					t.Errorf("过户走的机器应拒绝：%s", r)
				}
				if after := s.state(si); after != before {
					t.Errorf("新主人的机器不该变：%+v → %+v", before, after)
				}
				// 又转回来的照常能管
				s.f.Exec(`UPDATE service_instances SET tenant_id = $2 WHERE id = $1`, si, s.Tenant)
				if r := e.do(s, tok, host, c.verb); r.Status != 200 {
					t.Errorf("转回来以后应照常：%s", r)
				}
			})
		}
	}
}
