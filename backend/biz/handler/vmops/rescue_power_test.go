package vmops

// 2.6.1 走查 S9：进 / 出救援成功后，主机行里的电源态马上跟着变（以前要等十几分钟重拉）。
// 退出救援后立刻读 GET /:id/host，power_status 不应再是 rescue。所有实现了救援的渠道都一样（平台侧处理）。
// 需要真实 PostgreSQL（APP_DATABASE_URL，已迁移）；连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

const fuRescueName = "furescuefake"

// fuRescue 只会救援的假渠道（没有 Describe，读 /host 不会被上游覆盖，测的就是平台自己写的那一下）。
type fuRescue struct{ fuTrafficBase }

func (*fuRescue) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fuRescueName, Type: plugin.TypeProvisioner, Title: "救援渠道", Version: "0"}
}
func (*fuRescue) WithConfig(map[string]string) plugin.Plugin { return &fuRescue{} }
func (*fuRescue) EnterRescue(context.Context, plugin.ResourceRef) (string, error) {
	return "Tmp-Pass-1", nil
}
func (*fuRescue) ExitRescue(context.Context, plugin.ResourceRef) error { return nil }

func init() { plugin.Register(&fuRescue{}) }

func TestRescueUpdatesHostPowerImmediately(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	if err := globals.InitPluginManager(ctx); err != nil || globals.PluginManager == nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	tenantID, siID := pluginInstance(t, fuRescueName, `{}`)
	// 主机行上次同步是 1 小时前（读 /host 会想重拉；这个渠道没 Describe，重拉只会走 QueryStatus → running）
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE service_instance_hosts SET power_status = 'on', last_synced_at = NOW() - interval '1 hour' WHERE service_instance_id = $1`, siID); err != nil {
		t.Fatal(err)
	}
	r := vmEngine()
	r.Group("/api/v1/service-instances", ActionLog("user")).POST("/:id/rescue", Rescue)
	r.Group("/api/v1/service-instances", ActionLog("user")).GET("/:id/host", Host)
	base := fmt.Sprintf("/api/v1/service-instances/%d", siID)
	power := func() string {
		d, _ := callJSON(t, r, "GET", base+"/host", tenantID, "")["data"].(map[string]any)
		return fmt.Sprint(d["power_status"])
	}

	m := callJSON(t, r, "POST", base+"/rescue", tenantID, `{"action":"enter"}`)
	if m["code"] != float64(code.Success) {
		t.Fatalf("进救援: %v", m)
	}
	if p := power(); p != plugin.PowerRescue {
		t.Fatalf("进救援后立刻读主机信息应是 rescue，得到 %q", p)
	}
	m = callJSON(t, r, "POST", base+"/rescue", tenantID, `{"action":"exit"}`)
	if m["code"] != float64(code.Success) {
		t.Fatalf("出救援: %v", m)
	}
	if p := power(); p == plugin.PowerRescue || p != plugin.PowerOn {
		t.Fatalf("退出救援后立刻读主机信息不应再是 rescue（应是 on），得到 %q", p)
	}
	// 客户端操作记录：救援两行带 params.action（enter / exit），临时密码等别的一律不出；其它行没有 params
	if _, err := globals.DB.Pool.Exec(ctx, `INSERT INTO instance_action_logs (service_instance_id, tenant_id, actor_type, actor_id, actor_name, ip, action, params, result)
		VALUES ($1, $2, 'user', 42, 'x', '127.0.0.1', 'power.start', '{"action":"start"}'::jsonb, 'ok')`, siID, tenantID); err != nil {
		t.Fatal(err)
	}
	logs, _ := service_instance_service.ListClientActionLogs(ctx, siID, tenantID, 1, 20)
	raw, _ := sonic.Marshal(logs)
	if strings.Contains(string(raw), "Tmp-Pass-1") || strings.Contains(string(raw), "temp_pass") {
		t.Fatalf("客户端操作记录不能带出临时密码: %s", raw)
	}
	seen := map[string]bool{}
	for _, l := range logs {
		switch l.Action {
		case "rescue":
			a, _ := l.Params["action"].(string)
			if len(l.Params) != 1 || (a != "enter" && a != "exit") {
				t.Fatalf("救援行只该带 params.action: %+v", l.Params)
			}
			seen[a] = true
		default:
			if l.Params != nil {
				t.Fatalf("%s 行不该带 params: %+v", l.Action, l.Params)
			}
		}
	}
	if !seen["enter"] || !seen["exit"] {
		t.Fatalf("应有进 / 出救援两行: %s", raw)
	}
	if !strings.Contains(string(raw), `"params":{"action":"enter"}`) || strings.Count(string(raw), `"params"`) != 2 {
		t.Fatalf("JSON 里只有救援两行有 params: %s", raw)
	}

	// 管理端详情读到的是同一行
	var ps string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT power_status FROM service_instance_hosts WHERE service_instance_id = $1`, siID).Scan(&ps)
	if ps != plugin.PowerOn {
		t.Fatalf("主机行电源态应是 on，得到 %q", ps)
	}
}
