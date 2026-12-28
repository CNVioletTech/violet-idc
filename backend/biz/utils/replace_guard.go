package utils

import (
	"context"
	"fmt"

	"Printf/backend_template/pkg/errdetail"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// 「整份替换」的保存接口（计价项、阶梯、规格选项、等级商品折扣、角色权限）共用的一道保险。
//
// 这类接口是「这次没交上来的就删掉」，空列表等于清空。页面没取到数据时表格是空的，
// 点一下保存就把原来配好的全删了，接口还回成功。所以定一条规矩：
// 库里原来有、这次交上来是空的，必须在请求体里明确带上 "confirm_empty": true，否则拦下不保存。
// 新页面在站长真要清空时会先弹一次确认再带上；没带的（浏览器里缓存的旧页面、直接调接口的）会收到说明。

// ConfirmedEmpty 这次请求有没有明确说「就是要清空」。
func ConfirmedEmpty(c *app.RequestContext) bool {
	if c == nil || len(c.Request.Body()) == 0 {
		return false
	}
	var b struct {
		ConfirmEmpty bool `json:"confirm_empty"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	return b.ConfirmEmpty
}

// BlockReplaceToEmpty 该不该拦：这次交上来 incoming 条、库里原来 existing 条。
// 拦下时把原来有多少记进这次请求的错误说明（what 是给人看的名字，比如「计价项」），调用方回 code.ReplaceToEmptyNeedsConfirm。
func BlockReplaceToEmpty(ctx context.Context, c *app.RequestContext, incoming int, existing int64, what string) bool {
	if incoming > 0 || existing <= 0 || ConfirmedEmpty(c) {
		return false
	}
	errdetail.Set(ctx, fmt.Sprintf("现有%s %d 条", what, existing))
	return true
}
