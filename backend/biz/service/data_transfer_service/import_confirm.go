package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/htmlsan"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
)

// ImportConfirm 确认导入数据，执行批量 INSERT
func (s *DataTransferService) ImportConfirm(ctx context.Context, c *app.RequestContext, req *data_transfer.ImportConfirmReq) (*data_transfer.ImportConfirmResp, int) {
	var resp data_transfer.ImportConfirmResp

	// 1. 加载模板
	tpl := s.templateRepo.FindByID(ctx, req.TemplateId)
	if tpl == nil {
		return nil, code.NotFound
	}

	// 2. 解析列定义
	var columns []data_transfer.ColumnDef
	columnsJSON := templateColumnsJSON(tpl.Columns)
	if err := sonic.UnmarshalString(columnsJSON, &columns); err != nil {
		return nil, code.InvalidRequest
	}

	// 3. 解析导入数据
	var rows []map[string]string
	if err := sonic.UnmarshalString(req.Data, &rows); err != nil {
		return nil, code.InvalidRequest
	}

	if len(rows) == 0 {
		resp.Msg = "无数据需要导入"
		return &resp, code.Success
	}
	// 行数上限与预览一致：确认接口是可以绕过预览直接调的，
	// 上限只写在预览那边等于没写——一个几十万行的 JSON body
	// 会在这里逐行 INSERT，把连接池和事务日志一起拖垮。
	if len(rows) > maxImportRows {
		resp.Msg = fmt.Sprintf("单次导入最多 %d 行，请拆分后重试", maxImportRows)
		return &resp, code.FileTooLarge
	}

	// 3.5 表白名单（纵深防御）：模板可能建于加白名单之前，执行前必须再判一次。
	if !isAllowedTransferTable(tpl.TableName) {
		return nil, code.InvalidRequest
	}

	// 4. 确定导入字段列表
	importFields := make([]string, 0, len(columns))
	// 索引取指针：ColumnDef 内嵌 protoimpl.MessageState（含 sync.Mutex），按值遍历会复制锁。
	for i := range columns {
		col := &columns[i]
		fieldName := col.Field
		if col.ImportField != "" {
			fieldName = col.ImportField
		}
		// 敏感列（口令/密钥/证件号/余额/role_id）一律不接受来自文件的值；
		// 归属列（tenant_id）同样不接受——它由服务端在下面显式注入。
		if !validateColumnField(fieldName) || isServerInjectedColumn(fieldName) {
			continue
		}
		importFields = append(importFields, fieldName)
	}
	if len(importFields) == 0 {
		return nil, code.InvalidRequest
	}

	// 4.5 归属列强制由服务端注入：目标表带 tenant_id 时，值只能来自请求里显式声明的
	// 那一个租户，绝不能由导入文件逐行指定（否则一次导入就能把数据塞进任意租户名下）。
	//
	// 这里取的是**请求体里的 tenant_id**，不是登录态推导出来的租户：本接口挂在
	// /api/v1/admin/data 下，调用者是平台管理员、本身不属于任何业务租户，
	// 按登录态推导只会永远取不到值。管理员必须自己说清楚"这批数据导给谁"。
	var injectTenantID int64
	injectTenant := tableHasColumn(ctx, tpl.TableName, "tenant_id")
	if injectTenant {
		tid, ok := requestedTenantID(c)
		if !ok {
			hlog.CtxWarnf(ctx, "ImportConfirm 拒绝：目标表 %s 带 tenant_id，但请求未指定", tpl.TableName)
			resp.Msg = "目标表按租户隔离，请在请求体中指定 tenant_id（归属租户）"
			return &resp, code.InvalidRequest
		}
		if !tenantAlive(ctx, tid) {
			hlog.CtxWarnf(ctx, "ImportConfirm 拒绝：tenant_id=%d 不存在或已删除", tid)
			resp.Msg = fmt.Sprintf("租户 %d 不存在或已删除", tid)
			return &resp, code.InvalidRequest
		}
		injectTenantID = tid
		importFields = append(importFields, "tenant_id")
	}

	// 4.6 官网内容表的净化规则（正文 HTML / 链接列）。
	// 表不在名单里时 rule 为 nil，逐行判断时直接跳过。
	rule := siteSanitizeRules[strings.ToLower(strings.TrimSpace(tpl.TableName))]

	// 5. 逐行插入（带错误收集）
	var successCount, failCount int32
	var errors []string
	rowLabel := excelRowLabels(c, len(rows))

	for rowIdx, row := range rows {
		// 官网内容表的富文本/链接列必须过和后台表单同一套净化器，
		// 否则导入就是一条绕过 XSS 防护的旁路（详见 siteSanitizeRules 注释）。
		if rule != nil {
			if err := sanitizeSiteRow(rule, row); err != nil {
				failCount++
				hlog.CtxWarnf(ctx, "ImportConfirm 第 %d 行净化拒绝 table=%s: %v", rowIdx+1, tpl.TableName, err)
				errors = append(errors, fmt.Sprintf("%s: %v", rowLabel(rowIdx), err))
				continue
			}
		}
		values := make([]any, 0, len(importFields))
		for _, field := range importFields {
			if injectTenant && field == "tenant_id" {
				values = append(values, injectTenantID)
				continue
			}
			val, ok := row[field]
			if !ok || val == "" {
				values = append(values, nil)
			} else {
				values = append(values, val)
			}
		}

		ib := pgq.Insert(tpl.TableName).Columns(importFields...).Values(values...)
		sqlStr, args, err := ib.SQL()
		if err != nil {
			failCount++
			hlog.CtxErrorf(ctx, "ImportConfirm 第 %d 行构建 SQL 失败 table=%s: %v", rowIdx+1, tpl.TableName, err)
			errors = append(errors, rowLabel(rowIdx)+": 数据格式无法导入")
			continue
		}

		_, err = globals.DB.Pool.Exec(ctx, sqlStr, args...)
		if err != nil {
			failCount++
			// 原始 PG 错误只进服务端日志：它会带上表名、列名、约束名、
			// 有时还有触发冲突的那个值——等于把库结构和别人的数据一起
			// 回显到导入结果页上。回给前端的是一句用户能据以行动的话。
			hlog.CtxWarnf(ctx, "ImportConfirm 第 %d 行写入失败 table=%s: %v", rowIdx+1, tpl.TableName, err)
			errMsg := err.Error()
			switch {
			case strings.Contains(errMsg, "unique"), strings.Contains(errMsg, "duplicate"):
				errors = append(errors, rowLabel(rowIdx)+": 数据重复")
			case strings.Contains(errMsg, "violates"):
				errors = append(errors, rowLabel(rowIdx)+": 约束校验失败")
			default:
				errors = append(errors, rowLabel(rowIdx)+": 写入失败，请核对该行数据")
			}
			continue
		}

		successCount++
	}

	resp.Msg = fmt.Sprintf("导入完成: 成功 %d 条, 失败 %d 条", successCount, failCount)
	resp.SuccessCount = successCount
	resp.FailCount = failCount
	resp.Errors = errors

	// 一行都没写进去就是失败。写进去一部分的仍回成功码：回失败的话页面只剩一句话，
	// 看不到已经写进去几行，整份重来又会全部撞上「数据重复」。
	if successCount == 0 {
		errdetail.Set(ctx, fmt.Sprintf("%d 行都没写进去，%s", failCount, errors[0]))
		return &resp, code.FileImportNoneWritten
	}
	return &resp, code.Success
}

// excelRowLabels 失败明细里怎么称呼第 i 条数据。
//
// 页面会把预览标错的行先去掉再提交，所以「提交的第几条」和 Excel 里的行号对不上。
// 页面在请求体里带上 row_numbers（和 data 逐条对应，取自预览返回的 row_number）就用它；
// 没带或对不上数的，写成「提交的第 N 行」，不冒充 Excel 行号。
// 字段从请求体直接读的原因同 requestedTenantID。
func excelRowLabels(c *app.RequestContext, n int) func(i int) string {
	var body struct {
		RowNumbers []int `json:"row_numbers"`
	}
	if c != nil {
		_ = sonic.Unmarshal(c.Request.Body(), &body)
	}
	return func(i int) string {
		if len(body.RowNumbers) == n && body.RowNumbers[i] > 0 {
			return fmt.Sprintf("第 %d 行", body.RowNumbers[i])
		}
		return fmt.Sprintf("提交的第 %d 行", i+1)
	}
}

// requestedTenantID 取请求里显式声明的归属租户。
//
// 参数名固定为 tenant_id，优先从 JSON 请求体读（本接口是 application/json），
// 再退到表单 / 查询串。之所以不走 req 结构体：ImportConfirmReq 由 hz 从
// idl/hertz/data_transfer/data_transfer.proto 生成，目前没有这个字段。
// 补 proto（`int64 tenant_id = 3 [(api.body) = "tenant_id"];`）并用 hz 重新生成后，
// 这里可以直接换成 req.TenantId —— 但手改 *.pb.go 加字段会与 protoimpl 的
// 描述符对不上、init 阶段直接 panic，所以在重新生成之前只能这样读。
func requestedTenantID(c *app.RequestContext) (int64, bool) {
	if c == nil {
		return 0, false
	}
	var body struct {
		TenantID json.Number `json:"tenant_id"`
	}
	if raw := c.Request.Body(); len(raw) > 0 {
		if err := sonic.Unmarshal(raw, &body); err == nil && body.TenantID != "" {
			if v, err := body.TenantID.Int64(); err == nil && v > 0 {
				return v, true
			}
		}
	}
	for _, raw := range []string{c.PostForm("tenant_id"), c.Query("tenant_id")} {
		if v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && v > 0 {
			return v, true
		}
	}
	return 0, false
}

// tenantAlive 租户存在且未被软删。
// 不校验的话，一个打错的 tenant_id 会造出一整批谁也看不到的孤儿数据。
func tenantAlive(ctx context.Context, tenantID int64) bool {
	if tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tenants WHERE id = $1 AND deleted_at IS NULL)`,
		tenantID).Scan(&exists); err != nil {
		hlog.CtxErrorf(ctx, "ImportConfirm 校验租户 %d 失败: %v", tenantID, err)
		return false
	}
	return exists
}

// ---------- 官网内容表的输入净化 ----------

// siteSanitizeRule 一张官网内容表里需要净化的列。
type siteSanitizeRule struct {
	html  []string // 富文本列：按白名单重写（结果覆盖原值）
	link  []string // 跳转链接列：只允许 http(s) 与站内相对路径
	asset []string // 图片地址列：同上，另外允许 data:image/*
}

// siteSanitizeRules 三张官网内容表的净化规则。
//
// 为什么必须有这一段：site_articles / site_banners / site_solutions 的内容会被
// **原样渲染到公开官网**上，后台表单那一侧早就在写入时做了净化
// （biz/handler/sitecms/admin.go）。但这三张表同时也在数据导入的白名单里
// （table_guard.go），而导入走的是另一条路径 —— 也就是说，一段
// `<script>` 或 `javascript:` 链接从后台存不进去，换成上传一个 xlsx 就进去了，
// 净化器等于形同虚设。
//
// 列的选取与后台表单**逐条对齐**，不多不少：多净化会把纯文本里的 & < 转义得
// 面目全非，少净化就是留个洞。规则本体在 pkg/htmlsan（service 层不 import
// handler 包，见那个包的注释）。
var siteSanitizeRules = map[string]*siteSanitizeRule{
	// 正文是 HTML；封面图按图片地址判
	"site_articles": {html: []string{"content"}, asset: []string{"cover_url"}},
	// 首屏轮播：按钮链接 + 背景图
	"site_banners": {link: []string{"btn_link"}, asset: []string{"image_url"}},
	// 解决方案：配图。description 是纯文本（后台表单也不做 HTML 净化），
	// 在这里擅自跑一遍 SanitizeHTML 只会把正常文案里的 & < 转义掉。
	"site_solutions": {asset: []string{"image_url"}},
}

// sanitizeSiteRow 就地净化一行导入数据。
//
// 富文本列：净化结果覆盖原值（与后台表单一致，是"改写"而不是"拒绝"——
// 用户粘贴的正文里混进一个不认识的标签是常态，整行拒掉太糙）。
// 链接列：不合规直接**拒绝整行**。链接不能"改写成安全的样子"，
// 悄悄把它清空会让人以为导入成功了，点下去才发现按钮没反应。
func sanitizeSiteRow(rule *siteSanitizeRule, row map[string]string) error {
	for _, col := range rule.html {
		if v, ok := row[col]; ok && v != "" {
			row[col] = htmlsan.SanitizeHTML(v)
		}
	}
	for _, col := range rule.link {
		if v, ok := row[col]; ok && !htmlsan.SafeLink(v) {
			return fmt.Errorf("%s 只允许 http/https 或站内相对路径", col)
		}
	}
	for _, col := range rule.asset {
		if v, ok := row[col]; ok && !htmlsan.SafeAssetURL(v) {
			return fmt.Errorf("%s 只允许 http/https、站内相对路径或 data:image", col)
		}
	}
	return nil
}
