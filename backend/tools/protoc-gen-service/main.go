package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/protobuf/compiler/protogen"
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
			if !strings.Contains(f.Proto.GetName(), "hertz/") {
				continue
			}
			if err := generateServiceFiles(gen, f); err != nil {
				return err
			}
		}
		return nil
	})
}

func generateServiceFiles(gen *protogen.Plugin, file *protogen.File) error {
	if len(file.Services) == 0 {
		return nil
	}

	for _, service := range file.Services {
		if err := generateServiceInit(gen, file, service); err != nil {
			return err
		}
		if err := generateServiceMethods(gen, file, service); err != nil {
			return err
		}
	}
	return nil
}

func generateServiceInit(gen *protogen.Plugin, file *protogen.File, service *protogen.Service) error {
	serviceName := service.GoName
	packageName := codegen.ToSnakeCase(strings.TrimSuffix(serviceName, "Service"))

	entityName := extractEntityName(serviceName)
	entitySnake := codegen.ToSnakeCase(entityName)

	filename := fmt.Sprintf("biz/service/%s_service/init.go", packageName)

	if _, err := os.Stat(filepath.FromSlash(filename)); err == nil {
		return nil
	}

	g := gen.NewGeneratedFile(filename, "")
	moduleName := codegen.GetModuleName()

	g.P()
	g.P("package ", packageName, "_service")
	g.P()
	g.P("import (")
	g.P("\t\"", moduleName, "/biz/model/repo\"")
	g.P("\t\"sync\"")
	g.P(")")
	g.P()
	g.P("var (")
	g.P("\tsvc  *", serviceName)
	g.P("\tonce sync.Once")
	g.P(")")
	g.P()
	g.P("type ", serviceName, " struct {")

	repoFieldName := entitySnake + "Repo"
	repoTypeName := entityName + "Repo"

	g.P("\t", repoFieldName, " repo.", repoTypeName)
	g.P("}")
	g.P()
	g.P("func Get() *", serviceName, " {")
	g.P("\tonce.Do(func() {")
	g.P("\t\tsvc = &", serviceName, "{")
	g.P("\t\t\t", repoFieldName, ": repo.New", repoTypeName, "(),")
	g.P("\t\t}")
	g.P("\t})")
	g.P("\treturn svc")
	g.P("}")
	g.P()

	return nil
}

func generateServiceMethods(gen *protogen.Plugin, file *protogen.File, service *protogen.Service) error {
	serviceName := service.GoName
	packageName := codegen.ToSnakeCase(strings.TrimSuffix(serviceName, "Service"))

	for _, method := range service.Methods {
		if err := generateMethodFile(gen, file, service, method, packageName); err != nil {
			return err
		}
	}
	if err := generateServiceTestFile(gen, file, service, packageName); err != nil {
		return err
	}
	return nil
}

func generateMethodFile(gen *protogen.Plugin, file *protogen.File, service *protogen.Service, method *protogen.Method, packageName string) error {
	methodName := method.GoName
	methodSnake := codegen.ToSnakeCase(methodName)

	filename := fmt.Sprintf("biz/service/%s_service/%s.go", packageName, methodSnake)

	if _, err := os.Stat(filepath.FromSlash(filename)); err == nil {
		return nil
	}

	g := gen.NewGeneratedFile(filename, "")

	g.P()
	g.P("package ", packageName, "_service")
	g.P()

	methodType := detectMethodType(methodName)

	generateMethodImports(g, methodType, file)

	generateMethodImplementation(g, service, method, methodType, packageName, string(file.GoPackageName))

	return nil
}

func generateServiceTestFile(gen *protogen.Plugin, file *protogen.File, service *protogen.Service, packageName string) error {
	filename := fmt.Sprintf("biz/service/%s_service/%s_service_test.go", packageName, packageName)

	if _, err := os.Stat(filepath.FromSlash(filename)); err == nil {
		return nil
	}

	g := gen.NewGeneratedFile(filename, "")
	moduleName := codegen.GetModuleName()

	g.P()
	g.P("package ", packageName, "_service")
	g.P()
	g.P("import (")
	g.P("\t\"context\"")
	g.P("\t\"testing\"")
	g.P()
	g.P("\t\"", moduleName, "/internal/globals\"")
	g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
	g.P()
	g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
	g.P(")")
	g.P()

	for _, method := range service.Methods {
		writeDefaultServiceTest(g, file, service, method)
	}

	return nil
}

func writeDefaultServiceTest(g *protogen.GeneratedFile, file *protogen.File, service *protogen.Service, method *protogen.Method) {
	methodName := method.GoName
	g.P("func Test", service.GoName, "_", methodName, "(t *testing.T) {")
	g.P("\tif err := globals.Init(); err != nil {")
	g.P("\t\tt.Skipf(\"skip: init globals failed: %v\", err)")
	g.P("\t}")
	g.P("\tdefer globals.Close()")
	g.P("\tctx := context.Background()")
	g.P("\tc := app.NewContext(1)")
	g.P("\ts := Get()")
	g.P("\treq := &", file.GoPackageName, ".", method.Input.GoIdent.GoName, "{}")
	g.P("\tresp, code := s.", methodName, "(ctx, c, req)")
	g.P("\t_ = resp")
	g.P("\t_ = code")
	g.P("}")
	g.P()
}

func detectMethodType(methodName string) string {
	if strings.HasPrefix(methodName, "Create") {
		return "create"
	}
	if strings.HasPrefix(methodName, "Get") {
		return "get"
	}
	if strings.HasPrefix(methodName, "List") {
		return "list"
	}
	if strings.HasPrefix(methodName, "Update") {
		return "update"
	}
	if strings.HasPrefix(methodName, "Delete") {
		return "delete"
	}
	return "unknown"
}

func generateMethodImports(g *protogen.GeneratedFile, methodType string, file *protogen.File) {
	moduleName := codegen.GetModuleName()
	g.P("import (")

	switch methodType {
	case "create":
		g.P("\t\"", moduleName, "/biz/model/entity\"")
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
		g.P("\t\"github.com/cloudwego/hertz/pkg/common/hlog\"")
	case "get":
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
		g.P("\t\"github.com/cloudwego/hertz/pkg/common/hlog\"")
	case "list":
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/model/repo\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
	case "update":
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
		g.P("\t\"github.com/cloudwego/hertz/pkg/common/hlog\"")
	case "delete":
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
		g.P("\t\"github.com/cloudwego/hertz/pkg/common/hlog\"")
	default:
		g.P("\t\"", moduleName, "/biz/model/hertz/", file.GoPackageName, "\"")
		g.P("\t\"", moduleName, "/biz/utils\"")
		g.P("\t\"context\"")
		g.P()
		g.P("\t\"github.com/cloudwego/hertz/pkg/app\"")
	}

	g.P(")")
	g.P()
}

func generateMethodImplementation(g *protogen.GeneratedFile, service *protogen.Service, method *protogen.Method, methodType string, packageName string, goPackageName string) {
	serviceName := service.GoName
	methodName := method.GoName

	reqType := goPackageName + "." + method.Input.GoIdent.GoName
	respType := goPackageName + "." + method.Output.GoIdent.GoName

	entityName := extractEntityName(serviceName)
	entitySnake := codegen.ToSnakeCase(entityName)
	repoFieldName := entitySnake + "Repo"

	g.P("func (s *", serviceName, ") ", methodName, "(ctx context.Context, c *app.RequestContext, req *", reqType, ") (*", respType, ", int) {")

	switch methodType {
	case "create":
		generateCreateMethod(g, entityName, repoFieldName, respType)
	case "get":
		generateGetMethod(g, entityName, repoFieldName, respType)
	case "list":
		generateListMethod(g, entityName, repoFieldName, respType, goPackageName, method)
	case "update":
		generateUpdateMethod(g, entityName, repoFieldName, respType)
	case "delete":
		generateDeleteMethod(g, entityName, repoFieldName, respType)
	default:
		g.P("\tvar resp ", respType)
		g.P("\t// TODO: Implement ", methodName, " logic")
		g.P("\treturn &resp, code.Success")
	}

	g.P("}")
	g.P()
}

func generateCreateMethod(g *protogen.GeneratedFile, entityName, repoFieldName, respType string) {
	g.P("\tvar resp ", respType)
	g.P()
	g.P("\tentityData := utils.Copy[entity.", entityName, "](req)")
	g.P()
	g.P("\tok := s.", repoFieldName, ".Create(ctx, entityData)")
	g.P("\tif !ok {")
	g.P("\t\thlog.CtxErrorf(ctx, \"create ", entityName, " failed\")")
	g.P("\t\treturn &resp, code.CreateFailed")
	g.P("\t}")
	g.P()
	g.P("\treturn &resp, code.Success")
}

func generateGetMethod(g *protogen.GeneratedFile, entityName, repoFieldName, respType string) {
	g.P("\tresult := s.", repoFieldName, ".FindByID(ctx, req.Id)")
	g.P("\tif result == nil {")
	g.P("\t\thlog.CtxWarnf(ctx, \"", entityName, " not found, id=%v\", req.Id)")
	g.P("\t\treturn nil, code.NotFound")
	g.P("\t}")
	g.P()
	g.P("\treturn utils.Copy[", respType, "](result), code.Success")
}

func generateListMethod(g *protogen.GeneratedFile, entityName, repoFieldName, respType, packageName string, method *protogen.Method) {
	g.P("\tvar resp ", respType)
	g.P()

	methodName := method.GoName

	var repoMethodName string
	var repoReqType string

	standardListMethod := "List" + entityName
	if methodName == standardListMethod {
		repoMethodName = "FindList"
		repoReqType = "repo." + strings.Title(entityName) + "FindListReq"
	} else {
		repoMethodName = methodName
		repoReqType = "repo." + method.Input.GoIdent.GoName
	}

	var listItemType string
	if methodName == standardListMethod {
		listItemType = packageName + "." + entityName + "Info"
	} else {
		respTypeName := method.Output.GoIdent.GoName
		baseName := strings.TrimSuffix(strings.TrimPrefix(respTypeName, "List"), "Resp")
		listItemType = packageName + "." + baseName + "s"
	}

	g.P("\trepoReq := utils.Copy[", repoReqType, "](req)")
	g.P()
	g.P("\tresult := s.", repoFieldName, ".", repoMethodName, "(ctx, repoReq)")
	g.P("\tif result == nil {")
	g.P("\t\tresp.List = []*", listItemType, "{}")
	g.P("\t\tresp.Count = 0")
	g.P("\t\treturn &resp, code.Success")
	g.P("\t}")
	g.P()
	g.P("\tresp.List = utils.ArrCopyPtr[", listItemType, "](result.List)")
	g.P("\tresp.Count = result.Count")
	g.P("\treturn &resp, code.Success")
}

func generateUpdateMethod(g *protogen.GeneratedFile, entityName, repoFieldName, respType string) {
	g.P("\tvar resp ", respType)
	g.P()
	g.P("\texisting := s.", repoFieldName, ".FindByID(ctx, req.Id)")
	g.P("\tif existing == nil {")
	g.P("\t\thlog.CtxWarnf(ctx, \"", entityName, " not found for update, id=%v\", req.Id)")
	g.P("\t\treturn &resp, code.NotFound")
	g.P("\t}")
	g.P()
	g.P("\tutils.CopyInto(existing, req)")
	g.P()
	g.P("\tok := s.", repoFieldName, ".Update(ctx, existing)")
	g.P("\tif !ok {")
	g.P("\t\thlog.CtxErrorf(ctx, \"update ", entityName, " failed, id=%v\", req.Id)")
	g.P("\t\treturn &resp, code.UpdateFailed")
	g.P("\t}")
	g.P()
	g.P("\treturn &resp, code.Success")
}

func generateDeleteMethod(g *protogen.GeneratedFile, entityName, repoFieldName, respType string) {
	g.P("\tvar resp ", respType)
	g.P()
	g.P("\tok := s.", repoFieldName, ".Delete(ctx, req.Id)")
	g.P("\tif !ok {")
	g.P("\t\thlog.CtxErrorf(ctx, \"delete ", entityName, " failed, id=%v\", req.Id)")
	g.P("\t\treturn &resp, code.DeleteFailed")
	g.P("\t}")
	g.P()
	g.P("\treturn &resp, code.Success")
}

func extractEntityName(serviceName string) string {
	name := strings.TrimSuffix(serviceName, "Service")

	prefixes := []string{"Admin", "User", "Public", "Internal"}

	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			remaining := name[len(prefix):]
			if len(remaining) > 0 && remaining[0] >= 'A' && remaining[0] <= 'Z' {
				return remaining
			}
		}
	}

	return name
}
