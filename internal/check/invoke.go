package check

import (
	"maps"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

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

// notImplemented lists the operations that have a contract and that the
// engine does not have yet.
var notImplemented = []string{"facts", "password"}

// operation is an operation whose name is declared, but not bound yet.
type operation struct {
	node  *syntax.Invoke
	alias *binding // nil without "as"
}

func (c *checker) declareOperation(x *syntax.Invoke) *operation {
	op := &operation{node: x}
	if x.As != nil {
		b := &binding{name: x.As, v: &ir.Var{Name: x.As.Name, Span: c.span(x.As.Range)}, later: true}
		if c.declare(b) {
			op.alias = b
		}
	}
	return op
}

// check checks an operation and makes its result visible.
func (op *operation) check(c *checker) ir.Step {
	x := op.node
	out := &ir.Op{}
	if op.alias != nil {
		defer func() { op.alias.later = false }()
		out.Var = op.alias.v
	}
	if !c.unsupportedParts(x) {
		return out
	}
	head := headOf(x)
	out.Span = c.span(syntax.Range{Start: x.Start, End: head.End})
	out.Name = nameOf(x)
	cmd := c.target(x, out)
	var known facts
	if x.When != nil {
		out.When = c.property(x.When, boolType)
		known = learn(out.When, true)
	}
	c.within(known, func() {
		if x.Description != nil {
			out.Description = c.property(x.Description, stringType)
		}
		if cmd == nil {
			if x.Primary != nil {
				c.finish(c.expr(x.Primary))
			}
			for _, f := range slices.Concat(x.Args, x.Fields) {
				c.finish(c.value(f.Value, nil))
			}
			return
		}
		out.Args = c.arguments(x, cmd)
		c.result(x, cmd, out)
	})
	if out.Result == nil || out.Var == nil {
		return out
	}
	out.Var.Result = true
	out.Var.Type = withOutput(out)
	if out.When == nil {
		// The next steps run only if this one succeeded.
		c.scope.facts = join(c.scope.facts, succeeded(out.Var))
	}
	return out
}

// headOf returns the range of the name or the path of an invocation.
func headOf(x *syntax.Invoke) syntax.Range {
	if x.Path != nil {
		return x.Path.Range
	}
	return x.Name.Range
}

func nameOf(x *syntax.Invoke) string {
	if x.Path != nil {
		text, _ := x.Path.Plain()
		return text
	}
	return x.Name.String()
}

// target finds what an invocation runs, and returns its contract, or nil if
// there is none (gdx.md, section 13.10).
func (c *checker) target(x *syntax.Invoke, op *ir.Op) *contract.Command {
	m := c.self.at(c.project, x.Path)
	switch {
	case x.Path != nil:
		if m == nil {
			return nil // reported with the path
		}
	case c.foreign[x.Name.Parts[0]]:
		return nil
	case c.modules[x.Name.Parts[0]] != nil:
		m = c.modules[x.Name.Parts[0]]
		if len(x.Name.Parts) > 1 {
			c.reportf(diag.UnknownCommand, partOf(x.Name, 1), "a module has no operations")
			return nil
		}
	case x.Form == syntax.Include:
		c.reportf(diag.UnknownCommand, x.Name.Range, "unknown module %q", op.Name)
		return nil
	default:
		return c.registered(x.Name)
	}
	if slices.ContainsFunc(c.project.diags, func(d diag.Diagnostic) bool { return d.Span.File == m.name }) {
		return nil // a module with an error has no contract
	}
	if !m.checker.program.EntryPoint {
		c.reportf(diag.NoEntryPoint, headOf(x), "%s has only declarations, so it cannot run", m.name)
		return nil
	}
	op.Module = m.checker.program
	return moduleContract(op.Name, op.Module)
}

// moduleContract describes a scenario like an operation.
func moduleContract(name string, p *ir.Program) *contract.Command {
	out := &contract.Command{Name: name}
	for _, f := range p.Args.Type.Fields {
		out.Args = append(out.Args, &contract.CommandArg{Name: f.Name, Type: f.Type, Required: !f.Optional})
	}
	for _, in := range p.Inputs {
		if in.Primary {
			out.Primary = in.Var.Name
		}
	}
	if p.Output != nil {
		out.Output = &p.Output.Base().Type
	}
	return out
}

// registered returns the contract of a registered operation. If there is
// none, the error is at the first part of the name with which it is no
// longer the beginning of a known name (gdx.md, section 12.9).
func (c *checker) registered(name *syntax.QName) *contract.Command {
	if cmd := contract.Commands()[name.String()]; cmd != nil {
		if slices.Contains(notImplemented, cmd.Name) {
			c.reportf(diag.NotSupported, name.Range, "the operation %s is not supported yet", cmd.Name)
		}
		return cmd
	}
	known := slices.Sorted(maps.Keys(contract.Commands()))
	at := 0
	for i := range name.Parts {
		prefix := strings.Join(name.Parts[:i+1], ".") + "."
		if !slices.ContainsFunc(known, func(k string) bool { return strings.HasPrefix(k+".", prefix) }) {
			break
		}
		if at = i + 1; at == len(name.Parts) {
			at = 0 // only the beginning of a name
		}
	}
	known = append(known, slices.Collect(maps.Keys(c.modules))...)
	c.reportf(diag.UnknownCommand, partOf(name, at), "unknown operation %q%s", name, suggest(name.String(), known))
	return nil
}

func (c *checker) property(x syntax.Expr, want types.Type) ir.Expr {
	v := c.expr(x)
	c.assign(v, want)
	return v
}

// arguments binds the values of an invocation to its contract.
func (c *checker) arguments(x *syntax.Invoke, cmd *contract.Command) *ir.Record {
	t := types.Type{Kind: types.Record, Name: cmd.Name}
	for _, a := range cmd.Args {
		t.Fields = append(t.Fields, types.Field{
			Name: a.Name, Type: a.Type, Default: a.Default, Optional: !a.Required && a.Default == nil,
		})
	}
	var fields []*syntax.Field
	if x.Primary != nil {
		if cmd.Primary == "" {
			c.reportf(diag.TooManyArguments, x.Primary.Position(), "%s takes no value after its name", cmd.Name)
		} else {
			fields = append(fields, &syntax.Field{Range: x.Primary.Position(), Key: cmd.Primary, Value: x.Primary})
		}
	}
	fields = append(fields, slices.Concat(x.Args, x.Fields)...)
	slices.SortStableFunc(fields, func(a, b *syntax.Field) int { return a.Start.Offset - b.Start.Offset })
	c.duplicates(fields)
	args := c.build(&construction{
		Node: x, typ: t, forward: x.Forward, fields: fields, at: headOf(x), unknown: diag.UnknownArgument,
	})
	c.finish(args)
	c.argumentLimits(args, cmd)
	return args
}

// argumentLimits checks the constant arguments against their limits. An
// argument with an error of its own is skipped.
func (c *checker) argumentLimits(args *ir.Record, cmd *contract.Command) {
	for _, f := range args.Fields {
		if f.Value == nil || isInvalid(f.Value) || firstVariable(f.Value) != nil {
			continue
		}
		v, err := eval.Eval(f.Value, nil)
		if err != nil {
			continue // reported with the expression
		}
		if err := cmd.Check(cmd.Arg(f.Name), v); err != nil {
			c.reportAtf(diag.InvalidArgument, f.Value.Base().Span, "%s: %v", f.Name, err)
		}
	}
}

// result determines the type of the result, and checks "output".
func (c *checker) result(x *syntax.Invoke, cmd *contract.Command, op *ir.Op) {
	t := types.Type{Kind: types.Record, Name: "result of " + cmd.Name, Fields: commonResult()}
	if cmd.Output != nil {
		t.Fields = append(t.Fields, types.Field{Name: "output", Type: *cmd.Output, Optional: true})
	}
	t.Fields = append(t.Fields, cmd.Result...)
	op.Result = &ir.Var{Name: "result", Type: t, Span: op.Span, Result: true}
	if x.Output == nil {
		return
	}
	c.within(succeeded(op.Result), func() {
		c.scope.names["result"] = &binding{v: op.Result}
		op.Output = c.output(x.Output)
	})
}

// withOutput is the type of a result for the steps that follow.
func withOutput(op *ir.Op) types.Type {
	t := op.Result.Type
	if op.Output == nil {
		return t
	}
	out := types.Field{Name: "output", Type: op.Output.Base().Type, Optional: true}
	common := len(commonResult())
	rest := t.Fields[common:]
	if len(rest) > 0 && rest[0].Name == out.Name {
		rest = rest[1:]
	}
	t.Fields = slices.Concat(t.Fields[:common], []types.Field{out}, rest)
	return t
}

// succeeded returns what is known about the result of an operation that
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

// unsupportedParts reports the parts of an invocation that are not
// implemented yet. It tells whether the rest can be checked.
func (c *checker) unsupportedParts(x *syntax.Invoke) bool {
	before := len(c.diags)
	report := func(n syntax.Node, what string) {
		c.reportf(diag.NotSupported, n.Position(), "%s not supported yet", what)
	}
	if x.Form == syntax.EmbedFill {
		report(x, "slots are")
		return false
	}
	for _, p := range []struct {
		present bool
		what    string
	}{
		{x.Each != nil, "repetition is"},
		{x.Policy != nil, "policies are"},
		{x.Sensitive != nil, "sensitive results are"},
		{x.Uses != nil, "traits are"},
		{x.Notify != nil, "handlers are"},
		{x.Using != nil, "secrets and sessions are"},
		{x.OnFailure != nil || x.Always != nil, "hooks are"},
	} {
		if p.present {
			report(x, p.what)
		}
	}
	return len(c.diags) == before
}
