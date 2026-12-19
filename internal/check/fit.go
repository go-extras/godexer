package check

import (
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// place is where an expression stands: the type that is expected there, and
// whether the value can be missing.
type place struct {
	typ     types.Type
	missing bool
}

// assign checks that a complete expression has a type, and finishes it.
func (c *checker) assign(x ir.Expr, want types.Type) bool {
	return c.fit(x, want) && c.finish(x)
}

// fit checks that a value is present and has the expected type (gdx.md,
// sections 4.10 and 4.11).
func (c *checker) fit(x ir.Expr, want types.Type) bool {
	return c.fitPlace(x, place{typ: want})
}

func (c *checker) fitPlace(x ir.Expr, p place) bool {
	if isInvalid(x) || p.typ.Kind == types.Invalid {
		return false
	}
	n := x.Base()
	if parts, t := partsOf(x, p); parts != nil {
		ok := true
		for _, part := range parts {
			ok = c.fitPlace(part.x, part.place) && ok
		}
		if ok {
			n.Type = t
			delete(c.deferred, x)
		}
		return ok
	}
	if lit, ok := x.(*ir.Lit); ok && n.Type.Kind == types.Int && lit.Text != "" && !isOctal(lit.Text) {
		n.Type = types.Of(types.Literal)
	}
	if n.Type.Kind == types.Null && !types.Assignable(n.Type, p.typ) {
		c.reportAtf(diag.NullValueRead, n.Span, "expected %s, got null", p.typ)
		return false
	}
	if !types.Assignable(n.Type.NotNull(), p.typ.OrNull()) && !c.data(x) {
		return false
	}
	if !types.Assignable(n.Type.NotNull(), p.typ.OrNull()) {
		at := n.Span
		if _, isBlock := x.(*ir.Record); isBlock {
			at.End = at.Start // the first key
		}
		c.reportAtf(diag.TypeMismatch, at, "expected %s, got %s", p.typ, n.Type)
		return false
	}
	if n.Maybe && !p.missing {
		return c.present(x)
	}
	if !types.Assignable(n.Type, p.typ) {
		return c.notNull(x)
	}
	c.adapt(x, p.typ)
	return true
}

// part is a part of an expression that takes over the expected type.
type part struct {
	x ir.Expr
	place
}

// partsOf passes the expected type to the parts of an expression, and returns
// the type that the expression gets. It returns nil if the expression does
// not pass it on.
func partsOf(x ir.Expr, p place) ([]part, types.Type) {
	out := make([]part, 0)
	t := p.typ
	elem := func(k types.Kind) *types.Type {
		switch p.typ.Kind {
		case types.Any:
			return &p.typ
		case k:
			return p.typ.Elem
		}
		return nil
	}
	switch x := x.(type) {
	case *ir.List:
		want := elem(types.List)
		if want == nil {
			return nil, t
		}
		for _, el := range x.Elems {
			out = append(out, part{el, place{typ: *want}})
		}
		t = types.ListOf(*want)
	case *ir.Collect:
		want := elem(x.Type.Kind)
		if want == nil {
			return nil, t
		}
		out = append(out, part{x.Item, place{typ: *want}})
		t = types.Type{Kind: x.Type.Kind, Elem: want}
	case *ir.Cond:
		out = append(out, part{x.Then, p}, part{x.Else, p})
	case *ir.Match:
		for _, cs := range x.Cases {
			out = append(out, part{cs.Value, p})
		}
	case *ir.Default:
		if !x.Null {
			return nil, t
		}
		out = append(out, part{x.X, place{typ: p.typ.OrNull(), missing: true}}, part{x.Y, p})
	default:
		return nil, t
	}
	return out, t
}

// agree returns the common type of parts without an expected type, and gives
// it to them. If there is none, the error is kept until it is known that no
// expected type makes the parts valid.
func (c *checker) agree(owner ir.Expr, parts []ir.Expr) types.Type {
	if isInvalid(parts...) {
		return types.Type{}
	}
	t := types.Of(types.Never)
	for _, x := range parts {
		next, ok := types.Common(t, x.Base().Type)
		if !ok {
			c.deferf(owner, diag.TypeMismatch, x, "%s and %s have no common type", t, x.Base().Type)
			return types.Of(types.Mixed)
		}
		t = next
	}
	if t.Has(types.Mixed) {
		return types.Of(types.Mixed)
	}
	for _, x := range parts {
		c.adapt(x, t)
	}
	return types.Settle(t)
}

// elements is agree for the elements of a list, which cannot be missing.
func (c *checker) elements(owner ir.Expr, parts []ir.Expr) types.Type {
	for i, x := range parts {
		if x.Base().Maybe && !isInvalid(parts...) {
			if c.agree(owner, parts[:i+1]).Kind != types.Mixed {
				c.deferf(owner, diag.MissingValueRead, x, "an element of a list cannot be missing")
			}
			return types.Of(types.Mixed)
		}
	}
	return c.agree(owner, parts)
}

func (c *checker) deferf(owner ir.Expr, code string, at ir.Expr, format string, args ...any) {
	n := &checker{self: c.self, source: c.source}
	n.reportAtf(code, at.Base().Span, format, args...)
	c.deferred[owner] = n.diags[0]
}

// known reports the errors of parts that have no common type, because the
// expression gets no expected type. It tells whether the type is valid.
func (c *checker) known(x ir.Expr) bool {
	if isInvalid(x) {
		return false
	}
	if !x.Base().Type.Has(types.Mixed) {
		return true
	}
	ok := true
	for _, part := range ir.Children(x) {
		ok = c.known(part) && ok
	}
	if d, found := c.deferred[x]; found && ok {
		c.diags = append(c.diags, d)
	}
	x.Base().Type = types.Type{}
	return false
}

// adapt gives literals and empty collections the type that their place
// requires. The type of x is assignable to t.
func (c *checker) adapt(x ir.Expr, t types.Type) {
	n := x.Base()
	if lit, ok := x.(*ir.Lit); ok && t.Kind == types.Float && lit.Text != "" && n.Type.Kind != types.Null {
		n.Type = types.Of(types.Float)
		lit.Value, _ = rt.ParseLiteral(lit.Text, types.Float)
		return
	}
	if !n.Type.Has(types.Never) || t.Kind == types.Any {
		return
	}
	elem := types.Type{Kind: types.Never}
	if t.Elem != nil {
		elem = *t.Elem
	}
	switch x := x.(type) {
	case *ir.List:
		for _, el := range x.Elems {
			c.adapt(el, elem)
		}
	case *ir.Collect:
		c.adapt(x.Item, elem)
	case *ir.Cond:
		c.adapt(x.Then, t)
		c.adapt(x.Else, t)
	case *ir.Default:
		c.adapt(x.X, t)
		c.adapt(x.Y, t)
	case *ir.Match:
		for _, cs := range x.Cases {
			c.adapt(cs.Value, t)
		}
	case *ir.Record:
		for _, f := range x.Fields {
			if field, ok := t.Field(f.Name); ok {
				c.adapt(f.Value, field.Type)
			}
		}
	case *ir.Call:
		c.adaptCall(x, t)
	}
	if n.Type.Nullable {
		t = t.OrNull()
	}
	n.Type = t
}

// finish gives the remaining integer literals the type int, reports what has
// no type, and evaluates the constant parts of a complete expression.
func (c *checker) finish(x ir.Expr) bool {
	return c.known(x) && c.settle(x) && c.constants(x)
}

func (c *checker) settle(x ir.Expr) bool {
	ok := true
	for _, part := range ir.Children(x) {
		ok = c.settle(part) && ok
	}
	n := x.Base()
	if !ok || n.Type.Kind == types.Invalid {
		return false
	}
	n.Type = types.Settle(n.Type)
	at, unknown := n.Span, n.Type.Has(types.Never)
	if call, isCall := x.(*ir.Call); isCall {
		at.Start = n.At
		for _, t := range call.Types {
			unknown = unknown || t.Has(types.Never)
		}
	}
	if unknown {
		c.reportAtf(diag.CannotInferType, at, "the type of this value is not known; declare it")
		n.Type = types.Type{}
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Constant expressions (gdx.md, section 8.10)

// firstVariable returns the first part of an expression that makes it not
// constant, or nil.
func firstVariable(x ir.Expr) ir.Expr {
	switch x.(type) {
	case *ir.Ref, *ir.Collect, *ir.Match, *ir.Render:
		return x
	}
	for _, part := range ir.Children(x) {
		if v := firstVariable(part); v != nil {
			return v
		}
	}
	return nil
}

// constants evaluates every constant expression that is not part of a larger
// one, and checks constant arguments against the limits of their contract.
func (c *checker) constants(x ir.Expr) bool {
	before := len(c.diags)
	c.patterns(x)
	return len(c.diags) == before && c.evaluate(x)
}

func (c *checker) evalError(err error) {
	if e, ok := err.(*eval.Error); ok { //nolint:errorlint // Eval returns this type only
		c.diags = append(c.diags, e.Diagnostic)
	}
}

func (c *checker) evaluate(x ir.Expr) bool {
	if _, isLit := x.(*ir.Lit); isLit {
		return true
	}
	if firstVariable(x) == nil {
		_, err := eval.Eval(x, nil)
		c.evalError(err)
		return err == nil
	}
	ok := true
	for _, part := range ir.Children(x) {
		ok = c.evaluate(part) && ok
	}
	if call, isCall := x.(*ir.Call); isCall && ok {
		ok = c.limits(call)
	}
	return ok
}
