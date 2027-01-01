package gots

import (
	"errors"
	"go/ast"
	"go/types"
)

// testUnit is a module of a package's tests, type-checked.
type testUnit struct {
	p     *Package
	name  string // the module's file
	files []*ast.File
	info  *types.Info
	types *types.Package
}

// checkTests parses and checks a package's tests: its own test files
// together with the package, and its _test package on its own.
func checkTests(prog *Program, p *Package, needStd map[string]bool) ([]*testUnit, error) {
	var out []*testUnit
	var errs []error
	add := func(name, path string, goFiles []string, withPkg bool) {
		var files []*ast.File
		if withPkg {
			files = append(files, p.Files...)
		}
		extra, err := prog.parse(p.Dir, goFiles)
		if err != nil {
			errs = append(errs, err)
			return
		}
		files = append(files, extra...)
		info := newInfo()
		tpkg, err := prog.typeCheck(path, files, info, false)
		if err != nil {
			errs = append(errs, err)
			return
		}
		for _, f := range extra {
			for _, imp := range f.Imports {
				if q := prog.Packages[importPath(imp)]; q != nil && q.Std && !q.Transpile {
					needStd[q.Path] = true
				}
			}
		}
		out = append(out, &testUnit{p, name, files, info, tpkg})
	}
	if len(p.TestFiles) > 0 {
		add("mod_test.ts", p.Path, p.TestFiles, true)
	}
	if len(p.XTestFiles) > 0 {
		add("mod_x_test.ts", p.Path+"_test", p.XTestFiles, false)
	}
	return out, errors.Join(errs...)
}
