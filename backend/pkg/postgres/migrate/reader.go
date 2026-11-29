package migrate

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SchemaReader reads database schema information
type SchemaReader struct {
	pool *pgxpool.Pool
}

// NewSchemaReader creates a new schema reader
func NewSchemaReader(pool *pgxpool.Pool) *SchemaReader {
	return &SchemaReader{pool: pool}
}

// TableExists checks if a table exists in the database
func (sr *SchemaReader) TableExists(ctx context.Context, schema, tableName string) (bool, error) {
	var exists bool
	err := sr.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT FROM information_schema.tables
			WHERE table_schema = $1 AND table_name = $2
		)
	`, schema, tableName).Scan(&exists)
	return exists, err
}

// GetTableColumns reads all columns for a table
func (sr *SchemaReader) GetTableColumns(ctx context.Context, schema, tableName string) ([]ColumnMeta, error) {
	query := `
		SELECT
			c.column_name,
			CASE
				WHEN c.data_type = 'ARRAY' THEN 
					CASE
						WHEN c.udt_name = '_int8' THEN 'bigint[]'
						WHEN c.udt_name = '_int4' THEN 'integer[]'
						WHEN c.udt_name = '_int2' THEN 'smallint[]'
						WHEN c.udt_name = '_text' THEN 'text[]'
						WHEN c.udt_name = '_varchar' THEN 'varchar[]'
						WHEN c.udt_name = '_bool' THEN 'boolean[]'
						WHEN c.udt_name = '_float8' THEN 'double precision[]'
						WHEN c.udt_name = '_float4' THEN 'real[]'
						ELSE c.udt_name
					END
				WHEN c.data_type = 'character varying' THEN 'varchar(' || c.character_maximum_length || ')'
				WHEN c.data_type = 'character' THEN 'char(' || c.character_maximum_length || ')'
				WHEN c.data_type = 'numeric' AND c.numeric_precision IS NOT NULL THEN
					'numeric(' || c.numeric_precision || ',' || COALESCE(c.numeric_scale, 0) || ')'
				ELSE c.data_type
			END as data_type,
			c.is_nullable,
			c.column_default,
			COALESCE(pgd.description, '') as comment,
			CASE WHEN pk.column_name IS NOT NULL THEN true ELSE false END as is_pk,
			CASE 
				WHEN c.is_identity = 'YES' THEN true
				WHEN c.column_default LIKE 'nextval%' THEN true
				ELSE false 
			END as is_auto
		FROM information_schema.columns c
		LEFT JOIN pg_catalog.pg_statio_all_tables st ON c.table_schema = st.schemaname AND c.table_name = st.relname
		LEFT JOIN pg_catalog.pg_description pgd ON st.relid = pgd.objoid AND c.ordinal_position = pgd.objsubid
		LEFT JOIN (
			SELECT ku.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage ku ON tc.constraint_name = ku.constraint_name
			WHERE tc.constraint_type = 'PRIMARY KEY' AND tc.table_schema = $1 AND tc.table_name = $2
		) pk ON c.column_name = pk.column_name
		WHERE c.table_schema = $1 AND c.table_name = $2
		ORDER BY c.ordinal_position
	`

	rows, err := sr.pool.Query(ctx, query, schema, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var columns []ColumnMeta
	for rows.Next() {
		var col ColumnMeta
		var isNullable string
		var defaultVal *string
		err := rows.Scan(
			&col.Name,
			&col.Type,
			&isNullable,
			&defaultVal,
			&col.Comment,
			&col.IsPK,
			&col.IsAuto,
		)
		if err != nil {
			return nil, err
		}

		col.NotNull = isNullable == "NO"
		if defaultVal != nil {
			col.Default = *defaultVal
		}

		columns = append(columns, col)
	}

	return columns, rows.Err()
}

// GetTableIndexes reads all indexes for a table
func (sr *SchemaReader) GetTableIndexes(ctx context.Context, schema, tableName string) ([]IndexMeta, error) {
	query := `
		SELECT
			i.indexname as index_name,
			a.attname as column_name,
			ix.indisunique as is_unique,
			am.amname as index_method,
			pg_get_expr(ix.indpred, ix.indrelid) as where_clause,
			COALESCE(obj_description(ix.indexrelid, 'pg_class'), '') as comment
		FROM pg_indexes i
		JOIN pg_namespace n ON n.nspname = i.schemaname
		JOIN pg_class c ON c.relname = i.indexname AND c.relnamespace = n.oid
		JOIN pg_index ix ON c.oid = ix.indexrelid
		JOIN pg_class t ON ix.indrelid = t.oid
		-- indkey 是索引键在表里的 attnum 序列，**其下标才是索引的列序**。
		-- 原来写的是 a.attnum = ANY(ix.indkey) + ORDER BY a.attnum，那是按
		-- 表的物理列序取列 —— 只要多列索引的列序和建表列序不一致
		-- （如 uk_site_blocks_key (scope, block_key)，而表里 block_key 在 scope 前），
		-- 回读出来的 Columns 顺序就是错的，differ 判它和实体声明不等，
		-- 于是每次启动都 DROP + CREATE 一遍（唯一性真空 + 有重复行直接 CrashLoop）。
		JOIN LATERAL unnest(ix.indkey) WITH ORDINALITY AS k(attnum, ord) ON true
		JOIN pg_attribute a ON a.attrelid = t.oid AND a.attnum = k.attnum
		JOIN pg_am am ON c.relam = am.oid
		WHERE i.schemaname = $1
			AND i.tablename = $2
			AND NOT ix.indisprimary
		ORDER BY i.indexname, k.ord
	`

	rows, err := sr.pool.Query(ctx, query, schema, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	indexMap := make(map[string]*IndexMeta)
	for rows.Next() {
		var indexName, columnName, method, comment string
		var isUnique bool
		var whereClause *string

		err := rows.Scan(&indexName, &columnName, &isUnique, &method, &whereClause, &comment)
		if err != nil {
			return nil, err
		}

		if idx, exists := indexMap[indexName]; exists {
			idx.Columns = append(idx.Columns, columnName)
		} else {
			idx := &IndexMeta{
				Name:    indexName,
				Columns: []string{columnName},
				Unique:  isUnique,
				Method:  method,
				Comment: comment,
			}
			if whereClause != nil {
				idx.Where = *whereClause
			}
			indexMap[indexName] = idx
		}
	}

	var indexes []IndexMeta
	for _, idx := range indexMap {
		indexes = append(indexes, *idx)
	}

	return indexes, rows.Err()
}

// GetTableForeignKeys reads all foreign key constraints for a table
func (sr *SchemaReader) GetTableForeignKeys(ctx context.Context, schema, tableName string) ([]ForeignKeyMeta, error) {
	query := `
		SELECT
			kcu.column_name,
			ccu.table_name AS foreign_table_name,
			ccu.column_name AS foreign_column_name,
			rc.delete_rule,
			rc.update_rule
		FROM information_schema.table_constraints AS tc
		JOIN information_schema.key_column_usage AS kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		JOIN information_schema.constraint_column_usage AS ccu
			ON ccu.constraint_name = tc.constraint_name
			AND ccu.table_schema = tc.table_schema
		JOIN information_schema.referential_constraints AS rc
			ON tc.constraint_name = rc.constraint_name
			AND tc.table_schema = rc.constraint_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
			AND tc.table_schema = $1
			AND tc.table_name = $2
	`

	rows, err := sr.pool.Query(ctx, query, schema, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var foreignKeys []ForeignKeyMeta
	for rows.Next() {
		var fk ForeignKeyMeta
		err := rows.Scan(
			&fk.Column,
			&fk.ForeignTable,
			&fk.ForeignColumn,
			&fk.OnDelete,
			&fk.OnUpdate,
		)
		if err != nil {
			return nil, err
		}
		foreignKeys = append(foreignKeys, fk)
	}

	return foreignKeys, rows.Err()
}

// GetTableChecks reads all check constraints for a table
func (sr *SchemaReader) GetTableChecks(ctx context.Context, schema, tableName string) ([]CheckMeta, error) {
	query := `
		SELECT
			con.conname AS constraint_name,
			pg_get_constraintdef(con.oid) AS check_clause
		FROM pg_catalog.pg_constraint con
		JOIN pg_catalog.pg_class rel ON rel.oid = con.conrelid
		JOIN pg_catalog.pg_namespace nsp ON nsp.oid = connamespace
		WHERE nsp.nspname = $1
			AND rel.relname = $2
			AND con.contype = 'c'
	`

	rows, err := sr.pool.Query(ctx, query, schema, tableName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var checks []CheckMeta
	for rows.Next() {
		var check CheckMeta
		var checkClause string
		err := rows.Scan(&check.Name, &checkClause)
		if err != nil {
			return nil, err
		}
		// Extract the expression from "CHECK (expression)"
		check.Expr = extractCheckExpression(checkClause)
		checks = append(checks, check)
	}

	return checks, rows.Err()
}

// GetTableSchema reads complete table schema
func (sr *SchemaReader) GetTableSchema(ctx context.Context, schema, tableName string) (*TableMeta, error) {
	exists, err := sr.TableExists(ctx, schema, tableName)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}

	columns, err := sr.GetTableColumns(ctx, schema, tableName)
	if err != nil {
		return nil, fmt.Errorf("获取列信息失败: %w", err)
	}

	indexes, err := sr.GetTableIndexes(ctx, schema, tableName)
	if err != nil {
		return nil, fmt.Errorf("获取索引信息失败: %w", err)
	}

	foreignKeys, err := sr.GetTableForeignKeys(ctx, schema, tableName)
	if err != nil {
		return nil, fmt.Errorf("获取外键信息失败: %w", err)
	}

	checks, err := sr.GetTableChecks(ctx, schema, tableName)
	if err != nil {
		return nil, fmt.Errorf("获取检查约束失败: %w", err)
	}

	return &TableMeta{
		Name:        tableName,
		Schema:      schema,
		Columns:     columns,
		Indexes:     indexes,
		ForeignKeys: foreignKeys,
		Checks:      checks,
	}, nil
}

// extractCheckExpression extracts the expression from CHECK clause
func extractCheckExpression(checkClause string) string {
	// Remove "CHECK (" prefix and ")" suffix
	if len(checkClause) > 7 {
		expr := checkClause[6:] // Remove "CHECK "
		if len(expr) > 0 && expr[0] == '(' {
			expr = expr[1:]
		}
		if len(expr) > 0 && expr[len(expr)-1] == ')' {
			expr = expr[:len(expr)-1]
		}
		return expr
	}
	return checkClause
}
