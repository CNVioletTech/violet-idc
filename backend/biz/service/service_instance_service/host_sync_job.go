package service_instance_service

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AutoSyncHosts 定时把「有远端资源、但主机信息已经陈旧」的实例刷一遍。
//
// 为什么需要：主机行只在开通完成和管理员手动点「同步」时写过一次。之后上游那边
// 换了 IP、被上游管理员关机、配置项被改（转售场景尤其常见）——本地一直显示的是
// 开通那一刻的快照，用户在控制台看到的是过期数据。
//
// 三条自我约束，避免把上游打挂：
//   - 只挑运行中/已暂停且确实绑了渠道的实例；
//   - 只挑 staleAfter 之前同步过的（默认 30 分钟），刚同步过的跳过；
//   - 每轮最多 batchLimit 台（默认 50），按最久没试过的排前面，轮着来。
//
// 单台失败只记日志，并把主机行的 updated_at 记成现在、排到队尾（last_synced_at 不动，后台照样看得出多久没同步上）。
// 以前只按 last_synced_at 排，一直失败的永远排在最前面，有 batchLimit 台以上时其余机器再也轮不到——上游到期日、
// IP 都停在很久以前（#124）。
func AutoSyncHosts(ctx context.Context, staleAfter time.Duration, batchLimit int) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if staleAfter <= 0 {
		staleAfter = 30 * time.Minute
	}
	if batchLimit <= 0 {
		batchLimit = 50
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT si.id
		  FROM service_instances si
		  JOIN service_instance_hosts h ON h.service_instance_id = si.id
		 WHERE si.deleted_at IS NULL
		   AND si.status IN ($1, $2)
		   AND h.provisioner <> '' AND h.provisioner <> 'manual'
		   AND h.external_id <> ''
		   AND h.provision_status = $3
		   AND (h.last_synced_at IS NULL OR h.last_synced_at < NOW() - $4::interval)
		 ORDER BY GREATEST(h.last_synced_at, h.updated_at), h.service_instance_id
		 LIMIT $5`,
		repo.ServiceInstanceStatusActive, repo.ServiceInstanceStatusSuspended,
		entity.ProvisionStatusActive, staleAfter.String(), batchLimit)
	if err != nil {
		hlog.CtxWarnf(ctx, "auto sync hosts: query: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if len(ids) == 0 {
		return
	}
	siRepo := repo.NewServiceInstanceRepo()
	ok, failed := 0, 0
	for _, id := range ids {
		si := siRepo.FindByID(ctx, id)
		if si == nil {
			continue
		}
		if err := SyncHost(ctx, si); err != nil {
			failed++
			hlog.CtxWarnf(ctx, "auto sync hosts: instance %d: %v", id, err)
			if _, e := globals.DB.Pool.Exec(ctx, `UPDATE service_instance_hosts SET updated_at = NOW() WHERE service_instance_id = $1`, id); e != nil {
				hlog.CtxWarnf(ctx, "auto sync hosts: instance %d: 记这次试过了失败: %v", id, e)
			}
			continue
		}
		ok++
	}
	hlog.CtxInfof(ctx, "auto sync hosts: %d 台已刷新，%d 台失败（阈值 %s）", ok, failed, staleAfter)
}

// SyncHostIfStale 按需刷新：详情页打开时调，超过 staleAfter 没同步就现拉一次。
//
// 同步返回后调用方读到的就是新数据（用户点进详情立刻看到当前 IP/电源/规格），
// 失败时静默——页面照常显示上一次的快照，不因为上游抽风打不开详情。
func SyncHostIfStale(ctx context.Context, si *entity.ServiceInstance, staleAfter time.Duration) {
	if si == nil || si.Status == repo.ServiceInstanceStatusTerminated {
		return
	}
	if staleAfter <= 0 {
		staleAfter = 2 * time.Minute
	}
	var last *time.Time
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT last_synced_at FROM service_instance_hosts WHERE service_instance_id = $1`, si.Id).Scan(&last); err != nil {
		return // 没有主机行：还没开通，没什么可同步的
	}
	if last != nil && time.Since(*last) < staleAfter {
		return
	}
	// 上游卡住时不能把详情页一起拖死
	c, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := SyncHost(c, si); err != nil {
		hlog.CtxWarnf(ctx, "sync host on demand: instance %d: %v", si.Id, err)
	}
}
