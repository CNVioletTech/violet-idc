// Package currency 币种与汇率。
//
// 记账本位币恒为 CNY（Base）。外币只出现在两个地方：标价与收款。
// 任何一笔钱进入 asset_accounts / transaction_records / 出账引擎之前，
// 都必须已经用 ToBase 折算成 CNY——本包是那道折算口，别在业务代码里
// 自己乘汇率，否则四舍五入口径会各处不一致。
//
// 汇率一律表示为「1 单位外币 = N CNY」。CNY 自身汇率恒为 1，不入库。
package currency

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// 记账本位币。出厂是 CNY，后台可以换（config 表 currency.base，启动时由
// currencycfg.LoadBaseFromConfig 灌进来）。所有落库金额、余额、出账都按它计；
// 汇率表达为「1 单位外币 = N 本位币」。换本位币时余额按给定汇率折算，
// 历史订单/账单的数字不动（见 currencycfg.SetBaseCurrency）。
var (
	baseMu   sync.RWMutex
	baseCode = "CNY"
)

// Base 当前记账本位币代码。
func Base() string {
	baseMu.RLock()
	defer baseMu.RUnlock()
	return baseCode
}

// SetBaseCode 切换进程内的本位币（只改内存与缓存，落库由调用方负责）。
func SetBaseCode(code string) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if c == "" {
		return
	}
	baseMu.Lock()
	baseCode = c
	baseMu.Unlock()
	Invalidate()
}

// ErrNoRate 该币种没有可用汇率（没录过，或全部生效时间都在未来）。
var ErrNoRate = errors.New("currency: 缺少可用汇率")

// ErrUnknownCurrency 币种不在字典里或已停用。
var ErrUnknownCurrency = errors.New("currency: 币种未启用")

// Info 币种字典项。
type Info struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	Decimals int16  `json:"decimals"`
	Enabled  bool   `json:"enabled"`
	Sort     int32  `json:"sort"`
}

// Normalize 规整币种代码：去空白、转大写、空值回落本位币。
func Normalize(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	if c == "" {
		return Base()
	}
	return c
}

// IsBase 是否本位币。
func IsBase(code string) bool { return Normalize(code) == Base() }

// ---------- 缓存 ----------

// 汇率与币种字典都是低频变更、高频读取，缓存 60 秒。
// 录入汇率后调 Invalidate 立刻生效，不用等过期。
const cacheTTL = time.Minute

type cacheEntry struct {
	rates    map[string]decimal.Decimal
	infos    map[string]Info
	expireAt time.Time
}

var (
	cacheMu sync.RWMutex
	cached  *cacheEntry
)

// Invalidate 清空缓存，汇率/币种发生变更后调用。
func Invalidate() {
	cacheMu.Lock()
	cached = nil
	cacheMu.Unlock()
}

func load(ctx context.Context, db postgres.Querier) (*cacheEntry, error) {
	cacheMu.RLock()
	c := cached
	cacheMu.RUnlock()
	if c != nil && time.Now().Before(c.expireAt) {
		return c, nil
	}
	if pool, ok := db.(*pgxpool.Pool); db == nil || ok && pool == nil {
		return nil, ErrNoRate
	}

	entry := &cacheEntry{
		rates:    map[string]decimal.Decimal{Base(): decimal.NewFromInt(1)},
		infos:    map[string]Info{},
		expireAt: time.Now().Add(cacheTTL),
	}

	rows, err := db.Query(ctx,
		`SELECT code, name, symbol, decimals, enabled, sort FROM currencies ORDER BY sort, code`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i Info
		if err := rows.Scan(&i.Code, &i.Name, &i.Symbol, &i.Decimals, &i.Enabled, &i.Sort); err != nil {
			rows.Close()
			return nil, err
		}
		entry.infos[Normalize(i.Code)] = i
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 每个币种取 effective_at <= now 里最新的一行；未来生效的行不参与。
	rateRows, err := db.Query(ctx, `
		SELECT DISTINCT ON (code) code, rate
		FROM exchange_rates
		WHERE effective_at <= NOW()
		ORDER BY code, effective_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	for rateRows.Next() {
		var code, rate string
		if err := rateRows.Scan(&code, &rate); err != nil {
			rateRows.Close()
			return nil, err
		}
		code = Normalize(code)
		if code == Base() {
			continue // 本位币汇率恒为 1，库里录了也不认
		}
		if d := money.Parse(rate); d.IsPositive() {
			entry.rates[code] = d
		}
	}
	rateRows.Close()
	if err := rateRows.Err(); err != nil {
		return nil, err
	}

	cacheMu.Lock()
	cached = entry
	cacheMu.Unlock()
	return entry, nil
}

// ---------- 查询 ----------

// List 返回币种字典（含未启用项，管理端用）。
func List(ctx context.Context, db postgres.Querier) []Info {
	e, err := load(ctx, db)
	if err != nil {
		return nil
	}
	out := make([]Info, 0, len(e.infos))
	for _, i := range e.infos {
		out = append(out, i)
	}
	return out
}

// Rate 返回 1 单位 code = 多少 CNY。本位币恒为 1。
func Rate(ctx context.Context, db postgres.Querier, code string) (decimal.Decimal, error) {
	code = Normalize(code)
	if code == Base() {
		return decimal.NewFromInt(1), nil
	}
	e, err := load(ctx, db)
	if err != nil {
		return decimal.Zero, err
	}
	if info, ok := e.infos[code]; !ok || !info.Enabled {
		return decimal.Zero, ErrUnknownCurrency
	}
	r, ok := e.rates[code]
	if !ok || !r.IsPositive() {
		return decimal.Zero, ErrNoRate
	}
	return r, nil
}

// rateAny 跟 Rate 一样查汇率，但不管币种有没有「启用」。
//
// 「启用」是给客户看的：控制客户结算时能选哪些币。支付网关只认某个币种
// （支付宝只收人民币）是网关自己的事——本位币换成美元后运营把 CNY 停掉很自然
// （"我们是美元站"），但支付宝照样得把美元换成人民币去收，不能因此充不了值。
func rateAny(ctx context.Context, db postgres.Querier, code string) (decimal.Decimal, error) {
	code = Normalize(code)
	if code == Base() {
		return decimal.NewFromInt(1), nil
	}
	e, err := load(ctx, db)
	if err != nil {
		return decimal.Zero, err
	}
	if _, ok := e.infos[code]; !ok {
		return decimal.Zero, ErrUnknownCurrency
	}
	r, ok := e.rates[code]
	if !ok || !r.IsPositive() {
		return decimal.Zero, ErrNoRate
	}
	return r, nil
}

// Decimals 返回该币种的小数位数，未知币种按 2 位。
func Decimals(ctx context.Context, db postgres.Querier, code string) int32 {
	code = Normalize(code)
	e, err := load(ctx, db)
	if err != nil {
		return 2
	}
	if i, ok := e.infos[code]; ok {
		return int32(i.Decimals)
	}
	return 2
}

// ---------- 换算 ----------

// ToBase 把 amount(code) 折算为 CNY，同时返回所用汇率。
// 本位币直接返回原值，不查库也不会因为没录汇率而失败。
func ToBase(ctx context.Context, db postgres.Querier, amount string, code string) (cny string, rate string, err error) {
	code = Normalize(code)
	if code == Base() {
		return money.Normalize(amount), "1", nil
	}
	r, err := Rate(ctx, db, code)
	if err != nil {
		return "", "", err
	}
	return money.Format(money.Parse(amount).Mul(r)), r.String(), nil
}

// FromBase 把 CNY 金额折算为 code 的展示金额，按该币种小数位取整。
// 只用于展示——折算回去再折过来不保证等于原值，不要用它算账。
func FromBase(ctx context.Context, db postgres.Querier, cny string, code string) (string, error) {
	code = Normalize(code)
	if code == Base() {
		return money.Normalize(cny), nil
	}
	r, err := Rate(ctx, db, code)
	if err != nil {
		return "", err
	}
	return money.Parse(cny).Div(r).StringFixed(Decimals(ctx, db, code)), nil
}

// FromBaseAt 用给定汇率把 CNY 折回原币，按 decimals 位取整。
// 客户实际被扣的就是这个数——它乘回汇率不一定精确等于 CNY 记账额，
// 差的那几分以 CNY 记账额为准（网关也是这么做的）。
func FromBaseAt(cny string, rate string, decimals int32) string {
	r := money.Parse(rate)
	if !r.IsPositive() {
		return money.Normalize(cny)
	}
	if decimals < 0 || decimals > 8 {
		decimals = 2
	}
	return money.Parse(cny).Div(r).StringFixed(decimals)
}

// ConvertAt 用给定汇率折算，供订单回放使用：
// 订单存了下单当时的汇率，重算金额必须用那个值而不是当前汇率。
func ConvertAt(amount string, rate string) string {
	r := money.Parse(rate)
	if !r.IsPositive() {
		return money.Normalize(amount)
	}
	return money.Format(money.Parse(amount).Mul(r))
}

// Convert 把 amount(from) 换成 to 币种的金额：amount × rate(from) ÷ rate(to)，
// 按 to 的小数位取整。支付插件把本位币/结算币金额换成网关只认的币种时用它
// （支付宝只收人民币，本位币是美元时得先换）。
func Convert(ctx context.Context, db postgres.Querier, amount string, from, to string) (string, error) {
	from, to = Normalize(from), Normalize(to)
	if from == to {
		return money.Normalize(amount), nil
	}
	// 网关换币只要有汇率就行，不看「启用」（见 rateAny 的说明）
	rf, err := rateAny(ctx, db, from)
	if err != nil {
		return "", err
	}
	rt, err := rateAny(ctx, db, to)
	if err != nil {
		return "", err
	}
	return money.Parse(amount).Mul(rf).Div(rt).StringFixed(Decimals(ctx, db, to)), nil
}

// ---------- 网关实收核对 ----------

// ChargedTolerance 插件回报的实收金额与我们折算值之间允许的相对偏差（汇率来源不同、
// 取整方向不同都会有分位级差异）。超过它就不是四舍五入，是金额被改了。
var ChargedTolerance = decimal.NewFromFloat(0.02)

// VerifyCharged 核对支付插件建单时回报的网关实收（插件换算过币种时才有）。
//
// baseAmount 是本位币记账额，gatewayAmount/gatewayCurrency 是我们请插件收的金额与币种。
// 回报的 chargedAmount/chargedCurrency 必须与之对得上：同币种时相等；换过币种时按当前
// 汇率折算，允许 ChargedTolerance 的浮动。回调核对比的正是这个值——不校验等于把
// "这单该收多少"交给插件来定，插件（或路上的中间人）报一个 0.01 就能整笔入账。
// 通过时返回规整后的币种与金额，调用方写进支付单的 currency / foreign_amount。
func VerifyCharged(ctx context.Context, db postgres.Querier, chargedAmount, chargedCurrency, baseAmount, gatewayAmount, gatewayCurrency string) (string, string, error) {
	charged, err := money.ParseStrict(chargedAmount)
	if err != nil || !charged.IsPositive() {
		return "", "", fmt.Errorf("网关返回的收款金额非法：%q", chargedAmount)
	}
	cur := Normalize(chargedCurrency)
	var expect decimal.Decimal
	switch {
	case cur == Normalize(gatewayCurrency):
		expect = money.Parse(gatewayAmount)
	case cur == Base():
		expect = money.Parse(baseAmount)
	default:
		// 网关换币只看有没有汇率，不看「启用」（见 rateAny）：本位币换成美元后
		// 把 CNY 停掉，支付宝照样按人民币收
		conv, err := Convert(ctx, db, baseAmount, Base(), cur)
		if err != nil {
			return "", "", fmt.Errorf("网关按 %s 收款，但该币种没有可用汇率，无法核对金额：%w", cur, err)
		}
		expect = money.Parse(conv)
	}
	if !expect.IsPositive() {
		return "", "", fmt.Errorf("网关按 %s 收款，无法折算出应收金额", cur)
	}
	diff := charged.Sub(expect).Abs()
	if diff.GreaterThan(expect.Mul(ChargedTolerance)) && diff.GreaterThan(decimal.NewFromFloat(0.01)) {
		return "", "", fmt.Errorf("网关返回的收款金额 %s %s 与应收 %s %s 不符，已拒绝建单", money.Format(charged), cur, money.Format(expect), cur)
	}
	return cur, money.Format(charged), nil
}
