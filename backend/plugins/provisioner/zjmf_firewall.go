package provisioner

// v10 上游的安全组（实例级防火墙）。
//
// 与魔方云直连插件同一形态：v10 没有「实例防火墙」，只有**安全组**——实例关联一个组，
// 规则挂在组上。接口是安全组插件提供的一套 REST（2026-09-01 在真实上游逐条探过）：
//
//	GET    console/v1/security_group                 组列表
//	POST   console/v1/security_group {name}          建组 → data.id（会带一批默认规则）
//	GET    console/v1/security_group/{id}/rule       规则 → list[{id,direction,protocol,port,ip,description}]
//	POST   console/v1/security_group/{id}/rule       加规则（字段同上）→ data.id
//	DELETE console/v1/security_group/rule/{ruleId}   删规则（注意：不带组 id）
//	GET    console/v1/security_group/{id}/host       已关联主机
//	POST   console/v1/security_group/{id}/host       关联，参数是**数组** host_id[0]=<主机id>
//	DELETE console/v1/security_group/{id}/host/{hid} 解绑
//
// 主机详情里的 security_group.id = 0 表示还没关联。第一次加规则时自动建组并关联，
// 与魔方云插件的行为一致——否则用户在控制台加一条规则会先被要求"去建个安全组"。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

// securityGroupID 取实例关联的安全组；createIfMissing=true 时没有就建一个并关联。
func (p *zjmfPlugin) securityGroupID(ctx context.Context, ref plugin.ResourceRef, createIfMissing bool) (int64, error) {
	c, err := p.api()
	if err != nil {
		return 0, err
	}
	mod := p.moduleFor(ctx, nil, ref.ExternalID)
	if !isVMModule(mod) {
		return 0, fmt.Errorf("zjmf: 上游模块 %q 不支持安全组", mod)
	}
	detail, err := c.Call(ctx, http.MethodGet, "console/v1/re"+mod+"/"+ref.ExternalID, nil)
	if err != nil {
		return 0, err
	}
	if !detail.OK() {
		return 0, detail.Error("zjmf: 读取上游主机失败")
	}
	if sg := detail.Map("data", "security_group"); sg != nil {
		if id := int64(anyToFloat(sg["id"])); id > 0 {
			return id, nil
		}
	}
	if !createIfMissing {
		return 0, nil
	}
	created, err := c.Call(ctx, http.MethodPost, "console/v1/security_group", map[string]any{
		"name": "smart-" + orDefault(ref.InstanceNo, ref.ExternalID),
	})
	if err != nil {
		return 0, err
	}
	if !created.OK() {
		return 0, created.Error("zjmf: 上游创建安全组失败")
	}
	id := created.Int("data", "id")
	if id <= 0 {
		return 0, fmt.Errorf("zjmf: 上游建组未返回 id: %s", string(created.Body))
	}
	// 关联到本实例；参数是数组形式，写成 host_id 单值上游会回「参数错误」
	bind, err := c.Call(ctx, http.MethodPost, "console/v1/security_group/"+strconv.FormatInt(id, 10)+"/host",
		map[string]any{"host_id": []any{ref.ExternalID}})
	if err != nil {
		return 0, err
	}
	if !bind.OK() {
		return 0, bind.Error("zjmf: 上游安全组关联实例失败")
	}
	return id, nil
}

// ListFirewallRules 实现 plugin.FirewallOperator：没关联安全组时回空表，不报错
// （控制台据此显示「暂无规则」，加规则时再自动建组）。
func (p *zjmfPlugin) ListFirewallRules(ctx context.Context, ref plugin.ResourceRef) ([]plugin.FirewallRule, error) {
	sg, err := p.securityGroupID(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	if sg == 0 {
		return []plugin.FirewallRule{}, nil
	}
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	// 上游默认一页 20 条，要一次取全：删规则前要靠这份清单核对归属
	r, err := c.Call(ctx, http.MethodGet, "console/v1/security_group/"+strconv.FormatInt(sg, 10)+"/rule?limit=999", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取上游安全组规则失败")
	}
	var out []plugin.FirewallRule
	for _, it := range r.List("data", "list") {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		dir := "in"
		if strings.EqualFold(anyToStr(m["direction"]), "out") {
			dir = "out"
		}
		out = append(out, plugin.FirewallRule{
			Pos:     int(anyToFloat(m["id"])), // 上游按规则 id 删，这里就用 id 当位置
			Enable:  true,
			Type:    dir,
			Action:  "ACCEPT", // 上游安全组是白名单模型，列出来的都是放行规则
			Proto:   anyToStr(m["protocol"]),
			Source:  anyToStr(m["ip"]),
			DPort:   anyToStr(m["port"]),
			Comment: anyToStr(m["description"]),
		})
	}
	return out, nil
}

// AddFirewallRule 实现 plugin.FirewallOperator。
func (p *zjmfPlugin) AddFirewallRule(ctx context.Context, ref plugin.ResourceRef, rule plugin.FirewallRule) error {
	sg, err := p.securityGroupID(ctx, ref, true)
	if err != nil {
		return err
	}
	c, err := p.api()
	if err != nil {
		return err
	}
	dir := "in"
	if strings.EqualFold(rule.Type, "out") {
		dir = "out"
	}
	proto := strings.ToLower(strings.TrimSpace(rule.Proto))
	if proto == "" {
		proto = "tcp"
	}
	source := strings.TrimSpace(rule.Source)
	if source == "" {
		source = "0.0.0.0/0"
	}
	if strings.TrimSpace(rule.DPort) == "" {
		return errors.New("zjmf: 上游安全组规则必须指定端口")
	}
	r, err := c.Call(ctx, http.MethodPost, "console/v1/security_group/"+strconv.FormatInt(sg, 10)+"/rule", map[string]any{
		"direction": dir, "protocol": proto, "port": rule.DPort, "ip": source, "description": rule.Comment,
	})
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("zjmf: 上游添加安全组规则失败")
	}
	return nil
}

// DeleteFirewallRule 实现 plugin.FirewallOperator：pos 就是上游的规则 id（见 ListFirewallRules）。
func (p *zjmfPlugin) DeleteFirewallRule(ctx context.Context, ref plugin.ResourceRef, pos int) error {
	if pos <= 0 {
		return errors.New("zjmf: 缺少要删除的规则 id")
	}
	c, err := p.api()
	if err != nil {
		return err
	}
	r, err := c.Call(ctx, http.MethodDelete, "console/v1/security_group/rule/"+strconv.Itoa(pos), nil)
	if err != nil {
		return err
	}
	if !r.OK() {
		return r.Error("zjmf: 上游删除安全组规则失败")
	}
	return nil
}
