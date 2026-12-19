package check

import (
	"fmt"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

var (
	boolType   = types.Of(types.Bool)
	intType    = types.Of(types.Int)
	stringType = types.Of(types.String)
)

// node returns the common part of an expression. An expression that had an
// error has an invalid type, which suppresses further errors.
func (c *checker) node(x syntax.Node, t types.Type) ir.Node {
	r := x.Position()
	return ir.Node{Span: c.span(r), At: r.Start, Type: t}
}

func (c *checker) invalid(x syntax.Node) ir.Expr {
	return &ir.Lit{Node: c.node(x, types.Type{})}
}

func isInvalid(xs ...ir.Expr) bool {
	for _, x := range xs {
		if x.Base().Type.Kind == types.Invalid {
			return true
		}
	}
	return false
}

// expr checks an expression. Literals in the result can have an open type
// until assign, fit or finish gives them their final one.
func (c *checker) expr(x syntax.Expr) ir.Expr {
	switch x := x.(type) {
	case *syntax.Ident:
		return c.ident(x)
	case *syntax.Lit:
		return c.lit(x, x.Text)
	case *syntax.String:
		return c.str(x)
	case *syntax.List:
		return c.list(x, x.Elems)
	case *syntax.Paren:
		return c.expr(x.X)
	case *syntax.Unary:
		return c.unary(x)
	case *syntax.Binary:
		return c.binary(x)
	case *syntax.Is:
		return c.is(x)
	case *syntax.Cond:
		return c.cond(x)
	case *syntax.Select:
		return c.selection(x)
	case *syntax.Index:
		return c.index(x)
	case *syntax.Call:
		return c.call(x, nil)
	case *syntax.Pipe:
		v := c.call(x.Call, c.expr(x.X))
		v.Base().Span = c.span(x.Range)
		return v
	}
	return c.invalid(x)
}

func (c *checker) ident(x *syntax.Ident) ir.Expr {
	b := c.scope.find(x.Name)
	if b != nil && c.constant {
		c.reportf(diag.NotConstant, x.Range, "the default of a field must be constant")
		return c.invalid(x)
	}
	if b == nil && x.Name == "result" {
		c.reportf(diag.NotVisible, x.Range, `"result" is available after an operation only`)
		return c.invalid(x)
	}
	if b == nil && c.outside != nil && (c.inner[x.Name] || c.outside.find(x.Name) != nil) {
		c.reportf(diag.NotVisible, x.Range, "%q belongs to the module; a template sees its own names and the resources only", x.Name)
		return c.invalid(x)
	}
	if b == nil && c.inner[x.Name] {
		c.reportf(diag.NotVisible, x.Range, "%q belongs to the inside of another step", x.Name)
		return c.invalid(x)
	}
	if b == nil {
		c.reportf(diag.UnknownName, x.Range, "unknown name %q%s", x.Name, suggest(x.Name, c.scope.visible()))
		return c.invalid(x)
	}
	if b.alias {
		c.reportf(diag.NotVisible, x.Range, "%q is a module and has no value", x.Name)
		return c.invalid(x)
	}
	if b.session != nil && !b.later {
		c.reportf(diag.ResourceEscape, x.Range, "%q is a session and cannot be used as a value", x.Name)
		return c.invalid(x)
	}
	return c.ref(x, b)
}

func (c *checker) ref(x syntax.Node, b *binding) ir.Expr {
	if b.later {
		c.reportf(diag.NotVisible, x.Position(), "%q gets its value later", b.v.Name)
		return c.invalid(x)
	}
	c.resolve(b)
	r := &ir.Ref{Node: c.node(x, b.v.Type), Var: b.v}
	r.Maybe = b.v.Maybe
	return c.narrow(r)
}

var litKinds = map[syntax.LitKind]types.Kind{
	syntax.NullLit: types.Null, syntax.BoolLit: types.Bool, syntax.IntLit: types.Int,
	syntax.FloatLit: types.Float, syntax.DurationLit: types.Duration,
}

// lit checks a literal. The text of a number can have a minus sign that x
// does not have.
func (c *checker) lit(x *syntax.Lit, text string) ir.Expr {
	k := litKinds[x.Kind]
	out := &ir.Lit{Node: c.node(x, types.Of(k)), Text: text}
	switch k {
	case types.Null:
	case types.Bool:
		out.Value = text == "true"
	default:
		v, ok := rt.ParseLiteral(text, k)
		if !ok {
			c.reportf(diag.ConstantOutOfRange, x.Range, "%s is outside the range of %s", text, k)
			return c.invalid(x)
		}
		out.Value = v
		if k == types.Int && !isOctal(text) {
			out.Type = types.Of(types.Literal)
		}
	}
	return out
}

func isOctal(text string) bool {
	return len(text) > 1 && text[0] == '0' || len(text) > 2 && text[1] == '0' && text[0] == '-'
}

// literal returns a constant that is not written in the source.
func (c *checker) literal(at syntax.Range, v any, t types.Type) ir.Expr {
	return &ir.Lit{Node: ir.Node{Span: c.span(at), At: at.Start, Type: t}, Value: v}
}

func (c *checker) str(x *syntax.String) ir.Expr {
	if text, ok := x.Plain(); ok {
		return &ir.Lit{Node: c.node(x, stringType), Value: text}
	}
	out := &ir.Interp{Node: c.node(x, stringType)}
	for _, p := range x.Parts {
		switch {
		case p.X == nil:
			out.Parts = append(out.Parts, &ir.Lit{Node: c.node(x, stringType), Value: p.Text})
		case p.Fragment:
			if v, ok := c.fragment(&p); ok {
				out.Parts = append(out.Parts, v)
			}
		default:
			v := c.expr(p.X)
			if c.scalar(v) {
				out.Parts = append(out.Parts, v)
			}
		}
	}
	return out
}

// data reports a stream, or a value that holds one, in a place where only
// data can stand (network.md, section 10.3): an operand, an argument of a
// function, an element, a field or an output. It tells whether there is
// none.
func (c *checker) data(x ir.Expr) bool {
	if isInvalid(x) || !x.Base().Type.Has(types.Stream) {
		return true
	}
	c.reportAtf(diag.ResourceEscape, x.Base().Span, "a stream is not data: only an operation can read it")
	return false
}

// scalar checks that a value can be inserted into a string.
func (c *checker) scalar(x ir.Expr) bool {
	if !c.known(x) || !c.data(x) {
		return false
	}
	if n := x.Base(); n.Type.Kind != types.Null && !n.Type.NotNull().Satisfies("scalar") {
		c.reportAtf(diag.TypeMismatch, n.Span, "a value of the type %s cannot be inserted into a string", n.Type)
		return false
	}
	return c.filled(x)
}

// unparen returns what stands inside parentheses.
func unparen(x syntax.Expr) syntax.Expr {
	for {
		p, ok := x.(*syntax.Paren)
		if !ok {
			return x
		}
		x = p.X
	}
}

func (c *checker) unary(x *syntax.Unary) ir.Expr {
	if lit, ok := unparen(x.X).(*syntax.Lit); ok && x.Op == "-" && litKinds[lit.Kind] != types.Null && lit.Kind != syntax.BoolLit {
		out := c.lit(&syntax.Lit{Range: x.Range, Kind: lit.Kind, Text: lit.Text}, "-"+lit.Text)
		if isInvalid(out) { // the position is that of the literal, without the sign
			c.diags[len(c.diags)-1].Span = c.span(lit.Range)
		}
		return out
	}
	v := c.expr(x.X)
	out := &ir.Unary{Node: c.node(x, boolType), Op: x.Op, X: v}
	if !c.data(v) {
		return c.invalid(x)
	}
	if x.Op == "not" {
		if !c.fit(v, boolType) {
			return c.invalid(x)
		}
		return out
	}
	if !c.known(v) {
		return c.invalid(x)
	}
	t := v.Base().Type
	if t.Kind != types.Null && !t.NotNull().Is(types.Int, types.Literal, types.Float, types.Duration) {
		c.reportf(diag.InvalidOperands, syntax.Range{Start: x.Start, End: x.Start}, "the operator - is not defined for %s", t)
		return c.invalid(x)
	}
	if !c.filled(v) {
		return c.invalid(x)
	}
	out.Type = types.Settle(t)
	return out
}

// filled checks that the operands are present, and then that they are not
// null.
func (c *checker) filled(xs ...ir.Expr) bool {
	for _, x := range xs {
		if !c.present(x) {
			return false
		}
	}
	for _, x := range xs {
		if !c.notNull(x) {
			return false
		}
	}
	return true
}

func (c *checker) present(x ir.Expr) bool {
	if n := x.Base(); n.Maybe {
		what := "the value"
		if field, ok := x.(*ir.Select); ok {
			what = fmt.Sprintf("the field %q", field.Name)
		}
		c.reportAtf(diag.MissingValueRead, n.Span, "%s can be missing; use ?? or test it first", what)
		return false
	}
	return true
}

func (c *checker) notNull(x ir.Expr) bool {
	if n := x.Base(); n.Type.Nullable || n.Type.Kind == types.Null {
		c.reportAtf(diag.NullValueRead, n.Span, "the value can be null; use ?? or test it first")
		return false
	}
	return true
}

func (c *checker) binary(x *syntax.Binary) ir.Expr {
	switch x.Op {
	case "??":
		return c.coalesce(x)
	case "and", "or":
		l := c.expr(x.X)
		ok := c.fit(l, boolType)
		var r ir.Expr
		c.within(learn(l, x.Op == "and"), func() { r = c.expr(x.Y) })
		if !c.fit(r, boolType) || !ok {
			return c.invalid(x)
		}
		return c.operation(x, l, r, boolType)
	}
	l, r := c.expr(x.X), c.expr(x.Y)
	if !c.operands(l, r) {
		return c.invalid(x)
	}
	t, ok := boolType, false
	filled := func() bool { return c.filled(l, r) }
	switch x.Op {
	case "==", "!=":
		ok = c.equality(l, r)
		filled = func() bool { return c.present(l) && c.present(r) }
	case "in", "not in":
		if list, isList := r.(*ir.List); isList && l.Base().Type.Kind != types.Null && !floats(l, list) {
			l.Base().Type = types.Settle(l.Base().Type)
			if !c.fit(list, types.ListOf(l.Base().Type)) {
				return c.invalid(x)
			}
		}
		ok = c.contains(l, r)
		filled = func() bool { return c.present(l) && c.filled(r) && (holdsNull(r) || c.notNull(l)) }
	case "<", "<=", ">", ">=":
		_, ok = c.row(ordering, "<", l, r)
	default:
		var k types.Kind
		k, ok = c.row(arithmetic, x.Op, l, r)
		t = types.Of(k)
	}
	if !ok {
		c.reportf(diag.InvalidOperands, syntax.Range{Start: x.At, End: x.At}, "the operator %s is not defined for %s and %s",
			x.Op, l.Base().Type, r.Base().Type)
		return c.invalid(x)
	}
	if !filled() {
		return c.invalid(x)
	}
	return c.operation(x, l, r, t)
}

// operands checks that both operands of an operator have a type and are
// data.
func (c *checker) operands(l, r ir.Expr) bool {
	if left, right := c.known(l), c.known(r); !left || !right {
		return false
	}
	left, right := c.data(l), c.data(r)
	return left && right
}

func (c *checker) operation(x *syntax.Binary, l, r ir.Expr, t types.Type) ir.Expr {
	out := &ir.Binary{Node: c.node(x, t), Op: x.Op, X: l, Y: r}
	out.At = x.At
	return out
}

// row is a row of the table of an operator.
type row struct {
	ops          string
	l, r, result types.Kind
}

// The rows of gdx.md, section 8.5.
var arithmetic = []row{
	{"+-*/%", types.Int, types.Int, types.Int},
	{"+-*/", types.Float, types.Float, types.Float},
	{"+", types.String, types.String, types.String},
	{"+-", types.Duration, types.Duration, types.Duration},
	{"*/", types.Duration, types.Int, types.Duration},
	{"*", types.Int, types.Duration, types.Duration},
	{"/", types.Duration, types.Duration, types.Int},
	{"+-", types.Datetime, types.Duration, types.Datetime},
	{"+", types.Duration, types.Datetime, types.Datetime},
	{"-", types.Datetime, types.Datetime, types.Duration},
}

// The ordered types of gdx.md, section 8.8.
var ordering = []row{
	{"<", types.Int, types.Int, types.Bool},
	{"<", types.Float, types.Float, types.Bool},
	{"<", types.String, types.String, types.Bool},
	{"<", types.Duration, types.Duration, types.Bool},
	{"<", types.Datetime, types.Datetime, types.Bool},
}

// row finds the row for two operands, and returns the kind of the result.
// Null fits every row.
func (c *checker) row(table []row, op string, l, r ir.Expr) (types.Kind, bool) {
	fits := func(x ir.Expr, k types.Kind) bool {
		t := x.Base().Type.NotNull()
		return t.Kind == types.Null || types.Assignable(t, types.Of(k))
	}
	for _, row := range table {
		if strings.Contains(row.ops, op) && fits(l, row.l) && fits(r, row.r) {
			c.adapt(l, types.Of(row.l))
			c.adapt(r, types.Of(row.r))
			return row.result, true
		}
	}
	return types.Invalid, false
}

// equality implements gdx.md, section 8.8.
func (c *checker) equality(l, r ir.Expr) bool {
	a, b := l.Base().Type, r.Base().Type
	switch {
	case a.Kind == types.Any || b.Kind == types.Any:
		return true
	case a.Kind == types.Null || b.Kind == types.Null:
		return a.Kind == b.Kind || a.Nullable || b.Nullable
	}
	t, ok := types.Common(a, b)
	if !ok {
		return false
	}
	c.adapt(l, t)
	c.adapt(r, t)
	a, b = types.Settle(l.Base().Type), types.Settle(r.Base().Type)
	return types.Identical(a.NotNull(), b.NotNull())
}

// contains checks the types for "in".
func (c *checker) contains(l, r ir.Expr) bool {
	a, b := l.Base().Type, r.Base().Type
	switch b.Kind {
	case types.List:
		if !types.Assignable(a.NotNull(), b.Elem.OrNull()) {
			return false
		}
		c.adapt(l, *b.Elem)
		return true
	case types.Map:
		return a.Kind == types.String || a.Kind == types.Null
	}
	return false
}

// floats reports whether an integer literal is looked for in floats, and is
// one of them.
func floats(l ir.Expr, list *ir.List) bool {
	elem := list.Type.Elem
	return l.Base().Type.Kind == types.Literal && elem != nil && elem.Kind == types.Float
}

// holdsNull reports whether null can be an element of a collection.
func holdsNull(x ir.Expr) bool {
	t := x.Base().Type
	return t.Kind == types.List && types.Assignable(types.Of(types.Null), *t.Elem)
}

func (c *checker) coalesce(x *syntax.Binary) ir.Expr {
	l, r := c.expr(x.X), c.expr(x.Y)
	out := &ir.Default{Node: c.node(x, types.Type{}), Null: true, X: l, Y: r}
	out.Maybe = r.Base().Maybe
	// The value on the left is used only if it is not null.
	first := &ir.Lit{Node: *l.Base()}
	first.Type = first.Type.NotNull()
	out.Type = c.agree(out, []ir.Expr{first, r})
	if !isInvalid(out) {
		c.adapt(l, out.Type)
	}
	return out
}

func (c *checker) cond(x *syntax.Cond) ir.Expr {
	cond := c.expr(x.If)
	ok := c.fit(cond, boolType)
	out := &ir.Cond{Node: c.node(x, types.Type{}), If: cond}
	c.within(learn(cond, true), func() { out.Then = c.expr(x.Then) })
	c.within(learn(cond, false), func() { out.Else = c.expr(x.Else) })
	if ok {
		out.Type = c.agree(out, []ir.Expr{out.Then, out.Else})
	}
	out.Maybe = out.Then.Base().Maybe || out.Else.Base().Maybe
	return out
}

func (c *checker) list(x syntax.Node, elems []syntax.Expr) ir.Expr {
	out := &ir.List{Node: c.node(x, types.Type{})}
	for _, el := range elems {
		out.Elems = append(out.Elems, c.expr(el))
	}
	return c.listOf(out)
}

// listOf computes the type of a list from its elements.
func (c *checker) listOf(l *ir.List) ir.Expr {
	for _, el := range l.Elems {
		if !c.data(el) {
			return l // its type is invalid
		}
	}
	if t := c.elements(l, l.Elems); t.Kind != types.Invalid {
		l.Type = types.ListOf(t)
	}
	return l
}

func (c *checker) is(x *syntax.Is) ir.Expr {
	v := c.expr(x.X)
	out := &ir.Is{Node: c.node(x, boolType), X: v, Test: x.Test}
	if x.Type != nil {
		out.Target = c.typeOf(x.Type)
	}
	if !c.known(v) || !c.data(v) || x.Type != nil && out.Target.Kind == types.Invalid {
		return c.invalid(x)
	}
	t := types.Settle(v.Base().Type)
	if x.Type != nil && t.Kind != types.Any && !types.Assignable(out.Target, t) {
		c.reportf(diag.InvalidOperands, syntax.Range{Start: x.At, End: x.At}, "a value of the type %s is never %s", t, out.Target)
		return c.invalid(x)
	}
	return out
}

func (c *checker) selection(x *syntax.Select) ir.Expr {
	name := x.Name.Name
	// params.name is the parameter itself. A template has no "params".
	if all := c.scope.find("params"); all != nil && !all.record && isName(x.X, "params") && !c.constant {
		i := slices.IndexFunc(all.all, func(b *binding) bool { return b.v.Name == name })
		if i < 0 {
			c.reportf(diag.UnknownField, x.Name.Range, "there is no parameter %q%s", name, suggest(name, all.v.Type.FieldNames()))
			return c.invalid(x)
		}
		return c.ref(x, all.all[i])
	}
	v := c.expr(x.X)
	if !c.known(v) || v.Base().Type.Kind == types.Stream && !c.data(v) {
		return c.invalid(x)
	}
	out := &ir.Select{Node: c.node(x, types.Of(types.Any)), X: v, Name: name}
	out.At, out.NameAt = x.At, x.Name.Range.Start
	return c.field(out, x.Name.Range)
}

// isName reports whether x is the name given.
func isName(x syntax.Expr, name string) bool {
	id, ok := x.(*syntax.Ident)
	return ok && id.Name == name
}

// field finds the type of a field. at is the place of its name.
func (c *checker) field(x *ir.Select, at syntax.Range) ir.Expr {
	invalid := &ir.Lit{Node: x.Node}
	invalid.Type = types.Type{}
	t := x.X.Base().Type
	if t.Kind == types.Any {
		x.Maybe = true
		return c.narrow(x)
	}
	f, ok := t.Field(x.Name)
	if !ok {
		c.reportf(diag.UnknownField, at, "%s has no field %q%s", t, x.Name, suggest(x.Name, t.FieldNames()))
		return invalid
	}
	if f.Type.Kind == types.Invalid || !c.filled(x.X) {
		return invalid
	}
	x.Type, x.Maybe = f.Type, f.Optional
	return c.narrow(x)
}

func (c *checker) index(x *syntax.Index) ir.Expr {
	v, i := c.expr(x.X), c.expr(x.I)
	if left, right := c.known(v), c.known(i); !left || !right {
		return c.invalid(x)
	}
	if left, right := v.Base().Type.Is(types.Record) || c.data(v), c.data(i); !left || !right {
		return c.invalid(x)
	}
	out := &ir.Index{Node: c.node(x, types.Of(types.Any)), X: v, I: i}
	out.At = x.At
	t := v.Base().Type
	want := stringType
	switch t.Kind {
	case types.List:
		want = intType
		out.Type = *t.Elem
	case types.Map:
		out.Type, out.Maybe = *t.Elem, true
	case types.Any:
		out.Maybe = true
		if i.Base().Type.NotNull().Is(types.Int, types.Literal) {
			want = intType
		}
	case types.Record:
	default:
		c.reportf(diag.InvalidOperands, syntax.Range{Start: x.At, End: x.At}, "a value of the type %s has no elements", t)
		return c.invalid(x)
	}
	if !c.fit(i, want) {
		return c.invalid(x)
	}
	if t.Kind == types.Record {
		return c.fieldIndex(out)
	}
	if t.Kind != types.Any && !c.filled(v) {
		return c.invalid(x)
	}
	return c.narrow(out)
}

// fieldIndex handles record["name"].
func (c *checker) fieldIndex(x *ir.Index) ir.Expr {
	out := &ir.Select{Node: x.Node, X: x.X}
	at := x.I.Base().Span
	if first := firstVariable(x.I); first != nil {
		c.reportAtf(diag.NotConstant, first.Base().Span, "the name of a field must be constant")
		return &ir.Lit{Node: ir.Node{Span: x.Span, At: x.At}}
	}
	name, err := eval.Eval(x.I, nil)
	if err != nil {
		c.evalError(err)
		return &ir.Lit{Node: ir.Node{Span: x.Span, At: x.At}}
	}
	out.Name, _ = name.(string)
	return c.field(out, syntax.Range{Start: at.Start, End: at.End})
}
