// 汇率自动同步：从公开汇率源拉取「1 外币 = N CNY」并按现有口径插入 exchange_rates。
//
// 数据源 open.er-api.com（ExchangeRate-API 免费开放端点，无需密钥，约每日更新一次，
// CNY 基准，覆盖本页全部币种含 TWD；生产服务器已实测可达）。返回的是 1 CNY = x 外币，
// 入库前取倒数换算成本系统口径。
//
// 与手工录入同一张表同一规则：每次同步都插新行（source='auto'）而不是原地改——
// 订单锁的是下单当时的汇率，历史行必须留档；与最新一条完全相同时跳过，避免刷屏。
// 每日定时任务（internal/app/billing_events.go exchange_rate_sync）默认关闭，
// 由 config 表 exchange_rate.auto_daily 控制，页面上有开关。
package currencycfg

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	rateAPIBase = "https://open.er-api.com/v6/latest/" // + 本位币代码
	// AutoSyncConfigKey config 表里的每日自动同步开关（'1' 开 / 其它关）
	AutoSyncConfigKey = "exchange_rate.auto_daily"
)

var rateHTTP = &http.Client{Timeout: 15 * time.Second}

// SyncResult 一次同步的结果摘要。
type SyncResult struct {
	Updated []string `json:"updated"` // 插入了新汇率的币种
	Skipped []string `json:"skipped"` // 与最新一条相同，未重复插入
	Missing []string `json:"missing"` // 汇率源没有该币种
}

// SyncRates 拉取汇率并写库。operatorID 为 0 表示定时任务。
// 只同步 currencies 表里已存在的非本位币（不管启用与否：停用币种先把汇率备好，启用即可用）。
func SyncRates(ctx context.Context, operatorID int64) (*SyncResult, error) {
	base := currency.Base()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rateAPIBase+base, nil)
	if err != nil {
		return nil, err
	}
	resp, err := rateHTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求汇率源失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var payload struct {
		Result string             `json:"result"`
		Rates  map[string]float64 `json:"rates"`
	}
	if err := sonic.Unmarshal(body, &payload); err != nil || payload.Result != "success" || len(payload.Rates) == 0 {
		return nil, fmt.Errorf("汇率源响应异常: result=%q rates=%d", payload.Result, len(payload.Rates))
	}

	rows, err := globals.DB.Pool.Query(ctx, `SELECT code FROM currencies ORDER BY sort, code`)
	if err != nil {
		return nil, err
	}
	codes := []string{}
	for rows.Next() {
		var cur string
		if rows.Scan(&cur) == nil && !currency.IsBase(cur) {
			codes = append(codes, cur)
		}
	}
	rows.Close()

	out := &SyncResult{Updated: []string{}, Skipped: []string{}, Missing: []string{}}
	for _, cur := range codes {
		perCNY, ok := payload.Rates[cur]
		if !ok || perCNY <= 0 {
			out.Missing = append(out.Missing, cur)
			continue
		}
		// 源是 1 本位币 = perCNY 外币，本系统口径是 1 外币 = N 本位币
		rate := strconv.FormatFloat(1/perCNY, 'f', 8, 64)
		var latest string
		_ = globals.DB.Pool.QueryRow(ctx, `
			SELECT rate::text FROM exchange_rates
			WHERE code = $1 AND effective_at <= NOW()
			ORDER BY effective_at DESC, id DESC LIMIT 1`, cur).Scan(&latest)
		if latest != "" && sameRate(latest, rate) {
			out.Skipped = append(out.Skipped, cur)
			continue
		}
		if _, err := globals.DB.Pool.Exec(ctx, `
			INSERT INTO exchange_rates (code, rate, source, effective_at, remark, operator_id, created_at)
			VALUES ($1, $2::numeric, 'auto', NOW(), $3, $4, NOW())`,
			cur, rate, "exchangerate-api（"+base+" 基准取倒数）", operatorID); err != nil {
			return nil, fmt.Errorf("写入 %s 汇率失败: %w", cur, err)
		}
		out.Updated = append(out.Updated, cur)
	}
	if len(out.Updated) > 0 {
		currency.Invalidate()
	}
	return out, nil
}

// sameRate numeric(20,8) 存储会补零，字符串直接比会把 7.02 与 7.02000000 判成不同
func sameRate(a, b string) bool {
	fa, err1 := strconv.ParseFloat(a, 64)
	fb, err2 := strconv.ParseFloat(b, 64)
	if err1 != nil || err2 != nil {
		return a == b
	}
	diff := fa - fb
	return diff < 1e-9 && diff > -1e-9
}

// SyncNow POST /v1/admin/exchange-rates/sync 立即同步一次。
func SyncNow(ctx context.Context, c *app.RequestContext) {
	res, err := SyncRates(ctx, utils.CurrentAdminID(c))
	if err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 汇率同步失败: %v", err)
		utils.ErrorDetail(ctx, c, code.UpdateFailed, err.Error())
		return
	}
	utils.Ok(ctx, c, code.Success, res)
}

// AutoSyncGet GET /v1/admin/exchange-rates/auto-sync 查询每日自动同步开关。
func AutoSyncGet(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"enabled": AutoSyncEnabled(ctx)})
}

// AutoSyncSet PUT /v1/admin/exchange-rates/auto-sync body {"enabled":true}
func AutoSyncSet(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Enabled bool `json:"enabled"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	v := "0"
	if b.Enabled {
		v = "1"
	}
	// config.key 是主键，直接按键 upsert；行不进配置页分组（config_group 留空）
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, description, title, user_visible, type, sort_order)
		VALUES ($1, $2, '汇率每日自动同步开关（币种与汇率页维护）', '汇率自动同步', false, 'switch', 0)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, AutoSyncConfigKey, v); err != nil {
		hlog.CtxErrorf(ctx, "[CURRENCY] 保存自动同步开关失败: %v", err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"enabled": b.Enabled})
}

// AutoSyncEnabled 定时任务与查询接口共用的开关读取。
func AutoSyncEnabled(ctx context.Context) bool {
	if globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = $1`, AutoSyncConfigKey).Scan(&v); err != nil {
		return false
	}
	return v == "1"
}
