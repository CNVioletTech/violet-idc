package order_service

import (
	"context"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
)

// orderListFilters 订单列表实际生效的筛选条件
//
// 独立成一个类型是因为管理端有两条查询分支：走 FindListFiltered 的列表分支，
// 和传了 order_no 时走 FindByOrderNo 的单条分支。两条分支必须复核同一份条件，
// 否则「单号 + 类型」这类组合会各算各的，单号分支会返回不满足其它条件的订单。
type orderListFilters struct {
	tenantId  *int64
	typeName  *string
	status    *int32
	productId *int64
	startTime *time.Time
	endTime   *time.Time
}

// applyCommon 装配管理端与用户端共用的四个筛选条件
//
// 返回 false 表示筛选值非法（未知的订单类型、解析不了的时间），
// 调用方必须返回空集：让非法筛选退化成全量，比直接报错更难被发现。
// 传空串 / 0 视为「没传这个筛选」，正常回退到不过滤。
func (f *orderListFilters) applyCommon(orderType int32, productId int64, startTime, endTime string) bool {
	// 0 在这里是「未传筛选」。注意不能复用下单路径的语义：orderTypeName 把 0 当新购，
	// 那是给 CreateOrder 补默认值用的，筛选场景照搬会把「不筛类型」悄悄变成「只看新购」。
	if orderType != 0 {
		name, ok := orderTypeName(orderType)
		if !ok {
			return false
		}
		f.typeName = &name
	}
	// 负数商品 ID 不可能存在，和未知 order_type 同类：必须走空集。
	// 只判 `> 0` 的话它会掉进「没传筛选」分支，一个明显写错的筛选反而返回全量
	if productId < 0 {
		return false
	}
	if productId > 0 {
		v := productId
		f.productId = &v
	}
	if s := strings.TrimSpace(startTime); s != "" {
		t, ok := parseOrderTimeFilter(s, false)
		if !ok {
			return false
		}
		f.startTime = &t
	}
	if s := strings.TrimSpace(endTime); s != "" {
		t, ok := parseOrderTimeFilter(s, true)
		if !ok {
			return false
		}
		f.endTime = &t
	}
	return true
}

// toRepoReq 转成仓储层的查询条件
func (f *orderListFilters) toRepoReq(page, limit int32) *repo.OrderFilterListReq {
	return &repo.OrderFilterListReq{
		Page:      page,
		Limit:     limit,
		TenantId:  f.tenantId,
		Type:      f.typeName,
		Status:    f.status,
		ProductId: f.productId,
		StartTime: f.startTime,
		EndTime:   f.endTime,
	}
}

// matches 复核单条订单是否满足全部筛选条件，语义必须与 toRepoReq 生成的 WHERE 一致
func (f *orderListFilters) matches(ctx context.Context, orderRepo repo.OrderRepo, ord *entity.Order) bool {
	if ord == nil {
		return false
	}
	if f.tenantId != nil && ord.TenantId != *f.tenantId {
		return false
	}
	if f.typeName != nil && ord.Type != *f.typeName {
		return false
	}
	if f.status != nil && int32(ord.Status) != *f.status {
		return false
	}
	createdAt := time.Time(ord.CreatedAt)
	if f.startTime != nil && createdAt.Before(*f.startTime) {
		return false
	}
	if f.endTime != nil && createdAt.After(*f.endTime) {
		return false
	}
	if f.productId != nil {
		hit := false
		// 与 SQL 里的 EXISTS 半连接对齐：命中任意一条明细即算命中
		for _, it := range orderRepo.FindItemsByOrderId(ctx, ord.Id) {
			if it.ProductId == *f.productId {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// parseOrderTimeFilter 解析列表接口的时间筛选值，接受日期、日期时间与 RFC3339
//
// isEnd 用于区间右端：只给日期不给时分秒时要顺延到当天最后一微秒（对齐 PG 的
// timestamptz 精度），否则 end_time=2026-07-25 会被当成当天 00:00:00，
// 把当天创建的订单全部排除掉。
func parseOrderTimeFilter(s string, isEnd bool) (time.Time, bool) {
	const dateOnly = "2006-01-02"
	layouts := []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05",
		dateOnly,
	}
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, s, time.Local)
		if err != nil {
			continue
		}
		if isEnd && layout == dateOnly {
			t = t.AddDate(0, 0, 1).Add(-time.Microsecond)
		}
		return t, true
	}
	return time.Time{}, false
}
