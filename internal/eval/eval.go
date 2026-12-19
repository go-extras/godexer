// Package eval evaluates the expressions of checked scenarios.
package eval

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// Env holds the values of variables. A nested Env sees the values of the
// enclosing one.
type Env struct {
	parent *Env
	vars   map[*ir.Var]any
	// unknowns says that values can be rt.Unknown, in a dry run.
	unknowns bool
	// notKept says that values can be rt.NotKept, in a resumed run.
	notKept bool
}

// NewEnv returns an Env inside parent, which can be nil.
func NewEnv(parent *Env) *Env {
	e := &Env{parent: parent, vars: make(map[*ir.Var]any)}
	if parent != nil {
		e.unknowns, e.notKept = parent.unknowns, parent.notKept
	}
	return e
}

// AllowUnknown lets the values of e and of the Envs that are made inside it
// be rt.Unknown (dry-run.md, section 3). An expression that reads such a
// value fails with ErrUnknown.
func (e *Env) AllowUnknown() { e.unknowns = true }

// Unknowns reports whether values of e can be rt.Unknown.
func (e *Env) Unknowns() bool { return e != nil && e.unknowns }

// AllowNotKept lets the values of e and of the Envs that are made inside it
// be rt.NotKept (resume.md, section 7.2). An expression that reads such a
// value fails with diag.ValueNotKept.
func (e *Env) AllowNotKept() { e.notKept = true }

// NotKept reports whether err says that an expression read a value that a
// resumed run did not keep.
func NotKept(err error) bool {
	e, ok := errors.AsType[*Error](err)
	return ok && e.Code == diag.ValueNotKept
}

// ErrUnknown is the error of an expression that reads a value that is
// unknown in a dry run.
var ErrUnknown = errors.New("the value is not known before the run")

// Set binds a variable.
func (e *Env) Set(v *ir.Var, value any) { e.vars[v] = value }

// Get returns the value of a variable.
func (e *Env) Get(v *ir.Var) any {
	for ; e != nil; e = e.parent {
		if value, ok := e.vars[v]; ok {
			return value
		}
	}
	panic("the variable " + v.Name + " has no value") // a bug in the checker
}

// Copy returns a copy of e and of the Envs around it that a debugger can
// read while the run goes on. The values themselves are not copied.
func (e *Env) Copy() *Env {
	if e == nil {
		return nil
	}
	return &Env{parent: e.parent.Copy(), vars: maps.Clone(e.vars), unknowns: e.unknowns}
}

// Visible returns the variables that e and the Envs around it bind, the
// innermost first, for a debugger. A variable is listed once.
func (e *Env) Visible() []*ir.Var {
	var out []*ir.Var
	for ; e != nil; e = e.parent {
		own := make([]*ir.Var, 0, len(e.vars))
		for v := range e.vars {
			if !slices.Contains(out, v) {
				own = append(own, v)
			}
		}
		slices.SortFunc(own, func(a, b *ir.Var) int { return strings.Compare(a.Name, b.Name) })
		out = append(out, own...)
	}
	return out
}

// Eval evaluates an expression. The result is rt.Missing if the expression
// has no value. An error is a *diag.Diagnostic.
func Eval(x ir.Expr, env *Env) (any, error) {
	evaluate := eval
	switch {
	case env.Unknowns():
		evaluate = evalDry
	case env != nil && env.notKept:
		evaluate = evalResumed
	}
	v, err := evaluate(x, env)
	if fault, ok := errors.AsType[*rt.Fault](err); ok {
		at := x.Base().Span
		at.Start = x.Base().At
		msg := fault.Error()
		if ir.LevelOf(x) != ir.Public { // the text can quote a value
			msg = Hidden(fault.Code)
		}
		return nil, &Error{Diagnostic: diag.Diagnostic{Span: at, Code: fault.Code, Message: msg}}
	}
	return v, err
}

// Hidden is the message of an error about a sensitive value.
func Hidden(code string) string {
	return diag.Name(code) + ", for a value that is sensitive and therefore not shown"
}

// Redact hides the parts of a value that a mask covers.
func Redact(v any, m *ir.Mask) any {
	switch {
	case m == nil:
		return v
	case m.Elems != nil:
		list, _ := v.([]any)
		out := make([]any, len(list))
		for i, el := range list {
			out[i] = Redact(el, m.Elems[i])
		}
		return out
	case m.Fields != nil:
		fields, _ := v.(map[string]any)
		out := make(map[string]any, len(fields))
		for name, el := range fields {
			out[name] = Redact(el, m.Fields[name])
		}
		return out
	}
	return rt.Redacted
}

// Error is an error of an evaluation.
type Error struct {
	diag.Diagnostic
	// Frames has the invocations that led to the error, from the innermost
	// to the one in the entry file.
	Frames []diag.Span
}

func (e *Error) Error() string { return e.String() }

func isTrue(v any) bool { b, _ := v.(bool); return b }

func evalAll(xs []ir.Expr, env *Env) ([]any, error) {
	out := make([]any, len(xs))
	for i, x := range xs {
		v, err := Eval(x, env)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func eval(x ir.Expr, env *Env) (any, error) {
	switch x := x.(type) {
	case *ir.Lit:
		return x.Value, nil
	case *ir.Ref:
		return env.Get(x.Var), nil
	case *ir.Default:
		v, err := Eval(x.X, env)
		if err != nil || v != rt.Missing && (v != nil || !x.Null) {
			return v, err
		}
		return Eval(x.Y, env)
	case *ir.Cond:
		return cond(x, env)
	case *ir.Call:
		return call(x, env)
	case *ir.Render:
		return render(x, env)
	case *ir.Interp:
		return interpolate(x, env)
	case *ir.Record:
		return record(x, env)
	case *ir.Collect:
		return collect(x, env)
	case *ir.Match:
		return match(x, env)
	case *ir.Binary:
		if x.Op == "and" || x.Op == "or" {
			v, err := Eval(x.X, env)
			if err != nil || v == (x.Op == "or") {
				return v, err
			}
			return Eval(x.Y, env)
		}
	}
	parts, err := evalAll(ir.Children(x), env)
	if err != nil {
		return nil, err
	}
	return apply(x, parts)
}

// evalDry evaluates an expression in a dry run. A value that is read in
// full must not be unknown (dry-run.md, section 3.2).
func evalDry(x ir.Expr, env *Env) (any, error) {
	switch x.(type) {
	case *ir.Ref, *ir.Select, *ir.Index:
		v, err := selected(x, env)
		if err == nil && rt.HasUnknown(v) {
			return nil, ErrUnknown
		}
		return v, err
	}
	return eval(x, env)
}

// evalResumed evaluates an expression in a resumed run. A value that is read
// in full must be kept (resume.md, section 7.2).
func evalResumed(x ir.Expr, env *Env) (any, error) {
	switch x.(type) {
	case *ir.Ref, *ir.Select, *ir.Index:
		v, err := kept(x, env)
		if err == nil && rt.HasNotKept(v) {
			return nil, notKeptAt(x)
		}
		return v, err
	}
	return eval(x, env)
}

// kept evaluates a selection in a resumed run. It reads only what is
// selected.
func kept(x ir.Expr, env *Env) (any, error) {
	switch x := x.(type) {
	case *ir.Ref:
		return env.Get(x.Var), nil
	case *ir.Select, *ir.Index:
	default:
		return Eval(x, env)
	}
	parts := ir.Children(x)
	v, err := kept(parts[0], env)
	if err != nil {
		return nil, err
	}
	if v == rt.NotKept {
		return nil, notKeptAt(parts[0])
	}
	values := []any{v}
	if len(parts) > 1 {
		i, err := Eval(parts[1], env)
		if err != nil {
			return nil, err
		}
		values = append(values, i)
	}
	return apply(x, values)
}

// notKeptAt is the error of a selection that leads to a value that is not
// kept: at the name of the field, the opening bracket, or the name.
func notKeptAt(x ir.Expr) error {
	at := x.Base().Span
	at.Start = x.Base().At
	if s, ok := x.(*ir.Select); ok && s.NameAt.Line > 0 {
		at.Start = s.NameAt
	}
	at.End = at.Start
	return &Error{Diagnostic: diag.Diagnostic{
		Span: at, Code: diag.ValueNotKept,
		Message: "the record of the earlier run does not hold this value, so a resumed run cannot read it",
	}}
}

// selected evaluates a selection in a dry run. It reads only what is
// selected (dry-run.md, section 3.2).
func selected(x ir.Expr, env *Env) (any, error) {
	switch x := x.(type) {
	case *ir.Ref:
		return env.Get(x.Var), nil
	case *ir.Select, *ir.Index:
	default:
		return Eval(x, env)
	}
	parts := ir.Children(x)
	v, err := selected(parts[0], env)
	if err != nil {
		return nil, err
	}
	if v == rt.Unknown {
		return nil, ErrUnknown
	}
	values := []any{v}
	if len(parts) > 1 {
		i, err := Eval(parts[1], env)
		if err != nil {
			return nil, err
		}
		values = append(values, i)
	}
	return apply(x, values)
}

func cond(x *ir.Cond, env *Env) (any, error) {
	v, err := Eval(x.If, env)
	if err != nil {
		return nil, err
	}
	if isTrue(v) {
		return Eval(x.Then, env)
	}
	return Eval(x.Else, env)
}

func apply(x ir.Expr, v []any) (any, error) {
	switch x := x.(type) {
	case *ir.Select:
		if x.X.Base().Type.Kind == types.Any {
			return rt.Navigate(v[0], x.Name)
		}
		return rt.Index(v[0], x.Name)
	case *ir.Index:
		if x.X.Base().Type.Kind == types.Any {
			return rt.Navigate(v[0], v[1])
		}
		return rt.Index(v[0], v[1])
	case *ir.Unary:
		if b, ok := v[0].(bool); ok {
			return !b, nil
		}
		return rt.Negate(v[0])
	case *ir.Binary:
		return binary(x.Op, v[0], v[1])
	case *ir.Is:
		switch x.Test {
		case "missing":
			return v[0] == rt.Missing, nil
		case "present":
			return v[0] != rt.Missing, nil
		case "null":
			return v[0] == nil, nil
		case "value":
			return v[0] != nil && v[0] != rt.Missing, nil
		}
		return rt.Is(v[0], x.Target), nil
	}
	return v, nil // *ir.List
}

func binary(op string, l, r any) (any, error) {
	switch op {
	case "==":
		return rt.Equal(l, r), nil
	case "!=":
		return !rt.Equal(l, r), nil
	case "in":
		return rt.In(l, r), nil
	case "not in":
		return !rt.In(l, r), nil
	case "<", "<=", ">", ">=":
		return rt.Less(op, l, r), nil
	}
	return rt.Arith(op, l, r)
}

func call(x *ir.Call, env *Env) (any, error) {
	if x.Order == nil {
		args, err := evalAll(x.Args, env)
		if err != nil {
			return nil, err
		}
		return rt.Call(x.Func, args, x.Types)
	}
	args := make([]any, len(x.Args))
	for _, i := range x.Order {
		v, err := Eval(x.Args[i], env)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	return rt.Call(x.Func, args, x.Types)
}

func record(x *ir.Record, env *Env) (any, error) {
	out := make(map[string]any, len(x.Fields))
	for _, f := range x.Fields {
		v, err := Eval(f.Value, env)
		if err != nil {
			return nil, err
		}
		if v != rt.Missing {
			out[f.Name] = v
		}
	}
	return out, nil
}

func match(x *ir.Match, env *Env) (any, error) {
	v, err := Eval(x.X, env)
	if err != nil {
		return nil, err
	}
	for _, c := range x.Cases {
		if c.Patterns == nil || slices.Contains(c.Patterns, v) {
			return Eval(c.Value, env)
		}
	}
	return nil, &rt.Fault{Code: diag.NoMatchingCase, Msg: "no case for " + rt.Describe(v)}
}

func collect(x *ir.Collect, env *Env) (any, error) {
	in, err := Eval(x.In, env)
	if err != nil {
		return nil, err
	}
	list := make([]any, 0)
	dict := make(map[string]any)
	for _, e := range rt.Elements(in) {
		inner := NewEnv(env)
		inner.Set(x.Value, e.Value)
		if x.Index != nil {
			inner.Set(x.Index, e.Key)
		}
		if x.When != nil {
			ok, err := Eval(x.When, inner)
			if err != nil {
				return nil, err
			}
			if !isTrue(ok) {
				continue
			}
		}
		key := ""
		if x.Key != nil {
			v, err := Eval(x.Key, inner)
			if err != nil {
				return nil, err
			}
			key, _ = v.(string)
			if _, dup := dict[key]; dup {
				return nil, &rt.Fault{Code: diag.DuplicateKey, Msg: "two elements have the key " + key}
			}
		}
		item, err := Eval(x.Item, inner)
		if err != nil {
			return nil, err
		}
		list = append(list, item)
		dict[key] = item
	}
	if x.Key != nil {
		return dict, nil
	}
	return list, nil
}
