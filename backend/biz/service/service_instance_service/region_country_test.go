package service_instance_service

// 2.6.1 #110 A11：客户端实例详情 / 列表带 region_country_code（来自地域「国家」）。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
)

func TestCountryCodeOf(t *testing.T) {
	for in, want := range map[string]string{
		"US": "US", "hk": "HK", " jp ": "JP", "香港": "HK", "中国香港": "HK", "中国": "CN",
		"美国": "US", "United States": "US", "u.s.a": "US", "Hong Kong": "HK", "日本": "JP",
		"": "", "火星": "", "USA1": "", "1A": "",
	} {
		if got := CountryCodeOf(in); got != want {
			t.Errorf("CountryCodeOf(%q) = %q，想要 %q", in, got, want)
		}
	}
}

func TestClientExtrasRegionCountry(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
	region := func(country string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO resource_domains (code, name, type, country, status) VALUES ($1, $1, 'region', NULLIF($2, ''), 1) RETURNING id`,
			"rc-"+country+"-"+sfx, country).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM resource_domains WHERE id = $1`, id) })
		return id
	}
	us, hk, none, odd := region("us"), region("香港"), region(""), region("火星")
	list := []*service_instance.ServiceInstanceInfo{
		{Id: 900000001, RegionId: us}, {Id: 900000002, RegionId: hk}, {Id: 900000003, RegionId: none},
		{Id: 900000004, RegionId: odd}, {Id: 900000005},
	}
	got := ClientExtrasOf(ctx, list)
	want := map[int64]string{900000001: "US", 900000002: "HK", 900000003: "", 900000004: "", 900000005: ""}
	for id, w := range want {
		if got[id].RegionCountryCode != w {
			t.Errorf("实例 %d region_country_code = %q，想要 %q", id, got[id].RegionCountryCode, w)
		}
	}
}
