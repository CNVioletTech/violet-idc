// Package activity_service 跨实例操作记录：把本客户所有实例的 instance_action_logs 合成一页。
//
// 数据源就是实例详情「日志」页签读的那张表，记什么以现有写入点为准：
// 用户端 / 管理端 / 开放 API 的全部运维动词（vmops.ActionLog 中间件）、管理端的
// 开通 / 同步 / 改配 / 改财务字段 / 转移、上游回调（pvecloud webhook）、实例过户。
// 用户自助续费、升降配走订单，不写这张表——这些看订单记录，这里不凭空补。
package activity_service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"

	"Printf/backend_template/biz/model/entity"
)

// Group 一类操作（筛选下拉框的一项）。
type Group struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	prefixes []string // action 以这些开头
	exact    []string // action 等于这些
}

// Groups 操作类型分组（顺序即下拉框顺序）。键与 action 的对应关系见各项。
var Groups = []Group{
	{Key: "power", Label: "开关机", prefixes: []string{"power."}, exact: []string{"power"}},
	{Key: "reinstall", Label: "重装系统", exact: []string{"reinstall"}},
	{Key: "password", Label: "密码与登录信息", exact: []string{"reset-password", "credentials.read"}},
	{Key: "snapshot", Label: "快照", prefixes: []string{"snapshots."}},
	{Key: "backup", Label: "备份", prefixes: []string{"backups."}},
	{Key: "firewall", Label: "防火墙", prefixes: []string{"firewall."}},
	{Key: "network", Label: "IP 与反解", prefixes: []string{"ips."}, exact: []string{"rdns"}},
	{Key: "iso", Label: "ISO 挂载", prefixes: []string{"isos."}},
	{Key: "rescue", Label: "救援模式", exact: []string{"rescue"}},
	{Key: "console", Label: "远程控制台与面板", exact: []string{"console.read", "panel-url.read"}},
	{Key: "ssl", Label: "证书", prefixes: []string{"ssl."}},
	{Key: "spec", Label: "变配", exact: []string{"change-specs"}},
	{Key: "billing", Label: "到期与计费调整", exact: []string{"billing.update"}},
	{Key: "transfer", Label: "过户与转移", prefixes: []string{"transfer."}, exact: []string{"transfer"}},
	{Key: "provision", Label: "开通与同步", exact: []string{"provision", "activate", "sync", "host.update"}},
	{Key: "plugin", Label: "扩展操作", prefixes: []string{"actions."}},
	{Key: "upstream", Label: "上游通知", prefixes: []string{"webhook:"}},
}

// actionLabels 常见动作的中文名（没有的回原始 action）。
var actionLabels = map[string]string{
	"power.start": "开机", "power.stop": "强制关机", "power.shutdown": "关机", "power.reboot": "重启",
	"power.restart": "重启", "power.reset": "强制重启", "power.suspend": "挂起", "power.resume": "恢复",
	"reinstall": "重装系统", "reset-password": "重置密码", "credentials.read": "查看登录信息",
	"snapshots.create": "创建快照", "snapshots.delete": "删除快照", "snapshots.rollback": "回滚快照",
	"backups.create": "创建备份", "backups.restore": "恢复备份", "backups.delete": "删除备份",
	"firewall.create": "添加防火墙规则", "firewall.delete": "删除防火墙规则",
	"ips.create": "绑定 IP", "ips.detach": "解绑 IP", "rdns": "设置反解",
	"isos.attach": "挂载 ISO", "isos.detach": "卸载 ISO", "rescue": "救援模式",
	"console.read": "打开远程控制台", "panel-url.read": "打开面板",
	"ssl.verify": "提交证书验证", "ssl.download.read": "下载证书",
	"change-specs": "变配", "billing.update": "调整到期 / 计费", "transfer": "转移归属",
	"provision": "重试开通", "activate": "手工激活", "sync": "同步信息", "host.update": "修改主机信息", "suspend-reason.update": "修改暂停说明",
	"transfer.create": "发起过户", "transfer.cancel": "撤回过户", "transfer.rejected": "过户被拒绝",
	"transfer.expired": "过户超时失效", "transfer.admin_cancel": "过户被平台取消",
	"transfer.out": "过户转出", "transfer.in": "过户转入",
}

func groupByKey(k string) *Group {
	for i := range Groups {
		if Groups[i].Key == k {
			return &Groups[i]
		}
	}
	return nil
}

// GroupOf action 属于哪一组（"" = 其他）。
func GroupOf(action string) string {
	for _, g := range Groups {
		for _, e := range g.exact {
			if action == e {
				return g.Key
			}
		}
		for _, p := range g.prefixes {
			if strings.HasPrefix(action, p) {
				return g.Key
			}
		}
	}
	return "other"
}

// Query 筛选条件。
type Query struct {
	TenantID       int64
	ResourceTypeID int64  // 开通渠道（旧参数，前端已改传 ProductLine）
	ProductLine    string // 业务线 key：筛这条线所有渠道下的实例
	InstanceID     int64  // 某台实例
	Group          string // 操作类型分组（见 Groups）
	ActorType      string // user / admin / system / openapi
	Start, End     string // YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS；End 只给日期时含当天
	Page, Limit    int
}

// InstanceRef 记录对应的实例。
type InstanceRef struct {
	Id          int64  `json:"id"`
	Name        string `json:"name"`
	InstanceNo  string `json:"instance_no"`
	ProductLine string `json:"product_line"` // 业务线 key（不给开通渠道 id）
	// Owned 实例现在还在本客户名下。已过户 / 转走的实例只保留编号，不显示现在的名称。
	Owned bool `json:"owned"`
}

// systemParamKeys 系统行（过户、上游回调）给客户看的参数：过户单号、作废的账单、实例状态、计费状态、公网 IP。
// 上游原话（reason）、回调投递号、上游实例 / 任务编号不给。
var systemParamKeys = map[string]bool{"transfer_no": true, "voided_invoice_ids": true, "status": true, "billing_state": true, "public_ip": true}

// Actor 操作人（平台管理员不暴露姓名与来源 IP）。
type Actor struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// Item 一条操作记录。
type Item struct {
	Id          int64          `json:"id"`
	CreatedAt   string         `json:"created_at"`
	Action      string         `json:"action"`
	ActionLabel string         `json:"action_label"`
	Group       string         `json:"group"`
	Result      string         `json:"result"`
	Error       string         `json:"error"`
	DurationMs  int            `json:"duration_ms"`
	Actor       Actor          `json:"actor"`
	Ip          string         `json:"ip"`
	Params      map[string]any `json:"params"`
	Instance    InstanceRef    `json:"instance"`
}

func parseTime(s string, endOfDay bool) (*time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local); err == nil {
		return &t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		if endOfDay {
			t = t.AddDate(0, 0, 1)
		}
		return &t, true
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return &t, true
	}
	return nil, false
}

// List 本客户所有实例的操作记录（新→旧）。
func List(ctx context.Context, q Query) ([]Item, int64, int) {
	out := []Item{}
	if q.TenantID <= 0 {
		return out, 0, code.ActivityIdentityMissing
	}
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.Limit <= 0 || q.Limit > 100 {
		q.Limit = 20
	}
	start, ok1 := parseTime(q.Start, false)
	end, ok2 := parseTime(q.End, len(strings.TrimSpace(q.End)) == len("2006-01-02"))
	if !ok1 || !ok2 || (start != nil && end != nil && !end.After(*start)) {
		return out, 0, code.ActivityTimeRangeInvalid
	}

	where := []string{"l.tenant_id = $1"}
	args := []any{q.TenantID}
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	if q.InstanceID > 0 {
		where = append(where, "l.service_instance_id = "+arg(q.InstanceID))
	}
	if q.ResourceTypeID > 0 {
		where = append(where, `l.service_instance_id IN (SELECT si.id FROM service_instances si
			JOIN products p ON p.id = si.product_id WHERE p.resource_type_id = `+arg(q.ResourceTypeID)+`)`)
	}
	if pl := strings.TrimSpace(q.ProductLine); pl != "" {
		ids, known := productline_service.ResourceTypesOfLine(ctx, pl)
		if !known || len(ids) == 0 {
			return out, 0, code.Success // 认不出的业务线 / 一个渠道都没有：空结果，不报错
		}
		where = append(where, `l.service_instance_id IN (SELECT si.id FROM service_instances si
			JOIN products p ON p.id = si.product_id WHERE p.resource_type_id = ANY(`+arg(ids)+`))`)
	}
	if q.ActorType != "" {
		where = append(where, "l.actor_type = "+arg(q.ActorType))
	}
	if q.Group != "" {
		g := groupByKey(q.Group)
		if g == nil {
			return out, 0, code.Success // 未知分组：空结果，不报错
		}
		var ors []string
		for _, e := range g.exact {
			ors = append(ors, "l.action = "+arg(e))
		}
		for _, p := range g.prefixes {
			ors = append(ors, "left(l.action, "+strconv.Itoa(len(p))+") = "+arg(p))
		}
		where = append(where, "("+strings.Join(ors, " OR ")+")")
	}
	if start != nil {
		where = append(where, "l.created_at >= "+arg(*start))
	}
	if end != nil {
		where = append(where, "l.created_at < "+arg(*end))
	}
	cond := strings.Join(where, " AND ")

	var total int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM instance_action_logs l WHERE `+cond, args...).Scan(&total); err != nil {
		hlog.CtxWarnf(ctx, "activity: count: %v", err)
		return out, 0, code.Success
	}
	limitArg, offsetArg := arg(q.Limit), arg((q.Page-1)*q.Limit)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT l.id, l.service_instance_id, l.actor_type, l.actor_name, l.ip, l.action, COALESCE(l.params, '{}'::jsonb)::text,
		       l.result, l.error, l.duration_ms, l.created_at,
		       COALESCE(si.tenant_id, 0), COALESCE(si.name, ''), COALESCE(si.identifier, ''), COALESCE(p.resource_type_id, 0)
		  FROM instance_action_logs l
		  LEFT JOIN service_instances si ON si.id = l.service_instance_id
		  LEFT JOIN products p ON p.id = si.product_id
		 WHERE `+cond+`
		 ORDER BY l.id DESC LIMIT `+limitArg+` OFFSET `+offsetArg, args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "activity: list: %v", err)
		return out, total, code.Success
	}
	defer rows.Close()
	rts := []int64{}
	for rows.Next() {
		var (
			it                   Item
			siID, owner, rtID    int64
			actorType, actorName string
			params               string
			created              time.Time
			siName, ident        string
		)
		if err := rows.Scan(&it.Id, &siID, &actorType, &actorName, &it.Ip, &it.Action, &params, &it.Result, &it.Error,
			&it.DurationMs, &created, &owner, &siName, &ident, &rtID); err != nil {
			continue
		}
		it.CreatedAt = created.Local().Format("2006-01-02 15:04:05")
		it.Group = GroupOf(it.Action)
		it.ActionLabel = actionLabels[it.Action]
		if it.ActionLabel == "" {
			it.ActionLabel = it.Action
		}
		it.Actor = Actor{Type: actorType, Name: actorName}
		it.Params = map[string]any{}
		_ = sonic.UnmarshalString(params, &it.Params)
		// 失败原因：管理员的只留业务文案，其它去掉地址和 IP（和实例详情 /logs 同一口径）
		it.Error = service_instance_service.ClientErrorText(actorType, it.Error)
		switch actorType {
		case entity.ActorAdmin:
			// 客户看得到"平台做过什么"，看不到是哪位员工、从哪个 IP 做的，也不给请求参数（后台改配的 reason 等只做审计用）
			it.Actor.Name, it.Ip = service_instance_service.AdminActorLabel, ""
			it.Params = map[string]any{}
		case entity.ActorSystem:
			if it.Actor.Name == "" {
				it.Actor.Name = "系统"
			}
			it.Ip = ""
			// 系统 / 上游回调的参数只给白名单：pvecloud 回调把上游原话放在 reason 里（渠道地址、节点名）
			kept := map[string]any{}
			for k, v := range it.Params {
				if systemParamKeys[k] {
					kept[k] = v
				}
			}
			it.Params = kept
		}
		it.Instance = InstanceRef{Id: siID, Owned: owner == q.TenantID}
		if it.Instance.Owned {
			it.Instance.Name = siName
			it.Instance.InstanceNo = service_instance_service.InstanceNoOf(&entity.ServiceInstance{Name: siName, Identifier: zeronull.Text(ident)})
		}
		out = append(out, it)
		rts = append(rts, rtID)
	}
	rows.Close()
	if len(out) > 0 {
		lines := productline_service.ChannelLineKeys(ctx)
		for i := range out {
			out[i].Instance.ProductLine = productline_service.LineKeyOf(lines, rts[i])
		}
	}
	return out, total, code.Success
}
