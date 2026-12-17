//go:build dumplive

package migration_service

// 对真实备份跑规格映射（不写库、不打印密码）：
//
//	DUMP_PATH=/path/backup.sql.zip go test -tags dumplive -run TestSpecPlanLive -v -count=1 ./biz/service/migration_service/

import (
	"os"
	"sort"
	"strings"
	"testing"

	"Printf/backend_template/pkg/interop/migrate"
)

func TestSpecPlanLive(t *testing.T) {
	path := os.Getenv("DUMP_PATH")
	if path == "" {
		t.Skip("DUMP_PATH 未设置")
	}
	probe, err := migrate.ProbeFile(path)
	if err != nil {
		t.Fatal(err)
	}
	src, err := migrate.NewSource(probe.System)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := migrate.LoadFile(path, src)
	if err != nil {
		t.Fatal(err)
	}
	unreadable, tokens := 0, 0
	for _, u := range ds.Upstreams {
		if u.SecretUnreadable {
			unreadable++
		}
	}
	for _, s := range ds.Servers {
		if s.PasswordUnreadable {
			unreadable++
		}
		if s.Hash != "" {
			tokens++
		}
	}
	t.Logf("凭据解不开 %d 个（上游 %d + 服务器 %d），服务器里当作令牌的 hash %d 个", unreadable, len(ds.Upstreams), len(ds.Servers), tokens)

	servers := map[int64]*migrate.Server{}
	for _, s := range ds.Servers {
		servers[s.SrcID] = s
	}
	priced, mofangN := 0, 0
	warnKinds := map[string]int{}
	for _, p := range ds.Products {
		isMofang := p.UpstreamSrcID == 0 && servers[p.ServerSrcID] != nil && strings.EqualFold(servers[p.ServerSrcID].Module, "dcimcloud")
		pl := buildSpecPlan(p, isMofang)
		if isMofang {
			mofangN++
			if p.SrcID == 129 || p.SrcID == 67 {
				var codes []string
				for _, sd := range pl.Specs {
					codes = append(codes, sd.Code)
				}
				t.Logf("魔方云商品 %d：params=%v specs=%s", p.SrcID, pl.Params, strings.Join(codes, ","))
			}
		}
		for _, sd := range pl.Specs {
			if _, _, ok, _ := selectTiers(sd, "monthly"); ok {
				priced++
				break
			}
		}
		for _, w := range pl.Warnings {
			k := w
			if i := strings.Index(k, "」"); i > 0 {
				k = k[i:]
			}
			warnKinds[k]++
		}
	}
	t.Logf("商品 %d 个，其中魔方云 %d 个；月付有规格加价的 %d 个", len(ds.Products), mofangN, priced)
	var ks []string
	for k := range warnKinds {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		t.Logf("提醒 ×%d：…%s", warnKinds[k], k)
	}
}
