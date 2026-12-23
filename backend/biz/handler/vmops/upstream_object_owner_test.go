package vmops

// 动上游对象之前先核对它属于这台机器（#124 exec-01、02、03）：编号由客户传来，必须在这台机器自己的清单里；
// 不在清单里、清单读不出来都拒绝，不发给上游。自己的对象照常能动。
//
// 走真 handler → service → 真驱动，上游用 httptest 假服务；需要真实 PostgreSQL。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	_ "Printf/backend_template/plugins/provisioner"

	"github.com/cloudwego/hertz/pkg/route"
)

// ownUp 假上游：按「方法 路径」回固定内容，记下收到的请求。
type ownUp struct {
	sync.Mutex
	calls []string
	resp  map[string]string
	down  map[string]bool // 这些接口回 500
}

func (u *ownUp) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		if d, err := url.QueryUnescape(body); err == nil {
			body = d
		}
		key := r.Method + " " + r.URL.Path
		u.Lock()
		if !strings.Contains(r.URL.Path, "login") && !strings.HasSuffix(r.URL.Path, "/auth") {
			u.calls = append(u.calls, r.Method+" "+r.URL.RequestURI()+" "+body)
		}
		resp, ok := u.resp[key]
		down := u.down[key]
		u.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if down {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if !ok {
			resp = `{}`
		}
		_, _ = w.Write([]byte(resp))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// sent 收到过的、以 prefix 开头的请求；同时清空记录。
func (u *ownUp) sent(prefix string) string {
	u.Lock()
	defer u.Unlock()
	hit := ""
	for _, c := range u.calls {
		if strings.HasPrefix(c, prefix) {
			hit = c
			break
		}
	}
	u.calls = nil
	return hit
}

func (u *ownUp) setDown(key string, v bool) {
	u.Lock()
	defer u.Unlock()
	if u.down == nil {
		u.down = map[string]bool{}
	}
	u.down[key] = v
}

func ownSetup(t *testing.T, pluginName, externalID, cfg string) (tid, si int64) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	tid, si = pluginInstance(t, pluginName, `{"cpu":2}`)
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE provisioner_endpoints SET config = $2::jsonb, updated_at = NOW()
		WHERE id = (SELECT endpoint_id FROM service_instance_hosts WHERE service_instance_id = $1)`, si, cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE service_instance_hosts SET external_id = $2 WHERE service_instance_id = $1`, si, externalID); err != nil {
		t.Fatal(err)
	}
	return tid, si
}

func ownEngine() *route.Engine {
	r := noteEngine()
	g := r.Group("/api/v1/service-instances", ActionLog(entity.ActorUser))
	g.POST("/:id/isos/attach", AttachISO)
	g.DELETE("/:id/firewall/:pos", DeleteFirewallRule)
	g.POST("/:id/snapshots/:name/rollback", RollbackSnapshot)
	g.DELETE("/:id/snapshots/:name", DeleteSnapshot)
	return r
}

// ownStep 发一次请求：wantCode 是期望的返回码；wantSent 非空时上游应收到以它开头的请求，空的时候 forbid 开头的一条都不能有。
type ownStep struct {
	name, method, path, body string
	wantCode                 string
	wantSent, forbid         string
}

func runOwnSteps(t *testing.T, up *ownUp, tid, si int64, steps []ownStep) {
	t.Helper()
	r := ownEngine()
	for _, s := range steps {
		up.sent("")
		m := callJSON(t, r, s.method, fmt.Sprintf("/api/v1/service-instances/%d%s", si, s.path), tid, s.body)
		prefix := s.wantSent
		if prefix == "" {
			prefix = s.forbid
		}
		sent := up.sent(prefix)
		if s.wantSent == "" && sent != "" {
			t.Errorf("%s：不该发给上游，却发了 %q", s.name, sent)
		}
		if s.wantSent != "" && sent == "" {
			t.Errorf("%s：应发给上游（%s…），没发", s.name, s.wantSent)
		}
		if got := fmt.Sprint(m["code"]); got != s.wantCode {
			t.Errorf("%s：返回码 %s，应为 %s", s.name, got, s.wantCode)
		}
	}
}

func TestAttachISOMustBeListed(t *testing.T) {
	const (
		conf = "POST /api2/json/nodes/pve1/qemu/105/config"
		list = "GET /api2/json/nodes/pve1/storage/local/content"
	)
	up := &ownUp{resp: map[string]string{
		"GET /api2/json/nodes": `{"data":[{"node":"pve1","status":"online"}]}`,
		list:                   `{"data":[{"volid":"local:iso/debian-12.iso","size":1}]}`,
		"GET /api2/json/nodes/pve1/qemu/105/config": `{"data":{"name":"x","ide2":"none,media=cdrom"}}`,
		conf: `{"data":null}`,
	}}
	tid, si := ownSetup(t, "proxmox", "pve1/105", fmt.Sprintf(`{"api_url":%q,"token_id":"root@pam!smart","token_secret":"fake"}`, up.serve(t)))
	iso := func(id string) string { return fmt.Sprintf(`{"iso_id":%q}`, id) }
	runOwnSteps(t, up, tid, si, []ownStep{
		{"清单里的镜像", "POST", "/isos/attach", iso("local:iso/debian-12.iso"), "10000", conf + " ide2=local:iso/debian-12.iso,media=cdrom", ""},
		{"磁盘卷", "POST", "/isos/attach", iso("local-lvm:vm-101-disk-0"), "68214", "", conf},
		{"备份卷", "POST", "/isos/attach", iso("local:backup/vzdump-qemu-101.vma.zst"), "68214", "", conf},
		{"清单里没有的镜像", "POST", "/isos/attach", iso("local:iso/other.iso"), "68214", "", conf},
	})
	up.setDown(list, true)
	runOwnSteps(t, up, tid, si, []ownStep{
		{"清单读不出来", "POST", "/isos/attach", iso("local:iso/debian-12.iso"), "68204", "", conf},
	})
}

func TestDeleteFirewallRuleMustBeOwn(t *testing.T) {
	t.Run("mofang", func(t *testing.T) {
		const list = "GET /v1/security_groups/7/rules"
		up := &ownUp{resp: map[string]string{
			"POST /v1/login":    `"tok"`,
			"GET /v1/clouds/42": `{"id":42,"security":7,"status":"on","type":"host","user_id":3}`,
			list:                `{"data":[{"id":11,"direction":"in","protocol":"tcp","port":"22","ip":"0.0.0.0/0"}]}`,
		}}
		tid, si := ownSetup(t, "mofang", "42", fmt.Sprintf(`{"base_url":%q,"username":"u","password":"p"}`, up.serve(t)))
		runOwnSteps(t, up, tid, si, []ownStep{
			{"自己的规则", "DELETE", "/firewall/11", "", "10000", "DELETE /v1/security_group_rules/11", ""},
			{"不在清单里的规则", "DELETE", "/firewall/9001", "", "68231", "", "DELETE "},
		})
		up.setDown(list, true)
		runOwnSteps(t, up, tid, si, []ownStep{{"清单读不出来", "DELETE", "/firewall/11", "", "68204", "", "DELETE "}})
	})
	t.Run("zjmf", func(t *testing.T) {
		const list = "GET /console/v1/security_group/7/rule"
		up := &ownUp{resp: map[string]string{
			"POST /api/v1/auth":             `{"status":200,"data":{"jwt":"J"}}`,
			"GET /console/v1/remf_cloud/42": `{"status":200,"data":{"security_group":{"id":7}}}`,
			list:                            `{"status":200,"data":{"list":[{"id":11,"direction":"in","protocol":"tcp","port":"22","ip":"0.0.0.0/0"}]}}`,
			"DELETE /console/v1/security_group/rule/11":   `{"status":200,"msg":"ok"}`,
			"DELETE /console/v1/security_group/rule/9001": `{"status":200,"msg":"ok"}`,
		}}
		tid, si := ownSetup(t, "zjmf", "42", fmt.Sprintf(`{"base_url":%q,"username":"u","api_token":"p"}`, up.serve(t)))
		runOwnSteps(t, up, tid, si, []ownStep{
			{"自己的规则", "DELETE", "/firewall/11", "", "10000", "DELETE /console/v1/security_group/rule/11", ""},
			// 上游一页默认只给 20 条：清单要一次取全，否则第 21 条以后的自己的规则删不掉
			{"清单一次取全", "DELETE", "/firewall/11", "", "10000", "GET /console/v1/security_group/7/rule?limit=999", ""},
			{"不在清单里的规则", "DELETE", "/firewall/9001", "", "68231", "", "DELETE "},
		})
		up.setDown(list, true)
		runOwnSteps(t, up, tid, si, []ownStep{{"清单读不出来", "DELETE", "/firewall/11", "", "68204", "", "DELETE "}})
	})
}

func TestSnapshotMustBeOwn(t *testing.T) {
	const list = "GET /v1/clouds/42/snapshots"
	up := &ownUp{resp: map[string]string{
		"POST /v1/login":    `"tok"`,
		"GET /v1/clouds/42": `{"id":42,"security":7,"status":"on","type":"host","user_id":3,"disk":[{"id":3,"type":"system"}]}`,
		list:                `{"data":[{"id":11,"name":"mine","type":"snap","status":1}]}`,
	}}
	tid, si := ownSetup(t, "mofang", "42", fmt.Sprintf(`{"base_url":%q,"username":"u","password":"p"}`, up.serve(t)))
	runOwnSteps(t, up, tid, si, []ownStep{
		{"回滚自己的快照", "POST", "/snapshots/11/rollback", "", "10000", "POST /v1/snapshots/11/restore?hostid=42", ""},
		{"删自己的快照", "DELETE", "/snapshots/11", "", "10000", "DELETE /v1/snapshots/11?hostid=42", ""},
		{"回滚不在清单里的", "POST", "/snapshots/9001/rollback", "", "68230", "", "POST /v1/snapshots/"},
		{"删不在清单里的", "DELETE", "/snapshots/9001", "", "68230", "", "DELETE "},
	})
	up.setDown(list, true)
	runOwnSteps(t, up, tid, si, []ownStep{
		{"清单读不出来时回滚", "POST", "/snapshots/11/rollback", "", "68204", "", "POST /v1/snapshots/"},
		{"清单读不出来时删除", "DELETE", "/snapshots/11", "", "68204", "", "DELETE "},
	})
}
