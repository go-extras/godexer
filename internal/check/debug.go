package check

import (
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// Expr checks an expression that a debugger evaluates at a place of a run
// (gdx.md, section 28.7). vars are the variables that have values there; a
// name that comes again is ignored. want is the type that the expression
// must have, or nil. The expression is valid if the list has no errors.
func Expr(name, src string, vars []*ir.Var, want *types.Type) (ir.Expr, diag.List) {
	tree, diags := syntax.ParseExpr(name, src, diag.Pos{Line: 1, Col: 1})
	if len(diags) > 0 {
		return nil, diags
	}
	f := &file{name: name, tree: &syntax.File{}}
	c := newChecker(&project{files: map[string]*file{name: f}}, f)
	for _, v := range vars {
		if _, ok := c.scope.names[v.Name]; !ok {
			c.scope.names[v.Name] = &binding{name: &syntax.Ident{Name: v.Name}, v: v, record: v.Name == "params"}
		}
	}
	x := c.expr(tree)
	if want != nil {
		c.assign(x, *want)
	} else {
		c.finish(x)
	}
	c.diags.Sort()
	return x, c.diags
}
