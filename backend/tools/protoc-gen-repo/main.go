package main

import (
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	ormpb "Printf/backend_template/biz/model/base/orm"

	"google.golang.org/protobuf/compiler/protogen"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/pluginpb"

	"Printf/backend_template/tools/codegen"
)

func main() {
	var flags flag.FlagSet

	protogen.Options{
		ParamFunc: flags.Set,
	}.Run(func(gen *protogen.Plugin) error {
		gen.SupportedFeatures = uint64(pluginpb.CodeGeneratorResponse_FEATURE_PROTO3_OPTIONAL)

		for _, f := range gen.Files {
			if !f.Generate {
				continue
			}
			// Only generate for entity files
			if !strings.Contains(f.Proto.GetName(), "entity/") {
				continue
			}
			generateFile(gen, f)
		}
		return nil
	})
}

func generateFile(gen *protogen.Plugin, file *protogen.File) {
	if len(file.Messages) == 0 {
		return
	}

	moduleName := codegen.GetModuleName()
	entityName := ""
	if len(file.Messages) > 0 && file.Messages[0] != nil {
		entityName = file.Messages[0].GoIdent.GoName
	}
	filename := "biz/model/repo/" + toSnakeCase(entityName) + "_repo.gen.go"
	repoImportPath := protogen.GoImportPath(moduleName + "/biz/model/repo")
	g := gen.NewGeneratedFile(filename, repoImportPath)
	// Pre-load custom methods for header generation
	customMethods := loadCustomRepoMethods(entityName)
	imports := collectImportFlags(file, customMethods)
	skippedMethods := collectSkippedMethods(customMethods)
	
	// 输出跳过的方法信息到 stderr
	if len(skippedMethods) > 0 {
		fmt.Fprintf(os.Stderr, "[protoc-gen-repo] %s: 跳过已在 %s_repo.go 中实现的方法: %s\n",
			entityName, toSnakeCase(entityName), strings.Join(skippedMethods, ", "))
	}
	
	generateFileHeader(g, file, entityName, skippedMethods)
	g.P("package repo")
	g.P()

	// Import section
	g.P("import (")
	g.P(`	"context"`)
	if imports.usesEntity || imports.usesGlobals || imports.usesPostgres || imports.usesPgq || imports.usesPgx {
		g.P()
	}
	if imports.usesEntity {
		g.P("\t\"", moduleName, "/biz/model/entity\"")
	}
	if imports.usesGlobals {
		g.P("\t\"", moduleName, "/internal/globals\"")
	}
	if imports.usesPostgres {
		g.P("\t\"", moduleName, "/pkg/postgres\"")
	}
	if imports.usesPgq || imports.usesPgx {
		g.P()
	}
	if imports.usesPgq {
		g.P(`	"github.com/henvic/pgq"`)
	}
	if imports.usesPgx {
		g.P(`	"github.com/jackc/pgx/v5"`)
	}
	g.P(")")
	g.P()

	for _, message := range file.Messages {
		generateRepositoryFromEntity(gen, g, message, customMethods)
		generateCustomRepoFile(moduleName, message.GoIdent.GoName)
	}
}

func generateFileHeader(g *protogen.GeneratedFile, file *protogen.File, entityName string, skippedMethods []string) {
	g.P("// 此文件由 protoc-gen-repo 自动生成，请勿手动修改")
	g.P("// 来源: ", file.Proto.GetName())
	g.P("//")
	g.P("// 本文件包含自动生成的基础仓储代码")
	g.P("// 如需添加自定义方法:")
	g.P("//   1. 创建 ", toSnakeCase(entityName), "_repo.go 文件（如果不存在）")
	g.P("//   2. 定义 ", entityName, "Repo 接口并嵌入 ", entityName, "RepoBase")
	g.P("//   3. 在接口中添加自定义方法并实现")
	g.P("//")
	g.P("// 如需覆盖已生成的方法:")
	g.P("//   1. 在 ", toSnakeCase(entityName), "_repo.go 中实现该方法，接收者为 (*", entityName, "RepoImpl)")
	g.P("//   2. 重新运行代码生成，该方法将自动被跳过")
	g.P("//")
	if len(skippedMethods) > 0 {
		g.P("// 已跳过的方法（已在 ", toSnakeCase(entityName), "_repo.go 中实现）:")
		for _, method := range skippedMethods {
			g.P("//   - ", method)
		}
		g.P("//")
	}
	g.P("// 示例:")
	g.P("//   type ", entityName, "Repo interface {")
	g.P("//       ", entityName, "RepoBase  // 嵌入自动生成的方法")
	g.P("//       FindWithRelations(ctx, id) (*", entityName, "WithRelations, error)  // 自定义方法")
	g.P("//   }")
	g.P()
}

type UniqueIndex struct {
	Column  string
	Columns []string
}

type listFieldInfo struct {
	Column string
	GoName string
	GoType string
	// OrmType 是 (orm.type) 声明的**数据库**列类型（如 "numeric(16,4)" / "inet" / "date"）。
	// 必须带上：光看 proto 的 string 判不出列的真实类型——按本项目的金额约定，
	// numeric 列一律声明成 proto string（decimal 走字符串进出），date/inet 同理。
	// 不区分就会对非文本列发 ILIKE，而 PostgreSQL 没有 numeric/inet/date 的 ~~* 操作符。
	OrmType string
	Field   *protogen.Field
}

// textualOrmTypes 能直接接 ILIKE 的列类型前缀。
// 其余类型（numeric/date/timestamp/inet/uuid/bool/int…）必须先 ::text 再匹配。
var textualOrmTypes = []string{"text", "varchar", "char", "citext"}

// needsTextCastForLike 判断该列做模糊匹配前是否需要显式转 text。
// ormType 为空表示 proto 未声明列类型，由 protoc-gen-entity 按 proto 类型推导，
// string → varchar，本身就是文本列，无需转换。
func needsTextCastForLike(ormType string) bool {
	t := strings.ToLower(strings.TrimSpace(ormType))
	if t == "" {
		return false
	}
	for _, prefix := range textualOrmTypes {
		if strings.HasPrefix(t, prefix) {
			return false
		}
	}
	return true
}

func getMessageFieldGoType(field *protogen.Field) string {
	if field == nil {
		return "interface{}"
	}
	isOptional := field.Desc.HasOptionalKeyword() || (field.Desc.HasPresence() && field.Desc.Kind() != 8)

	var baseType string
	switch field.Desc.Kind().String() {
	case "bool":
		baseType = "bool"
	case "int32", "sint32", "sfixed32":
		baseType = "int32"
	case "int64", "sint64", "sfixed64":
		baseType = "int64"
	case "uint32", "fixed32":
		baseType = "uint32"
	case "uint64", "fixed64":
		baseType = "uint64"
	case "float":
		baseType = "float32"
	case "double":
		baseType = "float64"
	case "string":
		baseType = "string"
		if isOptional {
			return "*" + baseType
		}
		return baseType
	case "bytes":
		return "[]byte"
	case "enum":
		baseType = "int32"
	case "message":
		if field.Message != nil {
			isRepeated := field.Desc.Cardinality().String() == "repeated"
			if strings.HasPrefix(string(field.Message.Desc.FullName()), "entity.") {
				if isRepeated {
					return "[]entity." + field.Message.GoIdent.GoName
				}
				return "*entity." + field.Message.GoIdent.GoName
			}
			if isRepeated {
				return "[]" + field.Message.GoIdent.GoName
			}
			return "*" + field.Message.GoIdent.GoName
		}
		baseType = "interface{}"
	default:
		baseType = "interface{}"
	}

	if isOptional && baseType != "string" && baseType != "[]byte" {
		return "*" + baseType
	}
	return baseType
}

func generateCustomRepoFile(moduleName, entityName string) {
	if strings.TrimSpace(entityName) == "" {
		return
	}
	filename := toSnakeCase(entityName) + "_repo.go"
	targetDir := filepath.Join("biz", "model", "repo")
	targetPath := filepath.Join(targetDir, filename)
	if _, err := os.Stat(targetPath); err == nil {
		return
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return
	}
	content := strings.Join([]string{
		"// " + entityName + " 的自定义仓储方法",
		"// 本文件由人工维护，代码生成时不会被覆盖",
		"",
		"package repo",
		"",
		"// " + entityName + "Repo 是完整的仓储接口",
		"// 包含自动生成的基础方法和自定义方法",
		"type " + entityName + "Repo interface {",
		"\t" + entityName + "RepoBase  // 嵌入 " + toSnakeCase(entityName) + "_repo.gen.go 中自动生成的 CRUD 方法",
		"",
		"\t// 在下方添加自定义方法:",
		"\t// 示例: FindWithRelations(ctx context.Context, id int64) (*" + entityName + "WithRelations, error)",
		"}",
		"",
		"// New" + entityName + "Repo 返回默认的仓储实现",
		"// 实现来自 " + toSnakeCase(entityName) + "_repo.gen.go",
		"func New" + entityName + "Repo() " + entityName + "Repo {",
		"\treturn &" + entityName + "RepoImpl{}",
		"}",
		"",
		"// 验证 " + entityName + "RepoImpl 实现了 " + entityName + "Repo 接口",
		"var _ " + entityName + "Repo = (*" + entityName + "RepoImpl)(nil)",
		"",
		"// ============ 自定义方法实现 ============",
		"",
		"// 在此处添加自定义方法的实现",
		"// 示例:",
		"//",
		"// import (",
		"//     \"context\"",
		"//",
		"//     \"" + moduleName + "/biz/model/entity\"",
		"// )",
		"//",
		"// type " + entityName + "WithRelations struct {",
		"//     " + entityName + " entity." + entityName,
		"//     Relations []Related",
		"// }",
		"//",
		"// func (r *" + entityName + "RepoImpl) FindWithRelations(ctx context.Context, id int64) (*" + entityName + "WithRelations, error) {",
		"//     // 你的自定义实现",
		"//     return nil, nil",
		"// }",
		"",
	}, "\n")
	_ = os.WriteFile(targetPath, []byte(content), 0o644)
}

func generateRepositoryFromEntity(_ *protogen.Plugin, g *protogen.GeneratedFile, entity *protogen.Message, customMethods map[string]struct{}) {
	if entity == nil {
		return
	}

	entityName := entity.GoIdent.GoName
	repoName := entityName + "Repo"
	repoBaseName := repoName + "Base"

	tableName := extractTableOption(entity.Desc.Options())
	if tableName == "" {
		tableName = toSnakeCase(entityName)
	}

	entityMeta := buildEntityMeta(entityName, entity)
	uniqueIndexes := parseUniqueIndexes(entity)
	if entityMeta != nil && len(entityMeta.uniqueIndexes) > 0 {
		uniqueIndexes = entityMeta.uniqueIndexes
	}
	entityMeta.uniqueIndexes = uniqueIndexes
	uniqueColumns := collectUniqueColumns(entityMeta, uniqueIndexes)
	listFields := buildFindListFields(entity, entityMeta)

	// Generate request/response message types
	generateFindListTypes(g, entityName, listFields)

	// 生成仓储接口
	g.P("// ", repoBaseName, " 是自动生成的基础仓储接口")
	g.P("// 请勿直接实现此接口，应使用 ", toSnakeCase(entityName), "_repo.go 中的 ", repoName, " 接口")
	g.P("type ", repoBaseName, " interface {")
	idField := findIDField(entity, entityMeta)
	idType := getParamGoType(idField, "int64")
	if !hasCustomRepoMethod(customMethods, "FindByID") {
		g.P("\tFindByID(ctx context.Context, id ", idType, ") *entity.", entityName)
	}
	for _, column := range uniqueColumns {
		field := entityMeta.fieldByColumn[column]
		if field == nil {
			continue
		}
		methodName := "FindBy" + toPascalCase(column)
		paramName := toCamelCase(column)
		paramType := getParamGoType(field, "string")
		if hasCustomRepoMethod(customMethods, methodName) {
			continue
		}
		g.P("\t", methodName, "(ctx context.Context, ", paramName, " ", paramType, ") *entity.", entityName)
	}
	if !hasCustomRepoMethod(customMethods, "FindList") {
		g.P("\tFindList(ctx context.Context, req *", entityName, "FindListReq) *", entityName, "FindListResp")
	}
	entityParam := toCamelCase(entityName)
	if !hasCustomRepoMethod(customMethods, "Create") {
		g.P("\tCreate(ctx context.Context, ", entityParam, " *entity.", entityName, ") bool")
	}
	if !hasCustomRepoMethod(customMethods, "Update") {
		g.P("\tUpdate(ctx context.Context, ", entityParam, " *entity.", entityName, ") bool")
	}
	if !hasCustomRepoMethod(customMethods, "Delete") {
		g.P("\tDelete(ctx context.Context, id ", idType, ") bool")
	}
	g.P("}")
	g.P()

	// 生成仓储实现结构体
	implName := repoName + "Impl"
	g.P("// ", implName, " 仓储实现")
	g.P("type ", implName, " struct {")
	g.P("}")
	g.P()
	g.P()

	if !hasCustomRepoMethod(customMethods, "FindByID") {
		generateFindByIDMethod(g, implName, entityName, tableName, entityMeta, idField, idType)
	}
	for _, column := range uniqueColumns {
		field := entityMeta.fieldByColumn[column]
		if field == nil {
			continue
		}
		methodName := "FindBy" + toPascalCase(column)
		if hasCustomRepoMethod(customMethods, methodName) {
			continue
		}
		generateFindByColumnMethod(g, implName, entityName, tableName, entityMeta, column, field)
	}
	if !hasCustomRepoMethod(customMethods, "FindList") {
		generateFindListMethod(g, implName, entityName, tableName, entityMeta, listFields, idField)
	}
	if !hasCustomRepoMethod(customMethods, "Create") {
		generateCreateMethod(g, implName, entityName, tableName, entityMeta, entityParam)
	}
	if !hasCustomRepoMethod(customMethods, "Update") {
		generateUpdateMethod(g, implName, entityName, tableName, entityMeta, entityParam, idField)
	}
	if !hasCustomRepoMethod(customMethods, "Delete") {
		generateDeleteMethod(g, implName, tableName, entityMeta, idType, idField)
	}
}

func loadCustomRepoMethods(entityName string) map[string]struct{} {
	methods := map[string]struct{}{}
	if strings.TrimSpace(entityName) == "" {
		return methods
	}
	repoFile := filepath.Join("biz", "model", "repo", toSnakeCase(entityName)+"_repo.go")
	if _, err := os.Stat(repoFile); err != nil {
		return methods
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, repoFile, nil, parser.ParseComments)
	if err != nil || file == nil {
		// 输出解析错误以便调试
		fmt.Fprintf(os.Stderr, "[protoc-gen-repo] 警告: 无法解析 %s: %v\n", repoFile, err)
		return methods
	}

	implType := entityName + "RepoImpl"
	repoIface := entityName + "Repo"

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil || len(d.Recv.List) == 0 || d.Name == nil {
				continue
			}
			recv := d.Recv.List[0].Type
			recvName := ""
			switch r := recv.(type) {
			case *ast.Ident:
				recvName = r.Name
			case *ast.StarExpr:
				if id, ok := r.X.(*ast.Ident); ok {
					recvName = id.Name
				}
			}
			if recvName == implType {
				methods[d.Name.Name] = struct{}{}
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil || ts.Name.Name != repoIface {
					continue
				}
				if iface, ok := ts.Type.(*ast.InterfaceType); ok {
					for _, field := range iface.Methods.List {
						for _, name := range field.Names {
							if name != nil {
								methods[name.Name] = struct{}{}
							}
						}
					}
				}
			}
		}
	}
	return methods
}

func hasCustomRepoMethod(methods map[string]struct{}, name string) bool {
	if len(methods) == 0 || strings.TrimSpace(name) == "" {
		return false
	}
	_, ok := methods[name]
	return ok
}

// collectSkippedMethods returns a sorted list of method names that will be skipped
func collectSkippedMethods(customMethods map[string]struct{}) []string {
	if len(customMethods) == 0 {
		return nil
	}
	// Standard CRUD method names that can be overridden
	standardMethods := []string{"FindByID", "FindList", "Create", "Update", "Delete"}
	var skipped []string
	for _, method := range standardMethods {
		if _, ok := customMethods[method]; ok {
			skipped = append(skipped, method)
		}
	}
	// Also check for FindBy* methods
	for method := range customMethods {
		if strings.HasPrefix(method, "FindBy") && method != "FindByID" {
			skipped = append(skipped, method)
		}
	}
	return skipped
}

func extractTableOption(options proto.Message) string {
	if options == nil {
		return ""
	}
	msgOpts, ok := options.(*descriptorpb.MessageOptions)
	if !ok || msgOpts == nil {
		return ""
	}
	if proto.HasExtension(msgOpts, ormpb.E_Table) {
		val := proto.GetExtension(msgOpts, ormpb.E_Table)
		switch v := val.(type) {
		case string:
			return v
		case *string:
			if v != nil {
				return *v
			}
		}
	}
	return ""
}

func collectUniqueColumns(entityMeta *entityMeta, indexes []UniqueIndex) []string {
	if len(indexes) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, idx := range indexes {
		column := strings.TrimSpace(idx.Column)
		if column == "" {
			continue
		}
		if column == "id" {
			continue
		}
		if seen[column] {
			continue
		}
		if entityMeta != nil && entityMeta.fieldByColumn[column] == nil {
			continue
		}
		seen[column] = true
		out = append(out, column)
	}
	return out
}

func findIDField(entity *protogen.Message, entityMeta *entityMeta) *protogen.Field {
	if entityMeta != nil {
		for _, info := range entityMeta.fields {
			if info.isPK {
				return info.field
			}
		}
		if field := entityMeta.fieldByColumn["id"]; field != nil {
			return field
		}
	}
	if entity == nil {
		return nil
	}
	for _, field := range entity.Fields {
		if string(field.Desc.Name()) == "id" {
			return field
		}
	}
	return nil
}

func buildFindListFields(entity *protogen.Message, entityMeta *entityMeta) []listFieldInfo {
	if entity == nil {
		return nil
	}
	if entityMeta == nil {
		entityMeta = nil
	}
	uniqueIndexes := parseUniqueIndexes(entity)
	var fields []listFieldInfo
	for _, field := range entity.Fields {
		if field.Desc.Cardinality() == protoreflect.Repeated {
			continue
		}
		if field.Desc.Kind() == protoreflect.MessageKind {
			continue
		}
		column := getFieldColumnName(field)
		if column == "" {
			continue
		}
		if getFieldOptionBool(field, ormpb.E_Pk) {
			continue
		}
		if isUniqueIndexField(column, uniqueIndexes) {
			continue
		}
		if isSensitiveColumn(column) {
			continue
		}
		if column == "created_at" || column == "updated_at" || column == "deleted_at" {
			continue
		}
		// Skip jsonb fields (types.ANY) - they should not be used as query parameters
		ormType := getFieldOptionString(field, ormpb.E_Type)
		if ormType == "jsonb" {
			continue
		}
		goType := getGoType(field)
		if goType == "" {
			continue
		}
		fields = append(fields, listFieldInfo{
			Column:  column,
			GoName:  field.GoName,
			GoType:  goType,
			OrmType: ormType,
			Field:   field,
		})
	}
	return fields
}

func generateFindListTypes(g *protogen.GeneratedFile, entityName string, fields []listFieldInfo) {
	reqName := entityName + "FindListReq"
	respName := entityName + "FindListResp"

	g.P("type ", reqName, " struct {")
	g.P("\tPage int32 `db:\"page\" json:\"page\"`")
	g.P("\tLimit int32 `db:\"limit\" json:\"limit\"`")
	for _, field := range fields {
		tag := fmt.Sprintf("`db:\"%s\" json:\"%s\"`", field.Column, field.Column)
		g.P("\t", field.GoName, " *", field.GoType, " ", tag)
	}
	g.P("}")
	g.P()

	g.P("type ", respName, " struct {")
	g.P("\tList []entity.", entityName, " `db:\"list\" json:\"list\"`")
	g.P("\tCount int64 `db:\"count\" json:\"count\"`")
	g.P("}")
	g.P()
}

func getParamGoType(field *protogen.Field, defaultType string) string {
	if field == nil {
		return defaultType
	}
	goType := getMessageFieldGoType(field)
	if trimmed, ok := strings.CutPrefix(goType, "*"); ok {
		return trimmed
	}
	return goType
}

func generateFindByIDMethod(g *protogen.GeneratedFile, implName, entityName, tableName string, entityMeta *entityMeta, idField *protogen.Field, idType string) {
	idColumn := "id"
	if idField != nil {
		idColumn = getFieldColumnName(idField)
	}

g.P("// FindByID 根据ID查询单条记录")
g.P("func (r *", implName, ") FindByID(ctx context.Context, id ", idType, ") *entity.", entityName, " {")
	g.P("\tsb := pgq.Select(\"*\").From(", quoteStringLiteral(tableName), ")")
	g.P("\tsb = sb.Where(pgq.Expr(", quoteStringLiteral(idColumn+" = ?"), ", id))")
	if entityMeta != nil && entityMeta.hasDeletedAt {
		g.P("\tsb = sb.Where(pgq.Expr(\"deleted_at IS NULL\"))")
	}
g.P("\tresult, ok := postgres.Get[entity.", entityName, "](globals.DB.Pool, ctx, sb)")
g.P("\tif !ok {")
g.P("\t\treturn nil")
g.P("\t}")
g.P("\treturn result")
g.P("}")
g.P()
}

func generateFindByColumnMethod(g *protogen.GeneratedFile, implName, entityName, tableName string, entityMeta *entityMeta, column string, field *protogen.Field) {
	methodName := "FindBy" + toPascalCase(column)
	paramName := toCamelCase(column)
	paramType := getParamGoType(field, "string")

g.P("// ", methodName, " 根据 ", column, " 查询单条记录")
g.P("func (r *", implName, ") ", methodName, "(ctx context.Context, ", paramName, " ", paramType, ") *entity.", entityName, " {")
	g.P("\tsb := pgq.Select(\"*\").From(", quoteStringLiteral(tableName), ")")
	g.P("\tsb = sb.Where(pgq.Expr(", quoteStringLiteral(column+" = ?"), ", ", paramName, "))")
	if entityMeta != nil && entityMeta.hasDeletedAt {
		g.P("\tsb = sb.Where(pgq.Expr(\"deleted_at IS NULL\"))")
	}
g.P("\tresult, ok := postgres.Get[entity.", entityName, "](globals.DB.Pool, ctx, sb)")
g.P("\tif !ok {")
g.P("\t\treturn nil")
g.P("\t}")
g.P("\treturn result")
g.P("}")
g.P()
}

func generateFindListMethod(g *protogen.GeneratedFile, implName, entityName, tableName string, entityMeta *entityMeta, fields []listFieldInfo, idField *protogen.Field) {
	// 排序列取主键实际列名：主键并不总叫 id（如 real 表的 r_id、config 表的 key），
	// 硬编码 "id DESC" 会让这类表的列表查询直接报错返回空
	orderColumn := "id"
	if idField != nil {
		orderColumn = getFieldColumnName(idField)
	}
	respName := entityName + "FindListResp"
	reqName := entityName + "FindListReq"

g.P("// FindList 分页查询记录列表")
g.P("func (r *", implName, ") FindList(ctx context.Context, req *", reqName, ") *", respName, " {")
	g.P("\tsb := pgq.Select(\"*\").From(", quoteStringLiteral(tableName), ")")
	g.P("\tcountSb := pgq.Select(\"COUNT(*)\").From(", quoteStringLiteral(tableName), ")")
	if entityMeta != nil && entityMeta.hasDeletedAt {
		g.P("\tsb = sb.Where(pgq.Expr(\"deleted_at IS NULL\"))")
		g.P("\tcountSb = countSb.Where(pgq.Expr(\"deleted_at IS NULL\"))")
	}
	uniqueIndexes := []UniqueIndex{}
	if entityMeta != nil {
		uniqueIndexes = entityMeta.uniqueIndexes
	}
	for _, info := range fields {
		field := info.Field
		if field == nil {
			continue
		}
		column := getFieldColumnName(field)
		if isUniqueIndexField(column, uniqueIndexes) {
			continue
		}
		if isEnumField(field) || isBoolField(field) || isNumericField(field) || hasNormalIndex(column, entityMeta) {
			fieldName := field.GoName
			columnExpr := qualifyColumn("", column)
			g.P("\tif req.", fieldName, " != nil {")
			g.P("\t\tsb = sb.Where(pgq.Expr(", quoteStringLiteral(columnExpr+" = ?"), ", *req.", fieldName, "))")
			g.P("\t\tcountSb = countSb.Where(pgq.Expr(", quoteStringLiteral(columnExpr+" = ?"), ", *req.", fieldName, "))")
			g.P("\t}")
			continue
		}
		if isStringField(field) && !isSensitiveColumn(column) {
			fieldName := field.GoName
			columnExpr := qualifyColumn("", column)
			// proto 是 string 不代表列是文本：金额按项目约定用 numeric 列 + proto string
			// 承载，IP 是 inet，生日是 date。对这些列直接 ILIKE 会报
			// "operator does not exist: numeric ~~* unknown"，先转 text 再匹配。
			// 转换后 IP 可按网段搜、日期可按年份搜、金额可按数字片段搜，且任何输入都不会报错。
			likeExpr := columnExpr + " ILIKE ?"
			if needsTextCastForLike(info.OrmType) {
				likeExpr = columnExpr + "::text ILIKE ?"
			}
			g.P("\tif req.", fieldName, " != nil && *req.", fieldName, " != \"\" {")
			g.P("\t\tsb = sb.Where(pgq.Expr(", quoteStringLiteral(likeExpr), ", \"%\" + *req.", fieldName, " + \"%\"))")
			g.P("\t\tcountSb = countSb.Where(pgq.Expr(", quoteStringLiteral(likeExpr), ", \"%\" + *req.", fieldName, " + \"%\"))")
			g.P("\t}")
		}
	}

	g.P()
g.P("\tvar total int64")
g.P("\tsqlStr, args, err := countSb.SQL()")
g.P("\tif err != nil {")
g.P("\t\treturn &", respName, "{List: []entity.", entityName, "{}, Count: 0}")
g.P("\t}")
g.P("\tif err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {")
g.P("\t\treturn &", respName, "{List: []entity.", entityName, "{}, Count: 0}")
g.P("\t}")

	g.P()
	// 分页必须走 ClampPage：req.Limit 是用户输入，不钳制上限等于允许一次全表扫描
	g.P("\t// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）")
	g.P("\tpage, limit := postgres.ClampPage(req.Page, req.Limit)")
	// int64 运算：page/limit 都是 int32，(page-1)*limit 在 int32 里会溢出成负数
	// （ClampPage 之后最大 100000*500 = 5e7 虽然还在范围内，但生成代码不该依赖
	// 钳制常量的具体取值——改大一次上限就是一个静默的负 OFFSET）。
	g.P("\toffset := int64(page-1) * int64(limit)")
	g.P("\tsb = sb.OrderBy(", quoteStringLiteral(orderColumn+" DESC"), ")")
	g.P("\tsb = sb.Limit(uint64(limit)).Offset(uint64(offset))")
	g.P()
g.P("\tlist, ok := postgres.Select[entity.", entityName, "](ctx, globals.DB.Pool, sb)")
g.P("\tif !ok {")
g.P("\t\treturn &", respName, "{List: []entity.", entityName, "{}, Count: total}")
g.P("\t}")
g.P("\treturn &", respName, "{List: list, Count: total}")
g.P("}")
g.P()
}

func generateCreateMethod(g *protogen.GeneratedFile, implName, entityName, tableName string, entityMeta *entityMeta, entityParam string) {
	columns := buildInsertColumns(entityMeta)
	values := buildInsertValues(entityMeta)

g.P("// Create 创建新记录")
g.P("func (r *", implName, ") Create(ctx context.Context, ", entityParam, " *entity.", entityName, ") bool {")
g.P("\treq := ", entityParam)
if len(columns) == 0 || len(values) == 0 {
g.P("\treturn true")
g.P("}")
g.P()
		return
	}

	g.P("\tib := pgq.Insert(", quoteStringLiteral(tableName), ").Columns(")
	g.P("\t\t", joinQuoted(columns), ",")
	g.P("\t).Values(")
	g.P("\t\t", strings.Join(values, ", "), ",")
	g.P("\t).Returning(\"*\")")
	g.P()
g.P("\tsqlStr, args, err := ib.SQL()")
g.P("\tif err != nil {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\trows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)")
g.P("\tif err != nil {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\tcreated, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.", entityName, "])")
g.P("\tif err != nil {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\t// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，")
g.P("\t// 调用方创建完直接读 .Id，不用再按唯一键查一遍。")
g.P("\t*req = created")
g.P("\treturn true")
g.P("}")
g.P()
}

func generateUpdateMethod(g *protogen.GeneratedFile, implName, entityName, tableName string, entityMeta *entityMeta, entityParam string, idField *protogen.Field) {
	updateColumns := buildUpdateColumns(entityMeta)
	if len(updateColumns) == 0 && (entityMeta == nil || !entityMeta.hasUpdatedAt) {
g.P("// Update 更新记录")
g.P("func (r *", implName, ") Update(ctx context.Context, ", entityParam, " *entity.", entityName, ") bool {")
g.P("\treturn true")
g.P("}")
g.P()
		return
	}

	idColumn := "id"
	idFieldName := "Id"
	if idField != nil {
		idColumn = getFieldColumnName(idField)
		idFieldName = idField.GoName
	}

g.P("// Update 更新记录")
g.P("func (r *", implName, ") Update(ctx context.Context, ", entityParam, " *entity.", entityName, ") bool {")
	g.P("\treq := ", entityParam)
	g.P("\tub := pgq.Update(", quoteStringLiteral(tableName), ")")
	g.P("\tub = ub.Where(pgq.Expr(", quoteStringLiteral(idColumn+" = ?"), ", req.", idFieldName, "))")
	if entityMeta != nil && entityMeta.hasDeletedAt {
		// 软删的行不能再被 Update 改活。没有这道守卫，"删除后又更新"
		// （并发操作、前端拿着旧列表点保存、重放的请求）会把一条已删除的记录
		// 悄悄改写并留在库里——它在所有列表里都查不到（查询都带 deleted_at IS NULL），
		// 只有唯一索引冲突或对账时才会暴露出来。
		g.P("\tub = ub.Where(pgq.Expr(\"deleted_at IS NULL\"))")
	}
	g.P()
	for _, column := range updateColumns {
		field := entityMeta.fieldByColumn[column]
		if field == nil {
			continue
		}
		g.P("\tub = ub.Set(", quoteStringLiteral(column), ", req.", field.GoName, ")")
	}
	if entityMeta != nil && entityMeta.hasUpdatedAt {
		g.P("\tub = ub.Set(\"updated_at\", pgq.Expr(\"NOW()\"))")
	}
	g.P("\tub = ub.Returning(\"*\")")
	g.P()
g.P("\t_, ok := postgres.UpdateRet[entity.", entityName, "](globals.DB.Pool, ctx, ub)")
g.P("\tif !ok {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\treturn true")
g.P("}")
g.P()
}

func generateDeleteMethod(g *protogen.GeneratedFile, implName, tableName string, entityMeta *entityMeta, idType string, idField *protogen.Field) {
	idColumn := "id"
	if idField != nil {
		idColumn = getFieldColumnName(idField)
	}

g.P("// Delete 删除记录")
g.P("func (r *", implName, ") Delete(ctx context.Context, id ", idType, ") bool {")
if entityMeta != nil && entityMeta.hasDeletedAt {
		g.P("\tub := pgq.Update(", quoteStringLiteral(tableName), ")")
		g.P("\tub = ub.Where(pgq.Expr(", quoteStringLiteral(idColumn+" = ?"), ", id))")
g.P("\tok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)")
g.P("\tif !ok {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\treturn true")
} else {
		g.P("\tdb := pgq.Delete(", quoteStringLiteral(tableName), ")")
		g.P("\tdb = db.Where(pgq.Expr(", quoteStringLiteral(idColumn+" = ?"), ", id))")
g.P("\tok := postgres.HardDelete(globals.DB.Pool, ctx, db)")
g.P("\tif !ok {")
g.P("\t\treturn false")
g.P("\t}")
g.P("\treturn true")
}
g.P("}")
g.P()
}

func parseUniqueIndexes(msg *protogen.Message) []UniqueIndex {
	if msg == nil {
		return nil
	}
	indexes := extractIndexesOption(msg.Desc.Options())
	if len(indexes) == 0 {
		return nil
	}

	seen := make(map[string]bool)
	var out []UniqueIndex
	for _, idx := range indexes {
		if idx == nil || !idx.Unique || len(idx.Columns) != 1 {
			continue
		}
		column := strings.TrimSpace(idx.Columns[0])
		if column == "" {
			continue
		}
		if strings.Contains(column, "(") || strings.Contains(column, ")") {
			continue
		}
		if seen[column] {
			continue
		}
		seen[column] = true
		out = append(out, UniqueIndex{Column: column, Columns: []string{column}})
	}
	return out
}

func extractIndexesOption(options proto.Message) []*ormpb.IndexOptions {
	if options == nil {
		return nil
	}
	msgOpts, ok := options.(*descriptorpb.MessageOptions)
	if !ok || msgOpts == nil {
		return nil
	}
	if !proto.HasExtension(msgOpts, ormpb.E_Indexes) {
		return nil
	}
	val := proto.GetExtension(msgOpts, ormpb.E_Indexes)
	switch v := val.(type) {
	case []*ormpb.IndexOptions:
		return v
	case []ormpb.IndexOptions:
		out := make([]*ormpb.IndexOptions, 0, len(v))
		for i := range v {
			out = append(out, &v[i])
		}
		return out
	case *[]*ormpb.IndexOptions:
		if v != nil {
			return *v
		}
	}
	return nil
}

type importFlags struct {
	usesEntity   bool
	usesGlobals  bool
	usesPostgres bool
	usesPgq      bool
	usesPgx      bool
}

type entityMeta struct {
	name          string
	fields        []entityFieldInfo
	fieldByColumn map[string]*protogen.Field
	searchColumns []string
	uniqueIndexes []UniqueIndex
	hasDeletedAt  bool
	hasUpdatedAt  bool
}

type entityFieldInfo struct {
	column string
	field  *protogen.Field
	isPK   bool
	isAuto bool
	ignore bool
}

func buildEntityMeta(name string, msg *protogen.Message) *entityMeta {
	meta := &entityMeta{
		name:          name,
		fieldByColumn: make(map[string]*protogen.Field),
	}
	if msg == nil {
		return meta
	}
	for _, field := range msg.Fields {
		if getFieldOptionBool(field, ormpb.E_Ignore) {
			continue
		}
		column := getFieldColumnName(field)
		info := entityFieldInfo{
			column: column,
			field:  field,
			isPK:   getFieldOptionBool(field, ormpb.E_Pk),
			isAuto: getFieldOptionBool(field, ormpb.E_Auto),
		}
		meta.fields = append(meta.fields, info)
		meta.fieldByColumn[column] = field
		if column == "deleted_at" {
			meta.hasDeletedAt = true
		}
		if column == "updated_at" {
			meta.hasUpdatedAt = true
		}
		if isStringField(field) && !isSensitiveColumn(column) {
			meta.searchColumns = append(meta.searchColumns, column)
		}
	}
	return meta
}

func isEnumField(field *protogen.Field) bool {
	if field.Desc.Kind() != protoreflect.EnumKind {
		return false
	}
	enumName := string(field.Desc.Enum().FullName())
	// Check if it's a known enum type
	return strings.Contains(enumName, "Status") ||
		strings.Contains(enumName, "Permission") ||
		strings.Contains(enumName, "Gender") ||
		strings.Contains(enumName, "MenuType")
}

// isBoolField checks if field is boolean
func isBoolField(field *protogen.Field) bool {
	return field.Desc.Kind() == protoreflect.BoolKind
}

// isNumericField checks if field is numeric (int/int32/int64/float)
func isNumericField(field *protogen.Field) bool {
	kind := field.Desc.Kind()
	return kind == protoreflect.Int32Kind ||
		kind == protoreflect.Int64Kind ||
		kind == protoreflect.Uint32Kind ||
		kind == protoreflect.Uint64Kind ||
		kind == protoreflect.FloatKind ||
		kind == protoreflect.DoubleKind
}

// isUniqueIndexField checks if column is part of a unique index
func isUniqueIndexField(column string, uniqueIndexes []UniqueIndex) bool {
	for _, idx := range uniqueIndexes {
		if len(idx.Columns) == 1 && idx.Columns[0] == column {
			return true
		}
	}
	return false
}

// hasNormalIndex checks if column has a normal (non-unique) index
func hasNormalIndex(column string, entityMeta *entityMeta) bool {
	if entityMeta == nil {
		return false
	}
	// For now, check specific patterns
	// In the future, parse (orm.indexes) for non-unique indexes
	return strings.Contains(column, "wechat_openid") ||
		strings.Contains(column, "wechat_unionid")
}

// getGoType returns the Go type for a field (for pointer types in request)
func getGoType(field *protogen.Field) string {
	switch field.Desc.Kind() {
	case protoreflect.BoolKind:
		return "bool"
	case protoreflect.Int32Kind, protoreflect.Uint32Kind:
		return "int32"
	case protoreflect.Int64Kind, protoreflect.Uint64Kind:
		return "int64"
	case protoreflect.FloatKind:
		return "float32"
	case protoreflect.DoubleKind:
		return "float64"
	case protoreflect.StringKind:
		return "string"
	case protoreflect.EnumKind:
		return "int32"
	default:
		return "string"
	}
}

func collectImportFlags(file *protogen.File, customMethods map[string]struct{}) importFlags {
	flags := importFlags{}
	if len(file.Messages) > 0 {
		flags.usesEntity = true
		flags.usesGlobals = true
		flags.usesPostgres = true
		flags.usesPgq = true
	}

	if !hasCustomRepoMethod(customMethods, "Create") {
		for _, msg := range file.Messages {
			if msg == nil {
				continue
			}
			meta := buildEntityMeta(msg.GoIdent.GoName, msg)
			if len(buildInsertColumns(meta)) > 0 {
				flags.usesPgx = true
				break
			}
		}
	}

	return flags
}

func getFieldOptionBool(field *protogen.Field, ext protoreflect.ExtensionType) bool {
	if field == nil {
		return false
	}
	opts, ok := field.Desc.Options().(*descriptorpb.FieldOptions)
	if !ok || opts == nil {
		return false
	}
	if !proto.HasExtension(opts, ext) {
		return false
	}
	val := proto.GetExtension(opts, ext)
	flag, ok := val.(bool)
	return ok && flag
}

func getFieldOptionString(field *protogen.Field, ext protoreflect.ExtensionType) string {
	if field == nil {
		return ""
	}
	opts, ok := field.Desc.Options().(*descriptorpb.FieldOptions)
	if !ok || opts == nil {
		return ""
	}
	if !proto.HasExtension(opts, ext) {
		return ""
	}
	val := proto.GetExtension(opts, ext)
	str, ok := val.(string)
	if !ok {
		return ""
	}
	return str
}

func getFieldColumnName(field *protogen.Field) string {
	column := getFieldOptionString(field, ormpb.E_Column)
	if column == "" {
		column = toSnakeCase(field.GoName)
	}
	return column
}

func isSensitiveColumn(column string) bool {
	return strings.Contains(column, "password")
}

func buildInsertFields(entityMeta *entityMeta) []entityFieldInfo {
	if entityMeta == nil {
		return nil
	}
	fields := make([]entityFieldInfo, 0, len(entityMeta.fields))
	for _, info := range entityMeta.fields {
		if (info.isPK && !callerSuppliedPK(info)) || info.isAuto || isCreateSkipColumn(info.column) {
			continue
		}
		fields = append(fields, info)
	}
	return fields
}

// callerSuppliedPK 主键由调用方给值、库里不会自己生成：文本主键（config 表的 key）。
// 自增 id 交给库，INSERT 里不写；文本主键不写的话 INSERT 必然失败（NOT NULL），
// 系统配置页「新建配置」就是这样一直建不成的（2.6.3.1 新增-7）。
// 整数主键没标 orm.auto 的（migrations 的 id，实际是 SERIAL）照旧当库生成，不改它的生成结果。
func callerSuppliedPK(info entityFieldInfo) bool {
	return info.isPK && !info.isAuto && isStringField(info.field)
}

func buildInsertColumns(entityMeta *entityMeta) []string {
	fields := buildInsertFields(entityMeta)
	columns := make([]string, 0, len(fields))
	for _, info := range fields {
		columns = append(columns, info.column)
	}
	return columns
}

func buildInsertValues(entityMeta *entityMeta) []string {
	fields := buildInsertFields(entityMeta)
	values := make([]string, 0, len(fields))
	for _, info := range fields {
		values = append(values, "req."+info.field.GoName)
	}
	return values
}

func buildUpdateColumns(entityMeta *entityMeta) []string {
	if entityMeta == nil {
		return nil
	}
	columns := make([]string, 0, len(entityMeta.fields))
	for _, info := range entityMeta.fields {
		if info.isPK || info.isAuto || isUpdateSkipColumn(info.column) {
			continue
		}
		columns = append(columns, info.column)
	}
	return columns
}

func isCreateSkipColumn(column string) bool {
	switch column {
	case "created_at", "updated_at", "deleted", "deleted_at":
		return true
	default:
		return false
	}
}

func isUpdateSkipColumn(column string) bool {
	switch column {
	case "created_at", "updated_at", "deleted", "deleted_at":
		return true
	default:
		return false
	}
}

func qualifyColumn(alias, column string) string {
	if alias == "" {
		return column
	}
	return alias + "." + column
}

func joinQuoted(columns []string) string {
	if len(columns) == 0 {
		return quoteStringLiteral("*")
	}
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		parts = append(parts, quoteStringLiteral(column))
	}
	return strings.Join(parts, ", ")
}

func quoteStringLiteral(value string) string {
	return fmt.Sprintf("%q", value)
}

func isPointerField(field *protogen.Field) bool {
	if field == nil {
		return false
	}
	if field.Desc.Cardinality() == protoreflect.Repeated {
		return false
	}
	if field.Desc.Kind() == protoreflect.MessageKind {
		return true
	}
	if field.Desc.Kind() == protoreflect.BytesKind {
		return false
	}
	return field.Desc.HasOptionalKeyword() || field.Desc.HasPresence()
}

func isPointerScalar(field *protogen.Field) bool {
	return isPointerField(field) && field.Desc.Kind() != protoreflect.MessageKind
}

func isStringField(field *protogen.Field) bool {
	return field != nil && field.Desc.Kind() == protoreflect.StringKind
}

// Extract service and method options
func toSnakeCase(s string) string {
	re1 := regexp.MustCompile("([A-Z]+)([A-Z][a-z])")
	s = re1.ReplaceAllString(s, "${1}_${2}")

	re2 := regexp.MustCompile("([a-z0-9])([A-Z])")
	s = re2.ReplaceAllString(s, "${1}_${2}")

	return strings.ToLower(s)
}

func toPascalCase(s string) string {
	parts := strings.Split(s, "_")
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + part[1:]
		}
	}
	return strings.Join(parts, "")
}

func toCamelCase(s string) string {
	pascal := toPascalCase(s)
	if pascal == "" {
		return ""
	}
	runes := []rune(pascal)
	runes[0] = []rune(strings.ToLower(string(runes[0])))[0]
	return string(runes)
}
