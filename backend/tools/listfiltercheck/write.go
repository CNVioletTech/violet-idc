// 写入方向的检查：HTTP 写请求 DTO 有某字段，但它既没被 service 显式读取、
// 目标 entity 也没有同名列，也没有落进 extra —— 那就是运营填了会静默丢的字段。
//
// 背景：写操作用 utils.Copy[entity.X](req) / utils.CopyInto(existing, req) 按字段名拷贝，
// entity 里没有的同名字段被 pkg/copy 静默丢弃（reportDropped 只在 debug 开关下告警），
// 接口照样返回「操作成功」。这和请求筛选方向（check.go）、响应方向（resp.go）是同一类
// 根因的第三个面：名字配不上 → 数据无声消失。
//
// 为什么必须用 go/types 而不是纯 AST：utils.CopyInto(existing, req) 的目标类型是
// `existing` 变量的类型（来自 repo.FindByID 的返回值），AST 里根本没有这个信息，
// 只有类型推导能拿到。
package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

const (
	entityPkgPath  = modulePath + "/biz/model/entity"
	writeAllowPath = "tools/listfiltercheck/write_allow.txt"
)

// WriteFinding 一处「写请求字段填了会被静默丢弃」的可疑点
type WriteFinding struct {
	File       string
	Line       int
	ReqType    string // 形如 tenant.AdminUpdateTenantReq
	EntityType string // 形如 entity.Tenant
	Field      string
	Func       string
	Reason     string
	Key        string // 抑制用的 key：<reqpkg>.<Req>.<Field> -> <entitypkg>.<Entity>
}

// WriteResult 一次写入方向检查的结果
type WriteResult struct {
	New   []WriteFinding
	Known []WriteFinding
	Stale []string
	Sites int // 分析过的写入拷贝调用点数
}

func (r *WriteResult) Failed() bool { return len(r.New) > 0 || len(r.Stale) > 0 }

// RunWrite 执行写入方向检查
func RunWrite(root string) (*WriteResult, error) {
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
		return &WriteResult{}, nil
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

	res := &WriteResult{}
	var all []WriteFinding
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].PkgPath < pkgs[j].PkgPath })
	for _, p := range pkgs {
		if len(p.Syntax) == 0 {
			continue
		}
		f, n := analyzePkgWrite(p, abs)
		all = append(all, f...)
		res.Sites += n
	}

	allow, err := loadAllowlist(filepath.Join(abs, filepath.FromSlash(writeAllowPath)))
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
	sortWriteFindings(res.New)
	sortWriteFindings(res.Known)
	return res, nil
}

func sortWriteFindings(f []WriteFinding) {
	sort.Slice(f, func(i, j int) bool {
		if f[i].Key != f[j].Key {
			return f[i].Key < f[j].Key
		}
		return f[i].File < f[j].File
	})
}

// writeSite 一处「写请求 DTO -> entity」的泛型拷贝调用
type writeSite struct {
	entity *types.Named // 目标：biz/model/entity 里的类型
	req    *types.Named // 源：biz/model/hertz 里的写请求 DTO
	call   *ast.CallExpr
	fn     string
}

// analyzePkgWrite 分析一个 service 包：先建好「哪个函数显式读过哪些 DTO 字段 / req 被整体
// 传给谁」，再逐个「拷进 entity」的调用点比对，报出会被静默丢弃的字段。
func analyzePkgWrite(p *packages.Package, root string) ([]WriteFinding, int) {
	g := buildReadGraph(p)

	var findings []WriteFinding
	sites := 0
	seen := map[string]bool{} // 同一函数里多个调用点命中同一字段只报一次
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
			site, ok := writeSiteOf(p, call, funcNameOf(enclosing))
			if !ok {
				return true
			}
			sites++
			// req 被整体传给了追不进去的函数：无法确定字段有没有在别处被读，
			// 保守跳过整个函数（与 check.go 的 opaque 语义一致），宁可漏报不误报。
			if g.opaque(enclosing) {
				return true
			}
			pos := p.Fset.Position(call.Pos())
			rel, err := filepath.Rel(root, pos.Filename)
			if err != nil {
				rel = pos.Filename
			}
			reads := g.readsFrom(enclosing)
			entityNames := copyNames(site.entity)
			for _, rf := range writeReqFields(site.req) {
				// 目标 entity 有同名字段（含 copy 别名）→ 拷贝会搬过去，安全
				if entityNames[rf.copy] {
					continue
				}
				// service 显式读了它（req.X / req.GetX()）→ 会被落进列 / extra / 校验，安全。
				// 「塞进 extra」的场景天然被这条覆盖：要把字段写进 extra 必先读它。
				if reads[rf.goName] {
					continue
				}
				key := fmt.Sprintf("%s.%s -> %s", shortName(site.req), rf.goName, shortName(site.entity))
				if seen[funcNameOf(enclosing)+"|"+key] {
					continue
				}
				seen[funcNameOf(enclosing)+"|"+key] = true
				findings = append(findings, WriteFinding{
					File:       filepath.ToSlash(rel),
					Line:       pos.Line,
					ReqType:    shortName(site.req),
					EntityType: shortName(site.entity),
					Field:      rf.goName,
					Func:       site.fn,
					Reason: fmt.Sprintf("%s 没有同名列，%s 里也没有 req.%s 的显式读取，运营填了会被静默丢弃",
						shortName(site.entity), site.fn, rf.goName),
					Key: key,
				})
			}
			return true
		})
	}
	return findings, sites
}

// writeSiteOf 判断一次调用是不是「写请求 DTO 拷进 entity」，并解出 entity / req 类型。
// 与 resp.go 的 copySiteOf 对称：那边目标是 hertz DTO（响应），这边目标是 entity（写入）。
func writeSiteOf(p *packages.Package, call *ast.CallExpr, enclosing string) (writeSite, bool) {
	ident := calleeIdent(call.Fun)
	if ident == nil || !isCopyFunc(ident.Name) {
		return writeSite{}, false
	}
	obj, ok := p.TypesInfo.Uses[ident].(*types.Func)
	if !ok || obj.Pkg() == nil || obj.Pkg().Path() != utilsPkgPath {
		return writeSite{}, false
	}
	inst, ok := p.TypesInfo.Instances[ident]
	if !ok || inst.TypeArgs == nil || inst.TypeArgs.Len() < 2 {
		return writeSite{}, false
	}
	// 与 utils.Copy[T,S] / CopyInto[T,S] 的类型参数顺序一致：T=目标(At0)，S=源(At1)
	dst, dstOK := namedStruct(inst.TypeArgs.At(0))
	src, srcOK := namedStruct(inst.TypeArgs.At(1))
	if !dstOK || !srcOK {
		return writeSite{}, false
	}
	// 只看写入方向：目标是 entity，源是 HTTP 写请求 DTO
	if dst.Obj().Pkg() == nil || dst.Obj().Pkg().Path() != entityPkgPath {
		return writeSite{}, false
	}
	if src.Obj().Pkg() == nil || !strings.HasPrefix(src.Obj().Pkg().Path(), hertzPkgPrefix) {
		return writeSite{}, false
	}
	return writeSite{entity: dst, req: src, call: call, fn: enclosing}, true
}

// reqField 写请求 DTO 的一个待检字段
type reqField struct {
	goName string // Go 字段名，用于匹配 req.X / req.GetX() 的显式读取
	copy   string // pkg/copy 配对用的名字（默认等于 goName，可被 copy 标签改写）
}

// writeReqFields 写请求 DTO 里参与拷贝的导出字段（跳过未导出、copy:"-"）。
// 与 copyNames 一致地展开匿名嵌入。
func writeReqFields(n *types.Named) []reqField {
	var out []reqField
	seen := map[string]bool{}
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
			if seen[f.Name()] {
				continue
			}
			seen[f.Name()] = true
			out = append(out, reqField{goName: f.Name(), copy: name})
		}
	}
	walk(n)
	sort.Slice(out, func(i, j int) bool { return out[i].goName < out[j].goName })
	return out
}

// readGraph 「函数 -> 它直接读过的 DTO 字段名 / 它在同包里直接调用的函数 / 它是否把
// 整个 DTO 传给了追不进去的函数」。用来判断一个写请求字段有没有被显式消费。
type readGraph struct {
	direct   map[*ast.FuncDecl]map[string]bool
	callees  map[*ast.FuncDecl][]*ast.FuncDecl
	opaqueFn map[*ast.FuncDecl]bool
	cache    map[*ast.FuncDecl]map[string]bool
	cacheOp  map[*ast.FuncDecl]bool
}

// readsFrom 从 fn 出发（含自身）沿同包调用链能读到的全部 DTO 字段名
func (g *readGraph) readsFrom(fn *ast.FuncDecl) map[string]bool {
	if fn == nil {
		return map[string]bool{}
	}
	if cached, ok := g.cache[fn]; ok {
		return cached
	}
	out := map[string]bool{}
	seen := map[*ast.FuncDecl]bool{}
	var walk func(cur *ast.FuncDecl, depth int)
	walk = func(cur *ast.FuncDecl, depth int) {
		if cur == nil || seen[cur] || depth > maxAssignDepth {
			return
		}
		seen[cur] = true
		for name := range g.direct[cur] {
			out[name] = true
		}
		for _, callee := range g.callees[cur] {
			walk(callee, depth+1)
		}
	}
	walk(fn, 0)
	g.cache[fn] = out
	return out
}

// opaque 从 fn 出发沿调用链，是否有任何一处把整个 DTO 传给了无法分析的函数
func (g *readGraph) opaque(fn *ast.FuncDecl) bool {
	if fn == nil {
		return false
	}
	if v, ok := g.cacheOp[fn]; ok {
		return v
	}
	res := false
	seen := map[*ast.FuncDecl]bool{}
	var walk func(cur *ast.FuncDecl, depth int)
	walk = func(cur *ast.FuncDecl, depth int) {
		if cur == nil || seen[cur] || depth > maxAssignDepth || res {
			return
		}
		seen[cur] = true
		if g.opaqueFn[cur] {
			res = true
			return
		}
		for _, callee := range g.callees[cur] {
			walk(callee, depth+1)
		}
	}
	walk(fn, 0)
	g.cacheOp[fn] = res
	return res
}

// buildReadGraph 收集包内每个函数「读过哪些 DTO 字段」以及调用关系。
// 读取认两种写法：req.Field、req.GetField()。DTO 类型由 go/types 判定
// （字段的接收者类型落在 biz/model/hertz 下），因此不依赖变量叫不叫 req。
func buildReadGraph(p *packages.Package) *readGraph {
	g := &readGraph{
		direct:   map[*ast.FuncDecl]map[string]bool{},
		callees:  map[*ast.FuncDecl][]*ast.FuncDecl{},
		opaqueFn: map[*ast.FuncDecl]bool{},
		cache:    map[*ast.FuncDecl]map[string]bool{},
		cacheOp:  map[*ast.FuncDecl]bool{},
	}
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
		reads := map[string]bool{}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.SelectorExpr:
				// x.Field / x.GetField()，x 的类型落在 biz/model/hertz 下才算 DTO 读取
				if !isHertzDTOExpr(p, node.X) {
					return true
				}
				name := node.Sel.Name
				reads[name] = true
				if strings.HasPrefix(name, "Get") && len(name) > 3 {
					reads[name[3:]] = true
				}
			case *ast.CallExpr:
				id := calleeIdent(node.Fun)
				// utils.Copy/CopyInto 等本身就是拷贝调用点，不算「把 DTO 传给黑盒」
				if id != nil && isCopyFunc(id.Name) {
					if obj, ok := p.TypesInfo.Uses[id].(*types.Func); ok &&
						obj.Pkg() != nil && obj.Pkg().Path() == utilsPkgPath {
						return true
					}
				}
				// 整个 DTO（而非它的某个字段）被当实参传走：
				// 能追进同包函数就连边继续统计，否则判为 opaque。
				for _, a := range node.Args {
					if !isHertzDTOExpr(p, a) {
						continue
					}
					if callee := sameePkgCallee(p, node.Fun, decls); callee != nil {
						g.callees[fn] = append(g.callees[fn], callee)
					} else {
						g.opaqueFn[fn] = true
					}
				}
			}
			return true
		})
		g.direct[fn] = reads
	}
	return g
}

// isHertzDTOExpr e 的类型是不是（指向）biz/model/hertz 下的具名结构体
func isHertzDTOExpr(p *packages.Package, e ast.Expr) bool {
	t := p.TypesInfo.TypeOf(e)
	if t == nil {
		return false
	}
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	named, ok := t.(*types.Named)
	if !ok {
		return false
	}
	if _, ok := named.Underlying().(*types.Struct); !ok {
		return false
	}
	pkg := named.Obj().Pkg()
	return pkg != nil && strings.HasPrefix(pkg.Path(), hertzPkgPrefix)
}

// sameePkgCallee 把一次调用解析到同包的函数声明，解析不了返回 nil
func sameePkgCallee(p *packages.Package, fun ast.Expr, decls map[*types.Func]*ast.FuncDecl) *ast.FuncDecl {
	id := calleeIdent(fun)
	if id == nil {
		return nil
	}
	obj, ok := p.TypesInfo.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	return decls[obj]
}

// appendWriteBaseline 把当前发现追加为 TODO 条目，供工具首次接入时使用
func appendWriteBaseline(root string, findings []WriteFinding) (int, error) {
	path := filepath.Join(root, filepath.FromSlash(writeAllowPath))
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
		lines = append(lines, fmt.Sprintf("%s | TODO: 存量缺口，目标 entity 无同名列且 service 未显式读取，填了会静默丢弃（首见于 %s:%d）",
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
