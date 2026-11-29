package migrate

import (
	"fmt"
	"strings"
)

// DDLGenerator generates DDL statements for schema migrations
type DDLGenerator struct{}

// NewDDLGenerator creates a new DDL generator
func NewDDLGenerator() *DDLGenerator {
	return &DDLGenerator{}
}

// GenerateDDL generates all DDL statements needed to apply a schema diff
// 注意：此方法会在单次调用中生成包含外键的完整 DDL
// 如需分阶段迁移（解决外键依赖顺序问题），请使用 GenerateDDLPhase1
func (g *DDLGenerator) GenerateDDL(diff *SchemaDiff, meta *TableMeta) []string {
	var statements []string

	// Skip virtual tables
	if meta.IsVirtual {
		return statements
	}

	// Handle views separately
	if meta.IsView && meta.View != nil {
		return g.GenerateViewDDL(diff, meta)
	}

	if diff.NeedsCreate {
		// Generate CREATE TABLE statement
		statements = append(statements, g.GenerateCreateTable(meta))
		// Generate column comments
		for _, col := range meta.Columns {
			if col.Comment != "" {
				statements = append(statements, g.GenerateColumnComment(meta.Schema, meta.Name, col))
			}
		}
		// Generate CREATE INDEX statements
		for _, idx := range meta.Indexes {
			statements = append(statements, g.GenerateCreateIndex(meta.Schema, meta.Name, idx))
		}
		// Generate ALTER TABLE for foreign keys
		for _, fk := range meta.ForeignKeys {
			statements = append(statements, g.GenerateAddForeignKey(meta.Schema, meta.Name, fk))
		}
		// Generate simple references as foreign keys
		for _, col := range meta.Columns {
			if col.Reference != "" {
				fk := g.parseReference(col.Name, col.Reference)
				if fk != nil {
					statements = append(statements, g.GenerateAddForeignKey(meta.Schema, meta.Name, *fk))
				}
			}
		}
		// Generate ALTER TABLE for check constraints
		for _, chk := range meta.Checks {
			statements = append(statements, g.GenerateAddCheck(meta.Schema, meta.Name, chk))
		}
		// Generate exclusion constraint
		if meta.Exclude != "" {
			statements = append(statements, g.GenerateAddExclusion(meta.Schema, meta.Name, meta.Exclude))
		}
		return statements
	}

	// Drop constraints first (before modifying columns)
	for _, fkName := range diff.ForeignKeysToDrop {
		statements = append(statements, g.GenerateDropForeignKey(meta.Schema, meta.Name, fkName))
	}

	for _, chkName := range diff.ChecksToDrop {
		statements = append(statements, g.GenerateDropCheck(meta.Schema, meta.Name, chkName))
	}

	for _, idxName := range diff.IndexesToDrop {
		statements = append(statements, g.GenerateDropIndex(meta.Schema, idxName))
	}

	// Drop columns
	for _, colName := range diff.ColumnsToDrop {
		statements = append(statements, g.GenerateDropColumn(meta.Schema, meta.Name, colName))
	}

	// Rename columns
	for oldName, newName := range diff.ColumnsToRename {
		statements = append(statements, g.GenerateRenameColumn(meta.Schema, meta.Name, oldName, newName))
	}

	// Add columns
	for _, col := range diff.ColumnsToAdd {
		statements = append(statements, g.GenerateAddColumn(meta.Schema, meta.Name, col))
		if col.Comment != "" {
			statements = append(statements, g.GenerateColumnComment(meta.Schema, meta.Name, col))
		}
	}

	// Modify columns
	for _, colDiff := range diff.ColumnsToModify {
		stmts := g.GenerateModifyColumn(meta.Schema, meta.Name, colDiff)
		statements = append(statements, stmts...)
	}

	// Add indexes
	for _, idx := range diff.IndexesToAdd {
		statements = append(statements, g.GenerateCreateIndex(meta.Schema, meta.Name, idx))
	}

	// Add foreign keys
	for _, fk := range diff.ForeignKeysToAdd {
		statements = append(statements, g.GenerateAddForeignKey(meta.Schema, meta.Name, fk))
	}

	// Add check constraints
	for _, chk := range diff.ChecksToAdd {
		statements = append(statements, g.GenerateAddCheck(meta.Schema, meta.Name, chk))
	}

	return statements
}

// GenerateDDLPhase1 生成阶段一的 DDL（不含外键约束）
//
// 两阶段迁移策略中的第一阶段：
//   - 创建表结构（CREATE TABLE）
//   - 添加列（ALTER TABLE ADD COLUMN）
//   - 修改列（ALTER TABLE ALTER COLUMN）
//   - 创建索引（CREATE INDEX）
//   - 添加检查约束（ADD CONSTRAINT CHECK）
//   - 删除约束（用于后续重建）
//
// 外键约束将在阶段二由 GenerateAddForeignKey 单独生成
// 这样可以确保所有被引用的表都已存在，避免外键依赖顺序问题
func (g *DDLGenerator) GenerateDDLPhase1(diff *SchemaDiff, meta *TableMeta) []string {
	var statements []string

	// 跳过虚拟表
	if meta.IsVirtual {
		return statements
	}

	// 视图单独处理
	if meta.IsView && meta.View != nil {
		return g.GenerateViewDDL(diff, meta)
	}

	// ========================================
	// 新建表的情况
	// ========================================
	if diff.NeedsCreate {
		// 1. 创建表结构（列、主键）
		statements = append(statements, g.GenerateCreateTable(meta))

		// 2. 添加列注释
		for _, col := range meta.Columns {
			if col.Comment != "" {
				statements = append(statements, g.GenerateColumnComment(meta.Schema, meta.Name, col))
			}
		}

		// 3. 创建索引
		for _, idx := range meta.Indexes {
			statements = append(statements, g.GenerateCreateIndex(meta.Schema, meta.Name, idx))
		}

		// 4. 添加检查约束
		for _, chk := range meta.Checks {
			statements = append(statements, g.GenerateAddCheck(meta.Schema, meta.Name, chk))
		}

		// 5. 添加排除约束
		if meta.Exclude != "" {
			statements = append(statements, g.GenerateAddExclusion(meta.Schema, meta.Name, meta.Exclude))
		}

		// 注意：外键约束（ForeignKeys）将在阶段二添加
		return statements
	}

	// ========================================
	// 修改现有表的情况
	// ========================================

	// 1. 先删除约束（为后续修改做准备）
	//    - 删除外键（如果需要重建）
	for _, fkName := range diff.ForeignKeysToDrop {
		statements = append(statements, g.GenerateDropForeignKey(meta.Schema, meta.Name, fkName))
	}
	//    - 删除检查约束
	for _, chkName := range diff.ChecksToDrop {
		statements = append(statements, g.GenerateDropCheck(meta.Schema, meta.Name, chkName))
	}
	//    - 删除索引
	for _, idxName := range diff.IndexesToDrop {
		statements = append(statements, g.GenerateDropIndex(meta.Schema, idxName))
	}

	// 2. 删除列
	for _, colName := range diff.ColumnsToDrop {
		statements = append(statements, g.GenerateDropColumn(meta.Schema, meta.Name, colName))
	}

	// 3. 重命名列
	for oldName, newName := range diff.ColumnsToRename {
		statements = append(statements, g.GenerateRenameColumn(meta.Schema, meta.Name, oldName, newName))
	}

	// 4. 添加新列
	for _, col := range diff.ColumnsToAdd {
		statements = append(statements, g.GenerateAddColumn(meta.Schema, meta.Name, col))
		if col.Comment != "" {
			statements = append(statements, g.GenerateColumnComment(meta.Schema, meta.Name, col))
		}
	}

	// 5. 修改列（类型、默认值、NOT NULL 等）
	for _, colDiff := range diff.ColumnsToModify {
		stmts := g.GenerateModifyColumn(meta.Schema, meta.Name, colDiff)
		statements = append(statements, stmts...)
	}

	// 6. 添加索引
	for _, idx := range diff.IndexesToAdd {
		statements = append(statements, g.GenerateCreateIndex(meta.Schema, meta.Name, idx))
	}

	// 7. 添加检查约束
	for _, chk := range diff.ChecksToAdd {
		statements = append(statements, g.GenerateAddCheck(meta.Schema, meta.Name, chk))
	}

	// 注意：新增的外键（ForeignKeysToAdd）将在阶段二添加
	return statements
}

// GenerateCreateTable generates a CREATE TABLE statement
func (g *DDLGenerator) GenerateCreateTable(meta *TableMeta) string {
	var sb strings.Builder

	qualifiedName := g.qualifyName(meta.Schema, meta.Name)
	sb.WriteString(fmt.Sprintf("CREATE TABLE %s (\n", qualifiedName))

	// Generate column definitions
	var columnDefs []string
	var pkColumns []string

	for _, col := range meta.Columns {
		colDef := g.generateColumnDef(col)
		columnDefs = append(columnDefs, "  "+colDef)
		if col.IsPK {
			pkColumns = append(pkColumns, col.Name)
		}
	}

	sb.WriteString(strings.Join(columnDefs, ",\n"))

	// Add primary key constraint
	if len(pkColumns) > 0 {
		sb.WriteString(",\n")
		sb.WriteString(fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(pkColumns, ", ")))
	}

	sb.WriteString("\n)")

	// Add table comment
	if meta.Comment != "" {
		return sb.String() + ";\n" + g.GenerateTableComment(meta.Schema, meta.Name, meta.Comment)
	}

	return sb.String() + ";"
}

// generateColumnDef generates a column definition
// 支持普通类型和数组类型（包括多维数组）
func (g *DDLGenerator) generateColumnDef(col ColumnMeta) string {
	var parts []string

	parts = append(parts, col.Name)

	// 获取完整的列类型（包括数组标记）
	colType := g.getColumnTypeWithArray(col)

	if col.IsAuto {
		parts = append(parts, colType)
		parts = append(parts, "GENERATED BY DEFAULT AS IDENTITY")
	} else {
		parts = append(parts, colType)
	}

	if col.NotNull {
		parts = append(parts, "NOT NULL")
	}

	if col.Default != "" && !col.IsAuto {
		parts = append(parts, "DEFAULT "+col.Default)
	}

	return strings.Join(parts, " ")
}

// getColumnTypeWithArray 返回带有数组标记的完整列类型
// 如果 Type 已经包含 []，则直接返回
// 如果 IsArray=true 但 Type 不包含 []，则根据 ArrayDim 添加数组标记
//
// 示例：
//   - Type="integer", IsArray=true, ArrayDim=1 -> "integer[]"
//   - Type="integer", IsArray=true, ArrayDim=2 -> "integer[][]"
//   - Type="integer[]", IsArray=true -> "integer[]"（保持不变）
func (g *DDLGenerator) getColumnTypeWithArray(col ColumnMeta) string {
	// 如果类型已经包含数组标记，直接返回
	if strings.Contains(col.Type, "[]") {
		return col.Type
	}

	// 如果不是数组，直接返回类型
	if !col.IsArray {
		return col.Type
	}

	// 根据维度生成数组标记
	arrayDim := col.ArrayDim
	if arrayDim <= 0 {
		arrayDim = 1 // 默认一维数组
	}

	// 生成数组后缀（如 []、[][]、[][][] 等）
	arraySuffix := strings.Repeat("[]", arrayDim)
	return col.Type + arraySuffix
}

// GenerateAddColumn generates an ALTER TABLE ADD COLUMN statement
func (g *DDLGenerator) GenerateAddColumn(schema, tableName string, col ColumnMeta) string {
	qualifiedName := g.qualifyName(schema, tableName)
	colDef := g.generateColumnDef(col)
	return fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s;", qualifiedName, colDef)
}

// GenerateModifyColumn generates ALTER TABLE statements to modify a column
func (g *DDLGenerator) GenerateModifyColumn(schema, tableName string, diff ColumnDiff) []string {
	var statements []string
	qualifiedName := g.qualifyName(schema, tableName)

	// Handle auto-increment change (non-auto -> auto)
	if !diff.OldIsAuto && diff.NewIsAuto {
		stmts := g.generateAddAutoIncrement(schema, tableName, diff.Name)
		statements = append(statements, stmts...)
	}

	// Handle auto-increment removal (auto -> non-auto)
	if diff.OldIsAuto && !diff.NewIsAuto {
		stmts := g.generateRemoveAutoIncrement(schema, tableName, diff.Name)
		statements = append(statements, stmts...)
	}

	// Change type if different
	if normalizeType(diff.OldType) != normalizeType(diff.NewType) {
		usingClause := g.generateTypeConversion(diff.Name, diff.OldType, diff.NewType)
		stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s TYPE %s USING %s;",
			qualifiedName, diff.Name, diff.NewType, usingClause)
		statements = append(statements, stmt)
	}

	// Change NOT NULL constraint
	if diff.OldNotNull != diff.NewNotNull {
		if diff.NewNotNull {
			stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET NOT NULL;",
				qualifiedName, diff.Name)
			statements = append(statements, stmt)
		} else {
			stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s DROP NOT NULL;",
				qualifiedName, diff.Name)
			statements = append(statements, stmt)
		}
	}

	// Change default value (skip if auto-increment change already handled it)
	if !diff.NewIsAuto && !diff.OldIsAuto {
		if normalizeDefault(diff.OldDefault) != normalizeDefault(diff.NewDefault) {
			if diff.NewDefault != "" {
				stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s SET DEFAULT %s;",
					qualifiedName, diff.Name, diff.NewDefault)
				statements = append(statements, stmt)
			} else {
				stmt := fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s DROP DEFAULT;",
					qualifiedName, diff.Name)
				statements = append(statements, stmt)
			}
		}
	}

	// Update comment if changed
	if diff.CommentChanged {
		stmt := fmt.Sprintf("COMMENT ON COLUMN %s.%s IS '%s';",
			qualifiedName, diff.Name, escapeSQL(diff.NewComment))
		statements = append(statements, stmt)
	}

	return statements
}

func (g *DDLGenerator) generateAddAutoIncrement(schema, tableName, columnName string) []string {
	qualifiedName := g.qualifyName(schema, tableName)

	return []string{
		fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s ADD GENERATED BY DEFAULT AS IDENTITY;",
			qualifiedName, columnName),
		fmt.Sprintf("SELECT setval(pg_get_serial_sequence('%s', '%s'), COALESCE((SELECT MAX(%s) FROM %s), 1));",
			qualifiedName, columnName, columnName, qualifiedName),
	}
}

func (g *DDLGenerator) generateRemoveAutoIncrement(schema, tableName, columnName string) []string {
	qualifiedName := g.qualifyName(schema, tableName)

	return []string{
		fmt.Sprintf("ALTER TABLE %s ALTER COLUMN %s DROP IDENTITY IF EXISTS;", qualifiedName, columnName),
	}
}

// GenerateAddForeignKey generates an ALTER TABLE ADD FOREIGN KEY statement
func (g *DDLGenerator) GenerateAddForeignKey(schema, tableName string, fk ForeignKeyMeta) string {
	qualifiedName := g.qualifyName(schema, tableName)
	fkName := generateFKName(tableName, fk.Column)

	stmt := fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s FOREIGN KEY (%s) REFERENCES %s(%s)",
		qualifiedName, fkName, fk.Column, fk.ForeignTable, fk.ForeignColumn)

	if fk.OnDelete != "" && fk.OnDelete != "NO ACTION" {
		stmt += " ON DELETE " + fk.OnDelete
	}

	if fk.OnUpdate != "" && fk.OnUpdate != "NO ACTION" {
		stmt += " ON UPDATE " + fk.OnUpdate
	}

	return stmt + ";"
}

// GenerateDropForeignKey generates an ALTER TABLE DROP CONSTRAINT statement for foreign key
func (g *DDLGenerator) GenerateDropForeignKey(schema, tableName, fkName string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s;", qualifiedName, fkName)
}

// GenerateAddCheck generates an ALTER TABLE ADD CHECK statement
func (g *DDLGenerator) GenerateAddCheck(schema, tableName string, chk CheckMeta) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s ADD CONSTRAINT %s CHECK (%s);",
		qualifiedName, chk.Name, chk.Expr)
}

// GenerateDropCheck generates an ALTER TABLE DROP CONSTRAINT statement for check constraint
func (g *DDLGenerator) GenerateDropCheck(schema, tableName, chkName string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s DROP CONSTRAINT IF EXISTS %s;", qualifiedName, chkName)
}

// GenerateDropIndex generates a DROP INDEX statement
func (g *DDLGenerator) GenerateDropIndex(schema, idxName string) string {
	return fmt.Sprintf("DROP INDEX IF EXISTS %s.%s;", schema, idxName)
}

// GenerateTableComment generates a COMMENT ON TABLE statement
func (g *DDLGenerator) GenerateTableComment(schema, tableName, comment string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("COMMENT ON TABLE %s IS '%s';", qualifiedName, escapeSQL(comment))
}

// GenerateColumnComment generates a COMMENT ON COLUMN statement
func (g *DDLGenerator) GenerateColumnComment(schema, tableName string, col ColumnMeta) string {
	if col.Comment == "" {
		return ""
	}
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("COMMENT ON COLUMN %s.%s IS '%s';",
		qualifiedName, col.Name, escapeSQL(col.Comment))
}

// qualifyName returns schema-qualified table name
func (g *DDLGenerator) qualifyName(schema, tableName string) string {
	if schema == "" || schema == "public" {
		return tableName
	}
	return fmt.Sprintf("%s.%s", schema, tableName)
}

// escapeSQL escapes single quotes in SQL strings
func escapeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

// generateTypeConversion generates the USING clause for type conversion
func (g *DDLGenerator) generateTypeConversion(colName, oldType, newType string) string {
	oldNorm := strings.ToLower(normalizeType(oldType))
	newNorm := strings.ToLower(normalizeType(newType))

	// bigint/integer to timestamp/timestamptz: use to_timestamp()
	if (oldNorm == "bigint" || oldNorm == "integer" || oldNorm == "int") &&
		(newNorm == "timestamp" || newNorm == "timestamptz" || strings.HasPrefix(newNorm, "timestamp")) {
		return fmt.Sprintf("to_timestamp(%s)", colName)
	}

	// timestamp to bigint: use extract(epoch)
	if (oldNorm == "timestamp" || oldNorm == "timestamptz" || strings.HasPrefix(oldNorm, "timestamp")) &&
		(newNorm == "bigint" || newNorm == "integer") {
		return fmt.Sprintf("EXTRACT(EPOCH FROM %s)::bigint", colName)
	}

	// Default: direct cast
	return fmt.Sprintf("%s::%s", colName, newType)
}

func (g *DDLGenerator) GenerateDropColumn(schema, tableName, colName string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s DROP COLUMN IF EXISTS %s;", qualifiedName, colName)
}

func (g *DDLGenerator) GenerateRenameColumn(schema, tableName, oldName, newName string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;", qualifiedName, oldName, newName)
}

func (g *DDLGenerator) GenerateAddExclusion(schema, tableName, exclude string) string {
	qualifiedName := g.qualifyName(schema, tableName)
	return fmt.Sprintf("ALTER TABLE %s ADD EXCLUDE %s;", qualifiedName, exclude)
}

func (g *DDLGenerator) parseReference(colName, ref string) *ForeignKeyMeta {
	ref = strings.TrimSpace(ref)
	openParen := strings.Index(ref, "(")
	closeParen := strings.Index(ref, ")")
	if openParen == -1 || closeParen == -1 || closeParen <= openParen {
		return nil
	}
	return &ForeignKeyMeta{
		Column:        colName,
		ForeignTable:  ref[:openParen],
		ForeignColumn: ref[openParen+1 : closeParen],
	}
}

func (g *DDLGenerator) GenerateViewDDL(diff *SchemaDiff, meta *TableMeta) []string {
	var statements []string
	view := meta.View

	if diff.NeedsCreate {
		var sb strings.Builder
		switch view.Type {
		case ViewMaterialized:
			sb.WriteString("CREATE MATERIALIZED VIEW ")
		case ViewRecursive:
			sb.WriteString("CREATE RECURSIVE VIEW ")
		default:
			sb.WriteString("CREATE VIEW ")
		}

		sb.WriteString(g.qualifyName(meta.Schema, view.Name))
		sb.WriteString(" AS ")
		sb.WriteString(view.SelectSQL)

		if view.Type == ViewDefault {
			switch view.CheckOption {
			case CheckLocal:
				sb.WriteString(" WITH LOCAL CHECK OPTION")
			case CheckCascaded:
				sb.WriteString(" WITH CASCADED CHECK OPTION")
			}
		}

		if view.Type == ViewMaterialized && !view.WithData {
			sb.WriteString(" WITH NO DATA")
		}

		statements = append(statements, sb.String()+";")
	}

	return statements
}

func (g *DDLGenerator) GenerateCreateIndex(schema, tableName string, idx IndexMeta) string {
	var sb strings.Builder

	sb.WriteString("CREATE ")
	if idx.Unique {
		sb.WriteString("UNIQUE ")
	}
	sb.WriteString("INDEX ")
	if idx.Concurrent {
		sb.WriteString("CONCURRENTLY ")
	}
	sb.WriteString(idx.Name)
	sb.WriteString(" ON ")
	sb.WriteString(g.qualifyName(schema, tableName))

	if idx.Method != "" && idx.Method != "btree" {
		sb.WriteString(" USING ")
		sb.WriteString(idx.Method)
	}

	sb.WriteString(" (")
	var colDefs []string
	for _, col := range idx.Columns {
		colDef := col
		if idx.OpClasses != nil {
			if opClass, ok := idx.OpClasses[col]; ok {
				colDef = col + " " + opClass
			}
		}
		colDefs = append(colDefs, colDef)
	}
	sb.WriteString(strings.Join(colDefs, ", "))
	sb.WriteString(")")

	if len(idx.Include) > 0 {
		sb.WriteString(" INCLUDE (")
		sb.WriteString(strings.Join(idx.Include, ", "))
		sb.WriteString(")")
	}

	if idx.Where != "" {
		sb.WriteString(" WHERE ")
		sb.WriteString(idx.Where)
	}

	return sb.String() + ";"
}

func (g *DDLGenerator) GenerateCreateEnum(schema string, enum EnumMeta) string {
	var values []string
	for _, v := range enum.Values {
		values = append(values, "'"+escapeSQL(v.DBValue)+"'")
	}
	return fmt.Sprintf("CREATE TYPE %s.%s AS ENUM (%s);",
		schema, enum.Name, strings.Join(values, ", "))
}

func (g *DDLGenerator) GenerateCreatePartitionedTable(meta *TableMeta) string {
	baseCreate := g.GenerateCreateTable(meta)
	baseCreate = strings.TrimSuffix(baseCreate, ";")
	return baseCreate + " " + meta.PartitionBy + ";"
}
