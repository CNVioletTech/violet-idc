package provisioner

// 2.6.0.0 #10：三种转售上游在已经拿到上游主机详情的地方顺手带上「上游到期」（plugin.UpstreamExpiry），
// 平台记下来给后台实例列表的「上游到期」列。解析和续费同步读到期日是同一套函数：
//   - 魔方 V10：主机详情 due_time（Unix 秒），0 = 不按到期管；
//   - 老魔方财务：host_data.nextduedate（Unix 秒带时分秒，不看上游时区；万一是日期字符串按接入点「上游时区」）；
//   - Smart 对接 Smart：GET /instances/:id 的 expire_at（不带时区按接入点「上游时区」），空 = 不按到期管。
// 读不出来（字段缺失、格式认不出、上游时区配置认不出）一律不填（nil），平台保留上一次的，不当成「不限期」。
//
// 假上游都在进程内（httptest / handlerTransport），不连任何真实上游。

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func wantExpiry(t *testing.T, name string, got *plugin.UpstreamExpiry, at time.Time) {
	t.Helper()
	if got == nil || got.NoExpiry || !got.At.Equal(at) {
		t.Fatalf("%s：上游到期应为 %s，实际 %+v", name, at.Format(time.RFC3339), got)
	}
}

func TestV10UpstreamExpiry(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	c, err := p.api()
	if err != nil {
		t.Fatal(err)
	}
	c.Transport = handlerTransport{srv.Config.Handler}
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-EXP")); err != nil {
		t.Fatal(err)
	}
	h := f.hosts[456]
	h.due = time.Date(2027, 3, 5, 10, 20, 30, 0, cstZone).Unix()
	ref := plugin.ResourceRef{ExternalID: "456"}

	info, err := p.Describe(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry(t, "V10 拉取信息", info.UpstreamExpiry, time.Unix(h.due, 0))
	st, err := p.QueryStatus(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry(t, "V10 查状态", st.UpstreamExpiry, time.Unix(h.due, 0))

	// 解析口径和续费同步的 readDue 一致
	if e := v10HostExpiry(map[string]any{"due_time": float64(0)}); e == nil || !e.NoExpiry {
		t.Fatalf("due_time=0 应是「上游不按到期管」: %+v", e)
	}
	if e := v10HostExpiry(map[string]any{"due_time": "1800000000"}); e == nil || e.At.Unix() != 1800000000 {
		t.Fatalf("数字字符串的 due_time 应认: %+v", e)
	}
	for name, h := range map[string]map[string]any{
		"缺 due_time": {"status": "Active"},
		"认不出":        {"due_time": "next month"},
		"负数":         {"due_time": float64(-1)},
	} {
		if e := v10HostExpiry(h); e != nil {
			t.Fatalf("%s 不该填上游到期（会冲掉上一次读到的）: %+v", name, e)
		}
	}
}

func TestFinanceUpstreamExpiry(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "321"}
	due := time.Date(2027, 1, 10, 14, 30, 27, 0, cstZone) // 带时分秒（#40 实测）
	plug := func(h *ffHost, cfgPatch map[string]string) *mofangFinancePlugin {
		t.Helper()
		f, srv := newFakeFinance(t)
		f.hosts[h.id] = h
		cfg := financeTestConfig(srv.URL, false)
		for k, v := range cfgPatch {
			cfg[k] = v
		}
		p := (&mofangFinancePlugin{}).WithConfig(cfg).(*mofangFinancePlugin)
		c, err := p.api()
		if err != nil {
			t.Fatal(err)
		}
		c.Transport = handlerTransport{srv.Config.Handler}
		return p
	}

	// Unix 秒：拉取信息、查状态、开通进度三处都带；不看上游时区（配错了也照读）
	p := plug(&ffHost{id: 321, status: "Active", paid: true, due: due}, map[string]string{upstreamTZKey: "Mars/Base"})
	info, err := p.Describe(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry(t, "老财务 拉取信息", info.UpstreamExpiry, due)
	st, err := p.QueryStatus(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry(t, "老财务 查状态", st.UpstreamExpiry, due)
	done, pinfo, err := p.ProvisionProgress(ctx, ref)
	if err != nil || !done || pinfo == nil {
		t.Fatalf("开通进度: done=%v err=%v", done, err)
	}
	wantExpiry(t, "老财务 开通进度", pinfo.UpstreamExpiry, due)

	// 日期字符串（兼容）：按接入点的上游时区解析；上游在 UTC 时 14:30 UTC = 22:30 东八区
	p = plug(&ffHost{id: 321, status: "Active", paid: true, due: due, dueFormat: "2006-01-02 15:04:05", dueLoc: time.UTC},
		map[string]string{upstreamTZKey: "UTC"})
	info, err = p.Describe(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	wantExpiry(t, "老财务 日期字符串（上游 UTC）", info.UpstreamExpiry, due.Truncate(time.Second))
	// 日期字符串 + 上游时区认不出：不填（续费同步那边是转待人工）
	p = plug(&ffHost{id: 321, status: "Active", paid: true, due: due, dueFormat: "2006-01-02"}, map[string]string{upstreamTZKey: "Mars/Base"})
	if info, err = p.Describe(ctx, ref); err != nil || info.UpstreamExpiry != nil {
		t.Fatalf("上游时区认不出时不该填: %+v err=%v", info.UpstreamExpiry, err)
	}
	// 不按到期管 / 字段缺失
	if p = plug(&ffHost{id: 321, status: "Active", paid: true, dueRaw: "0000-00-00"}, nil); true {
		if info, err = p.Describe(ctx, ref); err != nil || info.UpstreamExpiry == nil || !info.UpstreamExpiry.NoExpiry {
			t.Fatalf("nextduedate=0000-00-00 应是「上游不按到期管」: %+v err=%v", info.UpstreamExpiry, err)
		}
	}
	p = plug(&ffHost{id: 321, status: "Active", paid: true, omitDue: true}, nil)
	if info, err = p.Describe(ctx, ref); err != nil || info.UpstreamExpiry != nil {
		t.Fatalf("没有 nextduedate 时不该填: %+v err=%v", info.UpstreamExpiry, err)
	}
}

func TestSmartUpstreamExpiry(t *testing.T) {
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "501"}
	due := time.Date(2027, 2, 1, 9, 0, 0, 0, cstZone)
	run := func(f *fakeUpstreamRenew, cfgPatch map[string]string) *plugin.ResourceStatus {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		t.Cleanup(srv.Close)
		p := newTestUpstream(srv.URL)
		for k, v := range cfgPatch {
			p.cfgOverride[k] = v
		}
		st, err := p.QueryStatus(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	wantExpiry(t, "Smart 上游 查状态（默认东八区）", run(&fakeUpstreamRenew{expire: due}, nil).UpstreamExpiry, due)
	// 上游服务器在 UTC：expire_at 按 UTC 格式化，接入点配了 UTC 就读对
	utc := func(t time.Time) string { return t.In(time.UTC).Format("2006-01-02 15:04:05") }
	wantExpiry(t, "Smart 上游 查状态（上游 UTC）", run(&fakeUpstreamRenew{expire: due, expireFormat: utc}, map[string]string{upstreamTZKey: "UTC"}).UpstreamExpiry, due)
	if e := run(&fakeUpstreamRenew{expire: due, expireRaw: ""}, nil).UpstreamExpiry; e == nil || !e.NoExpiry {
		t.Fatalf("expire_at 为空应是「上游不按到期管」: %+v", e)
	}
	if e := run(&fakeUpstreamRenew{expire: due, omit: true}, nil).UpstreamExpiry; e != nil {
		t.Fatalf("没有 expire_at 时不该填: %+v", e)
	}
	if e := run(&fakeUpstreamRenew{expire: due, expireRaw: "下个月"}, nil).UpstreamExpiry; e != nil {
		t.Fatalf("expire_at 认不出时不该填: %+v", e)
	}
	if e := run(&fakeUpstreamRenew{expire: due}, map[string]string{upstreamTZKey: "Mars/Base"}).UpstreamExpiry; e != nil {
		t.Fatalf("上游时区认不出时不该填: %+v", e)
	}

	// 开通刚回读的实例：有到期就带；还没写到期时间（空）不能当成「不限期」
	p := &upstreamPlugin{}
	if e := p.instExpiry(map[string]any{"expire_at": ""}, true); e != nil {
		t.Fatalf("开通回读时 expire_at 为空不该填: %+v", e)
	}
	wantExpiry(t, "开通回读", p.instExpiry(map[string]any{"expire_at": due.Format("2006-01-02 15:04:05")}, true), due)
}
