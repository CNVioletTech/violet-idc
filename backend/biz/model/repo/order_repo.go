// Order 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// OrderWithItems 聚合订单 + 订单项的查询结果
type OrderWithItems struct {
	Order entity.Order
	Items []entity.OrderItem
}

// OrderFilterListReq 订单列表的筛选条件
//
// 没有复用生成的 OrderFindListReq，因为它接不住列表接口真正需要的三类条件：
//   - Type 在生成代码里走的是 `type ILIKE '%…%'`，筛「new」会把「renew」一起捞出来
//   - 没有时间区间字段，只有 `created_at = ?` 这种等值列
//   - ProductId 根本不在 orders 表上，它在 order_items 上
type OrderFilterListReq struct {
	Page     int32
	Limit    int32
	TenantId *int64
	// Type 订单类型，精确匹配 orders.type
	Type   *string
	Status *int32
	// ProductId 命中 order_items.product_id 的订单
	ProductId *int64
	// StartTime / EndTime 按 orders.created_at 过滤的闭区间，已由调用方解析成时间
	StartTime *time.Time
	EndTime   *time.Time
}

// OrderRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type OrderRepo interface {
	OrderRepoBase // 嵌入 order_repo.gen.go 中自动生成的 CRUD 方法

	// CreateOrderWithItems 在事务内同时插入订单与订单项, 写回 ID
	CreateOrderWithItems(ctx context.Context, order *entity.Order, items []*entity.OrderItem) bool

	// FindOrderWithItems 加载订单及其全部明细
	FindOrderWithItems(ctx context.Context, id int64) *OrderWithItems

	// FindItemsByOrderId 查询某订单的全部明细
	FindItemsByOrderId(ctx context.Context, orderId int64) []entity.OrderItem

	// FindItemsByOrderIds 批量查询多个订单的明细, 返回 order_id -> 明细(组内按 id ASC)
	FindItemsByOrderIds(ctx context.Context, orderIds []int64) map[int64][]entity.OrderItem

	// MarkPaid 原子标记订单为已支付 (status=1, paid_at, paid_amount, payment_method)
	// 仅在 status=0 且未过期时生效
	MarkPaid(ctx context.Context, id int64, paymentMethod string, paidAmount string) bool

	// MarkCancelled 原子标记订单为已取消 (status=2, cancelled_at)
	// 仅在 status=0 时生效
	MarkCancelled(ctx context.Context, id int64) bool

	// UpdateRemarks 仅更新备注 / 管理员备注 / 扩展信息
	UpdateRemarks(ctx context.Context, id int64, remark *string, adminNotes *string, extra any) bool

	// FindByTenantId 列出某租户的订单
	FindByTenantId(ctx context.Context, tenantId int64, page, limit int32) (*OrderFindListResp, bool)

	// FindListFiltered 带完整筛选条件的订单分页查询
	FindListFiltered(ctx context.Context, req *OrderFilterListReq) *OrderFindListResp
}

// NewOrderRepo 返回默认的仓储实现
// 实现来自 order_repo.gen.go
func NewOrderRepo() OrderRepo {
	return &OrderRepoImpl{}
}

// 验证 OrderRepoImpl 实现了 OrderRepo 接口
var _ OrderRepo = (*OrderRepoImpl)(nil)

// ============ 自定义方法实现 ============

// CreateOrderWithItems 在事务内同时插入订单与订单项, 并将生成的 ID 写回入参
func (r *OrderRepoImpl) CreateOrderWithItems(ctx context.Context, order *entity.Order, items []*entity.OrderItem) bool {
	return CreateOrderWithItemsThen(ctx, order, items, nil)
}

// CreateOrderWithItemsThen 同 CreateOrderWithItems，then 在同一事务里、订单与订单项写完之后执行
// （拿得到 order.Id）。非商品行（域名等，见 cart_service/ext_lines.go）用它把自己的订单行
// 和订单一起落库：要么一起成功，要么一起回滚。then 为 nil 时与 CreateOrderWithItems 完全一样。
func CreateOrderWithItemsThen(ctx context.Context, order *entity.Order, items []*entity.OrderItem, then func(ctx context.Context, tx pgx.Tx) error) bool {
	return createOrder(ctx, nil, order, items, then)
}

// CreateOrderWithItemsTx 同 CreateOrderWithItems，写在调用方已经开着的事务里，由调用方提交。
// 回 false 时调用方要回滚。
func CreateOrderWithItemsTx(ctx context.Context, tx pgx.Tx, order *entity.Order, items []*entity.OrderItem) bool {
	return createOrder(ctx, tx, order, items, nil)
}

// createOrder 写订单和订单项。in 非 nil 就写在这个事务里；nil 就自己开一个、写完提交。
func createOrder(ctx context.Context, in pgx.Tx, order *entity.Order, items []*entity.OrderItem, then func(ctx context.Context, tx pgx.Tx) error) bool {
	if order == nil {
		return false
	}

	// 币种三件套是字符串字段，调用方漏填就是空串，进 numeric 列直接报
	// "invalid input syntax for type numeric"。在写入口兜底成本位币，
	// 比要求每个建单处都记得填要稳——建单路径有三条，将来还会更多。
	if order.Currency == "" {
		order.Currency = currency.Base()
	}
	if !money.IsPositive(order.ExchangeRate) {
		order.ExchangeRate = "1"
	}
	if order.ForeignAmount == "" {
		order.ForeignAmount = money.Normalize(order.PayableAmount)
	}
	// 调整额同理：三条建单路径里只有管理端会填，其余留空就该是 0
	if order.AdjustmentAmount == "" {
		order.AdjustmentAmount = "0.00"
	}

	write := func(tx pgx.Tx) error {
		// 1) 插入订单
		// 列清单是手写的：entity 加了字段但没同步到这里，就会静默落库默认值。
		// currency/exchange_rate/foreign_amount 漏一个，外币订单就变成按 1:1 记账。
		ib := pgq.Insert("orders").Columns(
			"tenant_id", "order_no", "type", "status",
			"total_amount", "discount_amount", "payable_amount", "paid_amount", "adjustment_amount",
			"currency", "exchange_rate", "foreign_amount",
			"coupon_id", "payment_method", "paid_at", "expires_at", "cancelled_at",
			"remark", "admin_notes", "extra",
		).Values(
			order.TenantId, order.OrderNo, order.Type, order.Status,
			order.TotalAmount, order.DiscountAmount, order.PayableAmount, order.PaidAmount, order.AdjustmentAmount,
			order.Currency, order.ExchangeRate, order.ForeignAmount,
			order.CouponId, order.PaymentMethod, order.PaidAt, order.ExpiresAt, order.CancelledAt,
			order.Remark, order.AdminNotes, order.Extra,
		).Returning("id", "created_at", "updated_at")

		sqlStr, args, err := ib.SQL()
		if err != nil {
			return err
		}
		row := tx.QueryRow(ctx, sqlStr, args...)
		if err := row.Scan(&order.Id, &order.CreatedAt, &order.UpdatedAt); err != nil {
			return err
		}

		// 2) 插入订单项
		if len(items) == 0 {
			if then != nil {
				return then(ctx, tx)
			}
			return nil
		}

		iib := pgq.Insert("order_items").Columns(
			"order_id", "service_instance_id", "product_id", "product_name",
			"specs_snapshot", "pricing_snapshot",
			"quantity", "unit_price", "amount",
			"type", "billing_type", "billing_cycle",
			"billing_period_start", "billing_period_end",
		)
		for _, it := range items {
			if it == nil {
				continue
			}
			it.OrderId = order.Id
			specs := it.SpecsSnapshot
			if specs == nil {
				specs = map[string]any{}
			}
			pricing := it.PricingSnapshot
			if pricing == nil {
				pricing = map[string]any{}
			}
			iib = iib.Values(
				it.OrderId, it.ServiceInstanceId, it.ProductId, it.ProductName,
				specs, pricing,
				it.Quantity, it.UnitPrice, it.Amount,
				it.Type, it.BillingType, it.BillingCycle,
				it.BillingPeriodStart, it.BillingPeriodEnd,
			)
		}
		sqlStr, args, err = iib.SQL()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return err
		}
		if then != nil {
			return then(ctx, tx)
		}
		return nil
	}
	var err error
	if in != nil {
		err = write(in)
	} else {
		err = postgres.Tx(globals.DB.Pool, ctx, write)
	}
	if err != nil {
		postgres.ExecErr(err, "orders", "CreateOrderWithItems")
		return false
	}
	return true
}

// FindOrderWithItems 加载订单及其全部明细
func (r *OrderRepoImpl) FindOrderWithItems(ctx context.Context, id int64) *OrderWithItems {
	order := r.FindByID(ctx, id)
	if order == nil {
		return nil
	}
	items := r.FindItemsByOrderId(ctx, id)
	return &OrderWithItems{Order: *order, Items: items}
}

// FindItemsByOrderId 查询某订单的全部明细
func (r *OrderRepoImpl) FindItemsByOrderId(ctx context.Context, orderId int64) []entity.OrderItem {
	sb := pgq.Select("*").From("order_items").
		Where(pgq.Expr("order_id = ?", orderId)).
		OrderBy("id ASC")
	list, ok := postgres.Select[entity.OrderItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return nil
	}
	return list
}

// FindItemsByOrderIds 批量查询多个订单的明细，返回 order_id -> 明细。
//
// 列表接口一页 N 行逐条 FindItemsByOrderId 就是 N+1：实测 limit=50 会多打
// 50 条 `SELECT * FROM order_items WHERE order_id = $1`，而 limit 上限是 200。
// 一次 = ANY(?) 把整页明细带回来，与行数无关（数组整体只占 1 个绑定参数，
// 不受每条语句 65535 参数上限约束）。
//
// ORDER BY 必须显式写成 order_id, id：调用方按 items[0] 取单商品订单的商品名，
// 逐条查询时的组内顺序来自那句 `ORDER BY id ASC`，批量查不写的话
// PostgreSQL 不保证返回顺序，同一订单的多条明细谁排第一会随执行计划变，
// 前端看到的商品名就会无规律地跳。
func (r *OrderRepoImpl) FindItemsByOrderIds(ctx context.Context, orderIds []int64) map[int64][]entity.OrderItem {
	ids := dedupPositive(orderIds)
	if len(ids) == 0 {
		return map[int64][]entity.OrderItem{}
	}
	sb := pgq.Select("*").From("order_items").
		Where(pgq.Expr("order_id = ANY(?)", ids)).
		OrderBy("order_id ASC", "id ASC")
	list, ok := postgres.Select[entity.OrderItem](ctx, globals.DB.Pool, sb)
	if !ok {
		// 查不到就返回空表，调用方回填不到的行保持原样：
		// 明细补齐失败不该把整页订单打成错误，金额/单号这些主数据是全的
		return map[int64][]entity.OrderItem{}
	}
	out := make(map[int64][]entity.OrderItem, len(ids))
	for _, it := range list {
		out[it.OrderId] = append(out[it.OrderId], it)
	}
	return out
}

// MarkPaid 原子标记订单为已支付
//   - 仅 status=0 (待支付) 且未过期 (expires_at IS NULL OR expires_at > NOW()) 才会生效
func (r *OrderRepoImpl) MarkPaid(ctx context.Context, id int64, paymentMethod string, paidAmount string) bool {
	ub := pgq.Update("orders").
		Set("status", int16(1)).
		Set("paid_at", pgq.Expr("NOW()")).
		Set("paid_amount", paidAmount).
		Set("payment_method", paymentMethod).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("status = ?", int16(0))).
		Where(pgq.Expr("(expires_at IS NULL OR expires_at > NOW())"))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		postgres.ExecErr(err, "orders", "MarkPaid.Build")
		return false
	}
	tag, err := globals.DB.Pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		postgres.ExecErr(err, "orders", "MarkPaid.Exec")
		return false
	}
	return tag.RowsAffected() == 1
}

// MarkCancelled 原子标记订单为已取消
//   - 仅 status=0 (待支付) 才会生效
func (r *OrderRepoImpl) MarkCancelled(ctx context.Context, id int64) bool {
	ub := pgq.Update("orders").
		Set("status", int16(2)).
		Set("cancelled_at", pgq.Expr("NOW()")).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("status = ?", int16(0)))

	sqlStr, args, err := ub.SQL()
	if err != nil {
		postgres.ExecErr(err, "orders", "MarkCancelled.Build")
		return false
	}
	tag, err := globals.DB.Pool.Exec(ctx, sqlStr, args...)
	if err != nil {
		postgres.ExecErr(err, "orders", "MarkCancelled.Exec")
		return false
	}
	return tag.RowsAffected() == 1
}

// orderExtraReservedKeys 是 orders.extra 里由系统写入、管理端不得改写的键。
//
//   - provisioned_at：开通的**原子认领**依据（provisioning.claimOrderForProvision），
//     被清掉之后开通幂等就没了，对账补偿任务会把已开通的单再开一遍；
//   - api_key_id：开放 API 的密钥归集键，当日额度统计按它归集
//     （order_service/open_api_guard.go），清掉即统计失效；
//   - coupon_returned：全额退款时退回过优惠券（payment_service/refund_order.go），清掉以后同一张订单能再退一次。
var orderExtraReservedKeys = []string{"provisioned_at", "api_key_id", "coupon_returned"}

// UpdateRemarks 仅更新备注 / 管理员备注 / 扩展信息。
//
// extra 走 **jsonb 合并**（`extra || $n`）而不是整列覆盖：管理端提交 {"extra":{}}
// 原来会把整列清空，连同上面那几个系统保留键一起抹掉。保留键即使出现在入参里也会被剔除，
// 系统写入的值永远只由系统改。
func (r *OrderRepoImpl) UpdateRemarks(ctx context.Context, id int64, remark *string, adminNotes *string, extra any) bool {
	ub := pgq.Update("orders").
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	if remark != nil {
		ub = ub.Set("remark", *remark)
	}
	if adminNotes != nil {
		ub = ub.Set("admin_notes", *adminNotes)
	}
	if extra != nil {
		patch, err := sonic.Marshal(stripReservedExtraKeys(extra))
		if err != nil {
			postgres.ExecErr(err, "orders", "UpdateRemarks.MarshalExtra")
			return false
		}
		ub = ub.Set("extra", pgq.Expr("COALESCE(extra, '{}'::jsonb) || ?::jsonb", string(patch)))
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// stripReservedExtraKeys 剔除系统保留键；非 map 入参原样返回（由上层 JSON 序列化兜底）。
func stripReservedExtraKeys(extra any) any {
	m, ok := extra.(map[string]any)
	if !ok {
		return extra
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	for _, k := range orderExtraReservedKeys {
		delete(out, k)
	}
	return out
}

// FindByTenantId 列出某租户的订单
func (r *OrderRepoImpl) FindByTenantId(ctx context.Context, tenantId int64, page, limit int32) (*OrderFindListResp, bool) {
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	req := &OrderFindListReq{Page: page, Limit: limit, TenantId: &tenantId}
	resp := r.FindList(ctx, req)
	return resp, resp != nil
}

// FindListFiltered 带完整筛选条件的订单分页查询
//
// 与生成的 FindList 的区别只在 WHERE：type 走等值而不是 ILIKE 模糊、多了 created_at
// 区间、多了 order_items 上的商品条件。排序 / 分页 / 返回结构保持一致。
func (r *OrderRepoImpl) FindListFiltered(ctx context.Context, req *OrderFilterListReq) *OrderFindListResp {
	empty := &OrderFindListResp{List: []entity.Order{}, Count: 0}
	if req == nil {
		return empty
	}

	sb := pgq.Select("*").From("orders")
	countSb := pgq.Select("COUNT(*)").From("orders")
	// 同一个条件要同时进列表和计数两条 SQL，漏一边会出现「翻页翻不到但总数不为 0」
	addWhere := func(expr pgq.SQLizer) {
		sb = sb.Where(expr)
		countSb = countSb.Where(expr)
	}

	if req.TenantId != nil {
		addWhere(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		// 等值而非 ILIKE：orders.type 是枚举字符串，模糊匹配会让 new 命中 renew
		addWhere(pgq.Expr("type = ?", *req.Type))
	}
	if req.Status != nil {
		addWhere(pgq.Expr("status = ?", *req.Status))
	}
	if req.ProductId != nil {
		// 用 EXISTS 半连接而不是 JOIN：一个订单可以有多个 order_items，
		// JOIN 会让同一订单重复成多行，COUNT(*) 也跟着虚高
		addWhere(pgq.Expr(
			"EXISTS (SELECT 1 FROM order_items oi WHERE oi.order_id = orders.id AND oi.product_id = ?)",
			*req.ProductId))
	}
	if req.StartTime != nil {
		addWhere(pgq.Expr("created_at >= ?", *req.StartTime))
	}
	if req.EndTime != nil {
		addWhere(pgq.Expr("created_at <= ?", *req.EndTime))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		postgres.ExecErr(err, "orders", "FindListFiltered.CountBuild")
		return empty
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		postgres.ExecErr(err, "orders", "FindListFiltered.Count")
		return empty
	}

	page, limit := postgres.ClampPage(req.Page, req.Limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64((page - 1) * limit))

	list, ok := postgres.Select[entity.Order](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OrderFindListResp{List: []entity.Order{}, Count: total}
	}
	return &OrderFindListResp{List: list, Count: total}
}
