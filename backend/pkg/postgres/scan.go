package postgres

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func RowToStructByName[T any](row pgx.CollectableRow) (T, error) {
	var value T
	err := (&namedStructRowScanner{ptrToStruct: &value, lax: false}).ScanRow(row)
	return value, err
}

// RowToStructByNameLax 将行数据扫描到结构体（宽松模式，明确支持部分字段）
//
// 此函数与 RowToStructByName 功能相同，但更明确地表示支持部分字段扫描。
// 当查询结果中的列数少于结构体字段数时，未匹配的字段将保持零值，不会报错。
//
// 用于 pgx.CollectRows 或 pgx.CollectOneRow
//
// 示例:
//
//	// 只查询 3 个字段，但扫描到有 20 个字段的结构体
//	rows, _ := pool.Query(ctx, "SELECT id, name, email FROM users")
//	users, err := pgx.CollectRows(rows, RowToStructByNameLax[entity.User])
//	// users[0].Id, Name, Email 有值，其他 17 个字段为零值
func RowToStructByNameLax[T any](row pgx.CollectableRow) (T, error) {
	var value T
	err := (&namedStructRowScanner{ptrToStruct: &value, lax: true}).ScanRow(row)
	return value, err
}

// RowToStructByNameStrict 将行数据扫描到结构体（严格模式）
//
// 与 RowToStructByName 不同，此函数要求查询结果中的所有列都必须在结构体中有对应字段。
// 如果结构体中有字段在查询结果中不存在，将返回错误。
//
// 注意：大多数情况下应使用 RowToStructByName 或 RowToStructByNameLax（宽松模式）
func RowToStructByNameStrict[T any](row pgx.CollectableRow) (T, error) {
	var value T
	err := (&namedStructRowScanner{ptrToStruct: &value, lax: false}).ScanRow(row)
	return value, err
}

type namedStructRowScanner struct {
	ptrToStruct any
	lax         bool
}

func (rs *namedStructRowScanner) ScanRow(rows pgx.CollectableRow) error {
	typ := reflect.TypeOf(rs.ptrToStruct).Elem()
	// 返回字段
	fldDesc := rows.FieldDescriptions()
	structFields, err := lookupNamedStructFields(typ, fldDesc)
	if err != nil {
		return err
	}
	if !rs.lax {
		if structFields.missingField != "" {
			return fmt.Errorf("返回结果中找不到字段 %s", structFields.missingField)
		}
		for i, f := range structFields.fields {
			if f.path == nil {
				return fmt.Errorf("struct doesn't have corresponding row field %s", fldDesc[i].Name)
			}
		}
	}
	fields := structFields.fields
	scanTargets := setupStructScanTargets(rs.ptrToStruct, fields)
	return rows.Scan(scanTargets...)
}

type structRowField struct {
	path []int
}

type namedStructFields struct {
	fields []structRowField
	// missingField 是结构体中第一个没有对应行字段的字段
	// 用于为非宽松查询构造正确的错误消息
	missingField string
}

type namedStructFieldsKey struct {
	t        reflect.Type
	colNames string
}

var namedStructFieldMap sync.Map

const structTagKey = "db"

func lookupNamedStructFields(t reflect.Type, fldDesc []pgconn.FieldDescription) (*namedStructFields, error) {
	key := namedStructFieldsKey{
		t:        t,
		colNames: joinFieldNames(fldDesc),
	}
	if cached, ok := namedStructFieldMap.Load(key); ok {
		return cached.(*namedStructFields), nil
	}

	// 可以使用两级缓存，首先为类型计算一次 key -> fields 映射，按类型缓存，
	// 然后使用它来计算给定列集的 column -> fields 映射
	fieldStack := make([]int, 0, 1)
	fields, missingField := computeNamedStructFields(
		fldDesc,
		t,
		make([]structRowField, len(fldDesc)),
		&fieldStack, "",
	)

	fieldsInterface, _ := namedStructFieldMap.LoadOrStore(
		key,
		&namedStructFields{fields: fields, missingField: missingField},
	)
	return fieldsInterface.(*namedStructFields), nil
}

func computeNamedStructFields(
	fldDesc []pgconn.FieldDescription,
	t reflect.Type,
	fields []structRowField,
	fieldStack *[]int,
	prefix string,
) ([]structRowField, string) {
	var missingField string
	tail := len(*fieldStack)
	*fieldStack = append(*fieldStack, 0)
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		(*fieldStack)[tail] = i
		if sf.PkgPath != "" && !sf.Anonymous {
			// 字段未导出，跳过
			continue
		}
		// 处理匿名结构体嵌入，但不处理嵌入的指针
		dbTag := sf.Tag.Get(structTagKey)
		// if dbTagPresent {
		// 	dbTag, _, _ = strings.Cut(dbTag, ",")
		// }
		if sf.Anonymous && sf.Type.Kind() == reflect.Struct {
			var prefixStr string
			if dbTag != "" {
				prefixStr = prefix + dbTag + "_"
			}
			var missingSubField string

			fields, missingSubField = computeNamedStructFields(
				fldDesc,
				sf.Type,
				fields,
				fieldStack,
				prefixStr,
			)
			if missingField == "" {
				missingField = missingSubField
			}
		} else {
			if dbTag == "-" {
				// 字段被忽略，跳过
				continue
			}
			colName := prefix + dbTag
			// fieldPos := fieldPosByName(fldDesc, colName, !dbTagPresent)
			// 可删除 dbTagPresent 是因为 db_gen 生成的字段均含有 `db` tag
			fieldPos := fieldPosByName(fldDesc, colName)
			if fieldPos == -1 {
				if missingField == "" {
					missingField = colName
				}
				continue
			}
			fields[fieldPos] = structRowField{
				path: append([]int(nil), *fieldStack...),
			}
		}
	}
	*fieldStack = (*fieldStack)[:tail]

	return fields, missingField
}
func joinFieldNames(fldDesc []pgconn.FieldDescription) string {
	switch len(fldDesc) {
	case 0:
		return ""
	case 1:
		return fldDesc[0].Name
	}

	totalSize := len(fldDesc) - 1 // 分隔符字节的空间
	for _, d := range fldDesc {
		totalSize += len(d.Name)
	}
	var b strings.Builder
	b.Grow(totalSize)
	b.WriteString(fldDesc[0].Name)
	for _, d := range fldDesc[1:] {
		b.WriteByte(0) // 使用 NUL 字节连接，因为它（可能）不是有效的列字符
		b.WriteString(d.Name)
	}

	return b.String()
}

func fieldPosByName(fldDesc []pgconn.FieldDescription, field string) (i int) {
	i = -1
	for i, desc := range fldDesc {
		if desc.Name == field {
			// fmt.Println("->search idx:", i)
			return i
		}
	}
	return
}

func setupStructScanTargets(receiver any, fields []structRowField) []any {
	scanTargets := make([]any, len(fields))
	v := reflect.ValueOf(receiver).Elem()
	for i, f := range fields {
		if f.path == nil {
			scanTargets[i] = new(any)
			continue
		}
		scanTargets[i] = v.FieldByIndex(f.path).Addr().Interface()
	}
	return scanTargets
}
