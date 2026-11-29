package service_instance_service

// 存量实例的主机行回填：把开通时写进 extra 的 {provisioner, endpoint_id, external_id, access}
// 搬进 service_instance_hosts。幂等（只补没有主机行的实例），启动时跑一次，
// 每次最多处理 batch 条、循环到没有为止；失败只记日志不阻塞启动。

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// BackfillHosts 回填缺失的主机行，返回处理条数。
func BackfillHosts(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	const batch = 500
	total := 0
	for round := 0; round < 200; round++ {
		rows, err := globals.DB.Pool.Query(ctx, `
			SELECT si.* FROM service_instances si
			 LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
			 WHERE h.service_instance_id IS NULL
			   AND si.extra ? 'provisioner'
			 ORDER BY si.id LIMIT $1`, batch)
		if err != nil {
			hlog.CtxErrorf(ctx, "host backfill: query: %v", err)
			return total
		}
		list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.ServiceInstance])
		if err != nil {
			hlog.CtxErrorf(ctx, "host backfill: scan: %v", err)
			return total
		}
		if len(list) == 0 {
			break
		}
		for i := range list {
			if backfillOne(ctx, &list[i]) {
				total++
			}
		}
		if len(list) < batch {
			break
		}
	}
	if total > 0 {
		hlog.CtxInfof(ctx, "host backfill: %d instances migrated from extra to service_instance_hosts", total)
	}
	return total
}

// backfillOne 由 extra 合成主机行并落库（密文原样搬，不解密）。
func backfillOne(ctx context.Context, si *entity.ServiceInstance) bool {
	m, ok := any(si.Extra).(map[string]any)
	if !ok {
		return false
	}
	prov, _ := m["provisioner"].(string)
	if prov == "" {
		return false
	}
	endpointID := anyToInt64(m["endpoint_id"])
	ext, _ := m["external_id"].(string)
	if ext == "" && !strings.HasPrefix(string(si.Identifier), "INS") {
		ext = string(si.Identifier)
	}
	p := hostPatch{Provisioner: &prov, EndpointId: &endpointID, ExternalId: &ext}
	status := entity.ProvisionStatusNone
	if ext != "" {
		status = entity.ProvisionStatusActive
	}
	if flag, _ := m["terminate_failed"].(bool); flag {
		status = entity.ProvisionStatusTerminateFailed
		if e, _ := m["terminate_error"].(string); e != "" {
			p.ProvisionError = &e
		}
	}
	p.ProvisionStatus = &status
	if access, ok := m["access"].(map[string]any); ok {
		ap := hostPatchFromAccess(access)
		// hostPatchFromAccess 只认明文密码；存量里是 password_enc 密文，直接搬
		p.MainIp, p.ExtraIps, p.Ipv6, p.Hostname, p.Username, p.Port = ap.MainIp, ap.ExtraIps, ap.Ipv6, ap.Hostname, ap.Username, ap.Port
		p.OsName, p.OsIcon, p.PanelUrl, p.Raw = ap.OsName, ap.OsIcon, ap.PanelUrl, ap.Raw
		norm := plugin.NormalizeAccess(access)
		if enc, _ := norm[plugin.AccessPassword+"_enc"].(string); enc != "" {
			if err := upsertHost(ctx, si.Id, p); err != nil {
				hlog.CtxWarnf(ctx, "host backfill si=%d: %v", si.Id, err)
				return false
			}
			if _, err := globals.DB.Pool.Exec(ctx,
				`UPDATE service_instance_hosts SET password_enc = $2 WHERE service_instance_id = $1 AND password_enc = ''`, si.Id, enc); err != nil {
				hlog.CtxWarnf(ctx, "host backfill password si=%d: %v", si.Id, err)
			}
			return true
		}
	}
	if err := upsertHost(ctx, si.Id, p); err != nil {
		hlog.CtxWarnf(ctx, "host backfill si=%d: %v", si.Id, err)
		return false
	}
	return true
}
