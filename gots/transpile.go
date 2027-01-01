package gots

import (
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"sort"
)

// Options say what to transpile and where to.
type Options struct {
	// Dir is the directory go list runs in.
	Dir string
	// Out is the directory the TypeScript is written to.
	Out string
	// Patterns are the packages to transpile, as go list takes them. Their
	// dependencies outside the standard library are transpiled too.
	Patterns []string
	// Tests also transpiles the packages' tests, as *_test.ts files that
	// run under deno test.
	Tests bool
	// Index writes a mod.ts at the top of Out exporting each requested
	// package under its name, for TypeScript code to import the lot from.
	Index bool
	// Web, when set, is a directory to write each requested program to as
	// a page for a browser: see writeWeb.
	Web string
}

// Transpile writes the TypeScript for the packages in opts and returns the
// files it wrote, relative to opts.Out.
func Transpile(opts Options) ([]string, error) {
	prog, err := Load(opts.Dir, opts.Tests, opts.Patterns...)
	if err != nil {
		return nil, err
	}
	lay := layout{module: prog.Module}
	var written []string
	var errs []error
	write := func(rel, src string) {
		dst := filepath.Join(opts.Out, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			errs = append(errs, err)
			return
		}
		if err := os.WriteFile(dst, []byte(src), 0o644); err != nil {
			errs = append(errs, err)
			return
		}
		written = append(written, rel)
	}
	needStd := map[string]bool{}
	var tests []*testUnit
	if opts.Tests {
		for _, p := range prog.Roots {
			units, err := checkTests(prog, p, needStd)
			errs = append(errs, err)
			tests = append(tests, units...)
		}
	}
	prog.prune(tests)
	srcs, imports := map[string]string{}, map[string][]string{}
	for _, path := range prog.order {
		p := prog.Packages[path]
		if p.Std && !p.Transpile || p.Path == "unsafe" {
			continue
		}
		e := newEmitter(prog, p, p.Info, p.Types, lay)
		srcs[path] = e.module(p.Files)
		imports[path] = e.importOrder
		errs = append(errs, e.errs...)
		for _, imp := range p.Imports {
			if q := prog.Packages[imp]; q != nil && q.Std && !q.Transpile {
				needStd[imp] = true
			}
		}
	}
	var from []string
	for _, p := range prog.Roots {
		from = append(from, p.Path)
	}
	for _, t := range tests {
		e := newEmitter(prog, t.p, t.info, t.types, lay)
		write(filepath.ToSlash(filepath.Join(lay.dir(t.p), t.name)), e.module(t.files))
		from = append(from, e.importOrder...)
		errs = append(errs, e.errs...)
		for _, s := range e.Skipped {
			fmt.Fprintf(os.Stderr, "gots: skipping a test function: %v\n", s)
		}
	}
	used := importedFrom(from, imports)
	for _, path := range prog.order {
		if src, ok := srcs[path]; ok && used[path] {
			write(lay.file(prog.Packages[path]), src)
		}
	}
	for p := range needStd {
		if unsupportedStd[p] != "" {
			write("_gots/std/"+p+"/mod.ts", stubModule(prog.Packages[p]))
		}
	}
	var missing []string
	for p := range needStd {
		if p != "unsafe" && !hasStd(p) && unsupportedStd[p] == "" {
			missing = append(missing, p)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		errs = append(errs, fmt.Errorf("no TypeScript version of standard package(s) %v yet", missing))
	}
	if opts.Index {
		write("mod.ts", indexModule(prog, lay))
	}
	if err := writeRuntime(opts.Out); err != nil {
		errs = append(errs, err)
	}
	if opts.Web != "" && len(errs) == 0 {
		errs = append(errs, writeWeb(opts, prog, lay))
	}
	return written, errors.Join(errs...)
}

// importedFrom is every package the modules of those in from import, and
// they themselves.
func importedFrom(from []string, imports map[string][]string) map[string]bool {
	used := map[string]bool{}
	var visit func(path string)
	visit = func(path string) {
		if used[path] {
			return
		}
		used[path] = true
		for _, p := range imports[path] {
			visit(p)
		}
		if hasStd(path) {
			for _, p := range stdDeps(path) {
				visit(p)
			}
		}
	}
	for _, path := range from {
		visit(path)
	}
	return used
}

func importPath(imp *ast.ImportSpec) string {
	s := imp.Path.Value
	return s[1 : len(s)-1]
}

var _ = types.Universe
