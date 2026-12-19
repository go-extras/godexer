package ir

import "slices"

// Level says whether a value can be shown (secrets.md, section 2).
type Level uint8

// The levels, from the lowest to the highest.
const (
	Public    Level = iota
	Marked          // sensitive, and allowed in an exposing sink
	Sensitive       // must not be shown
)

// LevelOf returns the level of an expression. It depends on the source only.
func LevelOf(x Expr) Level {
	level := Public
	switch x := x.(type) {
	case *Ref:
		if len(x.Var.Sensitive) > 0 {
			return Sensitive
		}
		return x.Var.Level
	case *Select:
		if v, index := resultOf(x.X); v != nil {
			return max(index, v.fieldLevel(x.Name))
		}
	}
	for _, part := range Children(x) {
		level = max(level, LevelOf(part))
	}
	if call, ok := x.(*Call); ok && call.Func == "expose" {
		return min(level, Marked)
	}
	return level
}

// fieldLevel returns the level of a field of a result.
func (v *Var) fieldLevel(name string) Level {
	if name == "iterations" || slices.Contains(v.Sensitive, name) {
		return Sensitive
	}
	return Public
}

// resultOf returns the variable of a result with sensitive fields if x is
// this result or one of its iterations, and the level of the index.
func resultOf(x Expr) (v *Var, index Level) {
	switch x := x.(type) {
	case *Ref:
		if len(x.Var.Sensitive) > 0 {
			return x.Var, Public
		}
	case *Index:
		if list, ok := x.X.(*Select); ok && list.Name == "iterations" {
			v, index = resultOf(list.X)
			return v, max(index, LevelOf(x.I))
		}
	}
	return nil, Public
}

// Mask says which parts of a value are not shown in events (secrets.md,
// section 7). A nil Mask shows everything, and one without parts nothing.
type Mask struct {
	Elems  []*Mask
	Fields map[string]*Mask
}

// MaskOf returns the mask for the value of an expression. A list or a block
// that is written in place is judged part by part.
func MaskOf(x Expr) *Mask {
	if LevelOf(x) == Public {
		return nil
	}
	out := &Mask{}
	switch x := x.(type) {
	case *List:
		for _, el := range x.Elems {
			out.Elems = append(out.Elems, MaskOf(el))
		}
	case *Record:
		out.Fields = make(map[string]*Mask, len(x.Fields))
		for _, f := range x.Fields {
			out.Fields[f.Name] = MaskOf(f.Value)
		}
	}
	return out
}

// Field returns the mask of a field.
func (m *Mask) Field(name string) *Mask {
	if m == nil || m.Fields == nil {
		return m
	}
	return m.Fields[name]
}
