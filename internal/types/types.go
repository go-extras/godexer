// Package types holds the types of GDX. Null is part of a type; absence is
// not: it is a property of a record field or of an expression.
package types

import (
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
)

// Kind is the kind of a type.
type Kind uint8

// The kinds. Never, Literal and Mixed are open: they occur only while an expression
// is checked. Never is the element type of an empty list and converts to
// every type. Literal is the type of an integer literal, which becomes an int
// or a float.
const (
	Invalid Kind = iota
	Never
	Literal
	Mixed
	Any
	Null
	Bool
	Int
	Float
	String
	Bytes
	Duration
	Datetime
	Scalar // a scalar type of an extension, whose values are text
	List
	Map
	Record
	Var    // a type parameter
	Stream // a reference to bytes outside the scenario (network.md, section 10)
)

var names = map[Kind]string{
	Invalid: "invalid", Never: "unknown", Literal: "int", Mixed: "unknown", Any: "any", Null: "null", Bool: "bool", Int: "int",
	Float: "float", String: "string", Bytes: "bytes", Duration: "duration", Datetime: "datetime",
	Scalar: "scalar", List: "list", Map: "map", Record: "record", Var: "type parameter", Stream: "stream",
}

// Builtin holds the named types without type arguments.
var Builtin = map[string]Kind{
	"string": String, "bytes": Bytes, "int": Int, "float": Float, "bool": Bool,
	"duration": Duration, "datetime": Datetime, "any": Any,
}

func (k Kind) String() string { return names[k] }

// Type is a type. A value of this type is not changed after construction.
type Type struct {
	Kind     Kind
	Nullable bool
	Elem     *Type   // List, Map
	Fields   []Field // Record
	Name     string  // declared name of a record or a scalar type, or name of a type parameter
}

// Field is a field of a record.
type Field struct {
	Name     string
	Type     Type
	Optional bool
	Default  *Constant // nil if the field has no default
}

// Constant is the value of a constant expression.
type Constant struct {
	Value any
	Span  diag.Span // of its expression
}

// Of returns a type without parameters.
func Of(k Kind) Type { return Type{Kind: k} }

// ListOf returns list[elem].
func ListOf(elem Type) Type { return Type{Kind: List, Elem: &elem} }

// MapOf returns map[elem].
func MapOf(elem Type) Type { return Type{Kind: Map, Elem: &elem} }

// OrNull returns t?. The types any and null include null already.
func (t Type) OrNull() Type {
	switch t.Kind {
	case Any, Null, Invalid:
	default:
		t.Nullable = true
	}
	return t
}

// NotNull returns t without null.
func (t Type) NotNull() Type { t.Nullable = false; return t }

// Field returns a field of a record.
func (t Type) Field(name string) (Field, bool) {
	for _, f := range t.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// FieldNames returns the names of the fields of a record.
func (t Type) FieldNames() []string {
	out := make([]string, len(t.Fields))
	for i, f := range t.Fields {
		out[i] = f.Name
	}
	return out
}

// Has reports whether one of the kinds occurs anywhere in the type.
func (t Type) Has(kinds ...Kind) bool {
	if slices.Contains(kinds, t.Kind) {
		return true
	}
	if t.Elem != nil && t.Elem.Has(kinds...) {
		return true
	}
	for _, f := range t.Fields {
		if f.Type.Has(kinds...) {
			return true
		}
	}
	return false
}

// Is reports whether the type is one of the kinds, and not nullable.
func (t Type) Is(kinds ...Kind) bool {
	return !t.Nullable && slices.Contains(kinds, t.Kind)
}

// Satisfies reports whether the type satisfies a constraint (gdx.md, section
// 4.8).
func (t Type) Satisfies(constraint string) bool {
	if t.Kind == Invalid || t.Kind == Never {
		return true
	}
	if t.Has(Stream) { // a resource type satisfies no constraint
		return false
	}
	switch constraint {
	case "scalar":
		return t.Is(String, Literal, Int, Float, Bool, Duration, Datetime, Scalar)
	case "numeric":
		return t.Is(Literal, Int, Float)
	case "ordered":
		return t.Is(Literal, Int, Float, String, Duration, Datetime)
	case "record":
		return t.Is(Record)
	}
	return true // any, comparable, serializable: every data type
}

func (t Type) String() string {
	s := t.Kind.String()
	switch {
	case t.Name != "":
		s = t.Name
	case t.Elem != nil:
		s += "[" + t.Elem.String() + "]"
	case t.Kind == Record:
		parts := make([]string, len(t.Fields))
		for i, f := range t.Fields {
			mark := ""
			if f.Optional {
				mark = "?"
			}
			parts[i] = f.Name + mark + ": " + f.Type.String()
		}
		s += "(" + strings.Join(parts, ", ") + ")"
	}
	if t.Nullable {
		s += "?"
	}
	return s
}

// Assignable reports whether every value of type from is a value of type to.
// It looks at structure, not at names.
func Assignable(from, to Type) bool {
	switch {
	case to.Kind == Invalid || from.Kind == Invalid: // already reported
		return true
	case from.Kind == Never:
		return true
	case from.Kind == Stream && to.Kind != Stream: // a resource type, and not data
		return false
	case to.Kind == Any:
		return true
	case from.Kind == Null:
		return to.Nullable || to.Kind == Null
	case from.Nullable && !to.Nullable:
		return false
	case to.Kind == Stream: // network.md, section 10.3
		return from.Kind == Stream || from.Kind == String || from.Kind == Bytes
	case from.Kind == Literal:
		return to.Kind == Int || to.Kind == Float || to.Kind == Literal
	case from.Kind != to.Kind:
		return false
	}
	switch from.Kind {
	case List, Map:
		return Assignable(*from.Elem, *to.Elem)
	case Var, Scalar:
		return from.Name == to.Name
	case Record:
		return recordAssignable(from, to)
	}
	return true
}

func recordAssignable(from, to Type) bool {
	for _, f := range from.Fields {
		if _, ok := to.Field(f.Name); !ok {
			return false
		}
	}
	for _, f := range to.Fields {
		src, ok := from.Field(f.Name)
		if !ok {
			if !f.Optional {
				return false
			}
			continue
		}
		if src.Optional && !f.Optional || !Assignable(src.Type, f.Type) {
			return false
		}
	}
	return true
}

// Common returns the common type of two types (gdx.md, section 4.11). An
// integer literal next to a float is a float.
func Common(a, b Type) (Type, bool) {
	switch {
	case a.Has(Mixed) || b.Has(Mixed):
		return Of(Mixed), true
	case a.Kind == Never || a.Kind == Literal && Assignable(a, b):
		return b, true
	case Assignable(b, a):
		return a, true
	case Assignable(a, b):
		return b, true
	case a.Kind == Null:
		return b.OrNull(), true
	case b.Kind == Null:
		return a.OrNull(), true
	case a.Nullable || b.Nullable:
		t, ok := Common(a.NotNull(), b.NotNull())
		return t.OrNull(), ok
	case a.Kind != b.Kind:
		return Type{}, false
	case a.Elem != nil:
		elem, ok := Common(*a.Elem, *b.Elem)
		return Type{Kind: a.Kind, Elem: &elem}, ok
	case a.Kind == Record && len(a.Fields) == len(b.Fields):
		out := Type{Kind: Record, Fields: make([]Field, len(a.Fields))}
		for i, f := range a.Fields {
			g, ok := b.Field(f.Name)
			if !ok {
				return Type{}, false
			}
			t, ok := Common(f.Type, g.Type)
			if !ok {
				return Type{}, false
			}
			out.Fields[i] = Field{Name: f.Name, Type: t, Optional: f.Optional || g.Optional}
		}
		return out, true
	}
	return Type{}, false
}

// Identical reports whether two types are the same, apart from the names and
// defaults of records.
func Identical(a, b Type) bool {
	if a.Kind != b.Kind || a.Nullable != b.Nullable || (a.Kind == Var || a.Kind == Scalar) && a.Name != b.Name {
		return false
	}
	if a.Elem != nil {
		return Identical(*a.Elem, *b.Elem)
	}
	if len(a.Fields) != len(b.Fields) {
		return false
	}
	for _, f := range a.Fields {
		g, ok := b.Field(f.Name)
		if !ok || f.Optional != g.Optional || !Identical(f.Type, g.Type) {
			return false
		}
	}
	return true
}

// Settle replaces the types of integer literals by int.
func Settle(t Type) Type {
	if !t.Has(Literal) {
		return t
	}
	if t.Kind == Literal {
		t.Kind = Int
		return t
	}
	if t.Elem != nil {
		elem := Settle(*t.Elem)
		t.Elem = &elem
	}
	t.Fields = mapFields(t.Fields, Settle)
	return t
}

func mapFields(fields []Field, f func(Type) Type) []Field {
	if fields == nil {
		return nil
	}
	out := make([]Field, len(fields))
	for i, field := range fields {
		field.Type = f(field.Type)
		out[i] = field
	}
	return out
}

// Partial returns a record with every field optional.
func Partial(t Type) Type {
	out := Type{Kind: Record, Name: "partial[" + t.String() + "]", Fields: make([]Field, len(t.Fields))}
	for i, f := range t.Fields {
		out.Fields[i] = Field{Name: f.Name, Type: f.Type, Optional: true}
	}
	return out
}

// Subst replaces type parameters.
func Subst(t Type, args map[string]Type) Type {
	if t.Kind == Var {
		arg, ok := args[t.Name]
		if !ok {
			return t
		}
		if t.Nullable {
			arg = arg.OrNull()
		}
		return arg
	}
	if t.Elem != nil {
		elem := Subst(*t.Elem, args)
		t.Elem = &elem
	}
	t.Fields = mapFields(t.Fields, func(f Type) Type { return Subst(f, args) })
	return t
}

// Fits reports whether an argument can have the type that a contract
// requires, for some choice of the type parameters. It ignores null.
func Fits(arg, param Type) bool {
	switch {
	case param.Kind == Var, param.Kind == Any, arg.Is(Never, Mixed, Null), arg.Kind == Null:
		return true
	case arg.Kind == Literal:
		return param.Kind == Int || param.Kind == Float
	case arg.Kind != param.Kind, arg.Kind == Scalar && arg.Name != param.Name:
		return false
	case arg.Elem != nil:
		return Fits(*arg.Elem, *param.Elem)
	}
	return true
}

// Infer compares a type that can contain type parameters with the type of an
// argument, and records the types of the parameters in args. A parameter
// that occurs several times gets the common type.
func Infer(param, arg Type, args map[string]Type) {
	switch {
	case param.Kind == Var:
		if param.Nullable {
			arg = arg.NotNull()
		}
		if arg.Kind == Invalid {
			return
		}
		if old, ok := args[param.Name]; ok {
			if t, ok := Common(old, arg); ok {
				args[param.Name] = t
			}
			return
		}
		args[param.Name] = arg
	case param.Elem != nil && arg.Kind == param.Kind:
		Infer(*param.Elem, *arg.Elem, args)
	}
}
