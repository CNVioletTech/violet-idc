// listfiltercheck 静态检查：HTTP 请求字段是否真的被服务层消费掉了。
//
// 背景：utils.Copy 按字段名做泛型拷贝，名字对不上就静默丢弃；手工构造 repo 请求时
// 漏掉一个字段同样没有任何编译期或运行期信号。这两种情况都表现为「接口声明了筛选参数，
// 实际返回全量数据」，只能靠人肉 curl 发现。本工具把它降级回可在 CI 拦截的错误。
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

const (
	modulePath  = "Printf/backend_template"
	hertzPkgDir = "biz/model/hertz/"
	repoPkgPath = modulePath + "/biz/model/repo"
)

// Finding 一处「请求字段没有被消费」的可疑点
type Finding struct {
	File    string
	Line    int
	ReqType string // 形如 coupon.AdminListCouponTemplateReq
	Field   string
	Func    string
	Reason  string
	Key     string // 抑制用的 key：<pkg>.<Type>.<Field>
}

// fieldInfo 一个导出字段。GoName 用于匹配 req.X 这样的显式读取，
// CopyName 是 pkg/copy 实际用来配对的名字（默认等于 GoName，可被 `copy:"别名"` 改写）
type fieldInfo struct {
	GoName   string
	CopyName string
}

// structIndex 记录 importPath -> 类型名 -> 导出字段
type structIndex struct {
	fields   map[string]map[string][]fieldInfo
	pkgNames map[string]string // importPath -> package 名
}

func newStructIndex() *structIndex {
	return &structIndex{
		fields:   map[string]map[string][]fieldInfo{},
		pkgNames: map[string]string{},
	}
}

// has 目标类型有没有一个能和 copyName 配对的字段
func (idx *structIndex) has(importPath, typeName, copyName string) bool {
	for _, f := range idx.fields[importPath][typeName] {
		if f.CopyName == copyName {
			return true
		}
	}
	return false
}

func (idx *structIndex) fieldsOf(importPath, typeName string) []fieldInfo {
	out := append([]fieldInfo(nil), idx.fields[importPath][typeName]...)
	sort.Slice(out, func(i, j int) bool { return out[i].GoName < out[j].GoName })
	return out
}

// indexStructs 扫描 biz/model 下所有结构体定义，建立字段索引
func indexStructs(root string) (*structIndex, error) {
	idx := newStructIndex()
	base := filepath.Join(root, "biz", "model")
	err := filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		importPath := modulePath + "/" + filepath.ToSlash(rel)
		idx.pkgNames[importPath] = file.Name.Name
		if idx.fields[importPath] == nil {
			idx.fields[importPath] = map[string][]fieldInfo{}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			var list []fieldInfo
			for _, f := range st.Fields.List {
				for _, name := range f.Names {
					if !name.IsExported() {
						continue
					}
					fi := fieldInfo{GoName: name.Name, CopyName: name.Name}
					// pkg/copy 支持 `copy:"别名"` 改写配对用的字段名
					if alias := copyTagName(f.Tag); alias != "" {
						fi.CopyName = alias
					}
					list = append(list, fi)
				}
			}
			idx.fields[importPath][ts.Name.Name] = list
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return idx, nil
}

// dstRef 一个拷贝/构造目标
type dstRef struct {
	importPath string
	typeName   string
	byCopy     bool // true=utils.Copy 按字段名拷贝；false=手工构造 composite literal
}

type fileStat struct {
	scanned int
	opaque  int
}

// funcEntry 包内一个函数声明及其所在文件的 import 表，用于跨函数追踪 req
type funcEntry struct {
	decl    *ast.FuncDecl
	imports map[string]string
}

// pkgIndex 同一个目录（包）里的全部函数，按函数名/方法名索引。
// 服务层常把 req 转交给同包的私有辅助函数，没有这张表就只能判定为「无法分析」，
// 于是被拆过函数的接口反而脱离了检查范围 —— 恰好是最需要检查的那些。
type pkgIndex struct {
	funcs map[string][]*funcEntry
}

// buildImports 解析一个文件的 import 表：本地名 -> importPath
func buildImports(file *ast.File, idx *structIndex) map[string]string {
	imports := map[string]string{}
	for _, im := range file.Imports {
		p := strings.Trim(im.Path.Value, `"`)
		name := ""
		if im.Name != nil {
			name = im.Name.Name
		} else if known, ok := idx.pkgNames[p]; ok {
			name = known
		} else {
			name = p[strings.LastIndex(p, "/")+1:]
		}
		imports[name] = p
	}
	return imports
}

// buildPkgIndex 把一个目录下所有文件的函数收进索引
func buildPkgIndex(files map[string]*ast.File, idx *structIndex) *pkgIndex {
	pi := &pkgIndex{funcs: map[string][]*funcEntry{}}
	for _, file := range files {
		imports := buildImports(file, idx)
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			pi.funcs[fn.Name.Name] = append(pi.funcs[fn.Name.Name], &funcEntry{decl: fn, imports: imports})
		}
	}
	return pi
}

// analyzeFile 分析单个 service 文件
func analyzeFile(path string, file *ast.File, fset *token.FileSet, idx *structIndex, pkg *pkgIndex) ([]Finding, fileStat, error) {
	var stat fileStat
	imports := buildImports(file, idx)

	var findings []Finding
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		reqName, reqPkgPath, reqType := hertzReqParam(fn, imports)
		if reqName == "" {
			continue
		}

		used, dsts, opaque := scanBody(fn.Body, reqName, imports, pkg)
		if len(dsts) == 0 {
			continue // 不涉及仓储/实体构造，不是本工具关心的形态
		}
		if opaque {
			stat.opaque++
			continue // req 被整个传给了别的函数，无法在本函数内判定消费情况
		}
		stat.scanned++

		pkgName := idx.pkgNames[reqPkgPath]
		if pkgName == "" {
			pkgName = reqPkgPath[strings.LastIndex(reqPkgPath, "/")+1:]
		}
		for _, field := range idx.fieldsOf(reqPkgPath, reqType) {
			if used[field.GoName] {
				continue
			}
			// utils.Copy 会按同名字段自动搬运，目标结构体有同名字段就算已消费
			covered := false
			for _, d := range dsts {
				if d.byCopy && idx.has(d.importPath, d.typeName, field.CopyName) {
					covered = true
					break
				}
			}
			if covered {
				continue
			}
			reason := "字段在本函数内既没有被显式读取，也没有同名的仓储字段可供泛型拷贝搬运"
			for _, d := range dsts {
				if d.byCopy {
					reason = fmt.Sprintf("utils.Copy 目标 %s 没有同名字段，且函数体未显式读取，会被静默丢弃", d.typeName)
					break
				}
			}
			findings = append(findings, Finding{
				File:    path,
				Line:    fset.Position(fn.Pos()).Line,
				ReqType: pkgName + "." + reqType,
				Field:   field.GoName,
				Func:    funcName(fn),
				Reason:  reason,
				Key:     pkgName + "." + reqType + "." + field.GoName,
			})
		}
	}
	return findings, stat, nil
}

// copyTagName 取出 `copy:"xxx"` 标签里的字段别名，没有则返回空
func copyTagName(tag *ast.BasicLit) string {
	if tag == nil {
		return ""
	}
	value, err := strconv.Unquote(tag.Value)
	if err != nil {
		return ""
	}
	name, ok := reflect.StructTag(value).Lookup("copy")
	if !ok {
		return ""
	}
	if idx := strings.Index(name, ","); idx >= 0 {
		name = name[:idx]
	}
	if name == "-" || name == "+" {
		return ""
	}
	return name
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv != nil && len(fn.Recv.List) > 0 {
		if t, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
			if id, ok := t.X.(*ast.Ident); ok {
				return id.Name + "." + fn.Name.Name
			}
		}
	}
	return fn.Name.Name
}

// hertzReqParam 找出函数里类型来自 biz/model/hertz 的请求参数
func hertzReqParam(fn *ast.FuncDecl, imports map[string]string) (name, pkgPath, typeName string) {
	if fn.Type.Params == nil {
		return "", "", ""
	}
	for _, p := range fn.Type.Params.List {
		star, ok := p.Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			continue
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			continue
		}
		path, ok := imports[id.Name]
		if !ok || !strings.Contains(path, hertzPkgDir) {
			continue
		}
		if len(p.Names) == 0 {
			continue
		}
		return p.Names[0].Name, path, sel.Sel.Name
	}
	return "", "", ""
}

// scanBody 扫描函数体，返回：被显式读取的请求字段、拷贝/构造目标、req 是否被整体传走
// 且无法追踪。req 被转交给同包函数时会递归进那个函数继续统计。
func scanBody(body *ast.BlockStmt, reqName string, imports map[string]string, pkg *pkgIndex) (map[string]bool, []dstRef, bool) {
	s := &scanner{pkg: pkg, used: map[string]bool{}, visiting: map[*ast.FuncDecl]bool{}}
	s.scan(body, reqName, imports)
	return s.used, s.dsts, s.opaque
}

// maxFollowDepth 跨函数追踪的最大层数，防环兼防爆栈；服务层的辅助函数嵌套很浅
const maxFollowDepth = 5

type scanner struct {
	pkg      *pkgIndex
	used     map[string]bool
	dsts     []dstRef
	opaque   bool
	depth    int
	visiting map[*ast.FuncDecl]bool
}

// follow 沿着「req 作为第 argIdx 个实参传给 callee」这条边继续统计。
// 返回 false 表示解析不了（跨包函数、同名歧义、超深度），调用方应判为 opaque。
func (s *scanner) follow(name string, argIdx int) bool {
	if s.pkg == nil || s.depth >= maxFollowDepth {
		return false
	}
	entries := s.pkg.funcs[name]
	if len(entries) != 1 { // 0 = 不在本包；>1 = 同名歧义，都不敢下结论
		return false
	}
	entry := entries[0]
	if s.visiting[entry.decl] { // 递归调用，这条边不带来新信息
		return true
	}
	paramName := paramNameAt(entry.decl, argIdx)
	if paramName == "" || paramName == "_" {
		return false
	}
	s.visiting[entry.decl] = true
	s.depth++
	s.scan(entry.decl.Body, paramName, entry.imports)
	s.depth--
	delete(s.visiting, entry.decl)
	return true
}

// paramNameAt 取第 i 个形参的名字，考虑 func(a, b *T) 这种共享类型的写法
func paramNameAt(fn *ast.FuncDecl, i int) string {
	if fn.Type.Params == nil {
		return ""
	}
	pos := 0
	for _, p := range fn.Type.Params.List {
		names := len(p.Names)
		if names == 0 {
			names = 1 // 匿名形参也占位
		}
		if i < pos+names {
			if len(p.Names) == 0 {
				return ""
			}
			return p.Names[i-pos].Name
		}
		pos += names
	}
	return ""
}

func (s *scanner) scan(body *ast.BlockStmt, reqName string, imports map[string]string) {
	used := s.used

	isReqIdent := func(e ast.Expr) bool {
		if u, ok := e.(*ast.UnaryExpr); ok {
			e = u.X
		}
		id, ok := e.(*ast.Ident)
		return ok && id.Name == reqName
	}

	ast.Inspect(body, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			// req.Field / req.GetField()
			if id, ok := node.X.(*ast.Ident); ok && id.Name == reqName {
				name := node.Sel.Name
				used[name] = true
				if strings.HasPrefix(name, "Get") && len(name) > 3 {
					used[name[3:]] = true
				}
			}
		case *ast.CompositeLit:
			if sel, ok := node.Type.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok {
					if path, ok := imports[id.Name]; ok && path == repoPkgPath {
						s.dsts = append(s.dsts, dstRef{importPath: path, typeName: sel.Sel.Name})
					}
				}
			}
		case *ast.CallExpr:
			fnSel, isSel := callSelector(node.Fun)
			typeArgs := callTypeArgs(node.Fun)
			if isSel && fnSel.pkg == "utils" && isCopyFunc(fnSel.name) {
				// utils.Copy[repo.XFindListReq](req)
				passesReq := false
				for _, a := range node.Args {
					if isReqIdent(a) {
						passesReq = true
					}
				}
				if passesReq {
					for _, ta := range typeArgs {
						if sel, ok := ta.(*ast.SelectorExpr); ok {
							if id, ok := sel.X.(*ast.Ident); ok {
								if path, ok := imports[id.Name]; ok {
									s.dsts = append(s.dsts, dstRef{importPath: path, typeName: sel.Sel.Name, byCopy: true})
								}
							}
						}
					}
				}
				return true
			}
			// req 被整体传给别的函数：能确定被调方就递归进去接着看，否则判为无法分析
			for i, a := range node.Args {
				if !isReqIdent(a) {
					continue
				}
				callee := calleeName(node.Fun, imports)
				if callee == "" || !s.follow(callee, i) {
					s.opaque = true
				}
			}
		}
		return true
	})
}

// calleeName 取被调函数名。同包直接调用（f(x)）与方法调用（s.f(x)）都取函数名本身；
// 跨包调用（pkg.F(x)）返回空 —— 索引里只有本包的函数，追不进去。
func calleeName(fun ast.Expr, imports map[string]string) string {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return calleeName(f.X, imports)
	case *ast.IndexListExpr:
		return calleeName(f.X, imports)
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if _, isPkg := imports[id.Name]; isPkg {
				return ""
			}
			return f.Sel.Name
		}
		return ""
	}
	return ""
}

type selInfo struct {
	pkg  string
	name string
}

func callSelector(fun ast.Expr) (selInfo, bool) {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return callSelector(f.X)
	case *ast.IndexListExpr:
		return callSelector(f.X)
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			return selInfo{pkg: id.Name, name: f.Sel.Name}, true
		}
	}
	return selInfo{}, false
}

func callTypeArgs(fun ast.Expr) []ast.Expr {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return []ast.Expr{f.Index}
	case *ast.IndexListExpr:
		return f.Indices
	}
	return nil
}

func isCopyFunc(name string) bool {
	switch name {
	case "Copy", "CopyInto", "ArrCopy", "ArrCopyPtr":
		return true
	}
	return false
}

// Result 一次检查的结果
type Result struct {
	New     []Finding // 未登记的新问题，必须修（或显式登记）
	Known   []Finding // allow.txt 里以 TODO: 开头的存量缺口，只提示不失败
	Stale   []string  // allow.txt 里已经不再命中的条目，说明问题已修，应删除
	Scanned int       // 分析过的服务函数数
	Opaque  int       // 因为 req 被整体传给其它函数而无法判定、跳过的函数数
}

// Failed 是否应当让 CI 失败
func (r *Result) Failed() bool { return len(r.New) > 0 || len(r.Stale) > 0 }

const allowRelPath = "tools/listfiltercheck/allow.txt"

// Run 执行检查
func Run(root string) (*Result, error) {
	idx, err := indexStructs(root)
	if err != nil {
		return nil, err
	}

	res := &Result{}
	var all []Finding
	for _, dir := range []string{filepath.Join(root, "biz", "service"), filepath.Join(root, "services")} {
		if _, statErr := os.Stat(dir); statErr != nil {
			continue
		}
		// 按目录（包）收集文件：req 常被转交给同包的辅助函数，逐文件分析看不到它们
		byDir := map[string][]string{}
		walkErr := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			d := filepath.Dir(path)
			byDir[d] = append(byDir[d], path)
			return nil
		})
		if walkErr != nil {
			return nil, walkErr
		}

		dirs := make([]string, 0, len(byDir))
		for d := range byDir {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)

		for _, d := range dirs {
			fset := token.NewFileSet()
			files := map[string]*ast.File{}
			paths := byDir[d]
			sort.Strings(paths)
			for _, path := range paths {
				parsed, err := parser.ParseFile(fset, path, nil, 0)
				if err != nil {
					return nil, err
				}
				files[path] = parsed
			}
			pkg := buildPkgIndex(files, idx)
			for _, path := range paths {
				f, stat, err := analyzeFile(path, files[path], fset, idx, pkg)
				if err != nil {
					return nil, err
				}
				rel, relErr := filepath.Rel(root, path)
				if relErr == nil {
					for i := range f {
						f[i].File = filepath.ToSlash(rel)
					}
				}
				all = append(all, f...)
				res.Scanned += stat.scanned
				res.Opaque += stat.opaque
			}
		}
	}

	allow, err := loadAllowlist(filepath.Join(root, filepath.FromSlash(allowRelPath)))
	if err != nil {
		return nil, err
	}
	hit := map[string]bool{}
	for _, f := range all {
		reason, ok := allow[f.Key]
		if !ok {
			res.New = append(res.New, f)
			continue
		}
		hit[f.Key] = true
		// TODO: 开头 = 已知存量缺口，保持可见但不阻塞；其余视为经过判断的永久豁免
		if strings.HasPrefix(reason, "TODO:") {
			f.Reason = reason
			res.Known = append(res.Known, f)
		}
	}
	for key := range allow {
		if !hit[key] {
			res.Stale = append(res.Stale, key)
		}
	}
	sort.Strings(res.Stale)
	sortFindings(res.New)
	sortFindings(res.Known)
	return res, nil
}

func sortFindings(f []Finding) {
	sort.Slice(f, func(i, j int) bool {
		if f[i].File != f[j].File {
			return f[i].File < f[j].File
		}
		return f[i].Field < f[j].Field
	})
}

// loadAllowlist 读取抑制清单：<pkg>.<Type>.<Field> | 理由
func loadAllowlist(path string) (map[string]string, error) {
	allow := map[string]string{}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return allow, nil
		}
		return nil, err
	}
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		key := strings.TrimSpace(parts[0])
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			return nil, fmt.Errorf("allow.txt 第 %d 行缺少理由（格式：<pkg>.<Type>.<Field> | 理由）: %s", i+1, line)
		}
		allow[key] = strings.TrimSpace(parts[1])
	}
	return allow, nil
}
