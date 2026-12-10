package service_instance_service

// 上游到期（2.6.0.0 #10）：转售上游（魔方 V10、老魔方财务、Smart 对接 Smart）那台机器的到期时间。
//
// 凡是读到上游到期日的地方都记一笔（service_instance_upstream_expiry，1:1 实例，整行覆盖 + 读取时间）：
//   - 续费同步前先读上游到期（RenewerUntil 的结果，noteRenewOutcome）；
//   - 「拉取信息」、打开详情自动刷新、定时主机同步（SyncHost：Describe 或退回 QueryStatus）；
//   - 开通回来带的（Provision 结果、开通后补的 Describe、开通进度查询）；
//   - 查远端状态带的（RemoteStatusOf）。
//
// 后台实例列表 / 详情显示「上游到期」和「读取于 …」，本地到期比上游晚的标红（客户以为没到期，上游可能先停机），
// 列表能筛出这些实例（upstream_first）。只在管理端出口填，客户端、开放接口不带。

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// upstreamFirstSQL 「上游先到期」的口径（列表筛选和字段 upstream_first 共用这一句；u = service_instance_upstream_expiry，
// si = service_instances）：读到过上游到期时间、实例没终止、本地到期比上游晚 1 分钟以上。
// 留 1 分钟只为盖住秒级取整（上游给的是 Unix 秒 / 到秒的字符串，本地带微秒），不是放宽。
const upstreamFirstSQL = `(u.expires_at IS NOT NULL AND NOT u.no_expiry AND si.status <> 4 ` +
	`AND si.expires_at IS NOT NULL AND si.expires_at > u.expires_at + interval '60 seconds')`

// RecordUpstreamExpiry 记下这次读到的上游到期时间（exp 为 nil 不动：没读到不等于不限期，保留上一次的）。
// 失败只打日志：它只是给后台看的，不能让续费同步、拉取信息因为它失败。
func RecordUpstreamExpiry(ctx context.Context, siID int64, exp *plugin.UpstreamExpiry, source string) {
	if siID <= 0 || exp == nil || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var at *time.Time
	noExpiry := exp.NoExpiry || exp.At.IsZero()
	if !noExpiry {
		t := exp.At
		at = &t
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO service_instance_upstream_expiry (service_instance_id, expires_at, no_expiry, source, read_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (service_instance_id) DO UPDATE
		   SET expires_at = EXCLUDED.expires_at, no_expiry = EXCLUDED.no_expiry, source = EXCLUDED.source,
		       read_at = NOW(), updated_at = NOW()`, siID, at, noExpiry, source); err != nil {
		hlog.CtxWarnf(ctx, "upstream expiry: 记实例 %d 的上游到期失败: %v", siID, err)
	}
}

// recordRenewOutcomeExpiry 续费同步的结果里带的上游到期：上游不按到期管、或续之后（不用续时就是读到的那个）的到期时间。
func recordRenewOutcomeExpiry(ctx context.Context, siID int64, out *plugin.RenewOutcome) {
	if out == nil {
		return
	}
	switch {
	case out.NoExpiry:
		RecordUpstreamExpiry(ctx, siID, &plugin.UpstreamExpiry{NoExpiry: true}, entity.UpstreamExpiryFromRenewSync)
	case !out.UpstreamAfter.IsZero():
		RecordUpstreamExpiry(ctx, siID, &plugin.UpstreamExpiry{At: out.UpstreamAfter}, entity.UpstreamExpiryFromRenewSync)
	case !out.UpstreamBefore.IsZero():
		RecordUpstreamExpiry(ctx, siID, &plugin.UpstreamExpiry{At: out.UpstreamBefore}, entity.UpstreamExpiryFromRenewSync)
	}
}

// upstreamExpiryView 一台实例记下的上游到期（给管理端出口用）。
type upstreamExpiryView struct {
	At       *time.Time
	NoExpiry bool
	Source   string
	ReadAt   time.Time
	First    bool
}

// loadUpstreamExpiry 整页一次查询取上游到期，顺带按 upstreamFirstSQL 算好「上游先到期」。
func loadUpstreamExpiry(ctx context.Context, ids []int64) map[int64]upstreamExpiryView {
	out := map[int64]upstreamExpiryView{}
	if len(ids) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT u.service_instance_id, u.expires_at, u.no_expiry, u.source, u.read_at, COALESCE(`+upstreamFirstSQL+`, false)
		  FROM service_instance_upstream_expiry u
		  JOIN service_instances si ON si.id = u.service_instance_id
		 WHERE u.service_instance_id = ANY($1)`, ids)
	if err != nil {
		hlog.CtxWarnf(ctx, "upstream expiry: 读上游到期失败: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var v upstreamExpiryView
		if err := rows.Scan(&id, &v.At, &v.NoExpiry, &v.Source, &v.ReadAt, &v.First); err != nil {
			hlog.CtxWarnf(ctx, "upstream expiry: 扫描失败: %v", err)
			continue
		}
		out[id] = v
	}
	return out
}

// enrichInstanceUpstream 管理端实例列表 / 详情补上游到期的 5 个字段（没有上游、没读到过的保持空串 / false）。
func enrichInstanceUpstream(ctx context.Context, infos []*service_instance.ServiceInstanceInfo) {
	ids := make([]int64, 0, len(infos))
	for _, i := range infos {
		if i != nil && i.Id > 0 {
			ids = append(ids, i.Id)
		}
	}
	views := loadUpstreamExpiry(ctx, ids)
	for _, i := range infos {
		if i == nil {
			continue
		}
		v, ok := views[i.Id]
		if !ok {
			continue
		}
		if v.At != nil && !v.NoExpiry {
			i.UpstreamExpireAt = formatTime(*v.At)
		}
		i.UpstreamExpireReadAt = formatTime(v.ReadAt)
		i.UpstreamExpireSource = v.Source
		i.UpstreamNoExpiry = v.NoExpiry
		i.UpstreamFirst = v.First
	}
}
