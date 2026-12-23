package provisioner

// PVE Cloud：插件自定义动作（plugin.CustomActionProvider）。
//
//	panel_login     打开 PVE Cloud 面板（SSO 免密，管理端/客户端都可用；未开「按客户归属」时灰显）
//	restore         撤销终止（保留期内恢复实例；POST /integration/instances/{id}/restore；仅管理端）
//	task_status     渠道任务状态诊断（GET /instances/{id}/running-task；仅管理端）

import (
	"context"
	"fmt"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.CustomActionProvider = (*pvecloudPlugin)(nil)

const (
	pvActPanelLogin = plugin.ActionPanelLogin
	pvActRestore    = "restore"
	pvActTaskStatus = "task_status"
)

func (p *pvecloudPlugin) Actions(ctx context.Context, ref plugin.ResourceRef) ([]plugin.ActionSpec, error) {
	restoreOK := false
	restoreHint := "仅已终止（保留期内）的实例可恢复"
	if inst, err := p.instance(ctx, ref.ExternalID); err == nil {
		restoreOK = inst.billingState() == "terminated"
		if restoreOK && inst.PurgeAfter != nil && *inst.PurgeAfter != "" {
			restoreHint = "保留至 " + *inst.PurgeAfter
		}
	}
	return []plugin.ActionSpec{
		{Key: pvActPanelLogin, Label: "打开 PVE Cloud 面板", Group: "面板", Scope: plugin.ActionScopeBoth,
			Enabled: p.perCustomer(), Hint: "插件未开启「按客户归属开通」"},
		{Key: pvActRestore, Label: "撤销终止", Group: "生命周期", Scope: plugin.ActionScopeAdmin, Enabled: restoreOK, Hint: restoreHint,
			Confirm: "将在 PVE Cloud 撤销该实例的终止状态（不会自动开机，需再执行恢复/开机）；本站计费状态不变，确认继续？"},
		{Key: pvActTaskStatus, Label: "渠道任务状态", Group: "诊断", Scope: plugin.ActionScopeAdmin, Enabled: true,
			Hint: "PVE Cloud 侧正在执行的任务（开通/重装/快照进行中时其它操作会被拒绝）"},
	}, nil
}

func (p *pvecloudPlugin) RunAction(ctx context.Context, ref plugin.ResourceRef, key string, params map[string]any) (*plugin.ActionResult, error) {
	if err := pvecloudCheckID(ref.ExternalID); err != nil {
		return nil, err
	}
	switch key {
	case pvActPanelLogin:
		return p.panelLoginAction(ctx, ref)
	case pvActRestore:
		var r struct {
			BillingState string `json:"billingState"`
		}
		if err := p.postInto(ctx, "POST", "/api/v1/integration/instances/"+ref.ExternalID+"/restore", nil, "", &r); err != nil {
			return nil, err
		}
		return &plugin.ActionResult{Message: "已撤销终止，当前计费状态：" + orDefault(r.BillingState, "active"),
			Data: map[string]any{"billing_state": r.BillingState}}, nil
	case pvActTaskStatus:
		var t struct {
			ID       string `json:"id"`
			Type     string `json:"type"`
			Status   string `json:"status"`
			Progress int    `json:"progress"`
			Message  string `json:"message"`
		}
		if err := p.get(ctx, "/api/v1/instances/"+ref.ExternalID+"/running-task", &t); err != nil {
			return nil, err
		}
		if t.ID == "" {
			return &plugin.ActionResult{Message: "没有进行中的任务"}, nil
		}
		return &plugin.ActionResult{
			Message: fmt.Sprintf("任务 %s（%s）%s %d%% %s", t.ID, t.Type, t.Status, t.Progress, t.Message),
			Data:    map[string]any{"task": t},
		}, nil
	}
	return nil, fmt.Errorf("pvecloud: 未知动作 %q", key)
}
