// Package check resolves names and types of a parsed scenario and produces
// its plan. The rules and the positions of the diagnostics are defined in
// spec/gdx.md and spec/diagnostics.yaml.
package check

import (
	"fmt"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

type checker struct {
	project *project
	self    *file
	// source is the name of the file that the checked expressions are in:
	// self, or an external template.
	source string
	// program is the plan of the file. Its parameters are nil until they
	// are declared.
	program *ir.Program
	// param is the parameter whose type is being resolved.
	param *syntax.Ident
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
	// templates has the declared templates by their names.
	templates     map[string]*template
	templateStack []*template
	// outside is the scope of the module while a template or a test is
	// checked, which cannot use it.
	outside *scope
	// modules has the imported files by their aliases.
	modules map[string]*file
	// foreign has the names of declarations that cannot be used, because
	// they are not supported yet or because their file is missing.
	foreign map[string]bool
	// inner has the names that steps bind in any scope.
	inner map[string]bool
	// deferred holds the errors of parts that have no common type.
	deferred map[ir.Expr]diag.Diagnostic
	// handler is the handler whose steps are checked, or nil.
	handler *handler
}

func newChecker(p *project, f *file) *checker {
	return &checker{
		project: p, self: f, source: f.name, program: &ir.Program{Name: f.name, Doc: f.tree.Doc}, types: make(map[string]*typeDecl), scope: newScope(nil), modules: make(map[string]*file),
		foreign: make(map[string]bool), deferred: make(map[ir.Expr]diag.Diagnostic),
		templates: make(map[string]*template),
	}
}

// file checks a file.
func (c *checker) file(f *syntax.File) {
	p := c.program
	p.EntryPoint = len(f.Steps) > 0 || f.Output != nil
	c.inner = boundInside(f.Steps)
	c.unsupported(f)
	c.declareImports(f)
	c.declareResources(f)
	templates := c.declareTemplates(f)
	declared := c.declareTypes(f)
	inputs := c.declareParams(f, p)
	for _, d := range declared {
		c.resolveDecl(d)
	}
	needs := c.declareNeeds(f)
	head := c.declareSessions(f)
	var handlers []*handler
	p.Handlers, handlers = c.declareHandlers(fileHandlers(f))
	steps := c.declareSteps(f.Steps)
	for _, fn := range c.defaults {
		fn()
	}
	for _, b := range inputs {
		c.resolve(b)
	}
	for _, t := range templates {
		c.checkTemplate(t)
	}
	c.checkTests(f)
	for _, b := range needs {
		b.later = false
	}
	p.Head = c.checkSteps(head, sequential)
	p.Steps = c.checkSteps(steps, sequential)
	c.checkHandlers(handlers)
	if f.Output != nil {
		p.Output = c.output(f.Output)
	}
}

// declareImports declares the aliases of the imported files.
func (c *checker) declareImports(f *syntax.File) {
	for _, d := range f.Imports {
		name := d.Name.Name
		if _, ok := contract.Commands()[name]; ok {
			c.reportf(diag.DuplicateDeclaration, d.Name.Range, "%q is the name of an operation", name)
			continue
		}
		b := &binding{name: d.Name, alias: true}
		if !c.declare(b) {
			continue
		}
		if c.modules[name] = c.self.at(c.project, d.Path); c.modules[name] == nil {
			c.foreign[name] = true
		}
	}
}

func (c *checker) span(r syntax.Range) diag.Span {
	return diag.Span{File: c.source, Start: r.Start, End: r.End}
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
	for _, d := range f.Extensions {
		report(d, "extensions are")
		c.foreign[d.Name.Name] = true
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *syntax.Param, *syntax.Params, *syntax.TypeDecl, *syntax.Template, *syntax.Resources, *syntax.Test,
			*syntax.Need, *syntax.Sessions, *syntax.Handler:
		default:
			report(d, "this declaration is")
		}
	}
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
			ps.declareParam(d)
		case *syntax.Params:
			for _, e := range d.Entries {
				if d, ok := e.(*syntax.Param); ok {
					ps.declareParam(d)
				} else if d, ok := e.(*syntax.Embed); ok {
					ps.embed(d)
				}
			}
		}
	}

	p.Args, p.Params = ps.records()
	c.scope.names["args"] = &binding{v: p.Args}
	c.scope.names["params"] = &binding{v: p.Params, all: ps.bindings}
	return ps.bindings
}

// records returns the variables for the supplied arguments and for all
// parameters.
func (ps *paramsOf) records() (supplied, all *ir.Var) {
	args, params := types.Type{Kind: types.Record, Name: "Args"}, types.Type{Kind: types.Record, Name: "Params"}
	for _, b := range ps.bindings {
		f := types.Field{Name: b.v.Name, Type: b.v.Type}
		params.Fields = append(params.Fields, f)
		f.Optional = b.optional
		args.Fields = append(args.Fields, f)
	}
	return &ir.Var{Name: "args", Type: args}, &ir.Var{Name: "params", Type: params}
}

// add declares a parameter. def checks its default, if it has one.
func (ps *paramsOf) add(name *syntax.Ident, in *ir.Param, def func(types.Type) ir.Expr) *binding {
	in.Var.Span = ps.span(name.Range)
	in.Var.Name = name.Name
	b := &binding{name: name, v: in.Var, optional: def != nil}
	b.resolve = func() {
		if def != nil {
			in.Default = def(in.Var.Type)
			in.Reads = variables(in.Default)
			if isInvalid(in.Default) {
				in.Var.Type = types.Type{}
			}
		}
	}
	if !ps.declare(b) {
		return nil
	}
	ps.bindings = append(ps.bindings, b)
	ps.program.Inputs = append(ps.program.Inputs, in) // in the order of the declarations (gdx.md, section 13.14)
	return b
}

func (ps *paramsOf) declareParam(d *syntax.Param) {
	ps.param = d.Name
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
	ps.param = &syntax.Ident{Range: d.Type.Range}
	fields := ps.embedded(d)
	if m := ps.modules[d.Type.Name.Parts[0]]; m != nil && len(d.Type.Name.Parts) == 2 && d.Type.Name.Parts[1] == "Params" {
		ps.embedParams(d, fields, m.checker.program)
		return
	}
	for _, f := range fields {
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

// embedParams declares the parameters of a module again. A default of the
// module reads the parameters of the module, so the new parameters set them
// too.
func (ps *paramsOf) embedParams(d *syntax.Embed, fields []types.Field, m *ir.Program) {
	inputs, bindings := make(map[string]*ir.Param), make(map[*ir.Var]*binding)
	for _, in := range m.Inputs {
		inputs[in.Var.Name] = in
	}
	ps.program.Resources = append(ps.program.Resources, m.Resources...)
	ps.program.AlsoArgs = append(append(ps.program.AlsoArgs, m.Args), m.AlsoArgs...)
	for _, f := range fields {
		from := inputs[f.Name]
		if from == nil {
			continue // it is part of a cycle
		}
		in := &ir.Param{
			Var: &ir.Var{Type: f.Type}, Doc: from.Doc, Also: append([]*ir.Var{from.Var}, from.Also...),
		}
		var def func(types.Type) ir.Expr
		if from.Default != nil {
			def = func(types.Type) ir.Expr {
				for _, v := range variables(from.Default) {
					if b := bindings[v]; b != nil {
						ps.resolve(b)
					}
				}
				return from.Default
			}
		}
		if b := ps.add(&syntax.Ident{Range: d.Type.Range, Name: f.Name}, in, def); b != nil {
			for _, v := range in.Also { // also those of the modules that this one embeds
				bindings[v] = b
			}
		}
	}
}

// variables returns the variables that an expression reads.
func variables(x ir.Expr) []*ir.Var {
	var out []*ir.Var
	if r, ok := x.(*ir.Ref); ok {
		out = append(out, r.Var)
	}
	for _, part := range ir.Children(x) {
		out = append(out, variables(part)...)
	}
	return out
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
				b.v.Type, b.v.Maybe, b.v.Level = x.Base().Type, x.Base().Maybe, ir.LevelOf(x)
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

func (*block) publish(*checker) {}

func (bl *block) check(c *checker) ir.Step {
	for _, b := range bl.entries {
		b.later = false
	}
	for _, b := range bl.entries {
		c.resolve(b)
	}
	return bl.let
}

// output checks the output of a step or of a scenario.
func (c *checker) output(o *syntax.Output) ir.Expr {
	x := c.outputValue(o)
	if c.finish(x) && o.Value != nil {
		c.present(x)
	}
	return x
}

// outputValue checks an output whose integer literals can still become
// floats.
func (c *checker) outputValue(o *syntax.Output) ir.Expr {
	if o.Value == nil {
		return c.record(&syntax.Record{Range: o.Range, Fields: o.Fields}, nil)
	}
	if o.Type == nil {
		x := c.value(o.Value, nil)
		if !c.data(x) {
			return c.invalid(o.Value)
		}
		return x
	}
	want := c.typeOf(o.Type)
	x := c.value(o.Value, &want)
	if !c.fit(x, want) {
		return c.invalid(o.Value)
	}
	return x
}
