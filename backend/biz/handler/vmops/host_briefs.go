package vmops

import (
	"context"
	"strconv"
	"strings"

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
	// 实例所属商品的资源类型：前端据此把实例归到产品线（云服务器 / 物理机 / 证书…）
	ResourceTypeId   int64  `json:"resource_type_id"`
	ResourceTypeCode string `json:"resource_type_code"`
	ResourceTypeName string `json:"resource_type_name"`
	ProvisionerType  string `json:"provisioner_type"`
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
// 还没有主机行的实例（手动开通、开通中）也会返回，主机字段为空，只带资源类型。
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
		       COALESCE(rt.id, 0), COALESCE(rt.code, ''), COALESCE(rt.name, ''),
		       COALESCE(rt.provisioner_type, '')
		FROM service_instances si
		LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		LEFT JOIN products p ON p.id = si.product_id
		LEFT JOIN cloud_resource_types rt ON rt.id = p.resource_type_id
		WHERE si.tenant_id = $1 AND si.id = ANY($2)`, tid, ids)
	if err != nil {
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var b hostBrief
		if err := rows.Scan(&b.ServiceInstanceId, &b.MainIp, &b.OsName, &b.PowerStatus, &b.Hostname,
			&b.ResourceTypeId, &b.ResourceTypeCode, &b.ResourceTypeName, &b.ProvisionerType); err != nil {
			utils.Error(ctx, c, code.DBQueryFailed)
			return
		}
		list = append(list, b)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}
