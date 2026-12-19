package check

import (
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// publicSink is the class of a place that accepts public values only.
const publicSink = ""

// sink checks that a place accepts the level of a value. A list or a block
// that is written in place is judged part by part, and the first part that
// does not fit is reported (secrets.md, section 5).
// EntryOutput reports GDX2401 if the output of a scenario is not public. A
// command-line tool writes the output of its entry scenario where everyone
// can read it (command-line.md).
func EntryOutput(p *ir.Program) diag.List {
	c := &checker{}
	if p.Output != nil {
		c.sink(p.Output, publicSink)
	}
	return c.diags
}

func (c *checker) sink(x ir.Expr, class string) bool {
	level := ir.LevelOf(x)
	if class == contract.Accept || level == ir.Public || class == contract.Expose && level == ir.Marked {
		return true
	}
	switch x := x.(type) {
	case *ir.List:
		for _, el := range x.Elems {
			if !c.sink(el, class) {
				return false
			}
		}
		return true
	case *ir.Record: // the fields are in the order of the source
		for _, f := range x.Fields {
			if !c.sink(f.Value, class) {
				return false
			}
		}
		return true
	}
	hint := ""
	if class == contract.Expose {
		hint = "; write expose(...) if other users of the machine may see it"
	}
	c.reportAtf(diag.SensitiveValueDisclosed, x.Base().Span, "a sensitive value would become visible here%s", hint)
	return false
}

// public checks a property that everybody can see.
func (c *checker) public(x syntax.Expr, want types.Type) ir.Expr {
	v := c.property(x, want)
	c.sink(v, publicSink)
	return v
}

// sensitiveOutput returns the names of the sensitive fields of a result that
// has the common fields and one of some outputs.
func sensitiveOutput(outputs ...ir.Expr) []string {
	for _, x := range outputs {
		if x != nil && ir.LevelOf(x) != ir.Public {
			return []string{"output"}
		}
	}
	return nil
}

// fieldsOfContract returns the names of the fields that only this operation
// has.
func fieldsOfContract(cmd *contract.Command) []string {
	out := []string{"output"}
	for _, f := range cmd.Result {
		out = append(out, f.Name)
	}
	return out
}

// sensitive evaluates the property "sensitive" (gdx.md, section 24.3). It
// returns the names that it lists, or true if it covers the whole result.
func (c *checker) sensitive(x *syntax.Invoke) (names []string, all bool) {
	if x.Sensitive == nil {
		return nil, false
	}
	v := c.expr(x.Sensitive)
	if first := firstVariable(v); first != nil {
		c.reportAtf(diag.NotConstant, first.Base().Span, `"sensitive" must be constant`)
		return nil, false
	}
	want := types.ListOf(stringType)
	if v.Base().Type.Is(types.Bool) {
		want = boolType
	}
	if !c.assign(v, want) {
		return nil, false
	}
	value, _ := constant(v)
	if all, ok := value.(bool); ok {
		return nil, all
	}
	list, _ := value.([]any)
	for _, el := range list {
		name, _ := el.(string)
		names = append(names, name)
	}
	return names, false
}

// sensitiveNames checks that the names in "sensitive" are fields of the
// result.
func (c *checker) sensitiveNames(x *syntax.Invoke, results ...types.Type) {
	list, ok := x.Sensitive.(*syntax.List)
	if !ok {
		return
	}
	for _, el := range list.Elems {
		s, ok := unparen(el).(*syntax.String)
		if !ok {
			continue
		}
		name, _ := s.Plain()
		known := slices.ContainsFunc(results, func(t types.Type) bool { _, ok := t.Field(name); return ok })
		if !known {
			c.reportf(diag.UnknownField, s.Range, "the result has no field %q%s", name, suggest(name, results[0].FieldNames()))
		}
	}
}
