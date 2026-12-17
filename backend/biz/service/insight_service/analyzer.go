// Package insight_service 资源利用率洞察（商业版）：在 metrics_service 采集的利用率上分析趋势、生成优化建议。
//
// 这是本系统的差异化能力：上游（如魔方云）本来就在返回每台实例的
// CPU/内存/带宽/流量利用率，接住这份数据后，
// 对客户可给出"降配省钱/升配避免瓶颈/流量将超"的建议，
// 对平台则沉淀"闲置资源清单 + 可升配增收线索"。
package insight_service

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/shopspring/decimal"
)

// 建议类型
const (
	AdviceDownsize = "downsize" // 长期低负载 → 降配省钱
	AdviceUpsize   = "upsize"   // 长期高负载 → 升配避免瓶颈（平台增收线索）
	AdviceTraffic  = "traffic"  // 流量将超 → 预警/加包
	AdviceIdle     = "idle"     // 疑似闲置未使用
)

// 建议状态
const (
	adviceOpen     = 1
	adviceAdopted  = 2
	adviceIgnored  = 3
	adviceObsolete = 4
)

// thresholds 分析阈值，走 config 表可调（键名 insight.*），未配置用默认值。
type thresholds struct {
	DownCPU, DownMem float64 // 低负载判定
	DownDays         int
	UpCPU, UpMem     float64 // 高负载判定
	UpDays           int
	TrafficPercent   float64 // 流量预警
	IdleCPU          float64 // 闲置判定
	IdleDays         int
}

func loadThresholds(ctx context.Context) thresholds {
	t := thresholds{
		DownCPU: 10, DownMem: 20, DownDays: 7,
		UpCPU: 80, UpMem: 85, UpDays: 3,
		TrafficPercent: 85,
		IdleCPU:        2, IdleDays: 14,
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return t
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT key, value FROM config WHERE key LIKE 'insight.%'`)
	if err != nil {
		return t
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) != nil {
			continue
		}
		f, ferr := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if ferr != nil {
			continue
		}
		switch k {
		case "insight.down_cpu":
			t.DownCPU = f
		case "insight.down_mem":
			t.DownMem = f
		case "insight.down_days":
			t.DownDays = int(f)
		case "insight.up_cpu":
			t.UpCPU = f
		case "insight.up_mem":
			t.UpMem = f
		case "insight.up_days":
			t.UpDays = int(f)
		case "insight.traffic_percent":
			t.TrafficPercent = f
		case "insight.idle_cpu":
			t.IdleCPU = f
		case "insight.idle_days":
			t.IdleDays = int(f)
		}
	}
	return t
}

// instanceStat 一台实例在观察窗口内的利用率统计。
type instanceStat struct {
	siID, tenantID int64
	name           string
	price          string
	avgCPU, maxCPU float64
	avgMem         float64
	maxTraffic     float64
	samples        int
	days           float64
}

// statsWithin 取窗口内每台实例的利用率统计（明细与日聚合都算）。
func statsWithin(ctx context.Context, days int) []instanceStat {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT m.service_instance_id, MIN(m.tenant_id), MIN(si.name),
		       MIN(si.current_price::text),
		       AVG(m.cpu_usage)::float8, MAX(m.cpu_usage)::float8,
		       AVG(m.mem_usage)::float8, MAX(m.traffic_percent)::float8,
		       COUNT(*),
		       EXTRACT(EPOCH FROM (MAX(m.collected_at) - MIN(m.collected_at))) / 86400.0
		FROM instance_metrics m
		JOIN service_instances si ON si.id = m.service_instance_id
		WHERE m.collected_at >= now() - ($1 || ' days')::interval
		  AND si.deleted_at IS NULL AND si.status = 1
		GROUP BY m.service_instance_id`, strconv.Itoa(days))
	if err != nil {
		hlog.CtxErrorf(ctx, "insight: stats query failed: %v", err)
		return nil
	}
	defer rows.Close()
	var out []instanceStat
	for rows.Next() {
		var s instanceStat
		if rows.Scan(&s.siID, &s.tenantID, &s.name, &s.price,
			&s.avgCPU, &s.maxCPU, &s.avgMem, &s.maxTraffic, &s.samples, &s.days) == nil {
			out = append(out, s)
		}
	}
	return out
}

// Analyze 生成/更新优化建议。返回新增建议数。
func Analyze(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	t := loadThresholds(ctx)
	created := 0

	// —— 降配 / 闲置：看长窗口 ——
	longWindow := t.DownDays
	if t.IdleDays > longWindow {
		longWindow = t.IdleDays
	}
	for _, s := range statsWithin(ctx, longWindow) {
		// 观察时长不足则不下结论，避免刚开通就被判"闲置"
		if s.samples < 3 {
			continue
		}
		switch {
		case s.days >= float64(t.IdleDays)*0.8 && s.maxCPU < t.IdleCPU:
			saving := monthlySaving(s.price, decimal.NewFromFloat(1)) // 闲置建议全额可省
			if upsert(ctx, s, AdviceIdle, 3,
				fmt.Sprintf("实例「%s」疑似闲置", s.name),
				fmt.Sprintf("过去 %d 天 CPU 峰值仅 %.1f%%，几乎无业务负载。若确已不再使用，可退订以停止计费；如仍需保留，可考虑降配。",
					t.IdleDays, s.maxCPU),
				s, saving, decimal.Zero) {
				created++
			}
		case s.days >= float64(t.DownDays)*0.8 && s.avgCPU < t.DownCPU && s.avgMem < t.DownMem:
			saving := monthlySaving(s.price, decimal.NewFromFloat(0.3)) // 降一档约省 30%
			if upsert(ctx, s, AdviceDownsize, 2,
				fmt.Sprintf("实例「%s」可降配省钱", s.name),
				fmt.Sprintf("过去 %d 天 CPU 平均 %.1f%%、内存平均 %.1f%%，资源明显富余。降低一档规格预计每月可省约 %s 元。",
					t.DownDays, s.avgCPU, s.avgMem, money.Format(saving)),
				s, saving, decimal.Zero) {
				created++
			}
		}
	}

	// —— 升配 / 流量：看短窗口 ——
	for _, s := range statsWithin(ctx, t.UpDays) {
		if s.samples < 2 {
			continue
		}
		if s.avgCPU > t.UpCPU || s.avgMem > t.UpMem {
			revenue := monthlySaving(s.price, decimal.NewFromFloat(0.5)) // 升一档约增收 50%
			if upsert(ctx, s, AdviceUpsize, 3,
				fmt.Sprintf("实例「%s」负载偏高，建议升配", s.name),
				fmt.Sprintf("过去 %d 天 CPU 平均 %.1f%%、内存平均 %.1f%%，已接近瓶颈，可能影响业务响应。建议升级规格。",
					t.UpDays, s.avgCPU, s.avgMem),
				s, decimal.Zero, revenue) {
				created++
			}
		}
		if s.maxTraffic > t.TrafficPercent {
			if upsert(ctx, s, AdviceTraffic, 3,
				fmt.Sprintf("实例「%s」流量即将用尽", s.name),
				fmt.Sprintf("本周期流量已使用 %.1f%%，超出后可能限速或产生额外费用。建议加购流量包或升级带宽。", s.maxTraffic),
				s, decimal.Zero, decimal.Zero) {
				created++
			}
		}
	}

	// 指标已回归正常的旧建议置为失效，避免面板堆积过期项
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE optimization_advices SET status = 4, updated_at = NOW()
		WHERE status = 1 AND updated_at < now() - interval '7 days'`); err != nil {
		hlog.CtxWarnf(ctx, "insight: expire stale advices failed: %v", err)
	}

	if created > 0 {
		hlog.CtxInfof(ctx, "insight: created %d advices", created)
	}
	return created
}

// monthlySaving 按当前月价与比例估算金额。
func monthlySaving(price string, ratio decimal.Decimal) decimal.Decimal {
	p := money.Parse(price)
	if p.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	return p.Mul(ratio).Round(2)
}

// upsert 同一实例同一类型只保留一条"待处理"建议：已存在则更新内容，
// 否则新建。返回是否为新建（用于计数与通知）。
func upsert(ctx context.Context, s instanceStat, adviceType string, severity int,
	title, detail string, stat instanceStat, saving, revenue decimal.Decimal) bool {

	evidence, _ := sonic.MarshalString(map[string]any{
		"avg_cpu": stat.avgCPU, "max_cpu": stat.maxCPU,
		"avg_mem": stat.avgMem, "max_traffic_percent": stat.maxTraffic,
		"samples": stat.samples, "window_days": stat.days,
	})

	var existingID int64
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id FROM optimization_advices
		WHERE service_instance_id = $1 AND type = $2 AND status = 1`, s.siID, adviceType).Scan(&existingID)
	if err == nil && existingID > 0 {
		_, _ = globals.DB.Pool.Exec(ctx, `
			UPDATE optimization_advices
			SET title=$2, detail=$3, evidence=$4::jsonb, severity=$5,
			    estimated_saving=$6, estimated_revenue=$7, updated_at=NOW()
			WHERE id=$1`,
			existingID, title, detail, evidence, severity, saving.String(), revenue.String())
		return false
	}

	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO optimization_advices
			(tenant_id, service_instance_id, type, severity, title, detail, evidence,
			 estimated_saving, estimated_revenue, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,1)`,
		s.tenantID, s.siID, adviceType, severity, title, detail, evidence,
		saving.String(), revenue.String()); err != nil {
		hlog.CtxWarnf(ctx, "insight: insert advice si=%d type=%s failed: %v", s.siID, adviceType, err)
		return false
	}

	// 高级别建议主动通知客户（走 D0 打通的通知管道）
	if severity >= 3 {
		notify_service.Dispatch(ctx, &notify_service.Notice{
			TenantID:  s.tenantID,
			Event:     "insight." + adviceType,
			Subject:   title,
			Content:   detail,
			Vars:      map[string]string{"title": title, "detail": detail},
			SkipNoRcp: true,
		})
	}
	return true
}
