package check

import (
	"maps"
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// arg is an argument of a call.
type arg struct {
	name *syntax.Ident // nil for a positional argument
	x    ir.Expr
	lead bool // the value on the left of a pipeline stage
}

// binding of a call to one signature.
type bound struct {
	sig   *contract.Signature
	slots []*arg // one for every argument of the contract
	rest  []*arg // variadic arguments
	types map[string]types.Type
}

func (c *checker) call(x *syntax.Call, lead ir.Expr) ir.Expr {
	if f := contract.Functions()[x.Func.String()]; f != nil && f.Rule == "render" {
		return c.render(x, lead)
	}
	var args []*arg
	ok := true
	if lead != nil {
		args = append(args, &arg{x: lead, lead: true})
		ok = !isInvalid(lead)
	}
	for _, a := range x.Args {
		v := c.expr(a.Value)
		ok = ok && !isInvalid(v)
		args = append(args, &arg{name: a.Name, x: v})
	}
	for _, a := range args {
		ok = ok && c.data(a.x) // no function takes a stream
	}
	explicit := make([]types.Type, len(x.Types))
	for i, t := range x.Types {
		explicit[i] = c.typeOf(t)
		ok = ok && explicit[i].Kind != types.Invalid
	}
	name := x.Func.String()
	f := contract.Functions()[name]
	if f == nil {
		known := slices.Sorted(maps.Keys(contract.Functions()))
		c.reportf(diag.UnknownFunction, x.Func.Range, "unknown function %q%s", name, suggest(name, known))
		return c.invalid(x)
	}
	if !ok {
		return c.invalid(x)
	}
	sig, ok := c.signature(x, f, args, explicit)
	if !ok {
		return c.invalid(x)
	}
	b := c.bind(x, f.Signatures()[sig], args, explicit)
	if b == nil || !c.inferTypes(x, b, explicit) || !c.fitArgs(x, b, args) || !c.rule(x, b, f.Rule) {
		return c.invalid(x)
	}
	return c.applied(x, name, sig, b, args)
}

// signature chooses the first signature that fits the arguments.
func (c *checker) signature(x *syntax.Call, f *contract.Function, args []*arg, explicit []types.Type) (int, bool) {
	sigs := f.Signatures()
	if len(sigs) == 1 {
		return 0, true
	}
	for i, s := range sigs {
		trial := &checker{self: c.self, source: c.source}
		if b := trial.bind(x, s, args, explicit); b != nil && b.fits() {
			return i, true
		}
	}
	code := diag.TypeMismatch
	if len(args) > 0 && args[0].lead {
		code = diag.IncompatiblePipelineStage
	}
	c.reportf(code, x.Func.Range, "no form of %s takes these arguments", x.Func)
	return 0, false
}

func (b *bound) fits() bool {
	for i, a := range b.sig.Args {
		for _, v := range b.values(i) {
			if !types.Fits(v.x.Base().Type, a.Resolved) {
				return false
			}
		}
	}
	return true
}

// values returns the arguments of a call for one argument of the contract.
func (b *bound) values(i int) []*arg {
	switch {
	case b.sig.Args[i].Variadic:
		return b.rest
	case b.slots[i] != nil:
		return b.slots[i : i+1]
	}
	return nil
}

// bind assigns the arguments of a call to the arguments of a contract
// (gdx.md, section 8.6, steps 3 to 6).
func (c *checker) bind(x *syntax.Call, s *contract.Signature, args []*arg, explicit []types.Type) *bound {
	if !c.typeArgs(x, s, explicit) {
		return nil
	}
	b := &bound{sig: s, slots: make([]*arg, len(s.Args)), types: make(map[string]types.Type)}
	next := 0
	for _, a := range args {
		switch {
		case a.name != nil:
		case next < len(s.Args) && s.Args[next].Variadic:
			b.rest = append(b.rest, a)
		case next < len(s.Args) && !s.Args[next].Named:
			b.slots[next] = a
			next++
		default:
			c.reportAtf(diag.TooManyArguments, a.x.Base().Span, "%s takes %d positional arguments", x.Func, next)
			return nil
		}
	}
	for _, a := range args {
		if a.name != nil && !c.bindNamed(b, a) {
			return nil
		}
	}
	for i, a := range s.Args {
		if b.slots[i] == nil && a.Default == nil && !a.Variadic {
			c.reportf(diag.MissingArgument, x.Func.Range, "%s needs the argument %q", x.Func, a.Name)
			return nil
		}
	}
	return b
}

func (c *checker) bindNamed(b *bound, a *arg) bool {
	names := make([]string, 0, len(b.sig.Args))
	for i, want := range b.sig.Args {
		if want.Variadic {
			continue
		}
		if want.Name != a.name.Name {
			names = append(names, want.Name)
			continue
		}
		if b.slots[i] != nil {
			c.reportf(diag.DuplicateBinding, a.name.Range, "the argument %q is given twice", want.Name)
			return false
		}
		b.slots[i] = a
		return true
	}
	c.reportf(diag.UnknownArgument, a.name.Range, "unknown argument %q%s", a.name.Name, suggest(a.name.Name, names))
	return false
}

// typeArgs checks the number of the type arguments in brackets.
func (c *checker) typeArgs(x *syntax.Call, s *contract.Signature, explicit []types.Type) bool {
	needed := 0
	for _, p := range s.Params {
		if p.Explicit {
			needed++
		}
	}
	n, all := len(explicit), len(s.Params)
	switch {
	case n == needed || n == all:
		return true
	case n < needed || n < all && n > needed && needed == 0:
		c.reportf(diag.InvalidTypeArguments, x.Func.Range, "%s needs %d type arguments", x.Func, max(needed, 1))
	case n > all:
		c.reportf(diag.InvalidTypeArguments, x.Types[all].Range, "%s takes %d type arguments", x.Func, all)
	default:
		c.reportf(diag.InvalidTypeArguments, x.Func.Range, "%s takes %d or %d type arguments", x.Func, needed, all)
	}
	return false
}

// inferTypes determines the type parameters (gdx.md, section 8.6, step 7).
func (c *checker) inferTypes(x *syntax.Call, b *bound, explicit []types.Type) bool {
	inferred := make(map[string]types.Type)
	for i, a := range b.sig.Args {
		for _, v := range b.values(i) {
			if a.Resolved.Has(types.Var) && !c.known(v.x) {
				return false
			}
			types.Infer(a.Resolved, v.x.Base().Type, inferred)
		}
	}
	for i, p := range b.sig.Params {
		t, at := types.Of(types.Never), x.Func.Range
		if found, ok := inferred[p.Name]; ok {
			t = types.Settle(found)
		}
		if i < len(explicit) {
			t, at = explicit[i], x.Types[i].Range
		}
		b.types[p.Name] = t
		if !t.Satisfies(p.Constraint) {
			c.reportf(diag.InvalidTypeArguments, at, "%s needs a type that is %s, got %s", x.Func, p.Constraint, t)
			return false
		}
	}
	return true
}

// fitArgs checks the types of the arguments in the order of the source
// (gdx.md, section 8.6, step 8).
func (c *checker) fitArgs(x *syntax.Call, b *bound, args []*arg) bool {
	for _, v := range args {
		for i, a := range b.sig.Args {
			if !slices.Contains(b.values(i), v) {
				continue
			}
			// The second argument of "default" can be missing as well; the
			// result can be missing then.
			p := place{typ: types.Subst(a.Resolved, b.types), missing: a.Missing || a.Lazy}
			if !c.fitArg(x, v, p) {
				return false
			}
		}
	}
	return true
}

func (c *checker) fitArg(x *syntax.Call, v *arg, p place) bool {
	before := len(c.diags)
	if c.fitPlace(v.x, p) {
		return true
	}
	if len(c.diags) > before {
		c.diags = c.diags[:before+1]
		if v.lead {
			c.diags = c.diags[:before]
			c.reportf(diag.IncompatiblePipelineStage, x.Func.Range, "%s expects %s, got %s", x.Func, p.typ, v.x.Base().Type)
		}
	}
	return false
}

// rule checks what a signature cannot express (contracts/functions.yaml).
func (c *checker) rule(x *syntax.Call, b *bound, rule string) bool {
	target := b.types["T"]
	switch rule {
	case "convert":
		from := b.slots[0].x.Base()
		if !convertible(from.Type, target) {
			c.reportAtf(diag.TypeMismatch, from.Span, "%s cannot be converted to %s", from.Type, target)
			return false
		}
	case "bind":
		if !target.Has(types.Record) {
			c.reportf(diag.TypeMismatch, x.Types[0].Range, "bind needs a type with a record, got %s", target)
			return false
		}
		if from := b.slots[0].x.Base(); !from.Type.Is(types.Any, types.Map, types.Record) {
			c.reportAtf(diag.TypeMismatch, from.Span, "expected any, a map or a record, got %s", from.Type)
			return false
		}
	case "sortBy":
		lit, ok := b.slots[1].x.(*ir.Lit)
		if !ok {
			return true
		}
		name, _ := lit.Value.(string)
		f, ok := target.Field(name)
		if !ok {
			c.reportAtf(diag.UnknownField, lit.Span, "%s has no field %q%s", target, name, suggest(name, target.FieldNames()))
			return false
		}
		if f.Optional || !f.Type.Satisfies("ordered") {
			c.reportAtf(diag.TypeMismatch, lit.Span, "the field %q has no order, or it can be missing or null", name)
			return false
		}
	}
	return true
}

// convertible implements the table of portability.md, section 10.2.
func convertible(from, to types.Type) bool {
	switch {
	case types.Assignable(from, to), from.Kind == types.Any:
		return true
	case from.Nullable || to.Nullable:
		return convertible(from.NotNull(), to.NotNull())
	case from.Kind == types.List && to.Kind == types.List, from.Kind == types.Map && to.Kind == types.Map:
		return convertible(*from.Elem, *to.Elem)
	}
	switch to.Kind {
	case types.Float:
		return from.Kind == types.Int
	case types.Int:
		return from.Kind == types.Float
	case types.String:
		return from.Satisfies("scalar") || from.Kind == types.Bytes
	case types.Bytes:
		return from.Kind == types.String
	}
	return false
}

// applied builds the plan of a call that was bound.
func (c *checker) applied(x *syntax.Call, name string, sig int, b *bound, args []*arg) ir.Expr {
	out := &ir.Call{Node: c.node(x, types.Subst(b.sig.Result, b.types)), Func: name, Sig: sig}
	out.At = x.Func.Start
	out.Maybe = b.sig.ReturnsMissing
	for _, p := range b.sig.Params {
		out.Types = append(out.Types, b.types[p.Name])
	}
	place := make(map[*arg]int)
	for i, a := range b.sig.Args {
		if a.Variadic {
			break
		}
		if s := b.slots[i]; s != nil {
			place[s] = i
			out.Args = append(out.Args, s.x)
			continue
		}
		out.Args = append(out.Args, c.literal(x.Range, *a.Default, a.Resolved))
	}
	for _, r := range b.rest {
		place[r] = len(out.Args)
		out.Args = append(out.Args, r.x)
	}
	order := make([]int, 0, len(out.Args))
	for _, a := range args {
		order = append(order, place[a])
	}
	if !slices.IsSorted(order) {
		for i := range out.Args {
			if !slices.Contains(order, i) {
				order = append(order, i)
			}
		}
		out.Order = order
	}
	if name == "default" {
		d := &ir.Default{Node: out.Node, X: out.Args[0], Y: out.Args[1]}
		d.Maybe = d.Y.Base().Maybe
		return d
	}
	return out
}

// adaptCall determines the type parameters that the arguments left open from
// the expected type of a call.
func (c *checker) adaptCall(x *ir.Call, want types.Type) {
	s := contract.Functions()[x.Func].Signatures()[x.Sig]
	found, bound := make(map[string]types.Type), make(map[string]types.Type)
	types.Infer(s.Result, want, found)
	for i, p := range s.Params {
		if t, ok := found[p.Name]; ok && x.Types[i].Has(types.Never) {
			x.Types[i] = t
			if !t.Satisfies(p.Constraint) {
				at := x.Span
				at.Start = x.At
				c.reportAtf(diag.InvalidTypeArguments, at, "%s needs a type that is %s, got %s", x.Func, p.Constraint, t)
			}
		}
		bound[p.Name] = x.Types[i]
	}
	for i, a := range s.Args {
		if i < len(x.Args) {
			c.adapt(x.Args[i], types.Subst(a.Resolved, bound))
		}
	}
}

// patterns checks the constant regular expressions in an expression.
func (c *checker) patterns(x ir.Expr) {
	for _, part := range ir.Children(x) {
		c.patterns(part)
	}
	call, ok := x.(*ir.Call)
	if !ok {
		return
	}
	for i, a := range contract.Functions()[call.Func].Signatures()[call.Sig].Args {
		if a.Format != "regex" || firstVariable(call.Args[i]) != nil {
			continue
		}
		v, err := eval.Eval(call.Args[i], nil)
		if err != nil {
			continue // reported by evaluate
		}
		text, _ := v.(string)
		if _, err := rt.CompilePattern(text); err != nil {
			c.reportAtf(diag.InvalidPattern, call.Args[i].Base().Span, "%v", err)
		}
	}
}

// limits checks constant arguments of a call that is not constant itself.
func (c *checker) limits(x *ir.Call) bool {
	for i, a := range contract.Functions()[x.Func].Signatures()[x.Sig].Args {
		if i >= len(x.Args) || firstVariable(x.Args[i]) != nil {
			continue
		}
		v, _ := eval.Eval(x.Args[i], nil)
		msg := ""
		switch v := v.(type) {
		case int64:
			if a.Minimum != nil && v < *a.Minimum || a.Maximum != nil && v > *a.Maximum {
				msg = "is outside its limits"
			}
		case string:
			if a.Format == "version" && !rt.CheckVersion(v) {
				msg = "is not a version"
			} else if a.Format == "json-pointer" && !rt.CheckPointer(v) {
				msg = "is not a JSON Pointer"
			}
		}
		if msg != "" {
			at := x.Span
			at.Start = x.At
			c.reportAtf(diag.InvalidArgument, at, "%s: the argument %q %s", x.Func, a.Name, msg)
			return false
		}
	}
	return true
}
