package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

// GetTableSchema 查询指定表的列结构信息
func (s *DataTransferService) GetTableSchema(ctx context.Context, c *app.RequestContext, req *data_transfer.GetTableSchemaReq) (*data_transfer.GetTableSchemaResp, int) {
	// 安全检查：表名必须是合法标识符，且落在导入导出白名单内 ——
	// 这个接口是模板编辑器的字段选择器数据源，放开它等于把 admins /
	// api_keys 的列结构（连同注释）直接摊给调用方。
	if !isAllowedTransferTable(req.TableName) {
		return nil, code.InvalidRequest
	}

	query := `SELECT
		c.column_name,
		c.data_type,
		c.is_nullable = 'YES' as is_nullable,
		COALESCE(
			(SELECT true FROM information_schema.table_constraints tc
			 JOIN information_schema.key_column_usage kcu ON tc.constraint_name = kcu.constraint_name
			 WHERE tc.table_name = c.table_name AND tc.constraint_type = 'PRIMARY KEY'
			 AND kcu.column_name = c.column_name LIMIT 1),
			false
		) as is_pk,
		COALESCE(pgd.description, '') as comment
	FROM information_schema.columns c
	LEFT JOIN pg_catalog.pg_statio_all_tables st
		ON st.schemaname = c.table_schema AND st.relname = c.table_name
	LEFT JOIN pg_catalog.pg_description pgd
		ON pgd.objoid = st.relid AND pgd.objsubid = c.ordinal_position
	WHERE c.table_schema = 'public' AND c.table_name = $1
	ORDER BY c.ordinal_position`

	rows, err := globals.DB.Pool.Query(ctx, query, req.TableName)
	if err != nil {
		return nil, code.DBQueryFailed
	}
	defer rows.Close()

	resp := &data_transfer.GetTableSchemaResp{
		TableName: req.TableName,
		Columns:   make([]*data_transfer.TableColumnInfo, 0),
	}

	for rows.Next() {
		var col data_transfer.TableColumnInfo
		if err := rows.Scan(&col.ColumnName, &col.DataType, &col.IsNullable, &col.IsPk, &col.Comment); err != nil {
			return nil, code.DBQueryFailed
		}
		resp.Columns = append(resp.Columns, &col)
	}

	if err := rows.Err(); err != nil {
		return nil, code.DBQueryFailed
	}

	return resp, code.Success
}
