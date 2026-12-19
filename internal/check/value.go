package check

import (
	"cmp"
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// value checks the right side of a field. want is the expected type, or nil.
// It decides how a block of fields is read. The caller checks that the value
// fits.
func (c *checker) value(x syntax.Value, want *types.Type) ir.Expr {
	switch x := x.(type) {
	case syntax.Expr:
		return c.expr(x)
	case *syntax.Record:
		return c.record(x, want)
	case *syntax.BlockList:
		return c.blockList(x, want)
	case *syntax.Collect:
		return c.collect(x, want)
	case *syntax.Match:
		return c.match(x, want)
	case *syntax.Construct:
		return c.construct(x)
	}
	return c.invalid(x)
}

// elemOf returns the expected type of the elements of a collection.
func elemOf(want *types.Type, k types.Kind) *types.Type {
	switch {
	case want == nil:
		return nil
	case want.Kind == types.Any:
		return want
	case want.Kind == k:
		return want.Elem
	}
	return nil
}

func (c *checker) blockList(x *syntax.BlockList, want *types.Type) ir.Expr {
	out := &ir.List{Node: c.node(x, types.Type{})}
	for _, el := range x.Elems {
		out.Elems = append(out.Elems, c.value(el, elemOf(want, types.List)))
	}
	return c.listOf(out)
}

// keyRange is the range of the key of a field.
func keyRange(f *syntax.Field) syntax.Range {
	return syntax.Range{Start: f.Start, End: f.Start}
}

// duplicates reports fields that are given twice.
func (c *checker) duplicates(fields []*syntax.Field) {
	seen := make(map[string]bool)
	for _, f := range fields {
		if seen[f.Key] {
			c.reportf(diag.DuplicateBinding, keyRange(f), "the field %q is given twice", f.Key)
		}
		seen[f.Key] = true
	}
}

// record checks a block of fields. With an expected record type it is a
// construction of that type, with an expected map type a map, and otherwise
// an anonymous record.
func (c *checker) record(x *syntax.Record, want *types.Type) ir.Expr {
	c.duplicates(x.Fields)
	if want != nil && want.Kind == types.Record {
		return c.build(&construction{Node: x, typ: want.NotNull(), fields: x.Fields, at: x.Range})
	}
	out := &ir.Record{Node: c.node(x, types.Type{})}
	t := types.Type{Kind: types.Record}
	var elem *types.Type
	if want != nil && want.Kind == types.Map {
		elem = want.Elem
		t = types.MapOf(*elem)
	}
	ok := true
	for _, f := range x.Fields {
		v := c.value(f.Value, elem)
		n := v.Base()
		if elem != nil {
			ok = c.fit(v, *elem) && ok
		} else {
			t.Fields = append(t.Fields, types.Field{Name: f.Key, Type: types.Settle(n.Type), Optional: n.Maybe})
		}
		ok = ok && !isInvalid(v)
		out.Fields = append(out.Fields, &ir.Field{Name: f.Key, Value: v})
	}
	if ok {
		out.Type = t
	}
	return out
}

func (c *checker) construct(x *syntax.Construct) ir.Expr {
	t := c.typeOf(x.Type)
	switch {
	case t.Kind == types.Invalid: // the values can have errors of their own
		c.record(&syntax.Record{Range: x.Range, Fields: x.Fields}, nil)
	case t.Kind == types.Record:
		c.duplicates(x.Fields)
		return c.build(&construction{Node: x, typ: t.NotNull(), forward: x.Forward, fields: x.Fields, at: x.Type.Range})
	case t.Kind == types.Map && x.Forward == nil:
		return c.record(&syntax.Record{Range: x.Range, Fields: x.Fields}, &t)
	default:
		c.reportf(diag.TypeMismatch, x.Type.Range, "a block of fields cannot be a value of the type %s", t)
	}
	return c.invalid(x)
}

// construction is a value of a record type, or the arguments of an
// operation.
type construction struct {
	syntax.Node
	typ     types.Type
	forward *syntax.Forward
	fields  []*syntax.Field
	at      syntax.Range // the place of the error for a missing field
	unknown string       // the code for an unknown field, if it is special
}

func (c *checker) build(x *construction) *ir.Record {
	t, at := x.typ, x.at
	out := &ir.Record{Node: c.node(x.Node, t)}
	given := make(map[string]ir.Expr)
	ok := true
	order := make(map[string]int)
	for i, f := range x.fields {
		field, declared := t.Field(f.Key)
		if !declared {
			c.reportf(cmp.Or(x.unknown, diag.UnknownField), keyRange(f), "%s has no field %q%s", t, f.Key, suggest(f.Key, t.FieldNames()))
			c.value(f.Value, nil)
			ok = false
			continue
		}
		v := c.value(f.Value, &field.Type)
		if given[f.Key] != nil { // reported as a duplicate
			c.finish(v)
			continue
		}
		given[f.Key], order[f.Key] = v, i
	}
	known := true // which fields the record gets
	if x.forward != nil {
		forwarded, valid := c.forward(x.forward, t)
		ok = ok && valid
		known = forwarded != nil
		for name, v := range forwarded {
			if given[name] == nil {
				given[name] = v
			}
		}
	}
	for _, field := range t.Fields {
		v := given[field.Name]
		switch {
		case v == nil && field.Default != nil:
			v = c.literal(at, field.Default.Value, field.Type)
		case v == nil:
			if !field.Optional && known {
				c.reportf(diag.MissingArgument, at, "the field %q is required", field.Name)
				ok = false
			}
			continue
		}
		v, valid := c.fieldValue(v, field, at)
		if !valid {
			v, ok = c.invalid(x.Node), false
		}
		out.Fields = append(out.Fields, &ir.Field{Name: field.Name, Value: v})
	}
	if !ok {
		out.Type = types.Type{}
	}
	// The values are computed in the order of the source.
	place := func(f *ir.Field) int {
		if i, explicit := order[f.Name]; explicit {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(out.Fields, func(a, b *ir.Field) int { return place(a) - place(b) })
	return out
}

// fieldValue checks the value of a field. A missing value takes the default
// of the field, or leaves out an optional field.
func (c *checker) fieldValue(v ir.Expr, f types.Field, at syntax.Range) (ir.Expr, bool) {
	if !c.fitPlace(v, place{typ: f.Type, missing: f.Default != nil || f.Optional}) {
		return v, false
	}
	if v.Base().Maybe && f.Default != nil {
		n := *v.Base()
		n.Maybe = false
		v = &ir.Default{Node: n, X: v, Y: c.literal(at, f.Default.Value, f.Type)}
	}
	return v, true
}

// forward returns the fields that "forward" passes to a record, or nil if
// the source has no known fields.
func (c *checker) forward(fw *syntax.Forward, t types.Type) (map[string]ir.Expr, bool) {
	var src syntax.Expr
	for i, part := range fw.Source.Parts {
		id := &syntax.Ident{Range: fw.Source.Range, Name: part}
		if i == 0 {
			src = id
			continue
		}
		src = &syntax.Select{Range: fw.Source.Range, At: fw.Source.Start, X: src, Name: id}
	}
	x := c.expr(src)
	if isInvalid(x) {
		return nil, false
	}
	from := x.Base().Type
	if from.Kind != types.Record {
		c.reportf(diag.InvalidForward, fw.Source.Range, "only a record with known fields can be forwarded, got %s", from)
		return nil, false
	}
	ok := c.filled(x)
	listed := make(map[string]bool)
	for _, id := range slices.Concat(fw.Only, fw.Except) {
		listed[id.Name] = true
		if _, known := from.Field(id.Name); !known {
			c.reportf(diag.InvalidForward, id.Range, "%s has no field %q%s", from, id.Name, suggest(id.Name, from.FieldNames()))
			ok = false
		} else if _, known := t.Field(id.Name); !known && fw.Only != nil {
			c.reportf(diag.UnknownArgument, id.Range, "%s has no field %q%s", t, id.Name, suggest(id.Name, t.FieldNames()))
			ok = false
		}
	}
	out := make(map[string]ir.Expr)
	for _, f := range from.Fields {
		if _, known := t.Field(f.Name); !known || fw.Only != nil && !listed[f.Name] || fw.Except != nil && listed[f.Name] {
			continue
		}
		field := &ir.Select{Node: *x.Base(), X: x, Name: f.Name}
		field.Type, field.Maybe = f.Type, f.Optional
		out[f.Name] = field
	}
	return out, ok
}

func (c *checker) collect(x *syntax.Collect, want *types.Type) ir.Expr {
	out := &ir.Collect{Node: c.node(x, types.Type{})}
	out.In = c.expr(x.Each.In)
	ok := c.kinds(out.In, "a list or a map", types.List, types.Map)
	outer := c.scope
	c.scope = newScope(outer)
	defer func() { c.scope = outer }()
	variable := func(id *syntax.Ident, t types.Type) *ir.Var {
		if id == nil {
			return nil
		}
		v := &ir.Var{Name: id.Name, Type: t, Span: c.span(id.Range)}
		c.declare(&binding{name: id, v: v})
		return v
	}
	index, value := types.Type{}, types.Type{}
	if ok {
		in := out.In.Base().Type
		index, value = intType, *in.Elem
		if in.Kind == types.Map {
			index = stringType
		}
		if value.Has(types.Never) { // an empty list; reported by finish
			value = types.Type{}
		}
	}
	out.Index = variable(x.Each.Key, index)
	out.Value = variable(x.Each.Value, value)
	var known facts
	if x.When != nil {
		out.When = c.expr(x.When)
		ok = c.fit(out.When, boolType) && ok
		known = learn(out.When, true)
	}
	kind := types.List
	c.within(known, func() {
		if x.Key != nil {
			kind = types.Map
			out.Key = c.expr(x.Key)
			ok = c.fit(out.Key, stringType) && ok
		}
		out.Item = c.value(x.Item, elemOf(want, kind))
	})
	if t := c.elements(out, []ir.Expr{out.Item}); ok && t.Kind != types.Invalid {
		out.Type = types.Type{Kind: kind, Elem: &t}
	}
	return out
}

// kinds checks that the type of a value is one of some kinds, and that the
// value is present and not null.
func (c *checker) kinds(x ir.Expr, what string, kinds ...types.Kind) bool {
	if !c.known(x) {
		return false
	}
	t := types.Settle(x.Base().Type)
	if t.Kind != types.Null && !slices.Contains(kinds, t.Kind) {
		c.reportAtf(diag.TypeMismatch, x.Base().Span, "expected %s, got %s", what, t)
		return false
	}
	x.Base().Type = t
	return c.filled(x)
}

func (c *checker) match(x *syntax.Match, want *types.Type) ir.Expr {
	out := &ir.Match{Node: c.node(x, types.Type{}), X: c.expr(x.X)}
	out.At = x.X.Position().Start
	ok := c.kinds(out.X, "string, int or bool", types.String, types.Int, types.Bool)
	if !ok {
		out.X = c.invalid(x.X)
	}
	var valid bool
	out.Cases, valid = c.patternsOf(x.Cases, out.X)
	values := make([]ir.Expr, 0, len(x.Cases))
	for i, cs := range x.Cases {
		v := c.value(cs.Value, want)
		values = append(values, v)
		out.Cases[i].Value = v
		out.Maybe = out.Maybe || v.Base().Maybe
	}
	if t := c.agree(out, values); ok && valid {
		out.Type = t
	}
	return out
}

// patternsOf checks the patterns of a match.
func (c *checker) patternsOf(cases []*syntax.Case, subject ir.Expr) ([]*ir.Case, bool) {
	out := make([]*ir.Case, len(cases))
	seen := make(map[any]bool)
	t := subject.Base().Type
	ok := true
	for i, cs := range cases {
		out[i] = &ir.Case{}
		for _, p := range cs.Patterns {
			x := c.expr(p)
			if isInvalid(x) || t.Kind == types.Invalid || !c.fit(x, t) {
				ok = false
				continue
			}
			lit, _ := x.(*ir.Lit)
			if seen[lit.Value] {
				c.reportAtf(diag.DuplicateCase, lit.Span, "this pattern occurs twice")
				ok = false
			}
			seen[lit.Value] = true
			out[i].Patterns = append(out[i].Patterns, lit.Value)
		}
	}
	return out, ok
}

// constantOf returns the value of a constant expression of a type.
func (c *checker) constantOf(x syntax.Expr, t types.Type) any {
	c.constant = true
	defer func() { c.constant = false }()
	v := c.expr(x)
	if !c.assign(v, t) {
		return nil
	}
	out, _ := eval.Eval(v, nil)
	return out
}
