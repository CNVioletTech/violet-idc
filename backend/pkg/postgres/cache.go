package postgres

import (
	"reflect"
	"strings"
	"sync"
)

// RelationType 关联关系类型
type RelationType string

const (
	HasOne    RelationType = "hasOne"
	HasMany   RelationType = "hasMany"
	BelongsTo RelationType = "belongsTo"
)

// Relation 表示关联关系
type Relation struct {
	Type       RelationType // hasOne, hasMany, belongsTo
	LocalKey   string
	ForeignKey string
	Target     string
}

// FieldSchema 字段元数据
type FieldSchema struct {
	GoName     string            // Go字段名
	ColumnName string            // 数据库列名
	Offset     uintptr           // 字段偏移量
	GoType     reflect.Type      // Go类型
	PrimaryKey bool              // 是否主键
	AutoIncr   bool              // 是否自增
	IsRelation bool              // 是否关联字段
	Relation   *Relation         // 关联关系信息
	Tags       map[string]string // 字段标签
}

// TableSchema 表元数据
type TableSchema struct {
	GoType        reflect.Type
	TableName     string
	Fields        []*FieldSchema
	PrimaryKey    *FieldSchema
	ColumnToField map[string]*FieldSchema
	Relations     map[string]*Relation // 关联关系映射
}

// schemaCache 使用 sync.Map 实现线程安全的 schema 缓存
//
// sync.Map 针对 "写少读多" 场景做了专门优化：
//   - 写入发生在应用启动阶段（RegisterModel），之后的读取路径接近无锁
//   - 每个类型同时注册元素类型（T）和指针类型（*T），GetSchema 热路径可直接命中，无需 Elem() 解引用
var schemaCache sync.Map // map[reflect.Type]*TableSchema

// RegisterModel 注册表模型（线程安全）
//
// 性能优化点：
//   - 使用 reflect.TypeFor[T]() 避免创建零值实例
//   - 预分配 Fields 切片和 ColumnToField map
//   - 使用 strings.Cut 替代 strings.Split 避免中间切片分配
//   - 同时注册 T 和 *T 两个缓存条目，GetSchema 热路径跳过 Kind()+Elem()
func RegisterModel[T any](tableName string) {
	typ := reflect.TypeFor[T]()
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}

	// 快速路径：已注册则跳过
	if _, ok := schemaCache.Load(typ); ok {
		return
	}

	numField := typ.NumField()
	schema := &TableSchema{
		GoType:        typ,
		TableName:     `"` + tableName + `"`,
		Fields:        make([]*FieldSchema, 0, numField),
		ColumnToField: make(map[string]*FieldSchema, numField),
		Relations:     make(map[string]*Relation),
	}

	for i := range numField {
		field := typ.Field(i)

		// 跳过非导出字段
		if field.PkgPath != "" {
			continue
		}

		// 解析字段标签
		ormTag := field.Tag.Get("orm")
		if ormTag == "-" {
			continue
		}
		fieldSchema := parseFieldSchemaExtended(field, ormTag)
		schema.Fields = append(schema.Fields, fieldSchema)
		schema.ColumnToField[fieldSchema.ColumnName] = fieldSchema

		// 记录主键
		if fieldSchema.PrimaryKey {
			schema.PrimaryKey = fieldSchema
		}

		// 记录关联关系
		if fieldSchema.IsRelation && fieldSchema.Relation != nil {
			schema.Relations[field.Name] = fieldSchema.Relation
		}
	}

	// 同时注册元素类型和指针类型，GetSchema 热路径可直接命中
	schemaCache.Store(typ, schema)
	schemaCache.Store(reflect.PointerTo(typ), schema)
}

// parseFieldSchemaExtended 解析字段标签
//
// 使用 strings.Cut 逐段迭代替代 strings.Split，
// 避免分配临时切片 (对于 "id,pk,auto" 节省一个 3 元素 []string 分配)
func parseFieldSchemaExtended(field reflect.StructField, ormTag string) *FieldSchema {
	fieldSchema := &FieldSchema{
		GoName:     field.Name,
		ColumnName: field.Name, // 默认使用字段名
		Offset:     field.Offset,
		GoType:     field.Type,
		Tags:       parseFieldTags(field.Tag),
	}

	// 解析逗号分隔的选项: "column,pk,auto"
	if ormTag != "" {
		name, rest, _ := strings.Cut(ormTag, ",")
		if name != "" {
			fieldSchema.ColumnName = name
		}
		for rest != "" {
			var opt string
			opt, rest, _ = strings.Cut(rest, ",")
			switch opt {
			case "pk":
				fieldSchema.PrimaryKey = true
			case "auto":
				fieldSchema.AutoIncr = true
			}
		}
	}

	// 检查是否是关联字段
	if relation := parseRelationFromTags(field, fieldSchema.Tags); relation != nil {
		fieldSchema.IsRelation = true
		fieldSchema.Relation = relation
	}

	return fieldSchema
}

// parseFieldTags 解析结构体标签
//
// 使用 strings.Cut 迭代替代 strings.Split，避免中间切片分配
func parseFieldTags(tag reflect.StructTag) map[string]string {
	ormTag := tag.Get("orm")
	jsonTag := tag.Get("json")

	tags := make(map[string]string, 4)

	// 解析 orm 标签中的 key:value 对（分号分隔）
	for ormTag != "" {
		var part string
		part, ormTag, _ = strings.Cut(ormTag, ";")
		if k, v, ok := strings.Cut(part, ":"); ok {
			tags[k] = v
		}
	}

	// 解析 json 标签
	if jsonTag != "" {
		tags["json"] = jsonTag
	}

	return tags
}

// parseRelationFromTags 从标签解析关联关系
func parseRelationFromTags(field reflect.StructField, tags map[string]string) *Relation {
	relationType := tags["relation"]
	if relationType == "" {
		return nil
	}

	// 推断目标表名（如果未指定）
	target := tags["target"]
	if target == "" {
		fieldType := field.Type
		if fieldType.Kind() == reflect.Slice {
			fieldType = fieldType.Elem()
		}
		if fieldType.Kind() == reflect.Ptr {
			fieldType = fieldType.Elem()
		}
		target = strings.ToLower(fieldType.Name())
	}

	return &Relation{
		Type:       RelationType(relationType),
		LocalKey:   tags["local_key"],
		ForeignKey: tags["foreign_key"],
		Target:     target,
	}
}

// ParseModelInfo 解析模型结构体（兼容旧接口）
//
// 已优化：首次解析后缓存结果，后续调用直接返回缓存
//
// 注意：此函数使用与 RegisterModel 不同的标签格式（orm:"primary:true;column:name"）
// 推荐使用 RegisterModel + GetSchema 获得更好的性能和一致性
func ParseModelInfo[T any]() *TableSchema {
	typ := reflect.TypeFor[T]()
	if typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}

	// 检查缓存
	if v, ok := schemaCache.Load(typ); ok {
		return v.(*TableSchema)
	}

	numField := typ.NumField()
	schema := &TableSchema{
		GoType:        typ,
		TableName:     getTableNameFromType(typ),
		Fields:        make([]*FieldSchema, 0, numField),
		Relations:     make(map[string]*Relation),
		ColumnToField: make(map[string]*FieldSchema, numField),
	}

	// 解析字段
	for i := range numField {
		field := typ.Field(i)
		fieldSchema := parseFieldForModel(field)

		if fieldSchema.PrimaryKey {
			schema.PrimaryKey = fieldSchema
		}

		if fieldSchema.IsRelation {
			schema.Relations[field.Name] = fieldSchema.Relation
		}

		schema.Fields = append(schema.Fields, fieldSchema)
		schema.ColumnToField[fieldSchema.ColumnName] = fieldSchema
	}

	// 缓存结果（同时注册元素类型和指针类型）
	schemaCache.Store(typ, schema)
	schemaCache.Store(reflect.PointerTo(typ), schema)

	return schema
}

// parseFieldForModel 解析结构体字段（兼容旧接口）
func parseFieldForModel(field reflect.StructField) *FieldSchema {
	tags := parseFieldTags(field.Tag)

	fieldSchema := &FieldSchema{
		GoName:     field.Name,
		ColumnName: getColumnNameFromField(field, tags),
		GoType:     field.Type,
		Offset:     field.Offset,
		Tags:       tags,
	}

	// 检查是否是主键
	if tags["primary"] == "true" {
		fieldSchema.PrimaryKey = true
	}

	// 检查是否是关联字段
	if relation := parseRelationFromTags(field, tags); relation != nil {
		fieldSchema.IsRelation = true
		fieldSchema.Relation = relation
	}

	return fieldSchema
}

// getTableNameFromType 获取表名
func getTableNameFromType(typ reflect.Type) string {
	// 默认使用结构体名称的小写形式
	return strings.ToLower(typ.Name())
}

// getColumnNameFromField 获取列名
func getColumnNameFromField(field reflect.StructField, tags map[string]string) string {
	// 优先使用 orm 标签中的 column
	if column := tags["column"]; column != "" {
		return column
	}

	// 其次使用 json 标签
	if json := tags["json"]; json != "" {
		return json
	}

	// 最后使用字段名的小写形式
	return strings.ToLower(field.Name)
}

// GetSchema 获取表元数据
//
// 热路径优化：RegisterModel 同时注册了 T 和 *T 的缓存条目，
// 传入指针时直接命中，省去 Kind() 判断和 Elem() 调用
func GetSchema(model any) *TableSchema {
	typ := reflect.TypeOf(model)
	// 快速路径：直接查找（指针和值类型均已注册）
	if v, ok := schemaCache.Load(typ); ok {
		return v.(*TableSchema)
	}
	// 回退路径：尝试解引用后查找（兼容未注册指针类型的旧缓存）
	if typ.Kind() == reflect.Ptr {
		if v, ok := schemaCache.Load(typ.Elem()); ok {
			return v.(*TableSchema)
		}
	}
	panic("model not registered: " + typ.String())
}

// TryGetSchema 安全获取表元数据，不会 panic
//
// 当不确定模型是否已注册时使用此函数
func TryGetSchema(model any) (*TableSchema, bool) {
	typ := reflect.TypeOf(model)
	if v, ok := schemaCache.Load(typ); ok {
		return v.(*TableSchema), true
	}
	if typ.Kind() == reflect.Ptr {
		if v, ok := schemaCache.Load(typ.Elem()); ok {
			return v.(*TableSchema), true
		}
	}
	return nil, false
}
