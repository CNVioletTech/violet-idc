package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
)

func main() {
	dsn := flag.String("dsn", "", "PostgreSQL connection string")
	table := flag.String("table", "", "Table name (empty = all tables)")
	outDir := flag.String("out", "./idl/hertz", "Output directory for .proto files")
	goPackage := flag.String("go-package", "Printf/backend_template/biz/model/hertz", "Go package prefix")
	flag.Parse()

	if *dsn == "" {
		log.Fatal("--dsn is required")
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, *dsn)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

	tables, err := listTables(ctx, conn, *table)
	if err != nil {
		log.Fatalf("list tables: %v", err)
	}

	for _, t := range tables {
		cols, err := listColumns(ctx, conn, t)
		if err != nil {
			log.Fatalf("list columns for %s: %v", t, err)
		}
		proto := generateProto(t, cols, *goPackage)

		dir := filepath.Join(*outDir, t)
		if err := os.MkdirAll(dir, 0755); err != nil {
			log.Fatalf("mkdir %s: %v", dir, err)
		}
		path := filepath.Join(dir, t+".proto")
		if err := os.WriteFile(path, []byte(proto), 0644); err != nil {
			log.Fatalf("write %s: %v", path, err)
		}
		fmt.Printf("Generated: %s\n", path)
	}
}

type TableColumn struct {
	Name       string
	DataType   string
	IsNullable bool
	IsPK       bool
	Comment    string
}

func listTables(ctx context.Context, conn *pgx.Conn, filter string) ([]string, error) {
	query := `
		SELECT table_name
		FROM information_schema.tables
		WHERE table_schema = 'public'
		  AND table_type = 'BASE TABLE'
		  AND table_name != 'spatial_ref_sys'`

	if filter != "" {
		query += fmt.Sprintf(" AND table_name = '%s'", filter)
	}
	query += " ORDER BY table_name"

	rows, err := conn.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		tables = append(tables, name)
	}
	return tables, nil
}

func listColumns(ctx context.Context, conn *pgx.Conn, table string) ([]TableColumn, error) {
	query := `
		SELECT
			c.column_name,
			c.data_type,
			c.is_nullable = 'YES' as is_nullable,
			COALESCE(tc.constraint_type = 'PRIMARY KEY', false) as is_pk,
			COALESCE(pgd.description, '') as comment
		FROM information_schema.columns c
		LEFT JOIN information_schema.key_column_usage kcu
			ON c.table_name = kcu.table_name
			AND c.column_name = kcu.column_name
			AND c.table_schema = kcu.table_schema
		LEFT JOIN information_schema.table_constraints tc
			ON kcu.constraint_name = tc.constraint_name
			AND tc.constraint_type = 'PRIMARY KEY'
		LEFT JOIN pg_catalog.pg_statio_all_tables st
			ON st.relname = c.table_name AND st.schemaname = c.table_schema
		LEFT JOIN pg_catalog.pg_description pgd
			ON pgd.objoid = st.relid
			AND pgd.objsubid = c.ordinal_position
		WHERE c.table_schema = 'public'
		  AND c.table_name = $1
		ORDER BY c.ordinal_position`

	rows, err := conn.Query(ctx, query, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var cols []TableColumn
	for rows.Next() {
		var col TableColumn
		if err := rows.Scan(&col.Name, &col.DataType, &col.IsNullable, &col.IsPK, &col.Comment); err != nil {
			return nil, err
		}
		cols = append(cols, col)
	}
	return cols, nil
}

func generateProto(table string, cols []TableColumn, goPackagePfx string) string {
	msgName := toProtoMessageName(table)
	pkgName := strings.ReplaceAll(table, "-", "_")

	var b strings.Builder
	b.WriteString("syntax = \"proto3\";\n\n")
	b.WriteString(fmt.Sprintf("package %s;\n\n", pkgName))
	b.WriteString(fmt.Sprintf("option go_package = \"%s/%s\";\n\n", goPackagePfx, pkgName))

	// Entity message
	b.WriteString(fmt.Sprintf("// %s 实体（由 dbcodegen 从数据库生成）\n", msgName))
	b.WriteString(fmt.Sprintf("message %s {\n", msgName))
	for i, col := range cols {
		protoType := pgTypeToProto(col.DataType)
		fieldName := col.Name // snake_case, proto3 convention
		comment := ""
		if col.Comment != "" {
			comment = " // " + col.Comment
		}
		if col.IsPK {
			comment += " [PK]"
		}
		b.WriteString(fmt.Sprintf("    %s %s = %d;%s\n", protoType, fieldName, i+1, comment))
	}
	b.WriteString("}\n\n")

	// Request/Response messages for CRUD
	// List request
	b.WriteString(fmt.Sprintf("message %sListReq {\n", msgName))
	b.WriteString("    int64 page = 1;\n")
	b.WriteString("    int64 page_size = 2;\n")
	b.WriteString("    string keyword = 3;\n")
	b.WriteString("}\n\n")

	// List response
	b.WriteString(fmt.Sprintf("message %sListResp {\n", msgName))
	b.WriteString(fmt.Sprintf("    repeated %s list = 1;\n", msgName))
	b.WriteString("    int64 count = 2;\n")
	b.WriteString("}\n\n")

	// Create request (exclude PK and auto fields)
	b.WriteString(fmt.Sprintf("message %sCreateReq {\n", msgName))
	idx := 1
	for _, col := range cols {
		if col.IsPK || col.Name == "created_at" || col.Name == "updated_at" || col.Name == "deleted_at" {
			continue
		}
		protoType := pgTypeToProto(col.DataType)
		b.WriteString(fmt.Sprintf("    %s %s = %d;\n", protoType, col.Name, idx))
		idx++
	}
	b.WriteString("}\n\n")

	// Update request (include PK)
	b.WriteString(fmt.Sprintf("message %sUpdateReq {\n", msgName))
	idx = 1
	for _, col := range cols {
		if col.Name == "created_at" || col.Name == "updated_at" || col.Name == "deleted_at" {
			continue
		}
		protoType := pgTypeToProto(col.DataType)
		b.WriteString(fmt.Sprintf("    %s %s = %d;\n", protoType, col.Name, idx))
		idx++
	}
	b.WriteString("}\n\n")

	// Delete request
	b.WriteString(fmt.Sprintf("message %sDeleteReq {\n", msgName))
	for _, col := range cols {
		if col.IsPK {
			b.WriteString(fmt.Sprintf("    %s %s = 1;\n", pgTypeToProto(col.DataType), col.Name))
			break
		}
	}
	b.WriteString("}\n\n")

	// Detail request
	b.WriteString(fmt.Sprintf("message %sDetailReq {\n", msgName))
	for _, col := range cols {
		if col.IsPK {
			b.WriteString(fmt.Sprintf("    %s %s = 1;\n", pgTypeToProto(col.DataType), col.Name))
			break
		}
	}
	b.WriteString("}\n")

	return b.String()
}

func pgTypeToProto(pgType string) string {
	switch strings.ToLower(pgType) {
	case "integer", "int", "int4":
		return "int32"
	case "bigint", "int8":
		return "int64"
	case "smallint", "int2":
		return "int32"
	case "boolean", "bool":
		return "bool"
	case "real", "float4":
		return "float"
	case "double precision", "float8":
		return "double"
	case "numeric", "decimal":
		return "string" // 精度敏感用 string
	case "text", "character varying", "varchar", "char", "character", "name", "uuid":
		return "string"
	case "timestamp without time zone", "timestamp with time zone", "timestamp", "timestamptz":
		return "string" // ISO 8601
	case "date":
		return "string"
	case "time without time zone", "time with time zone":
		return "string"
	case "jsonb", "json":
		return "string"
	case "bytea":
		return "bytes"
	case "inet", "cidr":
		return "string"
	case "array", "anyarray", "ARRAY":
		return "string" // 序列化
	default:
		return "string"
	}
}

func toProtoMessageName(tableName string) string {
	parts := strings.Split(tableName, "_")
	var b strings.Builder
	for _, p := range parts {
		if len(p) > 0 {
			b.WriteString(strings.ToUpper(p[:1]))
			b.WriteString(p[1:])
		}
	}
	return b.String()
}
