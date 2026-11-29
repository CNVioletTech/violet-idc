package data_transfer_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
)

// 导入导出的表 / 列白名单（D-04）。
//
// 模板里的 table_name 和 columns[].field 会被直接拼进 SQL（SELECT 列、INSERT 表名），
// 而模板本身是管理端可自由创建的。以前只在过滤条件那一层做了 isValidFieldName，
// 表名和列名完全没校验 —— 一个管理员（或任何拿到管理端令牌的人）可以建一个指向
// admins / api_keys / asset_accounts 的模板，把口令哈希、密钥、余额整表导出，
// 或者往 roles / menus 里插数据完成提权。
//
// 这里加两道硬约束，都写死在服务端、不受模板内容影响：
//  1. 表白名单：只放业务数据表，绝不含账号 / 权限 / 密钥 / 资金账户类表；
//  2. 敏感列名黑名单：口令、密钥、令牌、证件号、余额、角色与租户归属一律拒绝。

// allowedTransferTables 允许通过数据导入导出模板访问的表。
//
// 新增表前先问一句：这张表泄露或被写入后，能不能拿到别人的凭据、权限或钱？
// 只要沾边就不要加。账号（admins/users）、权限（roles/menus/menu_forms）、
// 密钥（api_keys/oauth_*）、资金（asset_accounts/asset_transactions/
// transaction_records/payments/refunds/withdrawals）、实名（real/
// real_name_verifications/tenants）与风控日志一律不在名单内。
var allowedTransferTables = map[string]bool{
	// 商品与规格
	"products": true, "product_categories": true, "product_addons": true,
	"spec_templates": true, "spec_options": true,
	// 计价
	"pricing_plans": true, "pricing_items": true, "pricing_tiers": true,
	// 交易单据（不含支付/退款流水）
	"orders": true, "order_items": true,
	"invoices": true, "invoice_items": true, "invoice_titles": true,
	"fapiao_requests": true,
	// 实例与用量
	"service_instances": true, "service_instance_configs": true,
	"usage_records": true, "instance_metrics": true,
	// 营销
	"coupons": true, "coupon_templates": true, "promotion_campaigns": true,
	// 工单与知识库
	"tickets": true, "ticket_replies": true, "ticket_categories": true,
	"kb_articles": true, "announcements": true,
	// 官网内容
	"site_articles": true, "site_banners": true, "site_solutions": true,
	// 资源目录
	"cloud_resource_types": true, "resource_pools": true,
	"resource_domains": true, "resource_instances": true,
	// 基础配置类
	"currencies": true, "exchange_rates": true, "tax_rates": true,
	"membership_levels": true, "icp_filings": true,
}

// sensitiveColumnHints 敏感列名片段（小写子串匹配）。命中即拒绝（导入导出都不放行）。
var sensitiveColumnHints = []string{
	"password", "passwd", "secret", "token", "salt",
	"api_key", "access_key", "private_key", "signature",
	"id_card", "cert_no", "kyc", "r_kyc",
	"balance", "role_id",
}

// serverInjectedColumns 归属类列：**可导出、不可导入**。
//
// 以前 tenant_id 和口令、密钥一起挂在 sensitiveColumnHints 里，代价是它在导出侧
// 也被一并拦掉——运营导一份工单/订单明细，最关键的"这条属于哪个租户"反而没有，
// 表格拿出去没法用。真正的风险只在**写入**方向：让导入文件自己指定 tenant_id，
// 一次导入就能把数据塞进任意租户名下。所以拆成两类：读随列走，写由服务端注入。
//
// id / created_by / user_id 同理，而且比 tenant_id 更硬：
//   - id 是自增主键，让导入文件指定它等于允许覆盖/占位任意主键，
//     还能把序列推到已有行前面，之后每次插入都撞唯一约束；
//   - created_by / user_id 是"这条数据算谁的"，由文件指定就能把订单、
//     工单、优惠券伪造到任意用户名下（配合 tenant_id 一起才算堵死）。
//
// 这几列在导入侧被直接跳过（不进 INSERT 列清单），由数据库默认值 /
// 服务端注入决定；导出侧不受影响，照常可以带出去。
var serverInjectedColumns = map[string]bool{
	"tenant_id":  true,
	"id":         true,
	"created_by": true,
	"user_id":    true,
}

// isServerInjectedColumn 该列的值是否只能由服务端决定（导入时忽略文件里的值）。
func isServerInjectedColumn(field string) bool {
	return serverInjectedColumns[strings.ToLower(strings.TrimSpace(field))]
}

// isAllowedTransferTable 表名必须是标识符且落在白名单里。
func isAllowedTransferTable(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	if !isValidFieldName(n) {
		return false
	}
	return allowedTransferTables[n]
}

// isSensitiveColumn 列名是否命中敏感片段。
func isSensitiveColumn(field string) bool {
	f := strings.ToLower(strings.TrimSpace(field))
	for _, h := range sensitiveColumnHints {
		if strings.Contains(f, h) {
			return true
		}
	}
	return false
}

// validateColumnField 单个列名：合法标识符 + 非敏感。
func validateColumnField(field string) bool {
	return isValidFieldName(field) && !isSensitiveColumn(field)
}

// validateTemplateColumns 校验模板的 columns JSON（每个 field / import_field）。
func validateTemplateColumns(columnsJSON string) bool {
	if strings.TrimSpace(columnsJSON) == "" {
		return false
	}
	var cols []data_transfer.ColumnDef
	if err := sonic.UnmarshalString(columnsJSON, &cols); err != nil {
		return false
	}
	if len(cols) == 0 {
		return false
	}
	for i := range cols {
		if !validateColumnField(cols[i].Field) {
			return false
		}
		if cols[i].ImportField != "" && !validateColumnField(cols[i].ImportField) {
			return false
		}
	}
	return true
}

// tableHasColumn 目标表是否存在某列（用于导入时强制注入 tenant_id）。
//
// 表名/列名必须先 ToLower 再查：information_schema 存的是 PostgreSQL 规范化之后的
// 小写标识符（未加引号的 `CREATE TABLE Orders` 落库就是 orders），而模板里的
// table_name 是人手填的，"Orders" / "ORDERS" 都可能。不归一的话这条查询返回
// false —— 于是 tenant_id 注入这一步被静默跳过，导入的数据不带租户归属，
// 白名单表的租户隔离就在这里破了。isAllowedTransferTable 用的也是同一套归一。
func tableHasColumn(ctx context.Context, table, column string) bool {
	t := strings.ToLower(strings.TrimSpace(table))
	col := strings.ToLower(strings.TrimSpace(column))
	if !isValidFieldName(t) || !isValidFieldName(col) {
		return false
	}
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM information_schema.columns
		   WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`,
		t, col).Scan(&exists); err != nil {
		return false
	}
	return exists
}

// templateColumnsJSON 把模板的 columns 列还原成 JSON 文本。
//
// columns 是 jsonb 列，扫进 types.ANY（= any）之后拿到的是 pgx 反序列化出来的
// []any / map[string]any，**不是** JSON 字符串。三处调用点此前一律写
// fmt.Sprintf("%v", tpl.Columns)，得到的是 Go 的调试打印形式
// `[map[field:name header:名称]]` —— 它不是 JSON，sonic 一解就报错，
// 于是导出 / 导入预览 / 导入确认三条路径对**所有**模板都返回 InvalidRequest，
// 整个数据传输功能是死的。
//
// string / []byte 分支留给历史数据：早期 UpdateTemplate 把请求里的 JSON 字符串
// 原样塞进 jsonb，存成了被再包一层的字符串。
func templateColumnsJSON(v types.ANY) string {
	switch c := v.(type) {
	case nil:
		return ""
	case string:
		return c
	case []byte:
		return string(c)
	}
	b, err := sonic.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
