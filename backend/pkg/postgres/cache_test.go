package postgres

import (
	"reflect"
	"sync"
	"testing"
)

// ========== 测试用模型 ==========

type BasicModel struct {
	ID   int64  `orm:"id,pk,auto" json:"id"`
	Name string `orm:"name" json:"name"`
	Age  int    `orm:"age" json:"age"`
}

type SkipFieldModel struct {
	ID      int64  `orm:"id,pk"`
	Name    string `orm:"name"`
	Ignored string `orm:"-"`
	private int    //nolint:unused // 测试：非导出字段应被跳过
}

type RelationParentModel struct {
	ID      int64                `orm:"id,pk,auto"`
	Name    string               `orm:"name"`
	Profile *RelationChildModel  `orm:"relation:hasOne;local_key:id;foreign_key:user_id"`
	Posts   []RelationChildModel `orm:"relation:hasMany;local_key:id;foreign_key:author_id"`
}

type RelationChildModel struct {
	ID       int64  `orm:"id,pk,auto"`
	UserID   int64  `orm:"user_id"`
	AuthorID int64  `orm:"author_id"`
	Title    string `orm:"title"`
}

type LegacyModel struct {
	ID   int64  `orm:"primary:true;column:id" json:"id"`
	Name string `orm:"column:name" json:"name"`
}

type NoTagFieldModel struct {
	ID   int64
	Name string
}

type ManyFieldsModel struct {
	F1  int64  `orm:"f1,pk"`
	F2  string `orm:"f2"`
	F3  string `orm:"f3"`
	F4  string `orm:"f4"`
	F5  string `orm:"f5"`
	F6  string `orm:"f6"`
	F7  string `orm:"f7"`
	F8  string `orm:"f8"`
	F9  string `orm:"f9"`
	F10 string `orm:"f10"`
}

// ========== RegisterModel 测试 ==========

func TestRegisterModel_Basic(t *testing.T) {
	RegisterModel[BasicModel]("basic_models")
	schema := GetSchema(&BasicModel{})

	if schema == nil {
		t.Fatal("schema should not be nil")
	}
	if schema.TableName != `"basic_models"` {
		t.Errorf("table name: got %q, want %q", schema.TableName, `"basic_models"`)
	}
	if len(schema.Fields) != 3 {
		t.Errorf("field count: got %d, want 3", len(schema.Fields))
	}
	if schema.GoType != reflect.TypeOf(BasicModel{}) {
		t.Errorf("GoType mismatch")
	}

	// 验证字段顺序
	expectedCols := []string{"id", "name", "age"}
	for i, f := range schema.Fields {
		if f.ColumnName != expectedCols[i] {
			t.Errorf("field[%d] column: got %q, want %q", i, f.ColumnName, expectedCols[i])
		}
	}
}

func TestRegisterModel_PrimaryKey(t *testing.T) {
	RegisterModel[BasicModel]("basic_models")
	schema := GetSchema(&BasicModel{})

	if schema.PrimaryKey == nil {
		t.Fatal("primary key should be set")
	}
	if schema.PrimaryKey.ColumnName != "id" {
		t.Errorf("pk column: got %q, want %q", schema.PrimaryKey.ColumnName, "id")
	}
	if !schema.PrimaryKey.PrimaryKey {
		t.Error("pk flag should be true")
	}
	if !schema.PrimaryKey.AutoIncr {
		t.Error("auto flag should be true")
	}
}

func TestRegisterModel_Idempotent(t *testing.T) {
	type IdempotentModel struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[IdempotentModel]("first_name")
	RegisterModel[IdempotentModel]("second_name") // 不应覆盖

	schema := GetSchema(&IdempotentModel{})
	if schema.TableName != `"first_name"` {
		t.Errorf("re-registration overwrote: got %q, want %q", schema.TableName, `"first_name"`)
	}
}

func TestRegisterModel_PointerTypeParam(t *testing.T) {
	type PtrTypeModel struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[*PtrTypeModel]("ptr_type_models")

	schema := GetSchema(&PtrTypeModel{})
	if schema == nil {
		t.Fatal("should find schema registered via pointer type param")
	}
	if schema.TableName != `"ptr_type_models"` {
		t.Errorf("table name: got %q", schema.TableName)
	}
}

func TestRegisterModel_SkipsIgnoredAndUnexported(t *testing.T) {
	RegisterModel[SkipFieldModel]("skip_fields")
	schema := GetSchema(&SkipFieldModel{})

	// ID + Name = 2 fields (Ignored has "-", private is unexported)
	if len(schema.Fields) != 2 {
		t.Errorf("field count: got %d, want 2", len(schema.Fields))
	}

	// 验证 ColumnToField 也只有 2 个
	if len(schema.ColumnToField) != 2 {
		t.Errorf("ColumnToField count: got %d, want 2", len(schema.ColumnToField))
	}
}

func TestRegisterModel_Relations(t *testing.T) {
	RegisterModel[RelationParentModel]("relation_parents")
	schema := GetSchema(&RelationParentModel{})

	if len(schema.Relations) != 2 {
		t.Errorf("relation count: got %d, want 2", len(schema.Relations))
	}

	// Profile: hasOne
	profileRel, ok := schema.Relations["Profile"]
	if !ok {
		t.Fatal("Profile relation not found")
	}
	if profileRel.Type != HasOne {
		t.Errorf("Profile type: got %q, want %q", profileRel.Type, HasOne)
	}
	if profileRel.LocalKey != "id" {
		t.Errorf("Profile local_key: got %q, want %q", profileRel.LocalKey, "id")
	}
	if profileRel.ForeignKey != "user_id" {
		t.Errorf("Profile foreign_key: got %q, want %q", profileRel.ForeignKey, "user_id")
	}

	// Posts: hasMany
	postsRel, ok := schema.Relations["Posts"]
	if !ok {
		t.Fatal("Posts relation not found")
	}
	if postsRel.Type != HasMany {
		t.Errorf("Posts type: got %q, want %q", postsRel.Type, HasMany)
	}
	if postsRel.ForeignKey != "author_id" {
		t.Errorf("Posts foreign_key: got %q, want %q", postsRel.ForeignKey, "author_id")
	}
}

func TestRegisterModel_ColumnToField(t *testing.T) {
	RegisterModel[BasicModel]("basic_models")
	schema := GetSchema(&BasicModel{})

	// 通过 ColumnToField 查找
	idField, ok := schema.ColumnToField["id"]
	if !ok {
		t.Fatal("ColumnToField should contain 'id'")
	}
	if idField.GoName != "ID" {
		t.Errorf("id field GoName: got %q, want %q", idField.GoName, "ID")
	}

	nameField, ok := schema.ColumnToField["name"]
	if !ok {
		t.Fatal("ColumnToField should contain 'name'")
	}
	if nameField.GoName != "Name" {
		t.Errorf("name field GoName: got %q, want %q", nameField.GoName, "Name")
	}
}

func TestRegisterModel_FieldOffset(t *testing.T) {
	RegisterModel[BasicModel]("basic_models")
	schema := GetSchema(&BasicModel{})

	// 字段偏移量应与 reflect 一致
	typ := reflect.TypeOf(BasicModel{})
	for _, f := range schema.Fields {
		structField, ok := typ.FieldByName(f.GoName)
		if !ok {
			t.Errorf("field %q not found in struct", f.GoName)
			continue
		}
		if f.Offset != structField.Offset {
			t.Errorf("field %q offset: got %d, want %d", f.GoName, f.Offset, structField.Offset)
		}
	}
}

// ========== GetSchema 测试 ==========

func TestGetSchema_WithPointer(t *testing.T) {
	type SchemaPtr struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[SchemaPtr]("schema_ptr")

	schema := GetSchema(&SchemaPtr{})
	if schema == nil {
		t.Fatal("GetSchema with pointer should work")
	}
}

func TestGetSchema_WithValue(t *testing.T) {
	type SchemaVal struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[SchemaVal]("schema_val")

	schema := GetSchema(SchemaVal{})
	if schema == nil {
		t.Fatal("GetSchema with value should work")
	}
}

func TestGetSchema_PointerAndValueReturnSame(t *testing.T) {
	type SameSchema struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[SameSchema]("same_schema")

	s1 := GetSchema(&SameSchema{})
	s2 := GetSchema(SameSchema{})
	if s1 != s2 {
		t.Error("pointer and value should return the same schema instance")
	}
}

func TestGetSchema_Panic(t *testing.T) {
	type UnregisteredModel struct{ X int }

	defer func() {
		r := recover()
		if r == nil {
			t.Error("GetSchema should panic for unregistered model")
		}
		msg, ok := r.(string)
		if !ok {
			t.Errorf("panic value should be string, got %T", r)
		}
		if msg == "" {
			t.Error("panic message should not be empty")
		}
	}()

	GetSchema(&UnregisteredModel{})
}

// ========== TryGetSchema 测试 ==========

func TestTryGetSchema_Found(t *testing.T) {
	type TryFound struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[TryFound]("try_found")

	schema, ok := TryGetSchema(&TryFound{})
	if !ok {
		t.Error("should find registered model")
	}
	if schema == nil {
		t.Error("schema should not be nil")
	}
}

func TestTryGetSchema_NotFound(t *testing.T) {
	type TryNotFound struct{ X int }

	schema, ok := TryGetSchema(&TryNotFound{})
	if ok {
		t.Error("should not find unregistered model")
	}
	if schema != nil {
		t.Error("schema should be nil")
	}
}

func TestTryGetSchema_ValueType(t *testing.T) {
	type TryValue struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[TryValue]("try_value")

	schema, ok := TryGetSchema(TryValue{})
	if !ok || schema == nil {
		t.Error("TryGetSchema should work with value type")
	}
}

// ========== ParseModelInfo 测试 ==========

func TestParseModelInfo_Basic(t *testing.T) {
	schema := ParseModelInfo[LegacyModel]()

	if schema == nil {
		t.Fatal("ParseModelInfo should return schema")
	}
	if schema.TableName != "legacymodel" {
		t.Errorf("table name: got %q, want %q", schema.TableName, "legacymodel")
	}
	if schema.PrimaryKey == nil {
		t.Fatal("primary key should be detected")
	}
	if schema.PrimaryKey.ColumnName != "id" {
		t.Errorf("pk column: got %q, want %q", schema.PrimaryKey.ColumnName, "id")
	}
}

func TestParseModelInfo_Cached(t *testing.T) {
	type CachedLegacy struct {
		ID int64 `orm:"primary:true;column:id" json:"id"`
	}

	s1 := ParseModelInfo[CachedLegacy]()
	s2 := ParseModelInfo[CachedLegacy]()

	if s1 != s2 {
		t.Error("second call should return cached schema (same pointer)")
	}
}

func TestParseModelInfo_ColumnPriority(t *testing.T) {
	type ColPriority struct {
		ID   int64  `orm:"column:custom_id" json:"json_id"`
		Name string `json:"json_name"`
		Raw  string
	}

	schema := ParseModelInfo[ColPriority]()

	// column tag 优先于 json tag
	idField := schema.ColumnToField["custom_id"]
	if idField == nil {
		t.Fatal("column tag should take priority")
	}

	// json tag 次优先
	nameField := schema.ColumnToField["json_name"]
	if nameField == nil {
		t.Fatal("json tag should be used when no column tag")
	}

	// 无 tag 使用小写字段名
	rawField := schema.ColumnToField["raw"]
	if rawField == nil {
		t.Fatal("should fallback to lowercase field name")
	}
}

// ========== parseFieldSchemaExtended 测试 ==========

func TestParseFieldSchemaExtended_FullTag(t *testing.T) {
	field := reflect.StructField{
		Name:   "ID",
		Type:   reflect.TypeOf(int64(0)),
		Offset: 0,
		Tag:    `orm:"id,pk,auto" json:"id"`,
	}

	schema := parseFieldSchemaExtended(field, "id,pk,auto")

	if schema.ColumnName != "id" {
		t.Errorf("column: got %q, want %q", schema.ColumnName, "id")
	}
	if !schema.PrimaryKey {
		t.Error("should be primary key")
	}
	if !schema.AutoIncr {
		t.Error("should be auto-increment")
	}
	if schema.GoName != "ID" {
		t.Errorf("GoName: got %q, want %q", schema.GoName, "ID")
	}
}

func TestParseFieldSchemaExtended_ColumnOnly(t *testing.T) {
	field := reflect.StructField{
		Name:   "Username",
		Type:   reflect.TypeOf(""),
		Offset: 8,
		Tag:    `orm:"user_name"`,
	}

	schema := parseFieldSchemaExtended(field, "user_name")

	if schema.ColumnName != "user_name" {
		t.Errorf("column: got %q, want %q", schema.ColumnName, "user_name")
	}
	if schema.PrimaryKey {
		t.Error("should not be primary key")
	}
	if schema.AutoIncr {
		t.Error("should not be auto-increment")
	}
}

func TestParseFieldSchemaExtended_EmptyTag(t *testing.T) {
	field := reflect.StructField{
		Name:   "SomeField",
		Type:   reflect.TypeOf(""),
		Offset: 0,
		Tag:    ``,
	}

	schema := parseFieldSchemaExtended(field, "")

	if schema.ColumnName != "SomeField" {
		t.Errorf("should default to field name: got %q", schema.ColumnName)
	}
}

func TestParseFieldSchemaExtended_PkOnly(t *testing.T) {
	field := reflect.StructField{
		Name:   "ID",
		Type:   reflect.TypeOf(int64(0)),
		Offset: 0,
		Tag:    `orm:"id,pk"`,
	}

	schema := parseFieldSchemaExtended(field, "id,pk")

	if !schema.PrimaryKey {
		t.Error("should be primary key")
	}
	if schema.AutoIncr {
		t.Error("should not be auto-increment")
	}
}

func TestParseFieldSchemaExtended_PreservesOffset(t *testing.T) {
	field := reflect.StructField{
		Name:   "Name",
		Type:   reflect.TypeOf(""),
		Offset: 42,
		Tag:    `orm:"name"`,
	}

	schema := parseFieldSchemaExtended(field, "name")

	if schema.Offset != 42 {
		t.Errorf("offset: got %d, want 42", schema.Offset)
	}
}

// ========== parseFieldTags 测试 ==========

func TestParseFieldTags_OrmKeyValue(t *testing.T) {
	tag := reflect.StructTag(`orm:"relation:hasOne;local_key:id;foreign_key:user_id"`)
	tags := parseFieldTags(tag)

	if tags["relation"] != "hasOne" {
		t.Errorf("relation: got %q, want %q", tags["relation"], "hasOne")
	}
	if tags["local_key"] != "id" {
		t.Errorf("local_key: got %q, want %q", tags["local_key"], "id")
	}
	if tags["foreign_key"] != "user_id" {
		t.Errorf("foreign_key: got %q, want %q", tags["foreign_key"], "user_id")
	}
}

func TestParseFieldTags_JsonTag(t *testing.T) {
	tag := reflect.StructTag(`json:"user_name"`)
	tags := parseFieldTags(tag)

	if tags["json"] != "user_name" {
		t.Errorf("json: got %q, want %q", tags["json"], "user_name")
	}
}

func TestParseFieldTags_OrmAndJson(t *testing.T) {
	tag := reflect.StructTag(`orm:"relation:hasOne;local_key:id" json:"profile"`)
	tags := parseFieldTags(tag)

	if tags["relation"] != "hasOne" {
		t.Errorf("relation: got %q", tags["relation"])
	}
	if tags["local_key"] != "id" {
		t.Errorf("local_key: got %q", tags["local_key"])
	}
	if tags["json"] != "profile" {
		t.Errorf("json: got %q", tags["json"])
	}
}

func TestParseFieldTags_Empty(t *testing.T) {
	tag := reflect.StructTag(``)
	tags := parseFieldTags(tag)

	if len(tags) != 0 {
		t.Errorf("empty tag should produce empty map, got %d entries", len(tags))
	}
}

func TestParseFieldTags_SimpleOrmTag(t *testing.T) {
	// 简单的 orm tag（无 key:value 格式）不应产生条目
	tag := reflect.StructTag(`orm:"name"`)
	tags := parseFieldTags(tag)

	// "name" 没有冒号，不会被解析为 key:value
	if _, ok := tags["name"]; ok {
		t.Error("simple orm tag without colon should not create entry")
	}
}

// ========== parseRelationFromTags 测试 ==========

func TestParseRelationFromTags_HasOne(t *testing.T) {
	field := reflect.StructField{
		Name: "Profile",
		Type: reflect.TypeOf(&RelationChildModel{}),
	}
	tags := map[string]string{
		"relation":    "hasOne",
		"local_key":   "id",
		"foreign_key": "user_id",
		"target":      "profiles",
	}

	rel := parseRelationFromTags(field, tags)

	if rel == nil {
		t.Fatal("should parse hasOne relation")
	}
	if rel.Type != HasOne {
		t.Errorf("type: got %q, want %q", rel.Type, HasOne)
	}
	if rel.Target != "profiles" {
		t.Errorf("target: got %q, want %q", rel.Target, "profiles")
	}
	if rel.LocalKey != "id" {
		t.Errorf("local_key: got %q", rel.LocalKey)
	}
	if rel.ForeignKey != "user_id" {
		t.Errorf("foreign_key: got %q", rel.ForeignKey)
	}
}

func TestParseRelationFromTags_HasMany(t *testing.T) {
	field := reflect.StructField{
		Name: "Posts",
		Type: reflect.SliceOf(reflect.TypeOf(RelationChildModel{})),
	}
	tags := map[string]string{
		"relation":    "hasMany",
		"local_key":   "id",
		"foreign_key": "author_id",
	}

	rel := parseRelationFromTags(field, tags)

	if rel == nil {
		t.Fatal("should parse hasMany relation")
	}
	if rel.Type != HasMany {
		t.Errorf("type: got %q, want %q", rel.Type, HasMany)
	}
	// 从 slice 元素推断 target
	if rel.Target != "relationchildmodel" {
		t.Errorf("inferred target: got %q, want %q", rel.Target, "relationchildmodel")
	}
}

func TestParseRelationFromTags_BelongsTo(t *testing.T) {
	field := reflect.StructField{
		Name: "Author",
		Type: reflect.TypeOf(&BasicModel{}),
	}
	tags := map[string]string{
		"relation":    "belongsTo",
		"local_key":   "author_id",
		"foreign_key": "id",
	}

	rel := parseRelationFromTags(field, tags)

	if rel == nil {
		t.Fatal("should parse belongsTo relation")
	}
	if rel.Type != BelongsTo {
		t.Errorf("type: got %q, want %q", rel.Type, BelongsTo)
	}
}

func TestParseRelationFromTags_InferTargetFromPointer(t *testing.T) {
	field := reflect.StructField{
		Name: "Profile",
		Type: reflect.TypeOf(&RelationChildModel{}),
	}
	tags := map[string]string{
		"relation":    "hasOne",
		"local_key":   "id",
		"foreign_key": "user_id",
	}

	rel := parseRelationFromTags(field, tags)

	if rel.Target != "relationchildmodel" {
		t.Errorf("inferred target from pointer: got %q", rel.Target)
	}
}

func TestParseRelationFromTags_NoRelation(t *testing.T) {
	field := reflect.StructField{
		Name: "Name",
		Type: reflect.TypeOf(""),
	}
	tags := map[string]string{}

	rel := parseRelationFromTags(field, tags)
	if rel != nil {
		t.Error("should return nil for non-relation field")
	}
}

// ========== getColumnNameFromField 测试 ==========

func TestGetColumnNameFromField(t *testing.T) {
	tests := []struct {
		name     string
		field    reflect.StructField
		tags     map[string]string
		expected string
	}{
		{
			name:     "column tag 优先",
			field:    reflect.StructField{Name: "UserName"},
			tags:     map[string]string{"column": "user_name"},
			expected: "user_name",
		},
		{
			name:     "json tag 次优先",
			field:    reflect.StructField{Name: "UserName"},
			tags:     map[string]string{"json": "userName"},
			expected: "userName",
		},
		{
			name:     "字段名小写兜底",
			field:    reflect.StructField{Name: "UserName"},
			tags:     map[string]string{},
			expected: "username",
		},
		{
			name:     "column 优先于 json",
			field:    reflect.StructField{Name: "UserName"},
			tags:     map[string]string{"column": "col_name", "json": "jsonName"},
			expected: "col_name",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getColumnNameFromField(tt.field, tt.tags)
			if got != tt.expected {
				t.Errorf("got %q, want %q", got, tt.expected)
			}
		})
	}
}

// ========== getTableNameFromType 测试 ==========

func TestGetTableNameFromType(t *testing.T) {
	typ := reflect.TypeOf(BasicModel{})
	name := getTableNameFromType(typ)
	if name != "basicmodel" {
		t.Errorf("got %q, want %q", name, "basicmodel")
	}
}

// ========== 并发安全测试 ==========

func TestConcurrentGetSchema(t *testing.T) {
	type ConcReadModel struct {
		ID   int64  `orm:"id,pk"`
		Name string `orm:"name"`
	}
	RegisterModel[ConcReadModel]("conc_read")

	var wg sync.WaitGroup
	for i := range 1000 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			schema := GetSchema(&ConcReadModel{})
			if schema == nil {
				t.Errorf("goroutine %d: schema is nil", n)
			}
			if schema.TableName != `"conc_read"` {
				t.Errorf("goroutine %d: wrong table name %q", n, schema.TableName)
			}
		}(i)
	}
	wg.Wait()
}

func TestConcurrentRegisterAndGet(t *testing.T) {
	type ConcRaceModel struct {
		ID int64 `orm:"id,pk"`
	}

	var wg sync.WaitGroup

	// 并发注册
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			RegisterModel[ConcRaceModel]("race_models")
		}()
	}
	wg.Wait()

	// 并发读取
	for range 1000 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			schema := GetSchema(&ConcRaceModel{})
			if schema == nil {
				t.Error("schema is nil")
			}
		}()
	}
	wg.Wait()
}

func TestConcurrentTryGetSchema(t *testing.T) {
	type ConcTryModel struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[ConcTryModel]("conc_try")

	var wg sync.WaitGroup
	for range 1000 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			schema, ok := TryGetSchema(&ConcTryModel{})
			if !ok || schema == nil {
				t.Error("should find registered model")
			}
		}()
	}
	wg.Wait()
}

// ========== Benchmark ==========

// BenchmarkGetSchema_Pointer 测试 GetSchema 热路径性能（指针类型直接命中）
func BenchmarkGetSchema_Pointer(b *testing.B) {
	type BenchPtrModel struct {
		ID   int64  `orm:"id,pk"`
		Name string `orm:"name"`
		Age  int    `orm:"age"`
	}
	RegisterModel[BenchPtrModel]("bench_ptr")
	m := &BenchPtrModel{}

	b.ResetTimer()
	for range b.N {
		GetSchema(m)
	}
}

// BenchmarkGetSchema_Value 测试 GetSchema 值类型回退路径
func BenchmarkGetSchema_Value(b *testing.B) {
	type BenchValModel struct {
		ID   int64  `orm:"id,pk"`
		Name string `orm:"name"`
	}
	RegisterModel[BenchValModel]("bench_val")
	m := BenchValModel{}

	b.ResetTimer()
	for range b.N {
		GetSchema(m)
	}
}

// BenchmarkGetSchema_Parallel 测试 GetSchema 并行性能（零竞争）
func BenchmarkGetSchema_Parallel(b *testing.B) {
	type BenchParModel struct {
		ID   int64  `orm:"id,pk"`
		Name string `orm:"name"`
	}
	RegisterModel[BenchParModel]("bench_par")
	m := &BenchParModel{}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			GetSchema(m)
		}
	})
}

// BenchmarkTryGetSchema 测试 TryGetSchema 性能
func BenchmarkTryGetSchema(b *testing.B) {
	type BenchTryModel struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[BenchTryModel]("bench_try")
	m := &BenchTryModel{}

	b.ResetTimer()
	for range b.N {
		TryGetSchema(m)
	}
}

// BenchmarkRegisterModel_AlreadyRegistered 测试已注册模型的快速跳过
func BenchmarkRegisterModel_AlreadyRegistered(b *testing.B) {
	type BenchRegModel struct {
		ID int64 `orm:"id,pk"`
	}
	RegisterModel[BenchRegModel]("bench_reg")

	b.ResetTimer()
	for range b.N {
		RegisterModel[BenchRegModel]("bench_reg")
	}
}

// BenchmarkParseFieldSchemaExtended 测试字段解析性能
func BenchmarkParseFieldSchemaExtended(b *testing.B) {
	field := reflect.TypeOf(BasicModel{}).Field(0) // ID field
	tag := "id,pk,auto"

	b.ResetTimer()
	for range b.N {
		parseFieldSchemaExtended(field, tag)
	}
}

// BenchmarkParseFieldTags 测试标签解析性能
func BenchmarkParseFieldTags(b *testing.B) {
	tag := reflect.StructTag(`orm:"relation:hasOne;local_key:id;foreign_key:user_id" json:"profile"`)

	b.ResetTimer()
	for range b.N {
		parseFieldTags(tag)
	}
}

// BenchmarkParseFieldTags_Simple 测试简单标签解析性能
func BenchmarkParseFieldTags_Simple(b *testing.B) {
	tag := reflect.StructTag(`orm:"name" json:"name"`)

	b.ResetTimer()
	for range b.N {
		parseFieldTags(tag)
	}
}

// BenchmarkGetSchema_ManyFields 测试多字段模型的 GetSchema 性能
func BenchmarkGetSchema_ManyFields(b *testing.B) {
	RegisterModel[ManyFieldsModel]("many_fields")
	m := &ManyFieldsModel{}

	b.ResetTimer()
	for range b.N {
		GetSchema(m)
	}
}
