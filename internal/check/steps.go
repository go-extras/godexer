package check

import (
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// step is a step whose names are declared.
type step interface {
	// check checks the step.
	check(c *checker) ir.Step
	// publish makes its names visible to the steps that follow.
	publish(c *checker)
}

func (c *checker) declareSteps(steps []syntax.Step) []step {
	var out []step
	for _, s := range steps {
		switch s := s.(type) {
		case *syntax.Values:
			out = append(out, c.declareBlock(s.Fields))
		case *syntax.Invoke:
			out = append(out, &operation{node: s, name: c.declareResult(s.As)})
		case *syntax.Group:
			out = append(out, &group{node: s, name: c.declareResult(s.As)})
		case *syntax.MatchStep:
			out = append(out, &choice{node: s, name: c.declareResult(s.As)})
		default:
			c.reportf(diag.NotSupported, s.Position(), "this step is not supported yet")
		}
	}
	return out
}

// checkSteps checks steps in their order. If they are parallel, the results
// become visible only at the next block of values (execution.md, section
// 6.1).
func (c *checker) checkSteps(steps []step, order stepOrder) []ir.Step {
	var out []ir.Step
	var batch []step
	publish := func() {
		for _, s := range batch {
			s.publish(c)
		}
		batch = nil
	}
	for _, s := range steps {
		_, isBlock := s.(*block)
		_, isSessions := s.(*sessions)
		if isBlock || isSessions || order == sequential {
			publish()
		}
		out = append(out, s.check(c))
		batch = append(batch, s)
	}
	publish()
	return out
}

// stepOrder says whether steps can run at the same time.
type stepOrder bool

const (
	sequential stepOrder = false
	parallel   stepOrder = true
)

// name is the name after "as", which holds the result of a step.
type name struct {
	binding *binding // nil without "as"
	// known is what the steps that follow know about the result.
	known facts
}

func (c *checker) declareResult(as *syntax.Ident) *name {
	if as == nil {
		return &name{}
	}
	b := &binding{name: as, v: &ir.Var{Name: as.Name, Span: c.span(as.Range)}, later: true}
	if !c.declare(b) {
		return &name{}
	}
	return &name{binding: b}
}

func (n *name) publish(c *checker) {
	if n.binding != nil {
		n.binding.later = false
		c.scope.facts = join(c.scope.facts, n.known)
	}
}

// bind gives the name its type. certain says that the following steps run
// only if the step succeeded.
func (n *name) bind(t types.Type, certain bool) *ir.Var { //nolint:revive // certain is a fact, not a mode
	if n.binding == nil {
		return nil
	}
	v := n.binding.v
	v.Type, v.Result = t, true
	if certain {
		n.known = succeeded(v)
	}
	return v
}

// succeeded returns what is known about the result of a step that
// succeeded: it has all its fields.
func succeeded(v *ir.Var) facts {
	out := make(facts)
	for _, f := range v.Type.Fields {
		if f.Optional {
			out[fieldPath(path{v: v}, f.Name)] = fact{present: true}
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Results

// commonResult returns the fields that every result has (operations.md,
// section 1.1), without "output".
func commonResult() []types.Field {
	return []types.Field{
		{Name: "status", Type: stringType},
		{Name: "outcome", Type: stringType},
		{Name: "succeeded", Type: boolType},
		{Name: "failed", Type: boolType},
		{Name: "skipped", Type: boolType},
		{Name: "changed", Type: boolType.OrNull()},
		{Name: "attempts", Type: intType},
		{Name: "duration", Type: types.Of(types.Duration)},
		{Name: "error", Type: contract.ErrorType().OrNull()},
	}
}

// resultType is the type of the result of one execution. output is nil if it
// publishes nothing.
func resultType(of string, output *types.Type, rest []types.Field) types.Type {
	t := types.Type{Kind: types.Record, Name: "result of " + of, Fields: commonResult()}
	if output != nil {
		t.Fields = append(t.Fields, types.Field{Name: "output", Type: *output, Optional: true})
	}
	t.Fields = append(t.Fields, rest...)
	return t
}

// repeatedType is the type of the result of a repeated step. one is the type
// of the result of one execution.
func repeatedType(one types.Type) types.Type {
	t := types.Type{Kind: types.Record, Name: one.Name, Fields: commonResult()}
	if output, ok := one.Field("output"); ok {
		t.Fields = append(t.Fields, types.Field{Name: "items", Type: types.ListOf(output.Type)})
	}
	t.Fields = append(t.Fields, types.Field{Name: "iterations", Type: types.ListOf(one)})
	return t
}

func typeOfOutput(x ir.Expr) *types.Type {
	if x == nil {
		return nil
	}
	return &x.Base().Type
}

// ---------------------------------------------------------------------------
// What operations, module invocations and groups have in common

// execution checks the repetition and the guard of a step. fn checks the
// rest in their scope.
func (c *checker) execution(x *syntax.Common, out *ir.Execution, fn func()) {
	var key, value types.Type
	if x.Each != nil {
		out.Each = &ir.Each{In: c.expr(x.Each.In)}
		ok := c.kinds(out.Each.In, "a list or a map", types.List, types.Map) && c.finish(out.Each.In)
		key, value = elementTypes(out.Each.In, ok)
	}
	out.Concurrency = c.limit(x.Concurrency)
	out.MaxFailures = c.limit(x.MaxFailures)
	c.within(nil, func() {
		if x.Each != nil {
			level := ir.LevelOf(out.Each.In)
			out.Each.Key = c.variable(x.Each.Key, key, level)
			out.Each.Value = c.variable(x.Each.Value, value, level)
		}
		var known facts
		if x.When != nil {
			out.When = c.property(x.When, boolType)
			known = learn(out.When, true)
		}
		c.within(known, fn)
	})
}

// limit checks "concurrency" or "maxFailures".
func (c *checker) limit(x syntax.Expr) ir.Expr {
	if x == nil {
		return nil
	}
	v := c.public(x, intType)
	c.constantLimit(v, contract.AtLeastOne)
	return v
}

// constantLimit tests a value that is known before the run.
func (c *checker) constantLimit(x ir.Expr, test func(any) error) {
	if v, ok := constant(x); ok {
		if err := test(v); err != nil {
			c.reportAtf(diag.InvalidArgument, x.Base().Span, "%v", err)
		}
	}
}

// constant returns the value of a constant expression without errors.
func constant(x ir.Expr) (any, bool) {
	if x == nil || isInvalid(x) || firstVariable(x) != nil {
		return nil, false
	}
	v, err := eval.Eval(x, nil)
	return v, err == nil
}

// elementTypes returns the types of the index or the key, and of the value,
// of the elements of a collection.
func elementTypes(in ir.Expr, ok bool) (key, value types.Type) { //nolint:revive // ok is the validity of in
	if !ok {
		return types.Type{}, types.Type{}
	}
	t := in.Base().Type
	key, value = intType, *t.Elem
	if t.Kind == types.Map {
		key = stringType
	}
	if value.Has(types.Never) { // an empty list; reported by finish
		value = types.Type{}
	}
	return key, value
}

// variable declares a name of "each". id can be nil.
func (c *checker) variable(id *syntax.Ident, t types.Type, level ir.Level) *ir.Var {
	if id == nil {
		return nil
	}
	v := &ir.Var{Name: id.Name, Type: t, Level: level, Span: c.span(id.Range)}
	c.declare(&binding{name: id, v: v})
	return v
}

// policies checks the policies of an operation or of a module invocation
// that judge a result, or the others (execution.md, section 3.1). cmd is nil
// if the operation is unknown.
func (c *checker) policies(x *syntax.Invoke, cmd *contract.Command, out *ir.Op, conditions bool) { //nolint:revive // two halves of one list
	for _, f := range x.Policy {
		p := contract.FindPolicy(f.Key)
		if p != nil && p.Condition != conditions || p == nil && conditions {
			continue
		}
		if p == nil {
			c.reportf(diag.UnknownArgument, keyRange(f), "unknown policy %q%s", f.Key, suggest(f.Key, contract.PolicyNames()))
			c.finish(c.value(f.Value, nil))
			continue
		}
		if out.Module != nil && !p.Module {
			c.reportf(diag.CapabilityNotSupported, keyRange(f), "a module invocation cannot have the policy %q", f.Key)
		}
		v := c.value(f.Value, &p.Type)
		if !c.assign(v, p.Type) {
			continue
		}
		if !conditions {
			c.sink(v, publicSink)
		}
		c.constantLimit(v, p.Check)
		if word, _ := constant(v); p.Name == "recovery" && word == "reconcile" && cmd != nil && !cmd.Reconciles {
			c.reportf(diag.CapabilityNotSupported, keyRange(f), "%s cannot be reconciled", out.Name)
		}
		out.Policies = append(out.Policies, &ir.Policy{Name: p.Name, Value: v})
	}
}

// toleratesFailure reports whether the next step can run after a failure.
func toleratesFailure(policies []*ir.Policy) bool {
	for _, p := range policies {
		if p.Name == "allowFail" {
			v, known := constant(p.Value)
			allowed, _ := v.(bool)
			return !known || allowed
		}
	}
	return false
}

// hooks checks "on failure" and "always". t is the type of the result of one
// execution.
func (c *checker) hooks(x *syntax.Common, out *ir.Execution, t types.Type) {
	if x.OnFailure == nil && x.Always == nil {
		return
	}
	out.Final = &ir.Var{Name: "result", Type: t, Span: out.Span, Result: true, Sensitive: out.Sensitive}
	check := func(steps []syntax.Step) (checked []ir.Step) {
		c.within(nil, func() {
			c.scope.names["result"] = &binding{v: out.Final}
			checked = c.checkSteps(c.declareSteps(steps), sequential)
		})
		return checked
	}
	out.OnFailure, out.Always = check(x.OnFailure), check(x.Always)
}

// published gives the name of a step the type of its result. one is the type
// of the result of one execution.
func (n *name) published(out *ir.Execution, one types.Type) {
	hidden := out.Sensitive
	if out.Each != nil {
		if _, out.Items = one.Field("output"); slices.Contains(hidden, "output") {
			hidden = append(slices.Clone(hidden), "items")
		}
		out.Var = n.bind(repeatedType(one), false)
	} else {
		out.Var = n.bind(one, out.When == nil && !out.Skips && !toleratesFailure(out.Policies))
	}
	if out.Var != nil {
		out.Var.Sensitive = hidden
	}
}

// ---------------------------------------------------------------------------
// Groups

// group is a group whose name is declared.
type group struct {
	node *syntax.Group
	*name
}

func (g *group) check(c *checker) ir.Step {
	x := g.node
	out := &ir.Group{Execution: ir.Execution{Name: "group", Span: c.firstWord(x, "group")}}
	if !c.supportedGroup(x) {
		return out
	}
	var one types.Type
	c.execution(&x.Common, &out.Execution, func() {
		out.Description = c.public(x.Name, stringType)
		order := sequential
		if n, known := constant(out.Concurrency); x.Each == nil && x.Concurrency != nil && (!known || n != int64(1)) {
			order, out.Parallel = parallel, true
		}
		c.within(nil, func() {
			head := c.declareHead(x)
			var handlers []*handler
			out.Handlers, handlers = c.declareHandlers(x.Handlers)
			steps := c.declareSteps(x.Steps)
			out.Head = c.checkSteps(head, sequential)
			out.Steps = c.checkSteps(steps, order)
			c.checkHandlers(handlers)
			if x.Output != nil {
				out.Output = c.output(x.Output)
			}
			out.Sensitive = sensitiveOutput(out.Output)
		})
		one = resultType("the group", typeOfOutput(out.Output), nil)
		c.hooks(&x.Common, &out.Execution, one)
		out.Notify = c.notify(x.Notify)
	})
	g.published(&out.Execution, one)
	return out
}

func (c *checker) supportedGroup(x *syntax.Group) bool {
	return c.supported(x, []unsupportedPart{
		{x.Defaults != nil, "defaults are"},
		{x.Uses != nil, "traits are"},
	})
}

// unsupportedPart is a part of a step that is not implemented yet.
type unsupportedPart struct {
	present bool
	what    string
}

// supported reports the parts of a step that are not implemented yet. It
// tells whether there are none.
func (c *checker) supported(x syntax.Node, parts []unsupportedPart) bool {
	ok := true
	for _, p := range parts {
		if p.present {
			c.reportf(diag.NotSupported, x.Position(), "%s not supported yet", p.what)
			ok = false
		}
	}
	return ok
}

// firstWord returns the place of the keyword that a step starts with.
func (c *checker) firstWord(x syntax.Node, word string) diag.Span {
	r := x.Position()
	r.End = r.Start
	r.End.Offset += len(word)
	r.End.Col += len(word)
	return c.span(r)
}

// ---------------------------------------------------------------------------
// Selection

// choice is a "match" step whose name is declared.
type choice struct {
	node *syntax.MatchStep
	*name
}

func (s *choice) check(c *checker) ir.Step {
	x := s.node
	out := &ir.Choice{Span: c.firstWord(x, "match"), X: c.expr(x.X), At: c.span(x.X.Position())}
	if !c.kinds(out.X, "string, int or bool", types.String, types.Int, types.Bool) || !c.finish(out.X) {
		out.X = c.invalid(x.X)
	}
	patterns, _ := c.patternsOf(x.Cases, out.X)
	// The outputs get one type, like the values of a "match" expression.
	outputs := &ir.Match{Node: c.node(x, types.Type{}), X: out.X}
	var values []ir.Expr
	for i, cs := range x.Cases {
		b := &ir.Branch{Patterns: patterns[i].Patterns}
		out.Cases = append(out.Cases, b)
		c.within(nil, func() {
			b.Steps = c.checkSteps(c.declareSteps(cs.Steps), sequential)
			if cs.Output != nil {
				b.Output = c.outputValue(cs.Output)
				values = append(values, b.Output)
				outputs.Cases = append(outputs.Cases, &ir.Case{Value: b.Output})
			}
		})
	}
	var output *types.Type
	if len(values) > 0 {
		outputs.Type = c.agree(outputs, values)
		if c.finish(outputs) {
			for _, v := range values {
				c.present(v)
			}
		}
		output = &outputs.Type
	}
	everywhere := len(values) == len(x.Cases)
	out.Var = s.bind(resultType("match", output, nil), everywhere)
	if out.Var != nil {
		out.Var.Sensitive = sensitiveOutput(values...)
		if !everywhere {
			out.Var.Result = false // a success does not say that there is an output
		}
	}
	return out
}

// ---------------------------------------------------------------------------

// walkSteps calls fn for every step, also for those inside other steps.
func walkSteps(steps []syntax.Step, fn func(syntax.Step)) {
	for _, s := range steps {
		fn(s)
		switch s := s.(type) {
		case *syntax.Invoke:
			for _, f := range s.Fills {
				walkSteps(f.Steps, fn)
				if f.With != nil {
					walkSteps([]syntax.Step{f.With}, fn)
				}
			}
			walkSteps(slices.Concat(s.OnFailure, s.Always), fn)
		case *syntax.Group:
			for _, h := range s.Handlers {
				walkSteps(h.Steps, fn)
			}
			walkSteps(slices.Concat(s.Steps, s.OnFailure, s.Always), fn)
		case *syntax.Slot:
			walkSteps(slices.Concat(s.Default, s.OnFailure, s.Always), fn)
		case *syntax.MatchStep:
			for _, cs := range s.Cases {
				walkSteps(cs.Steps, fn)
			}
		}
	}
}

// boundInside returns the names that steps bind, at any depth.
func boundInside(steps []syntax.Step) map[string]bool {
	out := make(map[string]bool)
	add := func(ids ...*syntax.Ident) {
		for _, id := range ids {
			if id != nil {
				out[id.Name] = true
			}
		}
	}
	common := func(x *syntax.Common) {
		add(x.As)
		if x.Each != nil {
			add(x.Each.Key, x.Each.Value)
		}
	}
	walkSteps(steps, func(s syntax.Step) {
		switch s := s.(type) {
		case *syntax.Values:
			for _, f := range s.Fields {
				out[f.Key] = true
			}
		case *syntax.Invoke:
			common(&s.Common)
		case *syntax.Group:
			common(&s.Common)
			for _, v := range s.Values {
				for _, f := range v.Fields {
					out[f.Key] = true
				}
			}
			for _, block := range s.Sessions {
				for _, item := range block.Items {
					add(item.Name)
				}
			}
		case *syntax.MatchStep:
			add(s.As)
		}
	})
	return out
}
