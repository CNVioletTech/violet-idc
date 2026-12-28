// Package health_service 客户健康分与流失预警。
//
// 目标：运营台一眼看出"谁要跑了、为什么、该做什么"。
// 特征全部来自既有数据，无需新增采集：
//   - 用量下降（instance_metrics，D1 采集）
//   - 付款逾期次数（invoices.status=2）
//   - 临期未续 / 关闭自动续费（service_instances）
//   - 工单堆积与差评（tickets，不含平台内部单）
//   - 余额过低（asset_accounts）
//   - 暂停/终止历史（service_instances.suspended_at/terminated_at）
//   - 长期未登录（users.last_login_at，经 tenants.user_id 关联租户属主）
package health_service

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 风险等级
const (
	RiskHealthy = 1 // 健康
	RiskWatch   = 2 // 观察
	RiskHigh    = 3 // 高风险
)

// factor 一条扣分归因。
type factor struct {
	Factor string `json:"factor"`
	Label  string `json:"label"`
	Delta  int    `json:"delta"` // 负数为扣分
}

// tenantSignals 一个租户的原始信号。
type tenantSignals struct {
	tenantID       int64
	name           string
	activeInst     int
	suspendedInst  int
	terminatedInst int
	autoRenewOff   int
	expiringSoon   int // 7 天内到期且未开自动续费
	overdueCount   int
	openTickets    int
	badRatings     int
	balance        float64
	lastLoginDays  float64 // 距上次登录天数；-1 表示从无登录记录
	cpuTrend       float64 // 近 7 天均值 - 前 7 天均值（负值表示用量下滑）
	hasMetrics     bool
}

// collectSignals 一次性把全部租户的信号捞出来（避免逐租户 N+1 查询）。
func collectSignals(ctx context.Context) []tenantSignals {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT t.id, t.name,
			COALESCE(si.active, 0), COALESCE(si.suspended, 0), COALESCE(si.terminated, 0),
			COALESCE(si.auto_renew_off, 0), COALESCE(si.expiring_soon, 0),
			COALESCE(inv.overdue_cnt, 0),
			COALESCE(tk.open_cnt, 0), COALESCE(tk.bad_cnt, 0),
			COALESCE(aa.balance, 0)::float8,
			COALESCE(EXTRACT(EPOCH FROM (now() - lu.last_login_at)) / 86400.0, -1)::float8,
			COALESCE(m.recent_cpu, 0)::float8 - COALESCE(m.prev_cpu, 0)::float8,
			(m.recent_cpu IS NOT NULL)
		FROM tenants t
		LEFT JOIN (
			SELECT tenant_id,
				COUNT(*) FILTER (WHERE status = 1) AS active,
				COUNT(*) FILTER (WHERE status = 2) AS suspended,
				COUNT(*) FILTER (WHERE status = 4) AS terminated,
				COUNT(*) FILTER (WHERE status = 1 AND auto_renew = false) AS auto_renew_off,
				COUNT(*) FILTER (WHERE status = 1 AND auto_renew = false
					AND expires_at IS NOT NULL AND expires_at < now() + interval '7 days') AS expiring_soon
			FROM service_instances WHERE deleted_at IS NULL GROUP BY tenant_id
		) si ON si.tenant_id = t.id
		LEFT JOIN (
			SELECT tenant_id, COUNT(*) AS overdue_cnt FROM invoices
			WHERE status = 2 AND created_at > now() - interval '180 days' GROUP BY tenant_id
		) inv ON inv.tenant_id = t.id
		LEFT JOIN (
			SELECT tenant_id,
				COUNT(*) FILTER (WHERE status IN (1,2,3)) AS open_cnt,
				COUNT(*) FILTER (WHERE rating BETWEEN 1 AND 2) AS bad_cnt
			-- 平台自己建的回访单不算客户的未结工单
			FROM tickets WHERE deleted_at IS NULL AND created_at > now() - interval '90 days' AND `+repo.CustomerTicketSQL("related_type")+`
			GROUP BY tenant_id
		) tk ON tk.tenant_id = t.id
		LEFT JOIN (
			SELECT tenant_id, SUM(balance) AS balance FROM asset_accounts
			WHERE status = 1 GROUP BY tenant_id
		) aa ON aa.tenant_id = t.id
		-- 最近登录取自租户属主用户（login_records 的 admin_id 外键指向 admins，
		-- 客户登录不会落在那张表里，按 tenant_id 聚合它永远是 NULL）
		LEFT JOIN users lu ON lu.id = t.user_id
		LEFT JOIN (
			SELECT tenant_id,
				AVG(cpu_usage) FILTER (WHERE collected_at > now() - interval '7 days') AS recent_cpu,
				AVG(cpu_usage) FILTER (WHERE collected_at BETWEEN now() - interval '14 days' AND now() - interval '7 days') AS prev_cpu
			FROM instance_metrics GROUP BY tenant_id
		) m ON m.tenant_id = t.id
		WHERE t.deleted_at IS NULL`)
	if err != nil {
		hlog.CtxErrorf(ctx, "health: collect signals failed: %v", err)
		return nil
	}
	defer rows.Close()

	var out []tenantSignals
	for rows.Next() {
		var s tenantSignals
		if rows.Scan(&s.tenantID, &s.name, &s.activeInst, &s.suspendedInst, &s.terminatedInst,
			&s.autoRenewOff, &s.expiringSoon, &s.overdueCount, &s.openTickets, &s.badRatings,
			&s.balance, &s.lastLoginDays, &s.cpuTrend, &s.hasMetrics) == nil {
			out = append(out, s)
		}
	}
	return out
}

// score 由信号算分与归因。满分 100，逐项扣分。
func score(s tenantSignals) (int, []factor, string) {
	sc := 100
	var fs []factor
	add := func(key, label string, delta int) {
		sc += delta
		fs = append(fs, factor{Factor: key, Label: label, Delta: delta})
	}

	// 已无活跃实例：最强流失信号
	if s.activeInst == 0 {
		if s.terminatedInst > 0 || s.suspendedInst > 0 {
			add("no_active", "已无运行中实例（曾有资源）", -40)
		} else {
			add("never_active", "从未开通任何实例", -20)
		}
	}
	if s.suspendedInst > 0 {
		add("suspended", fmt.Sprintf("%d 台实例因欠费暂停", s.suspendedInst), -15)
	}
	if s.overdueCount > 0 {
		d := -8 * s.overdueCount
		if d < -24 {
			d = -24
		}
		add("overdue", fmt.Sprintf("近半年逾期 %d 次", s.overdueCount), d)
	}
	if s.expiringSoon > 0 {
		add("expiring", fmt.Sprintf("%d 台将在 7 天内到期且未开自动续费", s.expiringSoon), -15)
	} else if s.autoRenewOff > 0 && s.activeInst > 0 {
		add("auto_renew_off", fmt.Sprintf("%d 台关闭了自动续费", s.autoRenewOff), -6)
	}
	// 用量下滑（需有指标数据才判断）
	if s.hasMetrics && s.cpuTrend < -10 {
		add("usage_drop", fmt.Sprintf("近 7 天 CPU 使用较前一周下降 %.0f 个百分点", -s.cpuTrend), -12)
	}
	if s.badRatings > 0 {
		add("bad_rating", fmt.Sprintf("%d 条工单差评", s.badRatings), -10)
	}
	if s.openTickets >= 3 {
		add("tickets", fmt.Sprintf("%d 个工单未关闭", s.openTickets), -6)
	}
	if s.activeInst > 0 && s.balance < 10 {
		add("low_balance", "账户余额不足 10 元", -8)
	}
	if s.lastLoginDays > 30 {
		add("inactive", fmt.Sprintf("已 %.0f 天未登录", s.lastLoginDays), -10)
	}

	if sc < 0 {
		sc = 0
	}

	// 建议动作：按最重的扣分项给
	suggestion := "状态良好，无需干预"
	if len(fs) > 0 {
		worst := fs[0]
		for _, f := range fs {
			if f.Delta < worst.Delta {
				worst = f
			}
		}
		switch worst.Factor {
		case "no_active", "never_active":
			suggestion = "客户已无在用资源，建议电话回访了解原因并发放回归优惠券"
		case "suspended", "overdue":
			suggestion = "存在欠费，建议主动联系催收并协助恢复服务"
		case "expiring":
			suggestion = "临期未续，建议提前触达并提供续费优惠"
		case "usage_drop":
			suggestion = "用量明显下滑，建议回访了解业务变化，必要时给出降配方案留住客户"
		case "bad_rating", "tickets":
			suggestion = "服务体验不佳，建议由资深客服跟进未结工单"
		case "low_balance":
			suggestion = "余额不足，建议提醒充值以免影响自动续费"
		case "inactive":
			suggestion = "长期未登录，建议发送激活关怀或体验优惠"
		}
	}
	return sc, fs, suggestion
}

func riskOf(sc int) int {
	switch {
	case sc < 60:
		return RiskHigh
	case sc < 80:
		return RiskWatch
	default:
		return RiskHealthy
	}
}

// Compute 计算全部租户健康分并写入当日快照。返回高风险租户数。
func Compute(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	today := time.Now().Format("2006-01-02")
	highRisk := 0

	for _, s := range collectSignals(ctx) {
		sc, fs, suggestion := score(s)
		risk := riskOf(sc)
		factorsJSON, _ := sonic.MarshalString(fs)

		// 每租户每天一条：同日重跑覆盖
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO tenant_health_scores (tenant_id, score, risk_level, factors, suggestion, computed_on)
			VALUES ($1, $2, $3, $4::jsonb, $5, $6)
			ON CONFLICT (tenant_id, computed_on) DO UPDATE
			SET score = EXCLUDED.score, risk_level = EXCLUDED.risk_level,
			    factors = EXCLUDED.factors, suggestion = EXCLUDED.suggestion`,
			s.tenantID, sc, risk, factorsJSON, suggestion, today); err != nil {
			hlog.CtxWarnf(ctx, "health: save score tenant=%d failed: %v", s.tenantID, err)
			continue
		}
		if risk == RiskHigh {
			highRisk++
		}
	}
	if highRisk > 0 {
		hlog.CtxInfof(ctx, "health: %d tenants at high churn risk", highRisk)
	}
	return highRisk
}

// NotifyHighRisk 把高风险客户汇总提醒给运营（发给平台自身联系人，非客户）。
// 这是"内部预警"，避免给客户发"你要流失了"这种反效果的消息。
func NotifyHighRisk(ctx context.Context, adminEmail string) {
	if adminEmail == "" {
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT h.tenant_id, COALESCE(t.name,''), h.score, h.suggestion
		FROM tenant_health_scores h
		LEFT JOIN tenants t ON t.id = h.tenant_id
		WHERE h.computed_on = $1 AND h.risk_level = 3
		ORDER BY h.score LIMIT 20`, time.Now().Format("2006-01-02"))
	if err != nil {
		return
	}
	defer rows.Close()
	body := "以下客户处于高流失风险，建议尽快跟进：\n\n"
	n := 0
	for rows.Next() {
		var tid int64
		var name, sug string
		var sc int
		if rows.Scan(&tid, &name, &sc, &sug) == nil {
			body += fmt.Sprintf("· %s（#%d）健康分 %d —— %s\n", name, tid, sc, sug)
			n++
		}
	}
	if n == 0 {
		return
	}
	notify_service.Dispatch(ctx, &notify_service.Notice{
		Event:     "health.high_risk",
		Subject:   fmt.Sprintf("客户流失预警：%d 个高风险客户待跟进", n),
		Content:   body,
		Vars:      map[string]string{"count": fmt.Sprint(n), "detail": body},
		ToEmail:   adminEmail,
		SkipNoRcp: true,
	})
}
