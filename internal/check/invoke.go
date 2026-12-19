package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// notImplemented lists the operations that have a contract and that the
// engine does not have yet.
var notImplemented = []string{"password"}

// operation is an operation or a module invocation whose name is declared.
type operation struct {
	node *syntax.Invoke
	*name
}

func (op *operation) check(c *checker) ir.Step {
	x := op.node
	out := &ir.Op{}
	if !c.supportedInvocation(x) {
		return out
	}
	out.Name, out.Span = nameOf(x), c.span(syntax.Range{Start: x.Start, End: headOf(x).End})
	cmd := c.target(x, out)
	var one types.Type // invalid if the target is unknown
	c.execution(&x.Common, &out.Execution, func() {
		if x.Description != nil {
			out.Description = c.public(x.Description, stringType)
		}
		c.policies(x, cmd, out, false)
		if cmd == nil {
			if x.Primary != nil {
				c.finish(c.expr(x.Primary))
			}
			for _, f := range slices.Concat(x.Args, x.Fields) {
				c.finish(c.value(f.Value, nil))
			}
		} else {
			var sh script
			out.Args = c.arguments(x, cmd, &sh)
			if cmd.Name == "sh" && cmd.Interface == "host" {
				c.asExec(out, &sh)
			}
			out.Mask = ir.MaskOf(out.Args)
			out.Skips = slices.ContainsFunc(out.Args.Fields, func(f *ir.Field) bool {
				return cmd.Name == "exec" && (f.Name == "creates" || f.Name == "removes")
			})
			c.using(x, out)
			one = c.result(x, cmd, out)
			if output, _ := one.Field("output"); x.Each != nil && output.Type.Has(types.Stream) {
				// The outputs of the iterations would be a list of streams.
				c.reportf(diag.ResourceEscape, headOf(x), "a repeated operation cannot publish a stream")
			}
		}
		c.hooks(&x.Common, &out.Execution, one)
		out.Notify = c.notify(x.Notify)
	})
	if cmd != nil {
		op.published(&out.Execution, one)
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
	if x.Path == nil && x.Form == syntax.Direct {
		if b := c.scope.find(x.Name.Parts[0]); b != nil && b.session != nil {
			return c.operationOf(b, x.Name, op)
		}
	}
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
		return c.registered(x.Name, 0, contract.Commands())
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
		out.Sensitive = sensitiveOutput(p.Output)
	}
	return out
}

// registered returns the contract of a registered operation, which the name
// has from the part first on. If there is none, the error is at the first
// part of the name with which it is no longer the beginning of a known name
// (gdx.md, section 12.9).
func (c *checker) registered(name *syntax.QName, first int, commands map[string]*contract.Command) *contract.Command {
	parts := name.Parts[first:]
	if cmd := commands[strings.Join(parts, ".")]; cmd != nil {
		if slices.Contains(notImplemented, cmd.Name) {
			c.reportf(diag.NotSupported, name.Range, "the operation %s is not supported yet", cmd.Name)
		}
		return cmd
	}
	if first == 0 && c.inner[parts[0]] && len(parts) > 1 {
		c.reportf(diag.NotVisible, name.Range, "%q belongs to the inside of another step", parts[0])
		return nil
	}
	known := slices.Sorted(maps.Keys(commands))
	at := 0
	for i := range parts {
		prefix := strings.Join(parts[:i+1], ".") + "."
		if !slices.ContainsFunc(known, func(k string) bool { return strings.HasPrefix(k+".", prefix) }) {
			break
		}
		if at = i + 1; at == len(parts) {
			at = 0 // only the beginning of a name
		}
	}
	if first == 0 {
		known = append(known, slices.Collect(maps.Keys(c.modules))...)
	}
	text := strings.Join(parts, ".")
	c.reportf(diag.UnknownCommand, partOf(name, first+at), "unknown operation %q%s", text, suggest(text, known))
	return nil
}

func (c *checker) property(x syntax.Expr, want types.Type) ir.Expr {
	v := c.expr(x)
	c.assign(v, want)
	return v
}

// arguments binds the values of an invocation to its contract. sh gets the
// variables of a script.
func (c *checker) arguments(x *syntax.Invoke, cmd *contract.Command, sh *script) *ir.Record {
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
	given := make(map[string]ir.Expr)
	sinks := make(map[string]bool) // the arguments whose sinks are checked
	for _, f := range fields {
		if a := cmd.Arg(f.Key); a != nil && a.Literal != "" && given[f.Key] == nil {
			given[f.Key], sinks[f.Key] = c.literalArg(f.Value, a, sh)
		}
	}
	args := c.build(&construction{
		Node: x, typ: t, forward: x.Forward, fields: fields, at: headOf(x), unknown: diag.UnknownArgument, given: given,
	})
	c.finish(args)
	for _, f := range args.Fields {
		a := cmd.Arg(f.Name)
		if !sinks[f.Name] {
			c.sink(f.Value, a.Sink)
		}
		c.limitsOf(f, a)
	}
	return args
}

// argument checks whether an argument or a setting accepts the level of its
// value, and a constant value against the limits. A value with an error of
// its own is skipped.
func (c *checker) argument(f *ir.Field, a *contract.CommandArg) {
	c.sink(f.Value, a.Sink)
	c.limitsOf(f, a)
}

func (c *checker) limitsOf(f *ir.Field, a *contract.CommandArg) {
	if rec, ok := f.Value.(*ir.Record); ok && a.Fields != nil {
		for _, part := range rec.Fields {
			i := slices.IndexFunc(a.Fields, func(b *contract.CommandArg) bool { return b.Name == part.Name })
			c.limitsOf(part, a.Fields[i])
		}
		return
	}
	c.constantLimit(f.Value, func(v any) error {
		if err := a.Check(v); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
		return nil
	})
}

// result checks the conditions and the output of an operation, which read
// its result, and returns the type of the result that it publishes.
func (c *checker) result(x *syntax.Invoke, cmd *contract.Command, op *ir.Op) types.Type {
	op.Result = &ir.Var{Name: "result", Type: resultType(cmd.Name, cmd.Output, cmd.Result), Span: op.Span, Result: true}
	hidden, all := c.sensitive(x)
	op.Result.Sensitive = slices.Concat(cmd.Sensitive, hidden)
	for _, field := range slices.Sorted(maps.Keys(cmd.SensitiveIf)) {
		if v := argument(op.Args, cmd.SensitiveIf[field]); v != nil && ir.LevelOf(v) != ir.Public {
			op.Result.Sensitive = append(op.Result.Sensitive, field)
		}
	}
	if all {
		op.Result.Sensitive = fieldsOfContract(cmd)
	}
	c.within(succeeded(op.Result), func() {
		c.scope.names["result"] = &binding{v: op.Result}
		c.policies(x, cmd, op, true)
		if x.Output != nil {
			op.Output = c.output(x.Output)
		}
	})
	published := op.Result.Type
	op.Sensitive = op.Result.Sensitive
	if op.Output != nil {
		published = resultType(cmd.Name, typeOfOutput(op.Output), cmd.Result)
		// The level of the output is its own, and not that of the output
		// that it replaces.
		op.Sensitive = slices.DeleteFunc(slices.Clone(op.Sensitive), func(name string) bool { return name == "output" })
		if all || slices.Contains(hidden, "output") || ir.LevelOf(op.Output) != ir.Public {
			op.Sensitive = append(op.Sensitive, "output")
		}
	}
	c.sensitiveNames(x, published, op.Result.Type)
	return published
}

// supportedInvocation reports the parts of an invocation that are not
// implemented yet. It tells whether there are none.
func (c *checker) supportedInvocation(x *syntax.Invoke) bool {
	return c.supported(x, []unsupportedPart{
		{x.Form == syntax.EmbedFill, "slots are"},
		{x.Uses != nil, "traits are"},
	})
}

// argument returns the value of an argument of an invocation, or nil.
func argument(args *ir.Record, name string) ir.Expr {
	if args == nil {
		return nil
	}
	for _, f := range args.Fields {
		if f.Name == name {
			return f.Value
		}
	}
	return nil
}
