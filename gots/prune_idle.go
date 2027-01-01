package gots

import (
	"go/ast"
	"go/token"
	"go/types"
)

// makers are functions that only make a value: a variable nobody uses that
// one of them initializes can go, and its initializer with it.
var makers = map[string]bool{
	"errors.New": true, "fmt.Errorf": true, "fmt.Sprintf": true, "internal/godebug.New": true, "math/big.NewInt": true,
	"regexp.MustCompile": true, "strings.NewReplacer": true, "reflect.TypeFor": true, "reflect.TypeOf": true,
	"unique.Make": true, "math.Inf": true, "math.NaN": true, "time.Unix": true, "sync.OnceValue": true, "sync.OnceFunc": true,
	"sync.OnceValues": true,
}

// idle reports whether working out xs does nothing but give their values.
func idle(info *types.Info, xs []ast.Expr) bool {
	does := false
	for _, x := range xs {
		ast.Inspect(x, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false // it is not called
			case *ast.UnaryExpr:
				does = does || n.Op == token.ARROW
			case *ast.CallExpr:
				does = does || !makes(info, n)
			}
			return !does
		})
	}
	return !does
}

// makes reports whether the call c is a conversion, or to a function that
// only makes a value.
func makes(info *types.Info, c *ast.CallExpr) bool {
	tv := info.Types[c.Fun]
	if tv.IsType() {
		return true
	}
	var id *ast.Ident
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	case *ast.IndexExpr:
		if s, ok := f.X.(*ast.SelectorExpr); ok {
			id = s.Sel
		}
	}
	if id == nil {
		return false
	}
	if tv.IsBuiltin() {
		switch id.Name {
		case "make", "new", "len", "cap", "append", "min", "max", "complex", "real", "imag":
			return true
		}
		return false
	}
	fn, ok := info.Uses[id].(*types.Func)
	return ok && fn.Pkg() != nil && fn.Signature().Recv() == nil && makers[fn.Pkg().Path()+"."+fn.Name()]
}
