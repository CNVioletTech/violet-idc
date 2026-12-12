package vmops

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// hostBriefMaxIDs 一次最多查多少台：实例列表一页最多 100 条。
const hostBriefMaxIDs = 100

// hostBrief 列表页每行要用的主机信息（比 HostView 少得多，不含上游原始数据）。
type hostBrief struct {
	ServiceInstanceId int64  `json:"service_instance_id"`
	MainIp            string `json:"main_ip"`
	OsName            string `json:"os_name"`
	PowerStatus       string `json:"power_status"`
	Hostname          string `json:"hostname"`
	// ProductLine 实例归哪条业务线（vm / dedicated / … / cl-<n>）：前端据此跳到对应的业务线页面。
	// 开通渠道（资源类型）的名称、编码、插件名不给客户端——那是进货上游和接入点的名字。
	ProductLine string `json:"product_line"`
	// CPU / MemoryMB / DiskGB 渠道回报的规格（同 GET /:id/host 的 raw.cpu / memory_mb / disk_gb，2.6.1 G2），
	// 列表的「配置」列用。拿不到（没主机行、渠道没报、不是正数）就不出这个字段，不回 0。
	CPU      *int64 `json:"cpu,omitempty"`
	MemoryMB *int64 `json:"memory_mb,omitempty"`
	DiskGB   *int64 `json:"disk_gb,omitempty"`
}

// briefNum 主机行 raw 里的规格数字（jsonb 取出来的文本）：正数才要，别的（空、0、非数字）返回 nil。
func briefNum(s string) *int64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f < 1 {
		return nil
	}
	n := int64(f)
	return &n
}

// parseHostBriefIDs 解析 ids=1,2,3：去掉非正整数和重复项，超过上限的截掉。
func parseHostBriefIDs(raw string) []int64 {
	seen := map[int64]struct{}{}
	out := make([]int64, 0, 16)
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= hostBriefMaxIDs {
			break
		}
	}
	return out
}

// HostBriefs GET /v1/service-instances/host-briefs?ids=1,2,3
//
// 实例列表页用：一次取回这一页所有实例的公网 IP、系统名和电源态。
// 列表接口本身只有订单侧的字段（名称、商品、到期），而 IP 和系统在主机表里；
// 逐台调 /:id/host 会触发逐台向上游同步，一页 20 台就是 20 次上游请求。
// 这里只读本地主机表、不同步上游——列表上的电源态以定时刷新的结果为准，
// 要看实时状态点进详情（详情页会现拉）。
//
// 只返回属于当前租户的实例；别人的 id、不存在的 id 直接不出现在结果里。
// 还没有主机行的实例（手动开通、开通中）也会返回，主机字段为空，只带业务线。
func HostBriefs(ctx context.Context, c *app.RequestContext) {
	tid := int64(0)
	if v, has := c.Get("tenant_id"); has {
		tid, _ = v.(int64)
	}
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	list := []hostBrief{}
	ids := parseHostBriefIDs(string(c.Query("ids")))
	if len(ids) == 0 {
		utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id, COALESCE(h.main_ip, ''), COALESCE(h.os_name, ''),
		       COALESCE(h.power_status, 'unknown'), COALESCE(h.hostname, ''),
		       COALESCE(p.resource_type_id, 0),
		       COALESCE(h.raw->>'cpu', ''), COALESCE(h.raw->>'memory_mb', ''), COALESCE(h.raw->>'disk_gb', '')
		FROM service_instances si
		LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		LEFT JOIN products p ON p.id = si.product_id
		WHERE si.tenant_id = $1 AND si.id = ANY($2)`, tid, ids)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	rts := make([]int64, 0, len(ids))
	for rows.Next() {
		var b hostBrief
		var rt int64
		var cpu, mem, disk string
		if err := rows.Scan(&b.ServiceInstanceId, &b.MainIp, &b.OsName, &b.PowerStatus, &b.Hostname, &rt, &cpu, &mem, &disk); err != nil {
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
		b.CPU, b.MemoryMB, b.DiskGB = briefNum(cpu), briefNum(mem), briefNum(disk)
		list = append(list, b)
		rts = append(rts, rt)
	}
	rows.Close()
	if len(list) > 0 {
		lines := productline_service.ChannelLineKeys(ctx)
		for i := range list {
			list[i].ProductLine = productline_service.LineKeyOf(lines, rts[i])
		}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}
