package zjmfcompat

// 供货购物车的占位。
//
// 下游开一台机器分三步：清购物车、加购物车、结算，只有头尾两步会报是给哪台下游主机开的。同一把密钥常常同时
// 在开好几台，购物车要是整把密钥共用一份，步骤一交错，就会拿这一台的主机编号、那一台的配置去下单。这里分两层：
//
//   - 排队：清购物车时占位，结算完让出来，后来的等一小会儿，等不到就回失败（下游的开通任务会自己重试）。
//     占位有过期时间，中途断掉的不会一直占着。
//   - 认单：每次占位有自己的编号，加进来的商品记在这个编号下，先到先得，后面再加不一样的会被拒绝；
//     结算时核对下游主机是不是占位的那一台。
//
// 会不会开错只靠第二层；排队只是让正常情况不用失败。占位过期、缓存抖一下，最多让一单失败重试。
//
// 都放在缓存里：多副本部署用的是同一个 Redis，几个副本看到的是同一份；一步一个 SetNX，不需要另外加锁。

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 时间（测试会调短）。
var (
	// cartWait 前面有人时最多等多久。下游一个请求 30 秒就算超时，要留出余量，让它收到的是明确的失败。
	cartWait = 15 * time.Second
	// cartHold 两步之间隔多久算断了。下游失败后会连着重试几次，等两轮就能轮到。
	cartHold = 30 * time.Second
	// cartSettleHold 结算期间占多久：建订单偶尔会慢，期间不能让同一台主机的重试再下一单。
	cartSettleHold = 2 * time.Minute
	cartPoll       = 100 * time.Millisecond
)

var (
	errCartBusy     = errors.New("同一把密钥正在开通另一台主机，请稍后重试")
	errCartMismatch = errors.New("购物车里不是这台主机的商品，请重新开通")
	errCartEmpty    = errors.New("cart empty")
	errCartStore    = errors.New("cart_unavailable")
)

// cartSlot 一次占位。
type cartSlot struct {
	N          string         `json:"n"`
	Downstream map[string]any `json:"downstream,omitempty"` // 清购物车时报的身份；没报就是空
}

// 下游主机靠 token + 编号认：编号是各下游系统自己的流水号，不同系统会重复。
func sameDownstreamHost(a, b map[string]any) bool {
	return str(a, "downstream_host_id") == str(b, "downstream_host_id") && str(a, "downstream_token") == str(b, "downstream_token")
}

func cartLockKey(apiKeyID int64) string { return fmt.Sprintf("zjmf:cartlock:%d", apiKeyID) } // 谁在占着；过期就让给别人
func cartSlotKey(apiKeyID int64) string { return fmt.Sprintf("zjmf:cartslot:%d", apiKeyID) } // 现在的购物车是谁的；占位过期了还在，没人接手就还能结算
func cartItemKey(apiKeyID int64, n string) string {
	return fmt.Sprintf("zjmf:cartitem:%d:%s", apiKeyID, n)
}

// cartDoneKey 这次占位已经在结算，或者被同一台主机的下一次接走了。两件事只能成一件，所以是同一个键。
func cartDoneKey(apiKeyID int64, n string) string {
	return fmt.Sprintf("zjmf:cartdone:%d:%s", apiKeyID, n)
}

func readCartSlot(ctx context.Context, cc cache.Cache, key string) *cartSlot {
	raw, err := cc.Get(ctx, key)
	if err != nil || raw == "" {
		return nil
	}
	var s cartSlot
	if sonic.UnmarshalString(raw, &s) != nil || s.N == "" {
		return nil
	}
	return &s
}

// openCart 占位并换上一个空购物车；downstream 是下游报的身份（可以为空）。前面有人就等，等不到回 errCartBusy。
func openCart(ctx context.Context, apiKeyID int64, downstream map[string]any) (*cartSlot, error) {
	cc := globals.CacheClient
	if cc == nil {
		return nil, errCartStore
	}
	slot := &cartSlot{N: strconv.FormatInt(rand.Int64N(1<<53-1)+1, 10), Downstream: downstream}
	raw, err := sonic.MarshalString(slot)
	if err != nil {
		return nil, err
	}
	lock := cartLockKey(apiKeyID)
	for deadline := time.Now().Add(cartWait); ; {
		got, err := cc.SetNX(ctx, lock, raw, cartHold)
		if err != nil {
			hlog.CtxErrorf(ctx, "zjmfcompat: cart lock: %v", err)
			return nil, errCartStore
		}
		if !got && str(downstream, "downstream_host_id") != "" {
			// 占着的就是这台主机自己：上一次没走完，接过来重新开始。上一次要是正在结算就接不走，等它结完。
			if held := readCartSlot(ctx, cc, lock); held != nil && sameDownstreamHost(held.Downstream, downstream) {
				if took, terr := cc.SetNX(ctx, cartDoneKey(apiKeyID, held.N), "1", cartTTL); terr == nil && took {
					got = cc.Set(ctx, lock, raw, cartHold) == nil
				}
			}
		}
		if got {
			break
		}
		if time.Now().After(deadline) {
			return nil, errCartBusy
		}
		select {
		case <-ctx.Done():
			return nil, errCartBusy
		case <-time.After(cartPoll):
		}
	}
	if err := cc.Set(ctx, cartSlotKey(apiKeyID), raw, cartTTL); err != nil {
		hlog.CtxErrorf(ctx, "zjmfcompat: cart slot: %v", err)
		leaveCart(ctx, apiKeyID, slot.N)
		return nil, errCartStore
	}
	return slot, nil
}

// addToCart 把商品放进占着位的那个购物车，返回占位编号。
//
// 这一步不知道是给哪台主机加的，所以先到先得：里面已经有别的商品就拒绝，绝不覆盖。
// 被拒的不管是占位的那台还是迟到的那台，都不会接着去结算；占位的那台重来一遍就好。
func addToCart(ctx context.Context, apiKeyID int64, item *cartItem) (string, error) {
	cc := globals.CacheClient
	if cc == nil {
		return "", errCartStore
	}
	raw, err := sonic.ConfigStd.MarshalToString(item) // 键排好序，同样的商品得到同样的内容
	if err != nil {
		return "", err
	}
	slot := readCartSlot(ctx, cc, cartLockKey(apiKeyID))
	if slot == nil {
		// 没先清购物车就直接加（不报主机编号的旧接法），或者上一份占位已经过期：另开一份
		if slot, err = openCart(ctx, apiKeyID, nil); err != nil {
			return "", err
		}
	}
	key := cartItemKey(apiKeyID, slot.N)
	ok, err := cc.SetNX(ctx, key, raw, cartTTL)
	if err != nil {
		hlog.CtxErrorf(ctx, "zjmfcompat: save cart: %v", err)
		return "", errCartStore
	}
	if !ok { // 同样的东西再发一遍，当成已经加好
		if had, gerr := cc.Get(ctx, key); gerr != nil || had != raw {
			return "", errCartBusy
		}
	}
	holdCart(ctx, apiKeyID, slot, cartHold)
	return slot.N, nil
}

// takeCart 结算前把购物车取出来。downstream 是结算时报的身份，pos 是老财务下游带回来的占位编号（没带就空着）。
//
// 取到的调用方必须收尾：下单成功调 closeCart，没成调 putBackCart。
func takeCart(ctx context.Context, apiKeyID int64, downstream map[string]any, pos string) (*cartSlot, *cartItem, error) {
	cc := globals.CacheClient
	if cc == nil {
		return nil, nil, errCartEmpty
	}
	slot := readCartSlot(ctx, cc, cartSlotKey(apiKeyID))
	if slot == nil {
		return nil, nil, errCartEmpty
	}
	if !sameDownstreamHost(slot.Downstream, downstream) || (pos != "" && pos != slot.N) {
		return nil, nil, errCartMismatch
	}
	if ok, err := cc.SetNX(ctx, cartDoneKey(apiKeyID, slot.N), "1", cartTTL); err != nil || !ok {
		return nil, nil, errCartBusy
	}
	holdCart(ctx, apiKeyID, slot, cartSettleHold)
	var item cartItem
	raw, err := cc.Get(ctx, cartItemKey(apiKeyID, slot.N))
	if err != nil || raw == "" || sonic.UnmarshalString(raw, &item) != nil {
		putBackCart(ctx, apiKeyID, slot.N)
		return nil, nil, errCartEmpty
	}
	return slot, &item, nil
}

// closeCart 下单成功：购物车清掉，位置让给下一单。
func closeCart(ctx context.Context, apiKeyID int64, n string) {
	cc := globals.CacheClient
	if s := readCartSlot(ctx, cc, cartSlotKey(apiKeyID)); s != nil && s.N == n {
		_ = cc.Del(ctx, cartSlotKey(apiKeyID))
	}
	_ = cc.Del(ctx, cartItemKey(apiKeyID, n))
	leaveCart(ctx, apiKeyID, n)
}

// putBackCart 没下成：东西留着，没人接手的话还能再结算一次；位置先让出来。
func putBackCart(ctx context.Context, apiKeyID int64, n string) {
	_ = globals.CacheClient.Del(ctx, cartDoneKey(apiKeyID, n))
	leaveCart(ctx, apiKeyID, n)
}

// leaveCart 让出位置。只让自己占的；已经过期被别人占了就不动。
func leaveCart(ctx context.Context, apiKeyID int64, n string) {
	cc := globals.CacheClient
	if held := readCartSlot(ctx, cc, cartLockKey(apiKeyID)); held != nil && held.N == n {
		_ = cc.Del(ctx, cartLockKey(apiKeyID))
	}
}

// rejectCart 加购被拒：下游不会再来结算，占着位的那一单到此为止，把位置让出来。
//
// 加购不报是哪台主机，被拒的可能是别人迟到的请求：占着位的已经加好东西了，就不是它，不动。
func rejectCart(ctx context.Context, apiKeyID int64) {
	cc := globals.CacheClient
	if cc == nil {
		return
	}
	held := readCartSlot(ctx, cc, cartLockKey(apiKeyID))
	if held == nil {
		return
	}
	if raw, err := cc.Get(ctx, cartItemKey(apiKeyID, held.N)); err == nil && raw != "" {
		return
	}
	leaveCart(ctx, apiKeyID, held.N)
}

// holdCart 把占位续到 ttl 之后；已经过期、又没人接手的重新占上。
func holdCart(ctx context.Context, apiKeyID int64, slot *cartSlot, ttl time.Duration) {
	cc, lock := globals.CacheClient, cartLockKey(apiKeyID)
	if held := readCartSlot(ctx, cc, lock); held != nil {
		if held.N == slot.N {
			_ = cc.Expire(ctx, lock, ttl)
		}
		return
	}
	if raw, err := sonic.MarshalString(slot); err == nil {
		_, _ = cc.SetNX(ctx, lock, raw, ttl)
	}
}
