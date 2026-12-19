package check

import (
	"slices"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// template is a declared template. Its plan is a program: the parameters are
// the inputs, the values and sections are a step, the body is the output.
type template struct {
	node    *syntax.Template
	program *ir.Program
	typ     types.Type // of the result; invalid if the template has errors
	done    bool
	cyclic  bool
}

// declareTemplates declares the templates of a file.
func (c *checker) declareTemplates(f *syntax.File) []*template {
	var out []*template
	for _, d := range f.Decls {
		node, ok := d.(*syntax.Template)
		if !ok {
			continue
		}
		if c.templates[node.Name.Name] != nil {
			c.reportf(diag.DuplicateDeclaration, node.Name.Range, "the template %q is declared twice", node.Name.Name)
			continue
		}
		t := &template{node: node, program: &ir.Program{Name: c.self.name, Doc: node.Doc}}
		c.templates[node.Name.Name] = t
		out = append(out, t)
	}
	return out
}

// checkTemplate checks a template, and first those that it uses.
func (c *checker) checkTemplate(t *template) {
	source := c.source // it can be that of a template that uses this one
	c.source = c.self.name
	defer func() { c.source = source }()
	if i := slices.Index(c.templateStack, t); i >= 0 {
		c.templateCycle(c.templateStack[i:])
		return
	}
	if t.done {
		return
	}
	c.templateStack = append(c.templateStack, t)
	c.isolated(func() { c.templateBody(t) })
	c.templateStack = c.templateStack[:len(c.templateStack)-1]
	t.done = true
}

func (c *checker) templateCycle(ts []*template) {
	first, known := ts[0], false
	for _, t := range ts {
		if t.node.Start.Offset < first.node.Start.Offset {
			first = t
		}
		known = known || t.cyclic
		t.cyclic = true
	}
	if !known {
		c.reportf(diag.DependencyCycle, first.node.Name.Range, "the template %q uses itself", first.node.Name.Name)
	}
}

// isolated runs fn in a scope that sees nothing of the module but the
// resources.
func (c *checker) isolated(fn func()) {
	scope, outside, stack, constant := c.scope, c.outside, c.stack, c.constant
	if outside == nil {
		c.outside = scope
	}
	c.scope, c.stack, c.constant = newScope(nil), nil, false
	if c.program.Resources != nil {
		c.scope.names["resources"] = &binding{v: c.program.Resources[0].Var}
	}
	fn()
	c.scope, c.outside, c.stack, c.constant = scope, outside, stack, constant
}

func (c *checker) templateBody(t *template) {
	p := t.program
	p.Resources = c.program.Resources
	ps := &paramsOf{checker: c, program: p}
	for _, d := range t.node.Params {
		ps.declareParam(d)
	}
	p.Args, p.Params = ps.records()
	values := c.declareParts(t.node)
	for _, b := range ps.bindings {
		c.resolve(b)
	}
	for _, b := range values.entries {
		c.resolve(b)
	}
	if len(values.entries) > 0 {
		p.Steps = []ir.Step{values.let}
	}

	want := stringType
	if t.node.Returns != nil {
		want = c.typeOf(t.node.Returns)
	}
	valid := true
	switch {
	case t.node.Source != nil:
		p.Output, valid = c.external(t.node.Source, want)
	case t.node.Text != nil:
		p.Output = c.value(t.node.Text, &want)
		valid = c.assign(p.Output, want)
	case t.node.Data != nil && t.node.Returns == nil:
		p.Output = c.value(t.node.Data, nil)
		valid = c.finish(p.Output) && c.present(p.Output)
	case t.node.Data != nil:
		p.Output = c.value(t.node.Data, &want)
		valid = c.assign(p.Output, want)
	}
	if valid && p.Output != nil {
		t.typ = p.Output.Base().Type
		if t.node.Returns != nil {
			t.typ = want
		}
	}
}

// declareParts declares the values and the sections of a template. Each can
// use the others, in any order.
func (c *checker) declareParts(t *syntax.Template) *block {
	var fields []*syntax.Field
	for _, v := range t.Values {
		fields = append(fields, v.Fields...)
	}
	out := c.declareBlock(fields)
	for _, b := range out.entries {
		b.later = false
	}
	for _, s := range t.Sections {
		b := &binding{name: s.Name, v: &ir.Var{Name: s.Name.Name, Type: types.ListOf(stringType), Span: c.span(s.Name.Range)}}
		b.resolve = func() { c.section(s, b, out.let) }
		if c.declare(b) {
			out.entries = append(out.entries, b)
		}
	}
	return out
}

// section checks a section. Its value is the list of its texts.
func (c *checker) section(s *syntax.Section, b *binding, let *ir.Let) {
	list := types.ListOf(stringType)
	var x ir.Expr
	if s.Each != nil {
		x = c.value(&syntax.Collect{Range: s.Name.Range, Each: s.Each, When: s.When, Item: s.Text}, &list)
	} else {
		x = c.optionalText(s)
	}
	if !c.assign(x, list) {
		b.v.Type = types.Type{}
	}
	let.Vars, let.Values = append(let.Vars, b.v), append(let.Values, x)
	if s.Separator == nil {
		return
	}
	b.separator = &ir.Var{Name: s.Name.Name, Type: stringType, Span: c.span(s.Separator.Position())}
	let.Vars, let.Values = append(let.Vars, b.separator), append(let.Values, c.property(s.Separator, stringType))
}

// optionalText is the value of a section without "each": a list with one
// text, or none if its condition is false.
func (c *checker) optionalText(s *syntax.Section) ir.Expr {
	list := types.ListOf(stringType)
	one := &ir.List{Node: c.node(s.Name, list)}
	if s.When == nil {
		one.Elems = []ir.Expr{c.value(s.Text, &stringType)}
		return one
	}
	out := &ir.Cond{Node: c.node(s.Name, list), If: c.property(s.When, boolType)}
	c.within(learn(out.If, true), func() { one.Elems = []ir.Expr{c.value(s.Text, &stringType)} })
	out.Then, out.Else = one, &ir.List{Node: c.node(s.Name, list)}
	return out
}

// external checks the text of a template in another file.
func (c *checker) external(path *syntax.String, want types.Type) (ir.Expr, bool) {
	ref := c.self.reference(path)
	if ref == nil || ref.text == nil {
		return nil, false // reported when the files were read
	}
	source := c.source
	c.source = ref.name
	defer func() { c.source = source }()
	x := c.expr(ref.text)
	return x, c.assign(x, want)
}

// fragment checks "$[...]" in a text.
func (c *checker) fragment(p *syntax.StringPart) (ir.Expr, bool) {
	out := &ir.Fragment{Node: c.node(p.X, stringType), X: c.expr(p.X), Indent: p.Indent}
	if id, ok := p.X.(*syntax.Ident); ok {
		if b := c.scope.find(id.Name); b != nil && b.separator != nil {
			out.Separator = &ir.Ref{Node: c.node(p.X, stringType), Var: b.separator}
		}
	}
	return out, c.assign(out.X, types.ListOf(stringType))
}

// findTemplate returns the template that the first argument of "render" or
// the property of a test names, or nil after an error.
func (c *checker) findTemplate(parts []string, at syntax.Range) *template {
	owner, name := c, parts[len(parts)-1]
	if len(parts) == 2 {
		if c.foreign[parts[0]] {
			return nil
		}
		m := c.modules[parts[0]]
		if m == nil {
			c.reportf(diag.UnknownName, at, "there is no module %q", parts[0])
			return nil
		}
		owner = m.checker
	}
	t := owner.templates[name]
	if t == nil {
		known := make([]string, 0, len(owner.templates))
		for n := range owner.templates {
			known = append(known, n)
		}
		slices.Sort(known)
		c.reportf(diag.UnknownName, at, "there is no template %q%s", name, suggest(name, known))
		return nil
	}
	if owner == c {
		c.checkTemplate(t)
	}
	if t.typ.Kind == types.Invalid {
		return nil
	}
	return t
}

// render checks a call of "render" (contracts/functions.yaml).
func (c *checker) render(x *syntax.Call, lead ir.Expr) ir.Expr {
	rest := func() ir.Expr { // the arguments can have errors of their own
		for _, a := range x.Args[min(1, len(x.Args)):] {
			c.finish(c.expr(a.Value))
		}
		return c.invalid(x)
	}
	switch {
	case c.constant:
		c.reportf(diag.NotConstant, x.Func.Range, "the default of a field must be constant")
		return c.invalid(x)
	case lead != nil:
		c.reportf(diag.IncompatiblePipelineStage, x.Func.Range, "the first argument of render is the name of a template, not a value")
		return c.invalid(x)
	case len(x.Types) > 0:
		c.reportf(diag.InvalidTypeArguments, x.Types[0].Range, "render takes no type arguments")
		return rest()
	case len(x.Args) == 0 || x.Args[0].Name != nil:
		c.reportf(diag.MissingArgument, x.Func.Range, "render needs the name of a template as its first argument")
		return rest()
	}
	parts := nameParts(x.Args[0].Value)
	at := x.Args[0].Value.Position()
	if parts == nil {
		c.reportf(diag.UnknownName, at, "the first argument of render is the name of a template")
		return rest()
	}
	t := c.findTemplate(parts, at)
	if t == nil {
		return rest()
	}
	fields := make([]*syntax.Field, 0, len(x.Args))
	for i, a := range x.Args[1:] {
		f := &syntax.Field{Range: a.Range, Value: a.Value}
		switch {
		case a.Name != nil:
			f.Key = a.Name.Name
		case i < len(t.node.Params):
			f.Key = t.node.Params[i].Name.Name
		default:
			c.reportf(diag.TooManyArguments, a.Range, "the template takes %d arguments", len(t.node.Params))
			return rest()
		}
		fields = append(fields, f)
	}
	return c.rendered(x, t, fields, x.Func.Range)
}

// rendered is the result of a template for named arguments.
func (c *checker) rendered(x syntax.Node, t *template, fields []*syntax.Field, at syntax.Range) ir.Expr {
	c.duplicates(fields)
	out := &ir.Render{Node: c.node(x, t.typ), Template: t.program, Frame: c.span(at)}
	out.At = at.Start
	out.Args = c.build(&construction{Node: x, typ: t.program.Args.Type, fields: fields, at: at, unknown: diag.UnknownArgument})
	if isInvalid(out.Args) {
		out.Type = types.Type{}
	}
	return out
}

// nameParts returns the parts of a name or of a name with an alias, or nil.
func nameParts(x syntax.Expr) []string {
	switch x := x.(type) {
	case *syntax.Ident:
		return []string{x.Name}
	case *syntax.Select:
		if id, ok := x.X.(*syntax.Ident); ok {
			return []string{id.Name, x.Name.Name}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Tests and resources

// checkTests checks the tests of the templates (gdx.md, section 22.8).
func (c *checker) checkTests(f *syntax.File) {
	for _, d := range f.Decls {
		node, ok := d.(*syntax.Test)
		if !ok {
			continue
		}
		t := c.findTemplate(node.Template.Parts, node.Template.Range)
		if t == nil {
			continue
		}
		c.isolated(func() { c.test(node, t) })
	}
}

func (c *checker) test(node *syntax.Test, t *template) {
	input, ok := node.Input.(*syntax.Record)
	if !ok {
		c.reportf(diag.TypeMismatch, node.Input.Position(), "the input of a test is a block with the parameters of the template")
		return
	}
	name, _ := node.Name.Plain()
	out := &ir.Test{Name: name, Span: c.span(node.Name.Range)}
	out.Got = c.rendered(node, t, input.Fields, node.Template.Range)
	out.Want = c.value(node.Expect, &t.typ)
	valid := c.finish(out.Got)
	if c.assign(out.Want, t.typ) && valid {
		c.program.Tests = append(c.program.Tests, out)
	}
}

// declareResources makes the static files available under "resources".
func (c *checker) declareResources(f *syntax.File) {
	t := types.Type{Kind: types.Record, Name: "resources"}
	values := make(map[string]any)
	for _, d := range f.Decls {
		node, ok := d.(*syntax.Resources)
		if !ok {
			continue
		}
		for _, a := range node.Assets {
			name := a.Name.Name
			if _, known := t.Field(name); known {
				c.reportf(diag.DuplicateDeclaration, a.Name.Range, "the resource %q is declared twice", name)
				continue
			}
			field := types.Field{Name: name, Type: stringType}
			if a.Bytes {
				field.Type = types.Of(types.Bytes)
			}
			ref := c.self.reference(a.Path)
			switch {
			case ref == nil || !ref.found:
				field.Type = types.Type{}
			case a.Bytes:
				values[name] = []byte(ref.content)
			case !utf8.ValidString(ref.content):
				c.reportf(diag.InvalidText, a.Path.Range, "the file %s is not valid UTF-8 text", ref.name)
				field.Type = types.Type{}
			default:
				values[name] = ref.content
			}
			t.Fields = append(t.Fields, field)
		}
	}
	v := &ir.Var{Name: "resources", Type: t}
	c.program.Resources = []*ir.Resources{{Var: v, Values: values}}
	c.scope.names["resources"] = &binding{v: v}
}
