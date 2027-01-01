package gots

import (
	"go/ast"
	"go/token"
	"go/types"
)

// cutImports drops the imports nothing uses any more, but for those of
// packages that do something as they are initialized, or import one that does.
func (pr *pruner) cutImports() {
	prog := pr.prog
	does := map[string]bool{}
	for _, path := range prog.order {
		p := prog.Packages[path]
		if p.Info == nil || p.Std && !p.Transpile {
			continue
		}
		does[path] = pr.whole[path] || pr.sets[path]
		for _, f := range p.Files {
			used := map[types.Object]bool{}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if pn, ok := p.Info.Uses[id].(*types.PkgName); ok {
						used[pn] = true
					}
				}
				return true
			})
			f.Imports = nil
			var decls []ast.Decl
			for _, d := range f.Decls {
				g, ok := d.(*ast.GenDecl)
				if !ok || g.Tok != token.IMPORT {
					decls = append(decls, d)
					continue
				}
				var specs []ast.Spec
				for _, s := range g.Specs {
					is := s.(*ast.ImportSpec)
					o := p.Info.Implicits[is]
					if is.Name != nil {
						o = p.Info.Defs[is.Name]
					}
					to := p.imported(is)
					does[path] = does[path] || does[to]
					if used[o] || does[to] || pr.whole[path] || is.Name != nil && is.Name.Name == "." {
						specs, f.Imports = append(specs, s), append(f.Imports, is)
					}
				}
				if g.Specs = specs; len(specs) > 0 {
					decls = append(decls, d)
				}
			}
			f.Decls = decls
		}
	}
}

// imported is the path of the package is means.
func (p *Package) imported(is *ast.ImportSpec) string {
	path := importPath(is)
	if m, ok := p.ImportMap[path]; ok {
		return m
	}
	return path
}
