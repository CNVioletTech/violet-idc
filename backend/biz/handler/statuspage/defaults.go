package statuspage

// 默认监控组件 + 基础设施自动探测。
//
// 状态页组件原本完全靠管理员在「平台运维 → 服务状态」里手工添加；
// 新装的系统一个都没有，用户打开「服务状态」只看到"暂无监控组件"，
// 像是页面坏了。这里在组件表为空时种一组平台核心组件，其中
// 数据库 / 缓存 / 消息队列 三项由后台定时探测真实连通性，其余由运维维护。
//
// 只在表为空时种：管理员删过、改过的不动。

import (
	"context"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 组件状态：1 正常 2 性能下降 3 部分故障 4 重大故障（与前端 STATUS_TEXT 一致）
const (
	stOK    = 1
	stMajor = 4
)

type defaultComponent struct {
	Name, Desc string
	// ProbeKey 非空表示由系统自动探测；空表示运维手工维护
	ProbeKey string
}

var defaultComponents = []defaultComponent{
	{"控制台与官网", "用户控制台、管理后台与官网页面访问", ""},
	{"API 服务", "开放接口与控制台后端服务", "api"},
	{"数据库", "核心业务数据存储", "db"},
	{"缓存服务", "会话与热点数据缓存", "cache"},
	{"消息队列", "订单开通、出账等异步任务投递", "mq"},
	{"计费与订单", "下单、计价、出账与自动续费", ""},
	{"支付网关", "支付宝 / 微信支付回调与对账", ""},
	{"资源开通", "云资源自动交付与变配", ""},
}

// EnsureDefaults 组件表为空时写入默认组件。
func EnsureDefaults(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM status_components`).Scan(&n); err != nil || n > 0 {
		return
	}
	for i, c := range defaultComponents {
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO status_components (name, description, status, sort_order, visible, created_at, updated_at)
			VALUES ($1, $2, 1, $3, true, NOW(), NOW())`, c.Name, c.Desc, (i+1)*10); err != nil {
			hlog.CtxWarnf(ctx, "[STATUS] 写入默认组件 %s 失败: %v", c.Name, err)
		}
	}
	hlog.CtxInfof(ctx, "[STATUS] 已写入 %d 个默认监控组件", len(defaultComponents))
}

// StartProbe 每分钟探测一次基础设施，把结果写到对应组件。
// 只改自动探测的三项；并且只在状态真的变化时写库，避免每分钟一次无意义更新。
func StartProbe(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		probeOnce(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				probeOnce(ctx)
			}
		}
	}()
}

func probeOnce(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	results := map[string]int{}
	// 数据库：能跑到这里说明进程活着，Ping 失败就是故障
	if err := globals.DB.Pool.Ping(pctx); err != nil {
		results["db"] = stMajor
	} else {
		results["db"] = stOK
	}
	// API：与本进程同生死，数据库可用即视为正常
	results["api"] = results["db"]
	// 缓存：用一次 Exists 代替 Ping（接口没有 Ping）；内存缓存永远成功
	if globals.CacheClient != nil {
		if _, err := globals.CacheClient.Exists(pctx, "status:probe"); err != nil {
			results["cache"] = stMajor
		} else {
			results["cache"] = stOK
		}
	}
	// 消息队列：关闭（noop）时**不探测**——那是配置选择，不是故障。
	//
	// 只判 != nil 是不够的：MQ 关闭时 globals.MQClient 是 noop 实现（非 nil），
	// 它的 Publish 永远返回 nil，于是状态页把一个根本没启用的组件显示成"正常"。
	// mq.IsReal 才是"真的连着 NATS"。
	//
	// 探活主题 status.probe 必须被 SMART 流覆盖（见 pkg/mq/nats.go 的 streamSubjects）：
	// JetStream 对没有流覆盖的主题直接拒收，漏了它状态页会把健康的 NATS
	// 永远标成重大故障。
	if mq.IsReal(globals.MQClient) {
		if err := globals.MQClient.Publish(pctx, "status.probe", []byte("ping")); err != nil {
			hlog.CtxWarnf(pctx, "[STATUS] MQ 探活失败: %v", err)
			results["mq"] = stMajor
		} else {
			results["mq"] = stOK
		}
	}

	for _, c := range defaultComponents {
		st, ok := results[c.ProbeKey]
		if c.ProbeKey == "" || !ok {
			continue
		}
		// 只在变化时写，避免把 updated_at 刷成"每分钟都在变"
		_, err := globals.DB.Pool.Exec(pctx, `
			UPDATE status_components SET status = $1, updated_at = NOW()
			WHERE name = $2 AND status <> $1`, st, c.Name)
		if err != nil {
			hlog.CtxWarnf(pctx, "[STATUS] 更新组件 %s 状态失败: %v", c.Name, err)
		}
	}
}
