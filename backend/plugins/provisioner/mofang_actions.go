package provisioner

// 魔方云：插件自定义动作（plugin.CustomActionProvider）—— 第一个范例。
//
// 放这里的是魔方云特有、平台没有标准接口的能力：流量包、NAT 转发、安全组。
// 前端按 ActionSpec 声明动态渲染按钮与参数表单，平台侧零改动。
// 接口路径对照官方 mf_cloud 模块 IdcsmartCloud.php：
//
//	GET/POST   clouds/{id}/traffic_package        流量包列表 / 新增 {name,size,expire_time,expire_with_reset}
//	GET/POST   clouds/{id}/nat_acl                NAT 转发列表 / 添加 {int_port, ext_port, protocol}
//	DELETE     nat_acl/{acl_id}?hostid={id}       删除 NAT 转发
//	GET        security_groups/{sg}/rules         安全组规则列表
//	POST       security_groups                    创建安全组并关联（见 securityGroupID）

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.CustomActionProvider = (*mofangPlugin)(nil)

const (
	mfActTrafficList   = "traffic_packages"
	mfActTrafficAdd    = "traffic_package_add"
	mfActNatList       = "nat_acl_list"
	mfActNatAdd        = "nat_acl_add"
	mfActNatDelete     = "nat_acl_delete"
	mfActSGEnsure      = "security_group_ensure"
	mfActSGRules       = "security_group_rules"
	mfActReleaseTasks  = "task_status"
	mfActPanelLogin    = plugin.ActionPanelLogin
	mfActionGroupNet   = "网络"
	mfActionGroupQuota = "流量"
	mfActionGroupSG    = "安全组"
)

// Actions 实现 plugin.CustomActionProvider。
// NAT 转发只对 VPC 网络 / 轻量主机开放（魔方云自己的限制），其它网络类型标为不可用并说明原因。
func (p *mofangPlugin) Actions(ctx context.Context, ref plugin.ResourceRef) ([]plugin.ActionSpec, error) {
	d := p.detail(ctx, ref.ExternalID)
	natOK := false
	natHint := "仅 VPC 网络 / 轻量主机支持 NAT 转发"
	sgHint := ""
	if d != nil {
		nt := strings.ToLower(anyToStr(d["network_type"]))
		typ := strings.ToLower(anyToStr(d["type"]))
		natOK = nt == "vpc" || typ == "lighthost"
		if int64(anyToFloat(d["security"])) > 0 {
			sgHint = "已关联安全组 #" + anyToStr(d["security"])
		} else {
			sgHint = "尚未关联安全组，执行后自动创建并关联"
		}
	}
	return []plugin.ActionSpec{
		{Key: mfActTrafficList, Label: "流量包", Group: mfActionGroupQuota, Scope: plugin.ActionScopeBoth, Enabled: true,
			Hint: "查看该实例的流量包与剩余量"},
		{Key: mfActTrafficAdd, Label: "赠送流量包", Group: mfActionGroupQuota, Scope: plugin.ActionScopeAdmin, Enabled: true,
			Confirm: "将为该实例新增一个临时流量包，确认继续？",
			Params: []plugin.ConfigField{
				{Key: "size", Label: "大小(GB)", Type: plugin.FieldNumber, Required: true, Default: "100"},
				{Key: "days", Label: "有效天数", Type: plugin.FieldNumber, Required: true, Default: "30", Help: "0 = 不过期"},
				{Key: "name", Label: "名称", Type: plugin.FieldText, Default: "平台赠送"},
				{Key: "expire_with_reset", Label: "流量重置时过期", Type: plugin.FieldSwitch, Default: "false"},
			}},
		{Key: mfActNatList, Label: "NAT 转发", Group: mfActionGroupNet, Scope: plugin.ActionScopeBoth, Enabled: natOK, Hint: natHint},
		{Key: mfActNatAdd, Label: "添加 NAT 转发", Group: mfActionGroupNet, Scope: plugin.ActionScopeBoth, Enabled: natOK, Hint: natHint,
			Params: []plugin.ConfigField{
				{Key: "int_port", Label: "内部端口", Type: plugin.FieldNumber, Required: true},
				{Key: "ext_port", Label: "外部端口", Type: plugin.FieldNumber, Help: "留空由魔方云分配；不能是 22/80/443"},
				{Key: "protocol", Label: "协议", Type: plugin.FieldSelect, Default: "tcp",
					Options: []plugin.Option{{Value: "tcp", Label: "TCP"}, {Value: "udp", Label: "UDP"}}},
			}},
		{Key: mfActNatDelete, Label: "删除 NAT 转发", Group: mfActionGroupNet, Scope: plugin.ActionScopeBoth, Enabled: natOK, Hint: natHint,
			Danger: true, Confirm: "删除后该端口映射立即失效",
			Params: []plugin.ConfigField{{Key: "acl_id", Label: "转发 ID", Type: plugin.FieldNumber, Required: true, Help: "从「NAT 转发」列表里取"}}},
		{Key: mfActSGEnsure, Label: "关联安全组", Group: mfActionGroupSG, Scope: plugin.ActionScopeAdmin, Enabled: true, Hint: sgHint,
			Confirm: "没有安全组时会在魔方云创建一个专属安全组并关联到该实例"},
		{Key: mfActSGRules, Label: "安全组规则", Group: mfActionGroupSG, Scope: plugin.ActionScopeBoth, Enabled: true},
		{Key: mfActPanelLogin, Label: "登录魔方云面板", Group: "面板", Scope: plugin.ActionScopeBoth,
			Enabled: p.perCustomer(), Hint: "插件未开启「按客户归属开通」"},
		{Key: mfActReleaseTasks, Label: "渠道任务状态", Group: "诊断", Scope: plugin.ActionScopeAdmin, Enabled: true,
			Hint: "魔方云侧正在执行的任务（快照/重装等进行中时其它操作会被拒绝）"},
	}, nil
}

// RunAction 实现 plugin.CustomActionProvider。
func (p *mofangPlugin) RunAction(ctx context.Context, ref plugin.ResourceRef, key string, params map[string]any) (*plugin.ActionResult, error) {
	switch key {
	case mfActPanelLogin:
		return p.panelLoginAction(ctx, ref)
	case mfActTrafficList:
		data, err := p.getJSON(ctx, "v1/clouds/"+ref.ExternalID+"/traffic_package")
		if err != nil {
			return nil, err
		}
		list := extractList(data)
		lines := make([]string, 0, len(list))
		for _, it := range list {
			lines = append(lines, fmt.Sprintf("#%s %s 大小 %sGB 已用 %sGB 到期 %s",
				anyToStr(it["id"]), anyToStr(it["name"]), anyToStr(firstNonEmpty(it, "size", "total")),
				anyToStr(firstNonEmpty(it, "used", "use")), mfExpire(it["expire_time"])))
		}
		if len(lines) == 0 {
			lines = append(lines, "该实例没有流量包")
		}
		return &plugin.ActionResult{Message: strings.Join(lines, "\n"), Data: map[string]any{"list": list}}, nil

	case mfActTrafficAdd:
		size := paramInt(params, "size")
		if size <= 0 {
			return nil, fmt.Errorf("流量包大小必须大于 0")
		}
		days := paramInt(params, "days")
		expire := int64(0)
		if days > 0 {
			expire = time.Now().Add(time.Duration(days) * 24 * time.Hour).Unix()
		}
		body := map[string]any{
			"name":              orDefault(anyToStr(params["name"]), "平台赠送"),
			"size":              size,
			"expire_time":       expire,
			"expire_with_reset": boolInt(params["expire_with_reset"]),
			"rel_id":            ref.InstanceNo,
		}
		if err := p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/traffic_package", body); err != nil {
			return nil, err
		}
		return &plugin.ActionResult{Message: fmt.Sprintf("已新增 %dGB 流量包", size)}, nil

	case mfActNatList:
		list, err := p.natRules(ctx, ref)
		if err != nil {
			return nil, err
		}
		lines := make([]string, 0, len(list))
		for _, it := range list {
			lines = append(lines, fmt.Sprintf("#%s %s 外部 %s → 内部 %s %s", anyToStr(it["id"]), anyToStr(it["protocol"]),
				anyToStr(it["ext_port"]), anyToStr(it["int_port"]), anyToStr(it["name"])))
		}
		if len(lines) == 0 {
			lines = append(lines, "没有 NAT 转发规则")
		}
		return &plugin.ActionResult{Message: strings.Join(lines, "\n"), Data: map[string]any{"list": list}}, nil

	case mfActNatAdd:
		intPort := paramInt(params, "int_port")
		if intPort <= 0 || intPort > 65535 {
			return nil, fmt.Errorf("内部端口非法")
		}
		body := map[string]any{"int_port": intPort, "protocol": orDefault(strings.ToLower(anyToStr(params["protocol"])), "tcp")}
		if ext := paramInt(params, "ext_port"); ext > 0 {
			body["ext_port"] = ext
		}
		if err := p.simplePost(ctx, "v1/clouds/"+ref.ExternalID+"/nat_acl", body); err != nil {
			return nil, err
		}
		return &plugin.ActionResult{Message: "NAT 转发已添加"}, nil

	case mfActNatDelete:
		aclID := paramInt(params, "acl_id")
		if aclID <= 0 {
			return nil, fmt.Errorf("转发 ID 非法")
		}
		// 转发编号是魔方云全站统一编号，删之前先核对在这台机器自己的列表里；列表读不出来按拒绝处理
		list, err := p.natRules(ctx, ref)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(list, func(it map[string]any) bool { return int(anyToFloat(it["id"])) == aclID }) {
			return nil, fmt.Errorf("转发 #%d 不存在或不属于该实例", aclID)
		}
		data, status, err := p.httpDo(ctx, http.MethodDelete,
			"v1/nat_acl/"+strconv.Itoa(aclID)+"?hostid="+ref.ExternalID, nil)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, fmt.Errorf("mofang delete nat_acl failed: http %d %s", status, truncate(data))
		}
		return &plugin.ActionResult{Message: "NAT 转发已删除"}, nil

	case mfActSGEnsure:
		sg, err := p.securityGroupID(ctx, ref, true)
		if err != nil {
			return nil, err
		}
		return &plugin.ActionResult{Message: fmt.Sprintf("已关联安全组 #%d", sg), Data: map[string]any{"security_group": sg}}, nil

	case mfActSGRules:
		sg, err := p.securityGroupID(ctx, ref, false)
		if err != nil {
			return nil, err
		}
		if sg == 0 {
			return &plugin.ActionResult{Message: "该实例尚未关联安全组"}, nil
		}
		rules, err := p.ListFirewallRules(ctx, ref)
		if err != nil {
			return nil, err
		}
		lines := make([]string, 0, len(rules))
		for _, r := range rules {
			lines = append(lines, fmt.Sprintf("#%d %s %s %s %s:%s %s", r.Pos, r.Type, r.Action, orDefault(r.Proto, "any"),
				orDefault(r.Source, "0.0.0.0/0"), orDefault(r.DPort, "*"), r.Comment))
		}
		if len(lines) == 0 {
			lines = append(lines, fmt.Sprintf("安全组 #%d 没有规则", sg))
		}
		return &plugin.ActionResult{Message: strings.Join(lines, "\n"), Data: map[string]any{"security_group": sg, "rules": rules}}, nil

	case mfActReleaseTasks:
		st, task, err := p.rawStatus(ctx, ref.ExternalID)
		if err != nil {
			return nil, err
		}
		msg := "魔方云状态：" + orDefault(st, "unknown")
		if task != "" {
			msg += "，进行中任务：" + task
		} else {
			msg += "，没有进行中的任务"
		}
		return &plugin.ActionResult{Message: msg, Data: map[string]any{"status": st, "task": task}}, nil
	}
	return nil, fmt.Errorf("mofang: 未知动作 %q", key)
}

// getJSON GET 并返回原始 body（2xx 以外报错）。
func (p *mofangPlugin) getJSON(ctx context.Context, path string) ([]byte, error) {
	data, status, err := p.httpDo(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang %s failed: http %d %s", path, status, truncate(data))
	}
	return data, nil
}

func paramInt(params map[string]any, key string) int {
	if params == nil {
		return 0
	}
	switch v := params[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	case sonicNumber:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

// sonicNumber 兼容 json.Number 形态的数字参数。
type sonicNumber interface{ Int64() (int64, error) }

func boolInt(v any) int {
	switch b := v.(type) {
	case bool:
		if b {
			return 1
		}
	case string:
		if b == "true" || b == "1" || b == "yes" {
			return 1
		}
	case float64:
		if b != 0 {
			return 1
		}
	}
	return 0
}

func mfExpire(v any) string {
	ts := int64(anyToFloat(v))
	if ts <= 0 {
		if s := anyToStr(v); s != "" && s != "0" {
			return s
		}
		return "不过期"
	}
	return time.Unix(ts, 0).Format("2006-01-02")
}

// natRules 这台机器自己的 NAT 转发列表。
func (p *mofangPlugin) natRules(ctx context.Context, ref plugin.ResourceRef) ([]map[string]any, error) {
	data, err := p.getJSON(ctx, "v1/clouds/"+ref.ExternalID+"/nat_acl?per_page=999")
	if err != nil {
		return nil, err
	}
	return extractList(data), nil
}
