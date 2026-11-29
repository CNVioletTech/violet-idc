// 响应方向的检查：DTO 字段会不会因为在源结构里找不到同名字段而恒为零值。
//
// 背景：utils.Copy 系列按「字段名」配对（copy 标签可改名），源里没有同名字段的目标字段
// 就保持零值，没有任何编译期或运行期信号 —— 这正是 coupon_type 恒 0、组织列表整行空、
// transaction_type 恒 0 那一类线上问题的成因。请求方向由 check.go 覆盖，这里补上响应方向。
//
// 为什么必须用 go/types 而不是纯 AST：`utils.ArrCopyPtr[coupon.CouponInfo](result.List)`
// 只写了目标类型，源类型 []entity.Coupon 是推导出来的，AST 里根本没有这个信息。
package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	utilsPkgPath   = modulePath + "/biz/utils"
	hertzPkgPrefix = modulePath + "/" + hertzPkgDir // 目标类型落在这里 = 响应方向
	respAllowPath  = "tools/listfiltercheck/resp_allow.txt"
)

// RespFinding 一处「DTO 字段没有来源」的可疑点
type RespFinding struct {
	File    string
	Line    int
	DstType string // 形如 coupon.CouponInfo
	SrcType string // 形如 entity.Coupon
	Field   string
	Func    string
	Reason  string
	Key     string // 抑制用的 key：<dstpkg>.<Dst>.<Field> <- <srcpkg>.<Src>
}

// RespResult 一次响应方向检查的结果
type RespResult struct {
	New   []RespFinding
	Known []RespFinding
	Stale []string
	Sites int // 分析过的拷贝调用点数
}

func (r *RespResult) Failed() bool { return len(r.New) > 0 || len(r.Stale) > 0 }

// RunResponse 执行响应方向检查
func RunResponse(root string) (*RespResult, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps,
		Dir:   abs,
		Tests: false,
	}
	var patterns []string
	for _, dir := range []string{"biz/service", "services"} {
		if _, statErr := os.Stat(filepath.Join(abs, filepath.FromSlash(dir))); statErr == nil {
			patterns = append(patterns, "./"+dir+"/...")
		}
	}
	if len(patterns) == 0 {
		return &RespResult{}, nil
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}
	// 类型信息不全就等于没查，宁可让 CI 红也不要静悄悄放过
	var loadErrs []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, p.PkgPath+": "+e.Error())
		}
	}
	if len(loadErrs) > 0 {
		sort.Strings(loadErrs)
		return nil, fmt.Errorf("加载包失败（类型信息不完整，检查结果不可信）:\n  %s", strings.Join(loadErrs, "\n  "))
	}

	res := &RespResult{}
	var all []RespFinding
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].PkgPath < pkgs[j].PkgPath })
	for _, p := range pkgs {
		if len(p.Syntax) == 0 {
			continue
		}
		f, n := analyzePkgResponse(p, abs)
		all = append(all, f...)
		res.Sites += n
	}

	allow, err := loadAllowlist(filepath.Join(abs, filepath.FromSlash(respAllowPath)))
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
	sortRespFindings(res.New)
	sortRespFindings(res.Known)
	return res, nil
}

func sortRespFindings(f []RespFinding) {
	sort.Slice(f, func(i, j int) bool {
		if f[i].Key != f[j].Key {
			return f[i].Key < f[j].Key
		}
		return f[i].File < f[j].File
	})
}

// copySite 一处响应方向的泛型拷贝调用
type copySite struct {
	dst  *types.Named
	src  *types.Named
	pos  ast.Node
	fn   string
	call string
}

// analyzePkgResponse 分析一个 service 包：先建好「哪个函数手工赋过哪些 DTO 字段」，
// 再逐个拷贝调用点比对。
//
// 补齐逻辑常常拆在同包的 helper 里（asset_service.fillAccountTypes、
// payment_service.fillTransactionTypes 就是），所以判定范围取
// 「调用点所在函数 + 它在同包里递归调用到的全部函数」；只看本函数会大面积误报，
// 放宽到整个包又会让「同包里另一个接口补过同名字段」把新接口的漏洞掩盖掉。
func analyzePkgResponse(p *packages.Package, root string) ([]RespFinding, int) {
	g := buildAssignGraph(p)

	var findings []RespFinding
	sites := 0
	for _, file := range p.Syntax {
		var enclosing *ast.FuncDecl
		ast.Inspect(file, func(n ast.Node) bool {
			if fn, ok := n.(*ast.FuncDecl); ok {
				enclosing = fn
				return true
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			site, ok := copySiteOf(p, call, funcNameOf(enclosing))
			if !ok {
				return true
			}
			sites++
			pos := p.Fset.Position(call.Pos())
			rel, err := filepath.Rel(root, pos.Filename)
			if err != nil {
				rel = pos.Filename
			}
			assigned := g.assignedFrom(p, enclosing)
			for _, f := range missingFields(site.dst, site.src, assigned) {
				key := fmt.Sprintf("%s.%s <- %s", shortName(site.dst), f, shortName(site.src))
				findings = append(findings, RespFinding{
					File:    filepath.ToSlash(rel),
					Line:    pos.Line,
					DstType: shortName(site.dst),
					SrcType: shortName(site.src),
					Field:   f,
					Func:    site.fn,
					Reason: fmt.Sprintf("%s 里没有可配对的同名字段，%s 里也没人显式赋值，该字段恒为零值",
						shortName(site.src), site.fn),
					Key: key,
				})
			}
			return true
		})
	}
	return findings, sites
}

// copySiteOf 判断一次调用是不是「响应方向的泛型拷贝」，并解出目标/源类型。
// 泛型实参多数是推导出来的（只写了目标类型），所以必须读 TypesInfo.Instances。
func copySiteOf(p *packages.Package, call *ast.CallExpr, enclosing string) (copySite, bool) {
	ident := calleeIdent(call.Fun)
	if ident == nil || !isCopyFunc(ident.Name) {
		return copySite{}, false
	}
	obj, ok := p.TypesInfo.Uses[ident].(*types.Func)
	if !ok || obj.Pkg() == nil || obj.Pkg().Path() != utilsPkgPath {
		return copySite{}, false
	}
	inst, ok := p.TypesInfo.Instances[ident]
	if !ok || inst.TypeArgs == nil || inst.TypeArgs.Len() < 2 {
		return copySite{}, false
	}
	dst, dstOK := namedStruct(inst.TypeArgs.At(0))
	src, srcOK := namedStruct(inst.TypeArgs.At(1))
	if !dstOK || !srcOK {
		return copySite{}, false
	}
	// 只看响应方向：目标是 HTTP DTO。目标是 repo 请求的那些由 check.go 负责
	if dst.Obj().Pkg() == nil || !strings.HasPrefix(dst.Obj().Pkg().Path(), hertzPkgPrefix) {
		return copySite{}, false
	}
	return copySite{dst: dst, src: src, pos: call, fn: enclosing, call: ident.Name}, true
}

func namedStruct(t types.Type) (*types.Named, bool) {
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return nil, false
	}
	if _, ok := named.Underlying().(*types.Struct); !ok {
		return nil, false
	}
	return named, true
}

func calleeIdent(fun ast.Expr) *ast.Ident {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return calleeIdent(f.X)
	case *ast.IndexListExpr:
		return calleeIdent(f.X)
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

func shortName(n *types.Named) string {
	name := n.Obj().Name()
	if pkg := n.Obj().Pkg(); pkg != nil {
		return pkg.Name() + "." + name
	}
	return name
}

// copyFieldName 一个字段在 pkg/copy 里用来配对的名字。
// 返回 "" 表示这个字段不参与拷贝（未导出，或打了 copy:"-"）。
func copyFieldName(f *types.Var, tag string) string {
	if !f.Exported() {
		return ""
	}
	name, ok := reflect.StructTag(tag).Lookup("copy")
	if !ok {
		return f.Name()
	}
	if idx := strings.Index(name, ","); idx >= 0 {
		name = name[:idx]
	}
	switch name {
	case "-":
		return "" // 显式排除
	case "", "+":
		return f.Name()
	}
	return name
}

// copyNames 一个结构体参与拷贝的全部字段名（含匿名嵌入展开，与 internal/cache 的遍历一致）
func copyNames(n *types.Named) map[string]bool {
	out := map[string]bool{}
	var walk func(t types.Type)
	walk = func(t types.Type) {
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			name := copyFieldName(f, st.Tag(i))
			if name == "" {
				continue
			}
			out[name] = true
			if f.Anonymous() {
				walk(f.Type())
			}
		}
	}
	walk(n)
	return out
}

// missingFields 目标结构体里「源结构体没有同名字段、包内也没人手工赋值」的字段
func missingFields(dst, src *types.Named, assigned map[*types.Var]bool) []string {
	srcNames := copyNames(src)
	var out []string
	var walk func(t types.Type)
	walk = func(t types.Type) {
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			return
		}
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			name := copyFieldName(f, st.Tag(i))
			if name == "" {
				continue
			}
			if f.Anonymous() {
				walk(f.Type())
				continue
			}
			if srcNames[name] || assigned[f] {
				continue
			}
			out = append(out, f.Name())
		}
	}
	walk(dst)
	sort.Strings(out)
	return out
}

func funcNameOf(fn *ast.FuncDecl) string {
	if fn == nil {
		return "<包级初始化>"
	}
	return funcName(fn)
}

// assignGraph 「函数 -> 它直接赋值过的字段 / 它在同包里直接调用的函数」两张表
type assignGraph struct {
	direct  map[*ast.FuncDecl]map[*types.Var]bool
	callees map[*ast.FuncDecl][]*ast.FuncDecl
	cache   map[*ast.FuncDecl]map[*types.Var]bool
}

// maxAssignDepth 沿调用链找补齐逻辑的最大层数；service 层的 helper 嵌套很浅
const maxAssignDepth = 8

// assignedFrom 从 fn 出发（含自身）能到达的全部函数里，被显式赋过值的字段集合
func (g *assignGraph) assignedFrom(p *packages.Package, fn *ast.FuncDecl) map[*types.Var]bool {
	if fn == nil {
		return map[*types.Var]bool{}
	}
	if cached, ok := g.cache[fn]; ok {
		return cached
	}
	out := map[*types.Var]bool{}
	seen := map[*ast.FuncDecl]bool{}
	var walk func(cur *ast.FuncDecl, depth int)
	walk = func(cur *ast.FuncDecl, depth int) {
		if cur == nil || seen[cur] || depth > maxAssignDepth {
			return
		}
		seen[cur] = true
		for v := range g.direct[cur] {
			out[v] = true
		}
		for _, callee := range g.callees[cur] {
			walk(callee, depth+1)
		}
	}
	walk(fn, 0)
	g.cache[fn] = out
	return out
}

// buildAssignGraph 收集包内每个函数「显式写过哪些结构体字段」以及同包调用关系。
// 赋值覆盖三种写法：`x.F = v`、复合字面量 `T{F: v}`、以及 `&x.F` 取地址后写入。
// 字段只要被赋过值就不能断言它恒为零值 —— 显式 mapper 正是这么写的。
func buildAssignGraph(p *packages.Package) *assignGraph {
	g := &assignGraph{
		direct:  map[*ast.FuncDecl]map[*types.Var]bool{},
		callees: map[*ast.FuncDecl][]*ast.FuncDecl{},
		cache:   map[*ast.FuncDecl]map[*types.Var]bool{},
	}
	// *types.Func -> 声明，用来把「调用」这条边接回 AST
	decls := map[*types.Func]*ast.FuncDecl{}
	var all []*ast.FuncDecl
	for _, file := range p.Syntax {
		for _, d := range file.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			all = append(all, fn)
			if obj, ok := p.TypesInfo.Defs[fn.Name].(*types.Func); ok {
				decls[obj] = fn
			}
		}
	}

	for _, fn := range all {
		assigned := map[*types.Var]bool{}
		mark := func(e ast.Expr) {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				return
			}
			if s := p.TypesInfo.Selections[sel]; s != nil {
				if v, ok := s.Obj().(*types.Var); ok {
					assigned[v] = true
				}
				return
			}
			// 包级变量的字段等场景 Selections 里没有，退回 Uses
			if v, ok := p.TypesInfo.Uses[sel.Sel].(*types.Var); ok && v.IsField() {
				assigned[v] = true
			}
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range node.Lhs {
					mark(lhs)
				}
			case *ast.IncDecStmt:
				mark(node.X)
			case *ast.UnaryExpr:
				if node.Op.String() == "&" {
					mark(node.X)
				}
			case *ast.CompositeLit:
				for _, elt := range node.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok {
						continue
					}
					if v, ok := p.TypesInfo.Uses[key].(*types.Var); ok && v.IsField() {
						assigned[v] = true
					}
				}
			case *ast.CallExpr:
				id := calleeIdent(node.Fun)
				if id == nil {
					return true
				}
				if obj, ok := p.TypesInfo.Uses[id].(*types.Func); ok {
					if callee, ok := decls[obj]; ok {
						g.callees[fn] = append(g.callees[fn], callee)
					}
				}
			}
			return true
		})
		g.direct[fn] = assigned
	}
	return g
}

// appendRespBaseline 把当前发现追加为 TODO 条目，供工具首次接入时使用。
// 返回去重后实际写入的行数（同一个字段在多个接口里命中只登记一次）
func appendRespBaseline(root string, findings []RespFinding) (int, error) {
	path := filepath.Join(root, filepath.FromSlash(respAllowPath))
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}
	seen := map[string]bool{}
	lines := make([]string, 0, len(findings))
	for _, f := range findings {
		if seen[f.Key] {
			continue
		}
		seen[f.Key] = true
		lines = append(lines, fmt.Sprintf("%s | TODO: 存量缺口，源结构里没有可配对的同名字段，该字段恒为零值（首见于 %s:%d）",
			f.Key, f.File, f.Line))
	}
	sort.Strings(lines)
	body := string(old)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	body += strings.Join(lines, "\n") + "\n"
	return len(lines), os.WriteFile(path, []byte(body), 0o644)
}
