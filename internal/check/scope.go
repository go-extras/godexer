package check

import (
	"slices"
	"strconv"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// scope is a lexical scope with the names that it declares and the facts
// that the conditions around it establish.
type scope struct {
	parent *scope
	names  map[string]*binding
	facts  facts
	// handlers has the handlers that the scope declares, or nil.
	handlers map[string]*handler
}

func newScope(parent *scope) *scope {
	return &scope{parent: parent, names: make(map[string]*binding)}
}

// binding is a declared name. Its value is checked when the name is used
// for the first time, so that the order of declarations does not matter.
type binding struct {
	name    *syntax.Ident // nil for a predefined name
	v       *ir.Var
	resolve func() // nil when done
	// separator is that of a section of a template, if it has one.
	separator *ir.Var
	later     bool // declared by a step that has not run yet
	cyclic    bool // part of a cycle that was reported
	alias     bool // of a module; it has no value
	// session is the type of a session, which is no value either.
	session *contract.Session

	optional bool       // a parameter with a default
	all      []*binding // the parameters, for "params"
	// record is set for the "params" of a debugger, which has the values
	// but not the bindings of the parameters: params.name is a field.
	record bool
}

// find returns the binding of a name.
func (s *scope) find(name string) *binding {
	for ; s != nil; s = s.parent {
		if b, ok := s.names[name]; ok {
			return b
		}
	}
	return nil
}

func (s *scope) visible() []string {
	var out []string
	for ; s != nil; s = s.parent {
		for name, b := range s.names {
			if !b.later {
				out = append(out, name)
			}
		}
	}
	slices.Sort(out)
	return out
}

var predefined = []string{"args", "params", "resources", "result"}

// declare adds a binding to the current scope.
func (c *checker) declare(b *binding) bool {
	name := b.name.Name
	if slices.Contains(predefined, name) {
		code := diag.DuplicateDeclaration
		if c.scope.parent != nil {
			code = diag.Shadowing
		}
		c.reportf(code, b.name.Range, "%q is predefined", name)
		return false
	}
	if _, ok := c.scope.names[name]; ok {
		c.reportf(diag.DuplicateDeclaration, b.name.Range, "%q is declared twice", name)
		return false
	}
	if old := c.scope.parent.find(name); old != nil && !old.later {
		c.reportf(diag.Shadowing, b.name.Range, "%q hides a name that is visible here", name)
		return false
	}
	c.scope.names[name] = b
	return true
}

// within runs fn in a nested scope with more facts.
func (c *checker) within(more facts, fn func()) {
	outer := c.scope
	c.scope = newScope(outer)
	c.scope.facts = more
	fn()
	c.scope = outer
}

// resolve checks the value of a binding, and first those that it uses.
func (c *checker) resolve(b *binding) {
	for _, dep := range b.all {
		c.resolve(dep)
	}
	if i := slices.Index(c.stack, b); i >= 0 {
		c.cycle(c.stack[i:])
		return
	}
	if b.resolve == nil {
		return
	}
	fn := b.resolve
	c.stack = append(c.stack, b)
	outer := c.scope
	for c.scope.names[b.name.Name] != b { // the scope of the declaration
		c.scope = c.scope.parent
	}
	fn()
	c.scope = outer
	c.stack = c.stack[:len(c.stack)-1]
	b.resolve = nil
}

// cycle reports declarations that depend on each other, once for a cycle.
func (c *checker) cycle(bs []*binding) {
	first, known := bs[0], false
	for _, b := range bs {
		if b.name.Start.Offset < first.name.Start.Offset {
			first = b
		}
		known = known || b.cyclic
		b.cyclic = true
	}
	if !known {
		c.reportf(diag.DependencyCycle, first.name.Range, "%q depends on itself", first.name.Name)
	}
}

// ---------------------------------------------------------------------------
// Flow-sensitive facts (gdx.md, section 8.7)

// path is a name, or a chain of field reads and constant indexes that starts
// at a name.
type path struct {
	v     *ir.Var
	chain string
}

// fact is what is known about the value of a path.
type fact struct {
	present bool
	notNull bool
	typ     *types.Type
}

type facts map[path]fact

func fieldPath(p path, name string) path {
	p.chain += "." + strconv.Quote(name)
	return p
}

func pathOf(x ir.Expr) (path, bool) {
	switch x := x.(type) {
	case *ir.Ref:
		return path{v: x.Var}, true
	case *ir.Select:
		p, ok := pathOf(x.X)
		return fieldPath(p, x.Name), ok
	case *ir.Index:
		p, ok := pathOf(x.X)
		if !ok || firstVariable(x.I) != nil {
			return p, false
		}
		i, err := eval.Eval(x.I, nil)
		switch i := i.(type) {
		case string:
			p = fieldPath(p, i)
		case int64:
			p.chain += "[" + strconv.FormatInt(i, 10) + "]"
		}
		return p, err == nil
	}
	return path{}, false
}

// narrow applies the facts about an expression to its type.
func (c *checker) narrow(x ir.Expr) ir.Expr {
	p, ok := pathOf(x)
	if !ok {
		return x
	}
	n := x.Base()
	for s := c.scope; s != nil; s = s.parent {
		f, ok := s.facts[p]
		if !ok {
			continue
		}
		if f.present {
			n.Maybe = false
		}
		if f.typ != nil && types.Assignable(*f.typ, n.Type) {
			n.Type = *f.typ
		}
		if f.notNull {
			n.Type = n.Type.NotNull()
		}
	}
	return x
}

// learn returns the facts that hold when a condition has a result.
func learn(cond ir.Expr, result bool) facts {
	switch x := cond.(type) {
	case *ir.Unary:
		return learn(x.X, !result)
	case *ir.Binary:
		switch {
		case x.Op == "and" && result, x.Op == "or" && !result:
			return join(learn(x.X, result), learn(x.Y, result))
		case x.Op == "==" && !result, x.Op == "!=" && result:
			return learnNotNull(x)
		}
	case *ir.Is:
		return learnIs(x, result)
	case *ir.Select:
		return learnStatus(x, result)
	}
	return nil
}

// learnStatus handles the status of an operation.
func learnStatus(x *ir.Select, result bool) facts {
	r, ok := x.X.(*ir.Ref)
	if !ok || !r.Var.Result {
		return nil
	}
	switch {
	case x.Name == "succeeded" && result:
		return succeeded(r.Var)
	case x.Name == "failed" && result:
		return facts{fieldPath(path{v: r.Var}, "error"): {notNull: true}}
	}
	return nil
}

// learnNotNull handles a comparison with null that shows a value.
func learnNotNull(x *ir.Binary) facts {
	if x.X.Base().Type.Kind == types.Null {
		return about(x.Y, fact{notNull: true})
	}
	if x.Y.Base().Type.Kind == types.Null {
		return about(x.X, fact{notNull: true})
	}
	return nil
}

func learnIs(x *ir.Is, result bool) facts {
	switch {
	case x.Test == "" && result:
		return about(x.X, fact{present: true, typ: &x.Target})
	case x.Test == "missing" && !result, x.Test == "present" && result:
		return about(x.X, fact{present: true})
	case x.Test == "value" && result:
		return about(x.X, fact{present: true, notNull: true})
	case x.Test == "null" && result:
		return about(x.X, fact{present: true})
	case x.Test == "null":
		return about(x.X, fact{notNull: true})
	}
	return nil
}

func about(x ir.Expr, f fact) facts {
	if p, ok := pathOf(x); ok {
		return facts{p: f}
	}
	return nil
}

func join(a, b facts) facts {
	out := make(facts, len(a)+len(b))
	for _, fs := range []facts{a, b} {
		for p, f := range fs {
			old := out[p]
			f.present = f.present || old.present
			f.notNull = f.notNull || old.notNull
			if f.typ == nil {
				f.typ = old.typ
			}
			out[p] = f
		}
	}
	return out
}
