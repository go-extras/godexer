package check

import (
	"maps"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// generic holds the built-in types with one type argument.
var generic = []string{"list", "map", "partial", "secret", "session"}

// typeDecl is a declared record type. Its fields can contain the formal type
// parameters.
type typeDecl struct {
	node *syntax.TypeDecl
	typ  types.Type
	done bool
}

func (c *checker) declareTypes(f *syntax.File) {
	var order []*typeDecl
	for _, d := range f.Decls {
		d, ok := d.(*syntax.TypeDecl)
		if !ok {
			continue
		}
		name := d.Name.Name
		_, isBuiltin := types.Builtin[name]
		if _, dup := c.types[name]; dup || isBuiltin || slices.Contains(generic, name) {
			c.reportf(diag.DuplicateDeclaration, d.Name.Range, "the type %q exists already", name)
			continue
		}
		c.types[name] = &typeDecl{node: d}
		order = append(order, c.types[name])
	}
	for _, d := range order {
		c.resolveDecl(d)
	}
}

// resolveDecl computes the fields of a declared type.
func (c *checker) resolveDecl(d *typeDecl) types.Type {
	name := d.node.Name
	if d.done {
		return d.typ
	}
	if i := slices.Index(c.typeStack, d); i >= 0 {
		first := d
		for _, other := range c.typeStack[i:] {
			other.done = true
			if other.node.Start.Offset < first.node.Start.Offset {
				first = other
			}
		}
		c.reportf(diag.DependencyCycle, first.node.Name.Range, "the type %q contains itself", first.node.Name.Name)
		return types.Type{}
	}
	c.typeStack = append(c.typeStack, d)
	formals := make(map[string]types.Type)
	for _, f := range d.node.Formals {
		_, dup := formals[f.Name]
		_, declared := c.types[f.Name]
		_, isBuiltin := types.Builtin[f.Name]
		switch {
		case dup:
			c.reportf(diag.DuplicateDeclaration, f.Range, "%q is declared twice", f.Name)
		case declared, isBuiltin, slices.Contains(generic, f.Name):
			c.reportf(diag.Shadowing, f.Range, "%q hides a type", f.Name)
		}
		formals[f.Name] = types.Type{Kind: types.Var, Name: f.Name}
	}
	t := types.Type{Kind: types.Record, Name: name.Name}
	t.Fields = c.members(d.node.Members, formals)
	c.typeStack = c.typeStack[:len(c.typeStack)-1]
	if !d.done { // not part of a cycle
		d.typ, d.done = t, true
	}
	return d.typ
}

func (c *checker) members(members []syntax.Node, formals map[string]types.Type) []types.Field {
	var out []types.Field
	add := func(f types.Field, at syntax.Range) {
		if slices.ContainsFunc(out, func(g types.Field) bool { return g.Name == f.Name }) {
			c.reportf(diag.DuplicateDeclaration, at, "the field %q is declared twice", f.Name)
			return
		}
		out = append(out, f)
	}
	for _, m := range members {
		switch m := m.(type) {
		case *syntax.Embed:
			t := c.resolveType(m.Type, formals)
			if t.Kind != types.Record && t.Kind != types.Invalid || t.Nullable {
				c.reportf(diag.TypeMismatch, m.Type.Range, "only a record type can be embedded")
				continue
			}
			for _, f := range t.Fields {
				add(f, m.Type.Range)
			}
		case *syntax.Member:
			f := types.Field{Name: m.Name.Name, Optional: m.Optional, Type: c.resolveType(m.Type, formals)}
			if m.Default != nil {
				f.Default = &types.Constant{Span: c.span(m.Default.Position())}
				c.defaults = append(c.defaults, func() { f.Default.Value = c.constantOf(m.Default, f.Type) })
			}
			add(f, m.Name.Range)
		}
	}
	return out
}

func (c *checker) embedded(d *syntax.Embed) []types.Field {
	t := c.typeOf(d.Type)
	if t.Kind != types.Record && t.Kind != types.Invalid || t.Nullable {
		c.reportf(diag.TypeMismatch, d.Type.Range, "only a record type can be embedded")
		return nil
	}
	return t.Fields
}

func (c *checker) typeOf(t *syntax.Type) types.Type { return c.resolveType(t, nil) }

// resolveType returns the type that a type expression denotes.
func (c *checker) resolveType(t *syntax.Type, formals map[string]types.Type) types.Type {
	if name := t.Name.String(); name == "session" || name == "secret" {
		c.reportf(diag.ResourceEscape, t.Range, "a %s cannot be used as data", name)
		return types.Type{}
	}
	args := make([]types.Type, len(t.Args))
	for i, a := range t.Args {
		args[i] = c.resolveType(a, formals)
	}
	out := c.namedType(t, args, formals)
	if t.Nullable {
		out = out.OrNull()
	}
	return out
}

func (c *checker) namedType(t *syntax.Type, args []types.Type, formals map[string]types.Type) types.Type {
	name := t.Name.String()
	arity := func(want int) bool {
		if len(args) == want {
			return true
		}
		at := t.Name.Range
		if want < len(args) {
			at = t.Args[want].Range
		}
		c.reportf(diag.InvalidTypeArguments, at, "%s takes %d type arguments, got %d", name, want, len(args))
		return false
	}
	simple, ok := formals[name]
	if k, isBuiltin := types.Builtin[name]; isBuiltin && !ok {
		simple, ok = types.Of(k), true
	}
	if ok {
		if !arity(0) {
			return types.Type{}
		}
		return simple
	}
	if slices.Contains(generic, name) {
		if !arity(1) {
			return types.Type{}
		}
		switch name {
		case "list":
			return types.ListOf(args[0])
		case "map":
			return types.MapOf(args[0])
		}
		if !args[0].Is(types.Record, types.Invalid) {
			c.reportf(diag.InvalidTypeArguments, t.Args[0].Range, "partial takes a record type")
			return types.Type{}
		}
		return types.Partial(args[0])
	}
	d, ok := c.types[name]
	if !ok {
		known := slices.Concat(slices.Collect(maps.Keys(types.Builtin)), slices.Collect(maps.Keys(c.types)), generic)
		slices.Sort(known)
		c.reportf(diag.UnknownType, t.Name.Range, "unknown type %q%s", name, suggest(name, known))
		return types.Type{}
	}
	if !arity(len(d.node.Formals)) {
		return types.Type{}
	}
	typ := c.resolveDecl(d)
	if len(args) == 0 {
		return typ
	}
	bound, names := make(map[string]types.Type), make([]string, len(args))
	for i, f := range d.node.Formals {
		bound[f.Name] = args[i]
		names[i] = args[i].String()
	}
	typ = types.Subst(typ, bound)
	typ.Name += "[" + strings.Join(names, ", ") + "]"
	return typ
}
