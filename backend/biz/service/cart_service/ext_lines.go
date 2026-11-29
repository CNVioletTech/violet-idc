package cart_service

// 非商品行：域名、企业邮箱这类「不是商品目录里的商品」的业务，也进统一购物车，
// 和云主机等商品一起结算成**一张**订单。
//
// 机制（各业务包只实现 ExtKind，不改本包）：
//   - 业务包在 init() 里 RegisterExtKind("domain", provider)
//   - 车里的行存 cart_ext_items(tenant_id, kind, dedupe_key, payload)
//   - List：每类业务给自己的行定价（Lines），和商品行一起回给前端（ext_list）
//   - Checkout：每类业务校验 + 定价（Prepare，拿到前端为该业务提交的结算设置），
//     券按行判定适用范围（非商品行默认不享受，见 coupon_policy.ExtScopes），
//     抵扣按金额分摊到各行；订单与各业务的订单行在**同一事务**里落库（Persist）
//   - 付款后的履约由业务包挂在 service_instance_service.RegisterExtFulfiller 上
//
// 业务没启用（包被 build tag 剔除 / 没登记）时，该类的行在列表里标成不可结算，结算直接拒绝。

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ExtLine 列表里的一条非商品行（已定价）。
type ExtLine struct {
	Id       int64          `json:"id"`
	Kind     string         `json:"kind"`
	Title    string         `json:"title"`    // 主标题，如 example.com
	Subtitle string         `json:"subtitle"` // 副标题，如「注册 · 1 年」
	Payload  map[string]any `json:"payload"`  // 业务字段（已脱敏），前端按 kind 渲染
	Amount   string         `json:"amount"`   // 小计（折前）
	// Extra 业务自定义的展示字段（如域名的首年价 / 续费价 / 特惠信息）
	Extra       map[string]any `json:"extra,omitempty"`
	Unavailable bool           `json:"unavailable,omitempty"`
	Reason      string         `json:"reason,omitempty"`
}

// ExtCheckoutLine 参与建单的一行。
type ExtCheckoutLine struct {
	CartItemID int64
	Amount     string // 折前金额
}

// ExtCheckout 一类业务的结算结果。
type ExtCheckout struct {
	Lines []ExtCheckoutLine
	// Persist 在建单事务里写本业务的订单行。discounts：CartItemID → 分摊到这一行的券抵扣。
	Persist func(ctx context.Context, tx pgx.Tx, order *entity.Order, discounts map[int64]string) error
	// AfterCommit 订单提交成功后调用（可选，如记日志）。
	AfterCommit func(ctx context.Context, order *entity.Order)
}

// ExtKind 一类非商品业务。
type ExtKind interface {
	// Normalize 加车/改行时校验并规范化 payload，返回要落库的 payload 和去重键
	// （同一租户同一 kind 同一 key 再加车 = 覆盖原行，如同一个域名只留一行）。
	Normalize(ctx context.Context, tenantID int64, payload map[string]any) (out map[string]any, dedupeKey string, ret int)
	// Lines 列表展示用定价；不可结算的行标 Unavailable，不要报错。
	Lines(ctx context.Context, tenantID int64, items []entity.CartExtItem) []ExtLine
	// Prepare 结算：校验全部行 + 定价。settings 是前端在 checkout 请求 ext_settings[kind] 里给的原始 JSON（可为空）。
	// 返回非成功码时整单不结算（行留在车里）。
	Prepare(ctx context.Context, tenantID int64, items []entity.CartExtItem, settings []byte) (*ExtCheckout, int)
}

var (
	extMu    sync.RWMutex
	extKinds = map[string]ExtKind{}
)

// RegisterExtKind 登记一类非商品业务（业务包 init() 里调用）。
func RegisterExtKind(kind string, k ExtKind) {
	kind = strings.TrimSpace(kind)
	if kind == "" || k == nil {
		return
	}
	extMu.Lock()
	extKinds[kind] = k
	extMu.Unlock()
}

func extKind(kind string) (ExtKind, bool) {
	extMu.RLock()
	defer extMu.RUnlock()
	k, ok := extKinds[kind]
	return k, ok
}

// ExtAddItem 一条加车请求。
type ExtAddItem struct {
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
}

// ExtAddReq 加车入参：单条（kind + payload）或批量（items）。
type ExtAddReq struct {
	Kind    string         `json:"kind"`
	Payload map[string]any `json:"payload"`
	Items   []ExtAddItem   `json:"items"`
}

// maxExtItems 一个租户车里最多多少条非商品行（与商品行 FindList 上限 100 对齐）。
const maxExtItems = 100

// ExtAdd 把一条或多条非商品行加进购物车。全部校验通过才落库（批量里有一条不行就都不加）。
func (s *CartService) ExtAdd(ctx context.Context, c *app.RequestContext, req *ExtAddReq) ([]int64, int) {
	tid := tenantOf(c)
	if tid <= 0 {
		return nil, code.CartUserIdentityMissing
	}
	return ExtAddForTenant(ctx, tid, req)
}

// ExtAddForTenant 同 ExtAdd，租户由调用方给（业务包的便捷加车接口用）。
func ExtAddForTenant(ctx context.Context, tid int64, req *ExtAddReq) ([]int64, int) {
	if req == nil {
		return nil, code.InvalidRequest
	}
	items := req.Items
	if len(items) == 0 && req.Kind != "" {
		items = []ExtAddItem{{Kind: req.Kind, Payload: req.Payload}}
	}
	if len(items) == 0 || len(items) > maxExtItems {
		return nil, code.InvalidRequest
	}
	type row struct {
		kind, key string
		payload   map[string]any
	}
	rows := make([]row, 0, len(items))
	for _, it := range items {
		k, ok := extKind(it.Kind)
		if !ok {
			return nil, code.CartExtKindUnsupported
		}
		if it.Payload == nil {
			it.Payload = map[string]any{}
		}
		out, key, ret := k.Normalize(ctx, tid, it.Payload)
		if ret != code.Success && ret != code.CartSuccess {
			return nil, ret
		}
		rows = append(rows, row{kind: it.Kind, key: key, payload: out})
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM cart_ext_items WHERE tenant_id = $1`, tid).Scan(&n); err == nil && n+len(rows) > maxExtItems {
		return nil, code.CartAddFailed
	}
	ids := make([]int64, 0, len(rows))
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		for _, r := range rows {
			raw, err := sonic.MarshalString(r.payload)
			if err != nil {
				return err
			}
			var id int64
			// 同 key 再加车 = 覆盖（如同一个域名改了年限）；无 key 的行每次都是新行
			key := r.key
			if key == "" {
				key = "#" + randKey()
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO cart_ext_items (tenant_id, kind, dedupe_key, payload, created_at, updated_at)
				VALUES ($1, $2, $3, $4::jsonb, NOW(), NOW())
				ON CONFLICT (tenant_id, kind, dedupe_key) DO UPDATE SET payload = EXCLUDED.payload, updated_at = NOW()
				RETURNING id`, tid, r.kind, key, raw).Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "cart ext add: tenant=%d: %v", tid, err)
		return nil, code.CartAddFailed
	}
	return ids, code.CartSuccess
}

// ExtUpdate 改一条非商品行（payload 与原 payload 合并后重新校验）。
func (s *CartService) ExtUpdate(ctx context.Context, c *app.RequestContext, id int64, patch map[string]any) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	it, ok := loadExtItem(ctx, tid, id)
	if !ok {
		return code.CartItemNotFound
	}
	k, ok := extKind(it.Kind)
	if !ok {
		return code.CartExtKindUnsupported
	}
	merged := anyToMap(it.Payload)
	for key, v := range patch {
		merged[key] = v
	}
	out, key, ret := k.Normalize(ctx, tid, merged)
	if ret != code.Success && ret != code.CartSuccess {
		return ret
	}
	if key == "" {
		key = it.DedupeKey
	}
	raw, err := sonic.MarshalString(out)
	if err != nil {
		return code.CartUpdateFailed
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE cart_ext_items SET payload = $3::jsonb, dedupe_key = $4, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2`, id, tid, raw, key); err != nil {
		hlog.CtxWarnf(ctx, "cart ext update %d: %v", id, err)
		return code.CartUpdateFailed
	}
	return code.CartSuccess
}

// ExtRemove 删一条非商品行。
func (s *CartService) ExtRemove(ctx context.Context, c *app.RequestContext, id int64) int {
	tid := tenantOf(c)
	if tid <= 0 {
		return code.CartUserIdentityMissing
	}
	tag, err := globals.DB.Pool.Exec(ctx, `DELETE FROM cart_ext_items WHERE id = $1 AND tenant_id = $2`, id, tid)
	if err != nil {
		return code.CartUpdateFailed
	}
	if tag.RowsAffected() == 0 {
		return code.CartItemNotFound
	}
	return code.CartSuccess
}

func loadExtItem(ctx context.Context, tid, id int64) (*entity.CartExtItem, bool) {
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM cart_ext_items WHERE id = $1 AND tenant_id = $2`, id, tid)
	if err != nil {
		return nil, false
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.CartExtItem])
	if err != nil || len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

// loadExtItems 租户车里全部非商品行（按 kind 分组，组内按加车顺序）。
func loadExtItems(ctx context.Context, tid int64) (map[string][]entity.CartExtItem, []string) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT * FROM cart_ext_items WHERE tenant_id = $1 ORDER BY id LIMIT $2`, tid, maxExtItems)
	if err != nil {
		hlog.CtxWarnf(ctx, "cart ext: load tenant=%d: %v", tid, err)
		return nil, nil
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.CartExtItem])
	if err != nil {
		hlog.CtxWarnf(ctx, "cart ext: scan tenant=%d: %v", tid, err)
		return nil, nil
	}
	groups := map[string][]entity.CartExtItem{}
	var kinds []string
	for _, it := range list {
		if _, seen := groups[it.Kind]; !seen {
			kinds = append(kinds, it.Kind)
		}
		groups[it.Kind] = append(groups[it.Kind], it)
	}
	sort.Strings(kinds)
	return groups, kinds
}

// extListLines 列表用：全部非商品行（已定价）与可结算部分的合计。
func extListLines(ctx context.Context, tid int64) ([]ExtLine, decimal.Decimal) {
	groups, kinds := loadExtItems(ctx, tid)
	out := []ExtLine{}
	total := decimal.Zero
	for _, kind := range kinds {
		items := groups[kind]
		k, ok := extKind(kind)
		if !ok {
			for _, it := range items {
				out = append(out, ExtLine{Id: it.Id, Kind: kind, Title: kind, Payload: map[string]any{}, Amount: "0.00",
					Unavailable: true, Reason: "该业务未启用"})
			}
			continue
		}
		for _, ln := range k.Lines(ctx, tid, items) {
			if ln.Payload == nil {
				ln.Payload = map[string]any{}
			}
			if !ln.Unavailable {
				total = total.Add(money.Parse(ln.Amount))
			}
			out = append(out, ln)
		}
	}
	return out, total
}

// extPrepared 结算时一类业务的准备结果（含它在券判定行里的下标区间）。
type extPrepared struct {
	kind     string
	co       *ExtCheckout
	firstIdx int // 在 couponLines 里的起始下标
	ids      []int64
}

// prepareExt 结算：逐类业务校验定价。settings 是 checkout 请求的 ext_settings。
func prepareExt(ctx context.Context, tid int64, settings map[string]any) ([]extPrepared, int) {
	groups, kinds := loadExtItems(ctx, tid)
	var out []extPrepared
	for _, kind := range kinds {
		k, ok := extKind(kind)
		if !ok {
			return nil, code.CartExtKindUnsupported
		}
		var raw []byte
		if v, has := settings[kind]; has && v != nil {
			raw, _ = sonic.Marshal(v)
		}
		co, ret := k.Prepare(ctx, tid, groups[kind], raw)
		if ret != code.Success && ret != code.CartSuccess {
			return nil, ret
		}
		if co == nil || len(co.Lines) == 0 {
			continue
		}
		p := extPrepared{kind: kind, co: co}
		for _, ln := range co.Lines {
			p.ids = append(p.ids, ln.CartItemID)
		}
		out = append(out, p)
	}
	return out, code.CartSuccess
}

// allocateDiscount 把整单券抵扣按金额比例分摊到适用的各行，返回下标 → 分摊额。
// 末行吃取整余数，保证合计精确等于 discount。
func allocateDiscount(discount string, amounts []string, applied []int) map[int]string {
	out := map[int]string{}
	d := money.Parse(discount)
	if !d.IsPositive() || len(applied) == 0 {
		return out
	}
	base := decimal.Zero
	for _, i := range applied {
		if i >= 0 && i < len(amounts) {
			base = base.Add(money.Parse(amounts[i]))
		}
	}
	if !base.IsPositive() {
		return out
	}
	left := d
	for n, i := range applied {
		if i < 0 || i >= len(amounts) {
			continue
		}
		var share decimal.Decimal
		if n == len(applied)-1 {
			share = left
		} else {
			share = d.Mul(money.Parse(amounts[i])).Div(base).Round(2)
			if share.GreaterThan(left) {
				share = left
			}
		}
		left = left.Sub(share)
		out[i] = money.Format(share)
	}
	return out
}

// randKey 无去重键的行用的随机键（16 位十六进制）。
func randKey() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	return fmt.Sprintf("%016x", binary.BigEndian.Uint64(b[:]))
}
