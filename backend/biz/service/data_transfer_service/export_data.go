package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/excel"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgtype"
)

// 导出的硬上限。
//
// 没有上限时，一个指向大表的模板会把整表读进内存再拼成 xlsx —— 内存打满、
// 请求超时，而且 Excel 本身也打不开百万行的表。50000 行是"人还能用"的量级。
// 分批取是为了避免一次性 Query 把游标挂在连接上太久（大表全表扫描期间
// 这条连接一直被占着），同时让内存分配呈阶梯而不是一次性峰值。
const (
	maxExportRows   = 50000
	exportBatchRows = 5000
)

// ExportData 根据模板导出数据到 Excel
// 注意: 此方法直接流式输出文件，不返回 JSON 响应
// 返回 0 表示文件已直接发送，handler 应跳过 JSON 响应
func (s *DataTransferService) ExportData(ctx context.Context, c *app.RequestContext, req *data_transfer.ExportDataReq) (*data_transfer.ExportDataResp, int) {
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

	// 2.5 表 / 列白名单（纵深防御）：模板可能是在加白名单之前建的，
	// 也可能被直接改库，执行前必须再判一次，不能只信创建时的校验。
	if !isAllowedTransferTable(tpl.TableName) {
		return nil, code.InvalidRequest
	}

	// 3. 构建动态 SQL 查询
	selectFields := make([]string, 0, len(columns))
	// 按索引取指针遍历：ColumnDef 内嵌 protoimpl.MessageState（含 sync.Mutex），
	// `for _, col := range` 会按值拷贝并复制锁，go vet 明确告警。下同。
	for i := range columns {
		col := &columns[i]
		if !validateColumnField(col.Field) {
			return nil, code.InvalidRequest
		}
		selectFields = append(selectFields, col.Field)
	}
	if len(selectFields) == 0 {
		return nil, code.InvalidRequest
	}

	sb := pgq.Select(selectFields...).From(tpl.TableName)
	// 软删过滤只在表真有 deleted_at 时加：白名单里像 exchange_rates、
	// instance_metrics 这类表是硬删除的，无条件拼上 deleted_at IS NULL
	// 会直接报 42703（列不存在），整个导出功能在这些表上永远失败。
	if tableHasColumn(ctx, tpl.TableName, "deleted_at") {
		sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	}

	// 4. 应用模板预设过滤 + 请求运行时过滤
	//
	// 过滤字段必须落在本模板声明的列里：field 是直接拼进 SQL 的，
	// 而且"悄悄丢掉一个不认识的过滤条件"会让导出范围**变大**——
	// 用户以为只导了自己那一批，实际拿到全表。所以这里不再 continue 跳过，
	// 不合法就整个请求拒掉。
	allowedFilterFields := make(map[string]bool, len(columns))
	for i := range columns {
		allowedFilterFields[columns[i].Field] = true
	}
	var ok bool
	if sb, ok = applyFilters(sb, tpl.Filters, allowedFilterFields); !ok {
		return nil, code.InvalidRequest
	}
	if req.Filters != nil && *req.Filters != "" {
		if sb, ok = applyJSONFilters(sb, *req.Filters, allowedFilterFields); !ok {
			return nil, code.InvalidRequest
		}
	}

	// 5. 排序
	// SortBy 直接拼进 ORDER BY，必须白名单校验（列名 + 可选 ASC/DESC），
	// 否则管理员可经 ORDER BY 子查询做盲注外带数据。列名限定在本模板已声明的字段内。
	if order, valid := sanitizeSortBy(req.SortBy, columns); valid {
		sb = sb.OrderBy(order)
	} else if order, valid := sanitizeSortBy(ptrOf(string(tpl.SortBy)), columns); valid {
		sb = sb.OrderBy(order)
	} else {
		sb = sb.OrderBy("id DESC")
	}

	// 6. 分页：无论请求怎么传，总行数都不超过 maxExportRows
	want := maxExportRows
	if req.Limit != nil && *req.Limit > 0 && int(*req.Limit) < want {
		want = int(*req.Limit)
	}
	baseOffset := 0
	if req.Limit != nil && *req.Limit > 0 && req.Page != nil && *req.Page > 1 {
		// 用 int64 算再收口：page 和 limit 都是 int32，
		// (page-1)*limit 在 int32 里会溢出成负数，转 uint64 之后就是一个天文数字的
		// OFFSET，pg 直接报错。翻过头的页当空结果处理。
		off := (int64(*req.Page) - 1) * int64(*req.Limit)
		if off < 0 || off > int64(maxExportRows)*int64(maxExportRows) {
			return nil, code.InvalidRequest
		}
		baseOffset = int(off)
	}

	// 7. 构建 Excel 列定义
	excelCols := make([]excel.ColumnDef, len(columns))
	for i := range columns {
		col := &columns[i]
		excelCols[i] = excel.ColumnDef{
			Header: col.Header,
			Field:  col.Field,
			Width:  col.Width,
		}
	}

	// 8. 分批查询 + 流式写 Excel
	//
	// 分批查完先攒成一个 []map[string]any 再整体交给 excel.ExportMaps，
	// 分批就白分了：5 万行 × 20 列的那个切片本身就是几百 MB（每行一个 map，
	// 还带各自的 header 开销），excelize 的普通写入器又在内存里再存一份单元格对象
	// —— 两份叠加，一个导出请求就能把进程打到 OOM，并发两个直接翻倍。
	// 现在一行取出来就写出去（excel.StreamExportMaps 落磁盘临时文件），
	// 峰值内存只跟"一批"有关，不随总行数增长。
	var fetchCode int
	f, err := excel.StreamExportMaps(func(emit func(map[string]any) error) error {
		for fetched := 0; fetched < want; {
			batch := want - fetched
			if batch > exportBatchRows {
				batch = exportBatchRows
			}
			n, ec := fetchExportBatch(ctx, sb, baseOffset+fetched, batch, emit)
			if ec != 0 {
				fetchCode = ec
				return errExportAborted
			}
			fetched += n
			if n < batch {
				break // 数据取完了
			}
		}
		return nil
	}, excelCols, tpl.Name)
	if err != nil {
		if fetchCode != 0 {
			return nil, fetchCode
		}
		return nil, code.SystemError
	}

	// StreamWriter 把行写在系统临时目录的文件里，Close 负责删掉它们。
	// 不 Close 的话每次导出都在磁盘上留一份（5 万行几十 MB），几天就能把 /tmp 撑满。
	// defer 在 SendExcel 把内容写进响应之后才执行，顺序是对的。
	defer func() { _ = f.Close() }()

	// 9. 直接发送
	excel.SendExcel(c, f, tpl.Name+".xlsx")
	return nil, 0 // 文件已直接发送
}

// errExportAborted 只用来把 StreamExportMaps 的回调打断，真正的业务错误码
// 由调用方从 fetchCode 里取。哨兵值不外泄，也不会被当成 excelize 的错误。
var errExportAborted = errors.New("export aborted")

// fetchExportBatch 取一批数据逐行交给 emit，返回本批实际行数与错误码（0 表示成功）。
//
// 交给回调而不是往切片里塞：整个导出的峰值内存就取决于这里"同时活着几行"。
func fetchExportBatch(ctx context.Context, sb pgq.SelectBuilder, offset, limit int, emit func(map[string]any) error) (int, int) {
	q := sb.Limit(uint64(limit)).Offset(uint64(offset)) //nolint:gosec // offset/limit 均由上面夹逼过，非负
	sqlStr, args, err := q.SQL()
	if err != nil {
		return 0, code.SystemError
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return 0, code.DBQueryFailed
	}
	defer rows.Close()

	n := 0
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return n, code.DBQueryFailed
		}
		row := make(map[string]any, len(values))
		for i, fd := range rows.FieldDescriptions() {
			row[string(fd.Name)] = normalizeCell(values[i])
		}
		if werr := emit(row); werr != nil {
			// 写 xlsx 临时文件失败（磁盘满、权限）：继续取数没有意义。
			return n, code.SystemError
		}
		n++
	}
	// 游标中途出错（连接断开、超时）时 rows.Next 只是返回 false：
	// 不查 rows.Err 就会把"截断了一半的结果"当成完整导出交给用户。
	if err := rows.Err(); err != nil {
		return n, code.DBQueryFailed
	}
	return n, 0
}

// normalizeCell 把 pgx 回来的原始值转成"人能读"的单元格内容。
//
// rows.Values() 对 numeric 列给的是 pgtype.Numeric（一个带 *big.Int 和指数的结构体），
// 对 timestamptz 给的是 time.Time，对 bytea 给的是 []byte。这些值后面被
// excel.ExportMaps 用 fmt.Sprintf("%v") 拍平，于是金额导出来是
// "{+12345 -2 false 0 true}" 这种内部表示 —— 财务对账单直接作废。
// 这里在装配 row 的时候就把它们转成十进制串 / RFC3339 / 文本。
func normalizeCell(v any) any {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.Format(time.RFC3339)
	case pgtype.Numeric:
		return numericText(x)
	case *pgtype.Numeric:
		if x == nil {
			return ""
		}
		return numericText(*x)
	}
	return v
}

// numericText pgtype.Numeric → 十进制字符串（NULL 给空串）。
func numericText(n pgtype.Numeric) string {
	if !n.Valid {
		return ""
	}
	// Value() 走的是 pg 文本编码，结果就是库里那个十进制串，精度不丢。
	if dv, err := n.Value(); err == nil {
		if s, ok := dv.(string); ok {
			return s
		}
	}
	// 兜底：MarshalJSON 对 NaN/Infinity 会带引号，去掉即可。
	if b, err := n.MarshalJSON(); err == nil {
		return strings.Trim(string(b), `"`)
	}
	return ""
}

// applyFilters 应用 types.ANY 类型的过滤条件。第二个返回值为 false 表示条件非法。
func applyFilters(sb pgq.SelectBuilder, filters any, allowedFields map[string]bool) (pgq.SelectBuilder, bool) {
	if filters == nil {
		return sb, true
	}
	filtersStr := fmt.Sprintf("%v", filters)
	if filtersStr == "" || filtersStr == "null" || filtersStr == "<nil>" {
		return sb, true
	}
	return applyJSONFilters(sb, filtersStr, allowedFields)
}

// applyJSONFilters 应用 JSON 格式的过滤条件
// JSON 格式: [{"field": "status", "op": "=", "value": "active"}]
//
// field 必须同时满足：合法标识符、非敏感列、且是本模板声明过的列。
// 任一条不满足就整体判非法 —— 静默忽略会让过滤范围放宽，导出到不该导的数据。
func applyJSONFilters(sb pgq.SelectBuilder, filtersJSON string, allowedFields map[string]bool) (pgq.SelectBuilder, bool) {
	var filters []struct {
		Field string `json:"field"`
		Op    string `json:"op"`
		Value any    `json:"value"`
	}
	if err := sonic.UnmarshalString(filtersJSON, &filters); err != nil {
		return sb, false
	}

	allowedOps := map[string]bool{
		"=": true, "!=": true, ">": true, "<": true,
		">=": true, "<=": true, "LIKE": true, "ILIKE": true,
		"IS NULL": true, "IS NOT NULL": true,
	}

	for _, f := range filters {
		if !allowedOps[f.Op] {
			return sb, false
		}
		// 安全检查：合法标识符 + 非敏感列 + 模板已声明
		if !validateColumnField(f.Field) || !allowedFields[f.Field] {
			return sb, false
		}
		if f.Op == "IS NULL" || f.Op == "IS NOT NULL" {
			sb = sb.Where(pgq.Expr(fmt.Sprintf("%s %s", f.Field, f.Op)))
		} else {
			sb = sb.Where(pgq.Expr(fmt.Sprintf("%s %s ?", f.Field, f.Op), f.Value))
		}
	}

	return sb, true
}

// isValidFieldName 验证字段名是否安全（防止 SQL 注入）
func isValidFieldName(name string) bool {
	for _, c := range name {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return len(name) > 0
}

// sanitizeSortBy 校验并规整排序表达式，只接受 "<字段> [ASC|DESC]"，
// 且字段必须是本模板已声明的列之一。防止 SortBy 经 ORDER BY 注入子查询做盲注。
// 返回安全的排序子句与是否有效。
func sanitizeSortBy(sortBy *string, cols []data_transfer.ColumnDef) (string, bool) {
	if sortBy == nil {
		return "", false
	}
	s := strings.TrimSpace(*sortBy)
	if s == "" {
		return "", false
	}
	parts := strings.Fields(s)
	if len(parts) == 0 || len(parts) > 2 {
		return "", false
	}
	field := parts[0]
	if !isValidFieldName(field) {
		return "", false
	}
	// 字段必须在模板列白名单内
	allowed := false
	for i := range cols {
		if cols[i].Field == field {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", false
	}
	dir := "ASC"
	if len(parts) == 2 {
		switch strings.ToUpper(parts[1]) {
		case "ASC":
			dir = "ASC"
		case "DESC":
			dir = "DESC"
		default:
			return "", false
		}
	}
	return field + " " + dir, true
}

func ptrOf(s string) *string { return &s }
