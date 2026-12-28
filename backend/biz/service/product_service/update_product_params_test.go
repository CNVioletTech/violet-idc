package product_service

// 编辑商品保存时的开通参数：字段表里有的键以交上来的为准（没带 = 清空），字段表里没有的键
// （新建向导写的固定配置、数据迁移带来的键）页面看不见也不会交，得留住；要清掉就明着传空。

import (
	"encoding/json"
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

type paramsFakePlugin struct {
	name string
	keys []string
}

func (p paramsFakePlugin) Manifest() plugin.Manifest {
	m := plugin.Manifest{Name: p.name, Type: plugin.TypeProvisioner, Title: p.name, Version: "0"}
	for _, k := range p.keys {
		m.ProductParamSchema = append(m.ProductParamSchema, plugin.ConfigField{Key: k})
	}
	return m
}

func init() {
	plugin.Register(paramsFakePlugin{"fuparamsa", []string{"region", "node", "spec_map"}})
	plugin.Register(paramsFakePlugin{"fuparamsb", []string{"node", "template"}})
}

func TestUpdateProduct_ProvisionParams(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	pool := globals.DB.Pool
	mkRT := func(prov string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, $2, 1) RETURNING id`,
			fmt.Sprintf("svc_crt_%s_%d", prov, tc.ts), prov).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, id) })
		return id
	}
	rtA, rtB := mkRT("fuparamsa"), mkRT("fuparamsb")
	defer pool.Exec(ctx, `UPDATE products SET resource_type_id = $2 WHERE id = $1`, tc.prodID, tc.crtID)

	const fixed = `{"region":"1","node":"n1","endpoint_id":"7","cpu":"2","memory_gb":4,"extra_obj":{"a":1}}`
	name := "改个名字"
	for _, k := range []struct {
		title, before string
		rt            int64 // 商品现在的资源类型
		to            int64 // 改成（0 = 不改）
		send          map[string]string
		want          string
	}{
		{"只改名字，不带开通参数", fixed, rtA, 0, nil, fixed},
		{"页面照字段表交，看不见的键留着", fixed, rtA, 0,
			map[string]string{"region": "2", "node": "n1", "endpoint_id": "7"},
			`{"region":"2","node":"n1","endpoint_id":"7","cpu":"2","memory_gb":4,"extra_obj":{"a":1}}`},
		{"字段表里的键没带就是清空", fixed, rtA, 0,
			map[string]string{"region": "1"},
			`{"region":"1","cpu":"2","memory_gb":4,"extra_obj":{"a":1}}`},
		{"字段全清空，看不见的键也还在", fixed, rtA, 0,
			map[string]string{},
			`{"cpu":"2","memory_gb":4,"extra_obj":{"a":1}}`},
		{"把读到的原样带回来，不改原来的类型", fixed, rtA, 0,
			map[string]string{"region": "1", "node": "n1", "endpoint_id": "7", "cpu": "2", "memory_gb": "4", "extra_obj": "map[a:1]"},
			fixed},
		{"看不见的键带了新值就改，传空就清掉", fixed, rtA, 0,
			map[string]string{"region": "1", "memory_gb": "8", "cpu": ""},
			`{"region":"1","memory_gb":"8","extra_obj":{"a":1}}`},
		{"换了资源类型：旧渠道的键不带过去，通用的固定配置留着", fixed, rtA, rtB,
			map[string]string{"node": "pve1", "template": "100"},
			`{"node":"pve1","template":"100","cpu":"2","memory_gb":4,"extra_obj":{"a":1}}`},
		{"原来没有开通参数", `null`, rtA, 0,
			map[string]string{"region": "1"}, `{"region":"1"}`},
	} {
		if _, err := pool.Exec(ctx, `UPDATE products SET resource_type_id = $2, provision_params = $3::jsonb WHERE id = $1`, tc.prodID, k.rt, k.before); err != nil {
			t.Fatal(err)
		}
		req := &product.UpdateProductReq{Id: tc.prodID, Name: &name, ProvisionParams: k.send}
		if k.to > 0 {
			req.ResourceTypeId = &k.to
		}
		if _, ret := s.UpdateProduct(ctx, c, req); ret != code.ProductSuccess {
			t.Fatalf("%s：保存失败 %d", k.title, ret)
		}
		var raw string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(provision_params::text, 'null') FROM products WHERE id = $1`, tc.prodID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		if !sameJSON(t, raw, k.want) {
			t.Errorf("%s：开通参数应为 %s，得到 %s", k.title, k.want, raw)
		}
	}
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	norm := func(s string) string {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(v)
		return string(out)
	}
	return norm(a) == norm(b)
}
