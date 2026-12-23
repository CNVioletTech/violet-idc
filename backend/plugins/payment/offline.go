package payment

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// offlinePlugin 对公转账（线下汇款）。
//
// 无网关回调：用户按指引把款打到平台对公账户并上传水单，
// 由财务在管理端「收款确认」核对后手工确认到账（走 payment_service.ConfirmPayment，
// 复用与网关回调相同的入账/开通链路）。
type offlinePlugin struct{}

func (offlinePlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		Name:        "offline",
		Type:        plugin.TypePayment,
		Title:       "对公转账",
		Version:     "1.0.1",
		Description: "线下银行转账/对公汇款：展示收款账户与转账备注，用户上传水单，财务人工确认到账",
		ConfigSchema: []plugin.ConfigField{
			{Key: "account_name", Label: "收款户名", Type: plugin.FieldText, Required: true},
			{Key: "account_no", Label: "收款账号", Type: plugin.FieldText, Required: true},
			{Key: "bank_name", Label: "开户行", Type: plugin.FieldText, Required: true},
			{Key: "bank_branch", Label: "支行名称", Type: plugin.FieldText},
			{Key: "notice", Label: "附加说明", Type: plugin.FieldTextarea,
				Help: "如到账时间、发票开具说明等，展示在付款指引下方"},
		},
	}
}

func (offlinePlugin) cfg() map[string]string {
	if globals.PluginManager == nil {
		return map[string]string{}
	}
	return globals.PluginManager.Config("offline")
}

// CreatePayment 生成付款指引（不产生任何网关请求）。
// 转账备注固定为支付单号，便于财务对账时定位。
func (p offlinePlugin) CreatePayment(ctx context.Context, req plugin.PaymentRequest) (*plugin.PaymentResult, error) {
	c := p.cfg()
	unit := amountUnit(req.Currency)
	var b strings.Builder
	if strings.TrimSpace(c["account_no"]) == "" {
		// 作为兜底渠道时后台可能从没配过收款账户：不报错，先让用户拿到支付单号去联系客服，
		// 财务收到款后照常在管理端确认到账
		fmt.Fprintf(&b, "平台暂未公布收款账户，请联系客服获取转账信息。\n")
		fmt.Fprintf(&b, "转账金额：%s %s\n", req.Amount, unit)
		fmt.Fprintf(&b, "转账备注：%s（务必填写，否则无法核对）", req.OutTradeNo)
		if n := strings.TrimSpace(c["notice"]); n != "" {
			fmt.Fprintf(&b, "\n\n%s", n)
		}
		return &plugin.PaymentResult{Instructions: b.String(), Manual: true}, nil
	}
	fmt.Fprintf(&b, "收款户名：%s\n", c["account_name"])
	fmt.Fprintf(&b, "收款账号：%s\n", c["account_no"])
	fmt.Fprintf(&b, "开 户 行：%s", c["bank_name"])
	if br := strings.TrimSpace(c["bank_branch"]); br != "" {
		fmt.Fprintf(&b, " %s", br)
	}
	fmt.Fprintf(&b, "\n转账金额：%s %s\n", req.Amount, unit)
	fmt.Fprintf(&b, "转账备注：%s（务必填写，否则无法自动核对）", req.OutTradeNo)
	if n := strings.TrimSpace(c["notice"]); n != "" {
		fmt.Fprintf(&b, "\n\n%s", n)
	}
	return &plugin.PaymentResult{Instructions: b.String(), Manual: true}, nil
}

// VerifyCallback 线下渠道无网关回调。
func (offlinePlugin) VerifyCallback(ctx context.Context, cb plugin.CallbackData) (*plugin.PaymentNotify, error) {
	return nil, errors.New("offline: 线下转账无网关回调，请在管理端确认收款")
}

// Refund 线下原路退回由财务操作，此处只记录退款单，不调用网关。
func (offlinePlugin) Refund(ctx context.Context, req plugin.RefundRequest) (string, error) {
	return "offline-" + req.RefundNo, nil
}

// RefundIsManual 钱要财务自己转回去（见 plugin.ManualRefund）。
func (offlinePlugin) RefundIsManual() bool { return true }

// Query 线下渠道无法查单，始终返回未支付（以人工确认为准）。
func (offlinePlugin) Query(ctx context.Context, outTradeNo string) (*plugin.PaymentQueryResult, error) {
	return &plugin.PaymentQueryResult{Paid: false}, nil
}

func init() { plugin.Register(offlinePlugin{}) }
