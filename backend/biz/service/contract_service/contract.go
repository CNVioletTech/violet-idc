// Package contract_service 电子合同：订单支付成功后按模板生成待签合同，
// 租户在线点击签署（记录时间/IP/UA 留痕）。
//
// 模板：优先 storage/contract_template.txt（部署可覆盖），否则内置默认。支持变量：
// {{tenant_name}} {{order_no}} {{products}} {{amount}} {{date}} {{contract_no}}
package contract_service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// defaultTemplate 未配置 contract.template 时的内置模板。
const defaultTemplate = `云服务采购协议

合同编号：{{contract_no}}
甲方（客户）：{{tenant_name}}
乙方（服务方）：本平台运营方
签署日期：{{date}}

一、服务内容
甲方通过订单 {{order_no}} 采购以下云服务：{{products}}，订单金额 {{amount}} 元。

二、服务与费用
1. 乙方按订单约定的规格与周期提供服务；费用按平台计费规则结算。
2. 甲方逾期未付费的，乙方有权按平台催收规则暂停或终止服务。

三、数据与安全
1. 甲方对其存放于服务中的数据内容的合法性负责。
2. 乙方对服务可用性与数据隔离承担平台服务条款约定的义务。

四、其他
本协议为电子协议，甲方在线点击"同意并签署"即视为签署生效，
与书面签署具有同等效力。`

// GenerateForOrder 为已支付订单生成待签合同（按 order_id 幂等，重复调用跳过）。
// 失败只记日志，不阻塞支付/开通主流程。
func GenerateForOrder(ctx context.Context, orderID int64) {
	if orderID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	var (
		tenantID   int64
		orderNo    string
		amount     string
		tenantName string
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT o.tenant_id, o.order_no, o.payable_amount::numeric::text, COALESCE(t.name, '')
		FROM orders o JOIN tenants t ON t.id = o.tenant_id
		WHERE o.id = $1`, orderID).Scan(&tenantID, &orderNo, &amount, &tenantName)
	if err != nil {
		hlog.CtxWarnf(ctx, "contract: load order %d failed: %v", orderID, err)
		return
	}
	var products string
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT string_agg(product_name, '、') FROM order_items WHERE order_id = $1`, orderID).Scan(&products)

	// 模板可用部署文件覆盖（config 表 value 列仅 64 字符放不下全文）
	tpl := defaultTemplate
	if raw, err := os.ReadFile("storage/contract_template.txt"); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		tpl = string(raw)
	}

	contractNo := fmt.Sprintf("CT%s%06d", time.Now().Format("20060102"), orderID%1000000)
	content := strings.NewReplacer(
		"{{contract_no}}", contractNo,
		"{{tenant_name}}", tenantName,
		"{{order_no}}", orderNo,
		"{{products}}", products,
		"{{amount}}", amount,
		"{{date}}", time.Now().Format("2006-01-02"),
	).Replace(tpl)

	// ON CONFLICT (order_id) DO NOTHING：支付重试/事件重放不会生成第二份
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO contracts (tenant_id, order_id, contract_no, title, content, status, created_at)
		VALUES ($1, $2, $3, $4, $5, 0, NOW())
		ON CONFLICT (order_id) DO NOTHING`,
		tenantID, orderID, contractNo, "云服务采购协议 "+orderNo, content); err != nil {
		hlog.CtxWarnf(ctx, "contract: create for order %d failed: %v", orderID, err)
		return
	}
	hlog.CtxInfof(ctx, "contract: generated for order %d (%s)", orderID, contractNo)
}

// contracts.status 取值：0 待签署，1 已签署。
const (
	contractStatusPending int16 = 0
	contractStatusSigned  int16 = 1
)

// Sign 租户签署合同（归属校验 + 幂等：已签直接成功）。
func Sign(ctx context.Context, tenantID, contractID int64, ip, ua string) int {
	if tenantID <= 0 || contractID <= 0 {
		return code.NotFound
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE contracts
		SET status = 1, signed_at = NOW(), sign_ip = $3, sign_ua = LEFT($4, 250)
		WHERE id = $1 AND tenant_id = $2 AND status = $5`, contractID, tenantID, ip, ua, contractStatusPending)
	if err != nil {
		return code.UpdateFailed
	}
	if tag.RowsAffected() == 0 {
		// 没更新到行，只有三种可能：合同不存在 / 不属于该租户 / 状态不是"待签署"。
		// 查一次把它们区分开。
		var status int16
		if err := globals.DB.Pool.QueryRow(ctx,
			`SELECT status FROM contracts WHERE id = $1 AND tenant_id = $2`,
			contractID, tenantID).Scan(&status); err != nil {
			return code.NotFound
		}
		// 只有"已签署"才是幂等成功（重复点提交、前端重试）。
		// 原来这里对任何状态都返回 Success：一份已作废/已终止的合同点签署，
		// 接口回成功、库里什么都没变，用户界面显示"签署完成"——
		// 一份根本没生效的合同被当成签过了，事后对不上账也说不清。
		if status != contractStatusSigned {
			hlog.CtxWarnf(ctx, "contract: sign rejected, contract=%d tenant=%d status=%d",
				contractID, tenantID, status)
			return code.UpdateFailed
		}
	}
	return code.Success
}
