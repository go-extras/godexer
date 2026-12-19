// Package rt holds the values of GDX and the operations on them: operators,
// text forms, conversions and the standard functions. The results are defined
// in spec/portability.md. Each rule that two implementations could get
// differently is one function here.
//
// A value is nil (null), bool, int64, float64, string, []byte, time.Duration,
// time.Time, []any, or map[string]any for a map or a record. A record does
// not know its type; a function that needs the order of its fields gets the
// type from the plan. Values are not changed after they were made.
package rt

import (
	"bytes"
	"cmp"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

type missing struct{}

// Missing is the result of an expression that has no value. It is never an
// element of a list or a map and never the value of a field.
var Missing any = missing{}

type redacted struct{}

// String is what a person sees in the place of the value.
func (redacted) String() string { return "[redacted]" }

// Redacted stands for a sensitive value in an event (secrets.md, section 7).
var Redacted any = redacted{}

type unknownValue struct{}

// String is what a person sees in the place of the value.
func (unknownValue) String() string { return "[unknown]" }

// Unknown stands for a value that only a run can produce, in a dry run
// (dry-run.md, section 3).
var Unknown any = unknownValue{}

// HasUnknown reports whether a value is Unknown or holds it.
func HasUnknown(v any) bool {
	switch v := v.(type) {
	case unknownValue:
		return true
	case []any:
		return slices.ContainsFunc(v, HasUnknown)
	case map[string]any:
		for _, el := range v {
			if HasUnknown(el) {
				return true
			}
		}
	}
	return false
}

type notKept struct{}

// String is what a person sees in the place of the value.
func (notKept) String() string { return "[not kept]" }

// NotKept stands for a value of an earlier run that its record does not
// hold, in a resumed run (resume.md, section 7.2).
var NotKept any = notKept{}

// HasNotKept reports whether a value is NotKept or holds it.
func HasNotKept(v any) bool {
	switch v := v.(type) {
	case notKept:
		return true
	case []any:
		return slices.ContainsFunc(v, HasNotKept)
	case map[string]any:
		for _, el := range v {
			if HasNotKept(el) {
				return true
			}
		}
	}
	return false
}

// Fault is an error in an evaluation. The caller adds the position.
type Fault struct {
	Code string // a code of spec/diagnostics.yaml
	Msg  string
	Path string // the place in a document as a JSON Pointer; "" for the root
}

func (f *Fault) Error() string {
	if f.Path == "" {
		return f.Msg
	}
	return f.Path + ": " + f.Msg
}

func fault(code, msg string) error { return &Fault{Code: code, Msg: msg} }

func overflow(what string) error {
	return fault(diag.IntegerOverflow, what+" is outside the range")
}

// KindOf returns the kind of a value. The kind of a record is Map.
func KindOf(v any) types.Kind {
	switch v.(type) {
	case nil:
		return types.Null
	case bool:
		return types.Bool
	case int64:
		return types.Int
	case float64:
		return types.Float
	case string:
		return types.String
	case []byte:
		return types.Bytes
	case time.Duration:
		return types.Duration
	case time.Time:
		return types.Datetime
	case []any:
		return types.List
	case map[string]any:
		return types.Map
	case Stream:
		return types.Stream
	}
	return types.Invalid
}

// SortedKeys returns the keys of a map in the order of the language: by code
// point, which is the order of the UTF-8 bytes.
func SortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}

// Equal compares two values. Values of different kinds are not equal.
func Equal(a, b any) bool {
	switch a := a.(type) {
	case []byte:
		b, ok := b.([]byte)
		return ok && bytes.Equal(a, b)
	case time.Time:
		b, ok := b.(time.Time)
		return ok && a.Equal(b)
	case []any:
		b, ok := b.([]any)
		return ok && slices.EqualFunc(a, b, Equal)
	case map[string]any:
		b, ok := b.(map[string]any)
		return ok && maps.EqualFunc(a, b, Equal)
	}
	switch b.(type) {
	case []byte, []any, map[string]any: // cannot be compared with ==
		return false
	}
	return a == b
}

// Compare orders two values of the same ordered type.
func Compare(a, b any) int {
	switch a := a.(type) {
	case int64:
		b, _ := b.(int64)
		return cmp.Compare(a, b)
	case float64:
		b, _ := b.(float64)
		return cmp.Compare(a, b)
	case string:
		b, _ := b.(string)
		return strings.Compare(a, b)
	case time.Duration:
		b, _ := b.(time.Duration)
		return cmp.Compare(a, b)
	case time.Time:
		b, _ := b.(time.Time)
		return a.Compare(b)
	}
	return 0
}

// Contains reports whether a list holds a value.
func Contains(list []any, v any) bool {
	return slices.ContainsFunc(list, func(el any) bool { return Equal(el, v) })
}

// Is reports whether a value has a type, without any conversion.
func Is(v any, t types.Type) bool {
	if v == nil {
		return t.Nullable || t.Kind == types.Null || t.Kind == types.Any
	}
	switch t.Kind {
	case types.Any:
		return v != Missing
	case types.Scalar:
		return KindOf(v) == types.String
	case types.Stream: // a string or bytes stand for the stream of their bytes
		return slices.Contains([]types.Kind{types.Stream, types.String, types.Bytes}, KindOf(v))
	case types.List:
		list, ok := v.([]any)
		return ok && !slices.ContainsFunc(list, func(el any) bool { return !Is(el, *t.Elem) })
	case types.Map:
		m, ok := v.(map[string]any)
		for _, el := range m {
			if !Is(el, *t.Elem) {
				return false
			}
		}
		return ok
	case types.Record:
		m, ok := v.(map[string]any)
		if !ok {
			return false
		}
		known := 0
		for _, f := range t.Fields {
			el, found := m[f.Name]
			if found && !Is(el, f.Type) || !found && !f.Optional {
				return false
			}
			if found {
				known++
			}
		}
		return known == len(m)
	}
	return KindOf(v) == t.Kind
}

// Element is an element of a list with its index, or an entry of a map with
// its key.
type Element struct{ Key, Value any }

// Elements lists the elements of a collection in the order of iteration.
func Elements(collection any) []Element {
	if l, ok := collection.([]any); ok {
		out := make([]Element, len(l))
		for i, v := range l {
			out[i] = Element{int64(i), v}
		}
		return out
	}
	m := dict(collection)
	out := make([]Element, 0, len(m))
	for _, k := range SortedKeys(m) {
		out = append(out, Element{k, m[k]})
	}
	return out
}

// Describe names a value in a message: a scalar with its text.
func Describe(v any) string {
	k := KindOf(v)
	if k == types.String {
		return strconv.Quote(Format(v))
	}
	if types.Of(k).Satisfies("scalar") {
		return "the " + k.String() + " " + Format(v)
	}
	return "a value of the type " + k.String()
}
