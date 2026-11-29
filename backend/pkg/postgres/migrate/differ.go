package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

// SchemaDiff represents differences between expected and actual schema
type SchemaDiff struct {
	TableName         string
	NeedsCreate       bool
	ColumnsToAdd      []ColumnMeta
	ColumnsToModify   []ColumnDiff
	ColumnsToDrop     []string
	ColumnsToRename   map[string]string
	IndexesToAdd      []IndexMeta
	IndexesToDrop     []string
	ForeignKeysToAdd  []ForeignKeyMeta
	ForeignKeysToDrop []string
	ChecksToAdd       []CheckMeta
	ChecksToDrop      []string
}

// ColumnDiff represents changes needed for a column
type ColumnDiff struct {
	Name           string
	OldType        string
	NewType        string
	OldDefault     string
	NewDefault     string
	OldNotNull     bool
	NewNotNull     bool
	OldIsAuto      bool
	NewIsAuto      bool
	CommentChanged bool
	NewComment     string
}

// Differ compares expected schema with actual database schema
type Differ struct{}

// NewDiffer creates a new schema differ
func NewDiffer() *Differ {
	return &Differ{}
}

// CompareSchemas compares expected table metadata with actual database schema
func (d *Differ) CompareSchemas(expected *TableMeta, actual *TableMeta) *SchemaDiff {
	diff := &SchemaDiff{
		TableName: expected.Name,
	}

	// If table doesn't exist, we need to create it
	if actual == nil {
		diff.NeedsCreate = true
		return diff
	}

	// Compare columns
	d.compareColumns(expected, actual, diff)

	// Compare indexes
	d.compareIndexes(expected, actual, diff)

	// Compare foreign keys
	d.compareForeignKeys(expected, actual, diff)

	// Compare check constraints
	d.compareChecks(expected, actual, diff)

	return diff
}

// compareColumns compares columns between expected and actual schemas
func (d *Differ) compareColumns(expected, actual *TableMeta, diff *SchemaDiff) {
	actualColMap := make(map[string]ColumnMeta)
	for _, col := range actual.Columns {
		actualColMap[col.Name] = col
	}

	for _, expectedCol := range expected.Columns {
		actualCol, exists := actualColMap[expectedCol.Name]
		if !exists {
			// Column doesn't exist, need to add
			diff.ColumnsToAdd = append(diff.ColumnsToAdd, expectedCol)
		} else {
			// Column exists, check for modifications
			colDiff := d.compareColumn(expectedCol, actualCol)
			if colDiff != nil {
				diff.ColumnsToModify = append(diff.ColumnsToModify, *colDiff)
			}
		}
	}
}

// compareColumn compares a single column
func (d *Differ) compareColumn(expected, actual ColumnMeta) *ColumnDiff {
	hasChanges := false
	colDiff := &ColumnDiff{
		Name:       expected.Name,
		OldType:    actual.Type,
		NewType:    expected.Type,
		OldDefault: actual.Default,
		NewDefault: expected.Default,
		OldNotNull: actual.NotNull,
		NewNotNull: expected.NotNull,
		OldIsAuto:  actual.IsAuto,
		NewIsAuto:  expected.IsAuto,
	}

	// Normalize types for comparison
	expectedType := normalizeType(expected.Type)
	actualType := normalizeType(actual.Type)

	if expectedType != actualType {
		hasChanges = true
	}

	// Skip NOT NULL comparison for primary key columns (PK is always NOT NULL)
	if expected.NotNull != actual.NotNull && !expected.IsPK && !actual.IsPK {
		hasChanges = true
	} else {
		colDiff.OldNotNull = actual.NotNull
		colDiff.NewNotNull = actual.NotNull
	}

	if normalizeDefault(expected.Default) != normalizeDefault(actual.Default) {
		hasChanges = true
	}

	if expected.Comment != actual.Comment {
		hasChanges = true
		colDiff.CommentChanged = true
		colDiff.NewComment = expected.Comment
	}

	if expected.IsAuto != actual.IsAuto {
		hasChanges = true
	}

	if !hasChanges {
		return nil
	}

	return colDiff
}

// compareIndexes compares indexes between expected and actual schemas
func (d *Differ) compareIndexes(expected, actual *TableMeta, diff *SchemaDiff) {
	actualIdxMap := make(map[string]IndexMeta)
	for _, idx := range actual.Indexes {
		actualIdxMap[idx.Name] = idx
	}

	for _, expectedIdx := range expected.Indexes {
		actualIdx, exists := actualIdxMap[expectedIdx.Name]
		if !exists {
			// Index doesn't exist, need to add
			diff.IndexesToAdd = append(diff.IndexesToAdd, expectedIdx)
		} else {
			// Index exists, check if it's the same
			if !indexesEqual(expectedIdx, actualIdx) {
				// Index is different, drop and recreate
				diff.IndexesToDrop = append(diff.IndexesToDrop, actualIdx.Name)
				diff.IndexesToAdd = append(diff.IndexesToAdd, expectedIdx)
			}
		}
	}
}

// compareForeignKeys compares foreign keys between expected and actual schemas
func (d *Differ) compareForeignKeys(expected, actual *TableMeta, diff *SchemaDiff) {
	actualFKMap := make(map[string]ForeignKeyMeta)
	for _, fk := range actual.ForeignKeys {
		key := fmt.Sprintf("%s->%s.%s", fk.Column, fk.ForeignTable, fk.ForeignColumn)
		actualFKMap[key] = fk
	}

	for _, expectedFK := range expected.ForeignKeys {
		key := fmt.Sprintf("%s->%s.%s", expectedFK.Column, expectedFK.ForeignTable, expectedFK.ForeignColumn)
		actualFK, exists := actualFKMap[key]
		if !exists {
			// Foreign key doesn't exist, need to add
			diff.ForeignKeysToAdd = append(diff.ForeignKeysToAdd, expectedFK)
		} else {
			// Check if actions are different
			if !foreignKeysEqual(expectedFK, actualFK) {
				// Foreign key is different, drop and recreate
				diff.ForeignKeysToDrop = append(diff.ForeignKeysToDrop, generateFKName(expected.Name, expectedFK.Column))
				diff.ForeignKeysToAdd = append(diff.ForeignKeysToAdd, expectedFK)
			}
		}
	}
}

// compareChecks compares check constraints between expected and actual schemas
func (d *Differ) compareChecks(expected, actual *TableMeta, diff *SchemaDiff) {
	actualCheckMap := make(map[string]CheckMeta)
	for _, chk := range actual.Checks {
		actualCheckMap[chk.Name] = chk
	}

	for _, expectedCheck := range expected.Checks {
		actualCheck, exists := actualCheckMap[expectedCheck.Name]
		if !exists {
			// Check constraint doesn't exist, need to add
			diff.ChecksToAdd = append(diff.ChecksToAdd, expectedCheck)
		} else {
			// Normalize and compare expressions
			if normalizeExpression(expectedCheck.Expr) != normalizeExpression(actualCheck.Expr) {
				// Check constraint is different, drop and recreate
				diff.ChecksToDrop = append(diff.ChecksToDrop, actualCheck.Name)
				diff.ChecksToAdd = append(diff.ChecksToAdd, expectedCheck)
			}
		}
	}
}

// normalizeType normalizes PostgreSQL type names for comparison
func normalizeType(typ string) string {
	typ = strings.ToLower(strings.TrimSpace(typ))

	// Map common type variations
	typeMap := map[string]string{
		"int4":                        "integer",
		"int8":                        "bigint",
		"int2":                        "smallint",
		"bool":                        "boolean",
		"character varying":           "varchar",
		"timestamp with time zone":    "timestamptz",
		"timestamp without time zone": "timestamp",
	}

	for old, new := range typeMap {
		if strings.HasPrefix(typ, old) {
			typ = strings.Replace(typ, old, new, 1)
		}
	}

	return typ
}

// normalizeDefault normalizes default value expressions
func normalizeDefault(def string) string {
	def = strings.TrimSpace(def)

	if idx := strings.Index(def, "::"); idx != -1 {
		def = def[:idx]
	}

	def = strings.Trim(def, "'")

	// Handle nextval functions (auto-increment)
	if strings.HasPrefix(def, "nextval(") {
		return "auto"
	}

	// Normalize boolean values
	if def == "true" || def == "'true'" || def == "1" {
		return "true"
	}
	if def == "false" || def == "'false'" || def == "0" {
		return "false"
	}

	// Normalize now() function
	if strings.Contains(def, "now()") || strings.Contains(def, "CURRENT_TIMESTAMP") {
		return "now()"
	}

	return def
}

// normalizeExpression normalizes SQL expressions for comparison
func normalizeExpression(expr string) string {
	expr = strings.TrimSpace(expr)
	expr = strings.ToLower(expr)
	expr = strings.TrimPrefix(expr, "check ")
	expr = strings.TrimPrefix(expr, "check")

	// PG 不保存表达式原文，只保存解析树，pg_get_expr 回读时把 `x IN (a, b)`
	// 渲染成 `x = ANY (ARRAY[a, b])`。实体里写的是前者，回读的是后者，两边
	// 字符串永远不等 —— uk_fapiao_requests_invoice_active（WHERE status IN (1, 2)）
	// 因此每次启动都被判成"变了"，DROP + CREATE 一遍。这里统一归一成 IN (...)。
	//
	// 必须放在下面的 Trim("()") 之前：Trim 会把 `...array[1, 2]))` 尾部的括号
	// 一并切掉，之后就再也匹配不到完整的 `= any (...)` 了。
	expr = anyArrayExprRe.ReplaceAllString(expr, "in ($1)")

	// `(col)::text` → `col` 同样要在 Trim 之前做：回读的 `((status)::text = 'x'::text)`
	// 先被 Trim 切掉开头两个括号，就只剩 `status)::text`，再也配不上了，
	// 部分索引 WHERE status = 'x' 因此每次启动都 DROP + CREATE。
	expr = colTextCastRe.ReplaceAllString(expr, "$1")

	expr = strings.Trim(expr, "()")

	expr = colTextCastRe.ReplaceAllString(expr, "$1")
	expr = regexp.MustCompile(`::text`).ReplaceAllString(expr, "")

	for strings.Contains(expr, "((") {
		expr = strings.ReplaceAll(expr, "((", "(")
	}
	for strings.Contains(expr, "))") {
		expr = strings.ReplaceAll(expr, "))", ")")
	}

	// 逗号两侧的空白：实体里常写 `in (1,2)`，pg_get_expr 渲染成 `1, 2`。
	expr = commaSpaceRe.ReplaceAllString(expr, ", ")

	expr = strings.Join(strings.Fields(expr), " ")
	return expr
}

var (
	// `= any (array[...])` → `in (...)`。此时 expr 已经全小写。
	anyArrayExprRe = regexp.MustCompile(`=\s*any\s*\(\s*array\[([^\]]*)\]\s*\)`)
	commaSpaceRe   = regexp.MustCompile(`\s*,\s*`)
	colTextCastRe  = regexp.MustCompile(`\(([a-z_]+)\)::text`)
)

// indexesEqual checks if two indexes are equivalent
func indexesEqual(a, b IndexMeta) bool {
	if a.Unique != b.Unique {
		return false
	}

	if len(a.Columns) != len(b.Columns) {
		return false
	}

	for i := range a.Columns {
		if a.Columns[i] != b.Columns[i] {
			return false
		}
	}

	if normalizeExpression(a.Where) != normalizeExpression(b.Where) {
		return false
	}

	return true
}

// foreignKeysEqual checks if two foreign keys are equivalent
func foreignKeysEqual(a, b ForeignKeyMeta) bool {
	return a.Column == b.Column &&
		a.ForeignTable == b.ForeignTable &&
		a.ForeignColumn == b.ForeignColumn &&
		normalizeAction(a.OnDelete) == normalizeAction(b.OnDelete) &&
		normalizeAction(a.OnUpdate) == normalizeAction(b.OnUpdate)
}

// normalizeAction normalizes foreign key action names
func normalizeAction(action string) string {
	action = strings.ToUpper(strings.TrimSpace(action))
	if action == "" {
		return "NO ACTION"
	}
	return action
}

// generateFKName generates a foreign key constraint name
func generateFKName(tableName, columnName string) string {
	return fmt.Sprintf("fk_%s_%s", tableName, columnName)
}

// HasChanges returns true if there are any changes to apply
func (d *SchemaDiff) HasChanges() bool {
	return d.NeedsCreate ||
		len(d.ColumnsToAdd) > 0 ||
		len(d.ColumnsToModify) > 0 ||
		len(d.IndexesToAdd) > 0 ||
		len(d.IndexesToDrop) > 0 ||
		len(d.ForeignKeysToAdd) > 0 ||
		len(d.ForeignKeysToDrop) > 0 ||
		len(d.ChecksToAdd) > 0 ||
		len(d.ChecksToDrop) > 0
}
