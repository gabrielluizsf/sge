package gots

import (
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

// pruner finds the declarations a program can reach, for the rest not to be
// written: a package of the standard library is most often imported for a
// few of its functions. It starts from all that the requested packages
// declare, what the hand-written TypeScript uses and what runs as a package
// is initialized, and follows every name from there.
//
// A method is reached when it is named, or when a type that is reached has
// it for an interface that is reached. What TypeScript code can be given
// keeps its exported methods, for it to call.
type pruner struct {
	prog   *Program
	decls  map[types.Object]*pruned // by what each declares
	keep   map[ast.Node]bool        // a FuncDecl or a Spec
	queue  []func()
	seen   map[types.Type]bool
	api    map[types.Type]bool
	named  []*types.Named // the types reached that have methods, or could
	struc  []*types.Struct
	ifaces []*types.Interface
	isIn   map[*types.Interface]bool
	paired map[[2]types.Type]bool
	whole  map[string]bool // packages that are written whole
	sets   map[string]bool // packages that do something as they are initialized
	exact  bool            // reflection looks methods up
}

// pruned is a declaration and the package it is in.
type pruned struct {
	node ast.Node
	p    *Package
}

// calledByRuntime are the methods the hand-written TypeScript calls by name
// on whatever it is given.
var calledByRuntime = map[string]bool{
	"Error": true, "String": true, "GoString": true, "Format": true, "Unwrap": true, "Is": true, "As": true,
	"Lock": true, "Unlock": true, "Read": true, "Write": true, "RuntimeError": true, "Timeout": true, "Scan": true,
}

// prune takes the declarations nothing reaches out of the packages that
// were not asked for by name. tests are the test files to be written too.
func (prog *Program) prune(tests []*testUnit) {
	pr := &pruner{prog: prog, decls: map[types.Object]*pruned{}, keep: map[ast.Node]bool{}, seen: map[types.Type]bool{},
		api: map[types.Type]bool{}, isIn: map[*types.Interface]bool{}, paired: map[[2]types.Type]bool{}, whole: map[string]bool{}, sets: map[string]bool{}}
	prog.cut = map[types.Object]bool{}
	for _, r := range prog.Roots {
		pr.whole[r.Path] = true
	}
	for _, path := range prog.order {
		p := prog.Packages[path]
		if p.Info == nil {
			continue
		}
		if p.Std && !p.Transpile {
			pr.handWritten(p)
			continue
		}
		pr.index(p)
	}
	for _, path := range prog.order {
		p := prog.Packages[path]
		if p.Info == nil || p.Std && !p.Transpile {
			continue
		}
		pr.roots(p)
	}
	for _, t := range tests {
		for _, f := range t.files {
			pr.walk(f, t.info)
		}
	}
	pr.fromTypeScript()
	for path := range prog.Public {
		pr.public(prog.Packages[path])
	}
	pr.run()
	for _, path := range prog.order {
		if p := prog.Packages[path]; p.Info != nil && (!p.Std || p.Transpile) && !pr.whole[path] {
			pr.cut(p)
		}
	}
	pr.cutImports()
	prog.decls = nil
}

// index notes where everything p declares at its top is declared.
func (pr *pruner) index(p *Package) {
	for _, f := range p.Files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if o := p.Info.Defs[d.Name]; o != nil {
					pr.decls[o] = &pruned{d, p}
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						pr.decls[p.Info.Defs[s.Name]] = &pruned{s, p}
					case *ast.ValueSpec:
						for _, n := range s.Names {
							if o := p.Info.Defs[n]; o != nil {
								pr.decls[o] = &pruned{s, p}
							}
						}
					}
				}
			}
		}
	}
}

// roots reaches what of p is written whatever is used: all of a requested
// package, and of the others what does something as they are initialized.
func (pr *pruner) roots(p *Package) {
	for _, f := range p.Files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if pr.whole[p.Path] || d.Recv == nil && (d.Name.Name == "init" || p.Name == "main" && d.Name.Name == "main") {
					pr.sets[p.Path] = true
					pr.reach(&pruned{d, p})
				}
			case *ast.GenDecl:
				for _, s := range d.Specs {
					if v, ok := s.(*ast.ValueSpec); pr.whole[p.Path] || ok && d.Tok == token.VAR && !idle(p.Info, v.Values) {
						pr.sets[p.Path] = true
						pr.reach(&pruned{s, p})
					}
				}
			}
		}
	}
}

// reach marks a declaration, and has what is in it followed.
func (pr *pruner) reach(d *pruned) {
	if pr.keep[d.node] {
		return
	}
	pr.keep[d.node] = true
	pr.queue = append(pr.queue, func() { pr.walk(d.node, d.p.Info) })
}

// walk reaches all that n names or uses.
func (pr *pruner) walk(n ast.Node, info *types.Info) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			pr.object(info.Uses[n])
			if o := info.Defs[n]; o != nil {
				pr.typ(o.Type())
			}
			if in, ok := info.Instances[n]; ok {
				for i := range in.TypeArgs.Len() {
					pr.typ(in.TypeArgs.At(i))
				}
				pr.typ(in.Type)
			}
		case *ast.SelectorExpr:
			if s := info.Selections[n]; s != nil {
				pr.typ(s.Recv())
				pr.object(s.Obj())
			}
		}
		if x, ok := n.(ast.Expr); ok {
			if tv, ok := info.Types[x]; ok {
				pr.typ(tv.Type)
			}
		}
		return true
	})
}

// object reaches what declares o, and the types it is made of.
func (pr *pruner) object(o types.Object) {
	switch v := o.(type) {
	case nil, *types.PkgName:
		return
	case *types.Func:
		o = v.Origin()
		if p := v.Pkg(); p != nil && p.Path() == "reflect" && (v.Name() == "Method" || v.Name() == "MethodByName") {
			pr.exact = true
		}
		if r := v.Signature().Recv(); r != nil {
			pr.typ(r.Type())
		}
	case *types.Var:
		o = v.Origin()
	}
	if d := pr.decls[o]; d != nil {
		pr.reach(d)
	}
	pr.typ(o.Type())
}

// typ reaches the types t is made of.
func (pr *pruner) typ(t types.Type) {
	if t == nil || pr.seen[t] {
		return
	}
	pr.seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		if d := pr.decls[t.Obj()]; d != nil {
			pr.reach(d)
		}
		pr.typ(types.Unalias(t))
	case *types.Named:
		for i := range t.TypeArgs().Len() {
			pr.typ(t.TypeArgs().At(i))
		}
		if d := pr.decls[t.Origin().Obj()]; d != nil {
			pr.reach(d)
		}
		pr.typ(t.Underlying())
		if !types.IsInterface(t) {
			pr.named = append(pr.named, t)
		}
	case *types.Pointer:
		pr.typ(t.Elem())
	case *types.Slice:
		pr.typ(t.Elem())
	case *types.Array:
		pr.typ(t.Elem())
	case *types.Chan:
		pr.typ(t.Elem())
	case *types.Map:
		pr.typ(t.Key())
		pr.typ(t.Elem())
	case *types.Signature:
		pr.typ(t.Params())
		pr.typ(t.Results())
	case *types.Tuple:
		for v := range t.Variables() {
			pr.typ(v.Type())
		}
	case *types.Struct:
		embeds := false
		for f := range t.Fields() {
			pr.typ(f.Type())
			embeds = embeds || f.Embedded()
		}
		if embeds {
			pr.struc = append(pr.struc, t)
		}
	case *types.Interface:
		pr.iface(t)
	case *types.Union:
		for i := range t.Len() {
			pr.typ(t.Term(i).Type())
		}
	case *types.TypeParam:
		pr.typ(t.Constraint())
	}
}

func (pr *pruner) iface(t *types.Interface) {
	if pr.isIn[t] {
		return
	}
	pr.isIn[t] = true
	if t.NumMethods() > 0 {
		pr.ifaces = append(pr.ifaces, t)
	}
	for m := range t.Methods() {
		pr.typ(m.Type())
	}
	for i := range t.NumEmbeddeds() {
		pr.typ(t.EmbeddedType(i))
	}
}

// run follows all that is reached until nothing new is.
func (pr *pruner) run() {
	named, struc, ifaces := 0, 0, 0
	exact := false
	for {
		for len(pr.queue) > 0 {
			f := pr.queue[len(pr.queue)-1]
			pr.queue = pr.queue[:len(pr.queue)-1]
			f()
		}
		n, s, i, e := len(pr.named), len(pr.struc), len(pr.ifaces), pr.exact
		if n == named && s == struc && i == ifaces && e == exact {
			return
		}
		for k, t := range pr.named[:n] {
			from := ifaces
			if k >= named || e != exact {
				pr.methods(t, func(name string, exported bool) bool { return calledByRuntime[name] || e && exported })
				from = 0
			}
			for _, in := range pr.ifaces[from:i] {
				pr.pair(types.NewPointer(t), in, generic(t))
			}
		}
		for k, t := range pr.struc[:s] {
			from := ifaces
			if k >= struc {
				from = 0
			}
			for _, in := range pr.ifaces[from:i] {
				pr.pair(types.NewPointer(t), in, true)
			}
		}
		named, struc, ifaces, exact = n, s, i, e
	}
}

// generic reports whether t is, or is an instance of, a generic type.
func generic(t *types.Named) bool { return t.TypeParams().Len() > 0 || t.TypeArgs().Len() > 0 }

// pair reaches the methods by which t is an in; loosely, those that only
// have the names.
func (pr *pruner) pair(t types.Type, in *types.Interface, loosely bool) {
	if !loosely && !types.Implements(t, in) {
		return
	}
	for m := range in.Methods() {
		o, _, _ := types.LookupFieldOrMethod(t, true, m.Pkg(), m.Name())
		if fn, ok := o.(*types.Func); ok {
			pr.object(fn)
		}
	}
}

// methods reaches the methods of t, its own and promoted, that want says.
func (pr *pruner) methods(t types.Type, want func(name string, exported bool) bool) {
	ms := types.NewMethodSet(types.NewPointer(t))
	for i := range ms.Len() {
		if fn := ms.At(i).Obj().(*types.Func); want(fn.Name(), fn.Exported()) {
			pr.object(fn)
		}
	}
}

// public reaches all that TypeScript code can come by through what p
// exports.
func (pr *pruner) public(p *Package) {
	scope := p.Types.Scope()
	for _, n := range scope.Names() {
		if o := scope.Lookup(n); o.Exported() {
			pr.given(o.Type())
		}
	}
}

// given reaches what can be called on a t.
func (pr *pruner) given(t types.Type) {
	if t == nil || pr.api[t] {
		return
	}
	pr.api[t] = true
	pr.typ(t)
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		for i := range t.TypeArgs().Len() {
			pr.given(t.TypeArgs().At(i))
		}
		pr.given(t.Underlying())
		ms := types.NewMethodSet(types.NewPointer(t))
		for i := range ms.Len() {
			if fn := ms.At(i).Obj().(*types.Func); fn.Exported() {
				pr.object(fn)
				pr.given(fn.Type())
			}
		}
	case interface{ Elem() types.Type }:
		pr.given(t.Elem())
		if m, ok := t.(*types.Map); ok {
			pr.given(m.Key())
		}
	case *types.Signature:
		for v := range t.Params().Variables() {
			pr.given(v.Type())
		}
		for v := range t.Results().Variables() {
			pr.given(v.Type())
		}
	case *types.Struct:
		for f := range t.Fields() {
			if f.Exported() {
				pr.given(f.Type())
			}
		}
	case *types.Interface:
		for m := range t.Methods() {
			if m.Exported() {
				pr.given(m.Type())
			}
		}
	}
}

// handWritten reaches the interfaces of a package that is hand-written:
// it may ask whatever it is given for any of them.
func (pr *pruner) handWritten(p *Package) {
	scope := p.Types.Scope()
	for _, n := range scope.Names() {
		if tn, ok := scope.Lookup(n).(*types.TypeName); ok && types.IsInterface(tn.Type()) {
			pr.typ(tn.Type())
		}
	}
}

var (
	tsAlias = regexp.MustCompile(`import (?:type )?\* as (\w+) from "([^"]+)/mod\.ts"`)
	tsNames = regexp.MustCompile(`import (?:type )?\{([^}]*)\} from "([^"]+)/mod\.ts"`)
)

// fromTypeScript reaches what the hand-written TypeScript uses of the
// packages that are transpiled, with every method of its types.
func (pr *pruner) fromTypeScript() {
	fs.WalkDir(runtimeFS, "runtime/std", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(file) != ".ts" {
			return err
		}
		b, err := runtimeFS.ReadFile(file)
		if err != nil {
			return err
		}
		src := string(b)
		use := func(dir, name string) {
			p := pr.prog.Packages[strings.TrimPrefix(path.Join(path.Dir(file), dir), "runtime/std/")]
			if p == nil || !p.Transpile {
				return
			}
			name, _, _ = strings.Cut(strings.TrimSpace(name), "$")
			if o := p.Types.Scope().Lookup(name); o != nil {
				pr.object(o)
				if _, ok := o.(*types.TypeName); ok {
					pr.methods(o.Type(), func(string, bool) bool { return true })
				}
			}
		}
		for _, m := range tsAlias.FindAllStringSubmatch(src, -1) {
			for _, u := range regexp.MustCompile(`\b`+m[1]+`\.([\w$]+)`).FindAllStringSubmatch(src, -1) {
				use(m[2], u[1])
			}
		}
		for _, m := range tsNames.FindAllStringSubmatch(src, -1) {
			for _, n := range strings.Split(m[1], ",") {
				n, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimSpace(n), "type "), " as ")
				use(m[2], n)
			}
		}
		return nil
	})
}

// cut takes out of p what was not reached.
func (pr *pruner) cut(p *Package) {
	for _, f := range p.Files {
		var decls []ast.Decl
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok != token.IMPORT {
				var specs []ast.Spec
				for _, s := range g.Specs {
					if pr.keep[s] {
						specs = append(specs, s)
						continue
					}
					switch s := s.(type) {
					case *ast.TypeSpec:
						pr.prog.cut[p.Info.Defs[s.Name]] = true
					case *ast.ValueSpec:
						for _, n := range s.Names {
							pr.prog.cut[p.Info.Defs[n]] = true
						}
					}
				}
				if len(specs) == 0 {
					continue
				}
				g.Specs = specs
			} else if fd, ok := d.(*ast.FuncDecl); ok && !pr.keep[fd] {
				pr.prog.cut[p.Info.Defs[fd.Name]] = true
				continue
			}
			decls = append(decls, d)
		}
		f.Decls = decls
	}
}

// gone reports whether prune took the method fn out.
func (prog *Program) gone(fn *types.Func) bool { return prog.cut[fn.Origin()] }
