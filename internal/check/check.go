// Package check resolves names and types of a parsed scenario and produces
// its plan. The rules and the positions of the diagnostics are defined in
// spec/gdx.md and spec/diagnostics.yaml.
package check

import (
	"fmt"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

type checker struct {
	file  string
	diags diag.List
	types map[string]*typeDecl
	scope *scope
	// stack holds the declarations that are being resolved.
	stack     []*binding
	typeStack []*typeDecl
	// defaults computes the defaults of record fields, which need to know
	// all declared names.
	defaults []func()
	// constant is set while such a default is checked.
	constant bool
	// foreign has the names of declarations that are not supported yet.
	foreign map[string]bool
	// deferred holds the errors of parts that have no common type.
	deferred map[ir.Expr]diag.Diagnostic
}

// Check checks a scenario. The program is valid if the list has no errors.
func Check(f *syntax.File) (*ir.Program, diag.List) {
	c := &checker{
		file: f.Name, types: make(map[string]*typeDecl), scope: newScope(nil),
		foreign: make(map[string]bool), deferred: make(map[ir.Expr]diag.Diagnostic),
	}
	p := &ir.Program{Name: f.Name}
	c.unsupported(f)
	c.declareTypes(f)
	inputs := c.declareParams(f, p)
	steps := c.declareSteps(f.Steps)
	for _, fn := range c.defaults {
		fn()
	}
	for _, b := range inputs {
		c.resolve(b)
	}
	for _, s := range steps {
		p.Steps = append(p.Steps, s.check(c))
	}
	if f.Output != nil {
		p.Output = c.output(f.Output)
	}
	c.diags.Sort()
	return p, c.diags
}

func (c *checker) span(r syntax.Range) diag.Span {
	return diag.Span{File: c.file, Start: r.Start, End: r.End}
}

func (c *checker) reportf(code string, r syntax.Range, format string, args ...any) {
	c.reportAtf(code, c.span(r), format, args...)
}

func (c *checker) reportAtf(code string, at diag.Span, format string, args ...any) {
	c.diags = append(c.diags, diag.Diagnostic{Span: at, Code: code, Message: fmt.Sprintf(format, args...)})
}

// suggest returns a hint for a name that is not known.
func suggest(name string, known []string) string {
	if s := diag.Suggest(name, known); s != "" {
		return fmt.Sprintf("; did you mean %q?", s)
	}
	return ""
}

// unsupported reports the parts of the language that are not implemented
// yet, at their first word.
func (c *checker) unsupported(f *syntax.File) {
	report := func(n syntax.Node, what string) {
		c.reportf(diag.NotSupported, n.Position(), "%s not supported yet", what)
	}
	for _, d := range f.Imports {
		report(d, "imports are")
		c.foreign[d.Name.Name] = true
	}
	for _, d := range f.Extensions {
		report(d, "extensions are")
		c.foreign[d.Name.Name] = true
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *syntax.Param, *syntax.Params, *syntax.TypeDecl:
		case *syntax.Need:
			report(d, "secrets and sessions are")
			c.foreign[d.Name.Name] = true
		case *syntax.Sessions:
			report(d, "sessions are")
			for _, s := range d.Items {
				c.foreign[s.Name.Name] = true
			}
		default:
			report(d, "this declaration is")
		}
	}
	for _, s := range f.Steps {
		switch s.(type) {
		case *syntax.Values, *syntax.Invoke:
		default:
			report(s, "this step is")
		}
	}
}

// step is a step whose names are declared.
type step interface {
	// check checks the step and makes its names visible to the next steps.
	check(c *checker) ir.Step
}

func (c *checker) declareSteps(steps []syntax.Step) []step {
	var out []step
	for _, s := range steps {
		switch s := s.(type) {
		case *syntax.Values:
			out = append(out, c.declareBlock(s.Fields))
		case *syntax.Invoke:
			out = append(out, c.declareOperation(s))
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Parameters

// paramsOf collects the parameters of a scenario.
type paramsOf struct {
	*checker
	program  *ir.Program
	bindings []*binding
}

func (c *checker) declareParams(f *syntax.File, p *ir.Program) []*binding {
	ps := &paramsOf{checker: c, program: p}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *syntax.Param:
			ps.param(d)
		case *syntax.Params:
			for _, e := range d.Entries {
				if d, ok := e.(*syntax.Param); ok {
					ps.param(d)
				} else if d, ok := e.(*syntax.Embed); ok {
					ps.embed(d)
				}
			}
		}
	}

	args, params := types.Type{Kind: types.Record, Name: "Args"}, types.Type{Kind: types.Record, Name: "Params"}
	for _, b := range ps.bindings {
		f := types.Field{Name: b.v.Name, Type: b.v.Type}
		params.Fields = append(params.Fields, f)
		f.Optional = b.optional
		args.Fields = append(args.Fields, f)
	}
	p.Args, p.Params = &ir.Var{Name: "args", Type: args}, &ir.Var{Name: "params", Type: params}
	c.scope.names["args"] = &binding{v: p.Args}
	c.scope.names["params"] = &binding{v: p.Params, all: ps.bindings}
	return ps.bindings
}

// add declares a parameter. def checks its default, if it has one.
func (ps *paramsOf) add(name *syntax.Ident, in *ir.Param, def func(types.Type) ir.Expr) {
	in.Var.Span = ps.span(name.Range)
	in.Var.Name = name.Name
	b := &binding{name: name, v: in.Var, optional: def != nil}
	b.resolve = func() {
		if def != nil {
			in.Default = def(in.Var.Type)
			if isInvalid(in.Default) {
				in.Var.Type = types.Type{}
			}
		}
		ps.program.Inputs = append(ps.program.Inputs, in)
	}
	if ps.declare(b) {
		ps.bindings = append(ps.bindings, b)
	}
}

func (ps *paramsOf) param(d *syntax.Param) {
	in := &ir.Param{Var: &ir.Var{Type: ps.typeOf(d.Type)}, Doc: d.Doc, Primary: d.Primary}
	if d.Default == nil {
		ps.add(d.Name, in, nil)
		return
	}
	ps.add(d.Name, in, func(t types.Type) ir.Expr {
		x := ps.value(d.Default, &t)
		if !ps.assign(x, t) {
			return ps.invalid(d.Default)
		}
		return x
	})
}

// embed declares a parameter for every field of a record type.
func (ps *paramsOf) embed(d *syntax.Embed) {
	for _, f := range ps.embedded(d) {
		name := &syntax.Ident{Range: d.Type.Range, Name: f.Name}
		in := &ir.Param{Var: &ir.Var{Type: f.Type}}
		switch {
		case f.Default != nil:
			ps.add(name, in, func(t types.Type) ir.Expr {
				x := ps.literal(d.Type.Range, f.Default.Value, t)
				x.Base().Span = f.Default.Span
				return x
			})
		case f.Optional:
			ps.reportf(diag.TypeMismatch, d.Type.Range, "the optional field %q has no default, so it cannot be a parameter", f.Name)
		default:
			ps.add(name, in, nil)
		}
	}
}

// ---------------------------------------------------------------------------
// Computed values

// block is one "values" block.
type block struct {
	entries []*binding
	let     *ir.Let
}

func (c *checker) declareBlock(fields []*syntax.Field) *block {
	bl := &block{let: &ir.Let{}}
	for _, f := range fields {
		name := &syntax.Ident{Range: syntax.Range{Start: f.Start, End: f.Start}, Name: f.Key}
		b := &binding{name: name, v: &ir.Var{Name: f.Key, Span: c.span(name.Range)}, later: true}
		b.resolve = func() {
			x := c.value(f.Value, nil)
			if c.finish(x) {
				b.v.Type, b.v.Maybe = x.Base().Type, x.Base().Maybe
			}
			bl.let.Vars = append(bl.let.Vars, b.v)
			bl.let.Values = append(bl.let.Values, x)
		}
		if c.declare(b) {
			bl.entries = append(bl.entries, b)
		}
	}
	return bl
}

func (bl *block) check(c *checker) ir.Step {
	for _, b := range bl.entries {
		b.later = false
	}
	for _, b := range bl.entries {
		c.resolve(b)
	}
	return bl.let
}

func (c *checker) output(o *syntax.Output) ir.Expr {
	if o.Value == nil {
		x := c.record(&syntax.Record{Range: o.Range, Fields: o.Fields}, nil)
		c.finish(x)
		return x
	}
	var want *types.Type
	if o.Type != nil {
		t := c.typeOf(o.Type)
		want = &t
	}
	x := c.value(o.Value, want)
	if want != nil {
		c.assign(x, *want)
	} else if c.finish(x) {
		c.present(x)
	}
	return x
}
