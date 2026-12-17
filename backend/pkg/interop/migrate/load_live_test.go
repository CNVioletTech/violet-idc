//go:build dumplive

package migrate

// 对真实备份跑 探测 + 加载，只打印统计（不打印任何行值）：
//
//	DUMP_PATH=/path/backup.sql.tar.gz go test -tags dumplive -run TestLoadLiveDump -v -count=1 ./pkg/interop/migrate/

import (
	"os"
	"testing"
	"time"
)

func TestLoadLiveDump(t *testing.T) {
	path := os.Getenv("DUMP_PATH")
	if path == "" {
		t.Skip("DUMP_PATH 未设置")
	}
	start := time.Now()
	probe, err := ProbeFile(path)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Logf("probe: system=%s tables=%d rows=%d bytes=%.1fMB skip=%.1fMB (%d 张日志表) in %s",
		probe.System, len(probe.Tables), probe.TotalRows, float64(probe.Bytes)/1048576, float64(probe.SkipBytes)/1048576, len(probe.SkipTables), time.Since(start))
	if probe.System == "" {
		t.Fatal("认不出来源系统")
	}
	src, err := NewSource(probe.System)
	if err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	ds, err := LoadFile(path, src)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	t.Logf("load in %s: version=%q meta=%v", time.Since(start), ds.Version, ds.Meta)
	t.Logf("groups=%d clients=%d admins=%d categories=%d upstreams=%d servers=%d products=%d hosts=%d orders=%d invoices=%d creditlogs=%d transactions=%d depts=%d tickets=%d promos=%d articles=%d warnings=%d",
		len(ds.Groups), len(ds.Clients), len(ds.Admins), len(ds.Categories), len(ds.Upstreams), len(ds.Servers), len(ds.Products), len(ds.Hosts),
		len(ds.Orders), len(ds.Invoices), len(ds.CreditLogs), len(ds.Transactions), len(ds.TicketDepts), len(ds.Tickets), len(ds.PromoCodes), len(ds.Articles), len(ds.Warnings))
	for _, w := range ds.Warnings {
		t.Logf("  warn: %s", w)
	}
	// 聚合质量指标
	schemes := map[PasswordScheme]int{}
	for _, c := range ds.Clients {
		schemes[c.PasswordScheme]++
	}
	t.Logf("client password schemes: %v", schemes)
	status := map[string]int{}
	cycles := map[string]int{}
	withIP, withPW, withUp, withUpHost, withSpecs, withCloud := 0, 0, 0, 0, 0, 0
	for _, h := range ds.Hosts {
		status[h.Status]++
		cycles[h.BillingCycle]++
		if h.MainIP != "" {
			withIP++
		}
		if h.Password != "" {
			withPW++
		}
		if h.UpstreamSrcID > 0 {
			withUp++
		}
		if h.UpstreamHostID > 0 {
			withUpHost++
		}
		if len(h.Specs) > 0 {
			withSpecs++
		}
		if _, ok := h.Raw["cloud_instance_id"]; ok {
			withCloud++
		}
	}
	t.Logf("hosts: status=%v cycles=%v ip=%d password=%d upstream=%d upstream_host_id=%d specs=%d cloud_instance=%d", status, cycles, withIP, withPW, withUp, withUpHost, withSpecs, withCloud)
	modules := map[string]int{}
	pupstream, pprices, popts := 0, 0, 0
	for _, p := range ds.Products {
		modules[p.Module]++
		if p.UpstreamSrcID > 0 {
			pupstream++
		}
		if len(p.Prices) > 0 {
			pprices++
		}
		if len(p.ConfigOptions) > 0 {
			popts++
		}
	}
	t.Logf("products: modules=%v upstream=%d with_prices=%d with_config_options=%d", modules, pupstream, pprices, popts)
	otypes := map[string]int{}
	oitems := 0
	for _, o := range ds.Orders {
		otypes[o.Type+"/"+o.Status]++
		oitems += len(o.Items)
	}
	t.Logf("orders: %v items=%d", otypes, oitems)
	tstatus := map[string]int{}
	treplies := 0
	for _, tk := range ds.Tickets {
		tstatus[tk.Status]++
		treplies += len(tk.Replies)
	}
	t.Logf("tickets: %v replies=%d", tstatus, treplies)
	for _, u := range ds.Upstreams {
		t.Logf("upstream #%d kind=%s url_set=%v user_set=%v secret_set=%v", u.SrcID, u.Kind, u.URL != "", u.Username != "", u.Secret != "")
	}
	for _, s := range ds.Servers {
		t.Logf("server #%d module=%s url_set=%v cred_set=%v", s.SrcID, s.Module, s.URL != "", s.Username != "" || s.Hash != "")
	}
}
