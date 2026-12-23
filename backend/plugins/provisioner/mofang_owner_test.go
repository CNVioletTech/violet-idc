package provisioner

// 魔方云：过户以后改归属（#124 exec-19）。假魔方云照官方 V10 对接模块的产品转移写：
// PUT clouds/{id}/users 起一个异步任务，做完才换主人；正在做的时候再调会被拒绝。
// 新主人的映射直接写进库里；需要真实 PostgreSQL。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

func TestMofangChangeOwner(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	const tenant = int64(990_019_019)
	var (
		owner  = 7
		vpc    = 0
		task   = "" // ""=没有任务，"1"=进行中，"2"=成功，"3"=失败
		puts   []string
		badGet bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		raw, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/login"):
			_, _ = io.WriteString(w, `"tok"`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/clouds/42":
			_, _ = fmt.Fprintf(w, `{"data":{"id":42,"user_id":%d,"network":[{"vpc":%d}]}}`, owner, vpc)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/vpc_networks/5":
			_, _ = io.WriteString(w, `{"data":{"id":5,"ips":"10.8.0.0/16"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tasks/77":
			if badGet {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = fmt.Fprintf(w, `{"data":{"id":77,"status":%s}}`, task)
		case r.Method == http.MethodPut && r.URL.Path == "/v1/clouds/42/users":
			if task == "1" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			var b map[string]any
			_ = json.Unmarshal(raw, &b)
			puts = append(puts, fmt.Sprintf("uid=%v vpc_ips=%v", b["uid"], b["vpc_ips"]))
			task = "1"
			_, _ = io.WriteString(w, `{"data":{"taskid":77}}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	conf := func(perCustomer string) *mofangPlugin {
		return &mofangPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "u", "password": "p", "per_customer": perCustomer}}
	}
	if conf("").OwnedByCustomer() || !conf("true").OwnedByCustomer() {
		t.Error("默认不按客户归属，打开了才算")
	}
	p := conf("true")
	saveProvisionerAccount(ctx, tenant, mfPluginName, p.endpointKey(), 88, "buyer@example.com")
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM provisioner_accounts WHERE tenant_id = $1`, tenant)
	})
	ref := plugin.ResourceRef{ExternalID: "42"}
	step := func(name, taskID string, want plugin.OwnerChange, wantErr bool, wantPuts int) {
		t.Helper()
		got, err := p.ChangeOwner(ctx, ref, tenant, taskID)
		if got != want || (err != nil) != wantErr || len(puts) != wantPuts {
			t.Errorf("%s：%+v err=%v 已发 %v；应为 %+v err=%v 发 %d 次", name, got, err, puts, want, wantErr, wantPuts)
		}
	}
	vpc = 5
	step("发起", "", plugin.OwnerChange{TaskID: "77"}, false, 1)
	if len(puts) == 1 && puts[0] != "uid=88 vpc_ips=10.8.0.0/16" {
		t.Errorf("发给魔方云的=%s", puts[0])
	}
	step("上游还在做", "77", plugin.OwnerChange{TaskID: "77"}, false, 1)
	badGet = true
	step("进度查不到：任务号留着，不重发", "77", plugin.OwnerChange{TaskID: "77"}, true, 1)
	badGet, task = false, "3"
	step("上游做失败：下次重新发起", "77", plugin.OwnerChange{}, true, 1)
	vpc = 0
	step("重新发起", "", plugin.OwnerChange{TaskID: "77"}, false, 2)
	if len(puts) == 2 && puts[1] != "uid=88 vpc_ips=" {
		t.Errorf("不在 VPC 里的应传空网段，发的=%s", puts[1])
	}
	task, owner = "2", 88
	step("做完", "77", plugin.OwnerChange{Done: true}, false, 2)
	step("已经是新主人的：不再发", "", plugin.OwnerChange{Done: true}, false, 2)
}
