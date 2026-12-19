package conformance

import (
	"reflect"
	"slices"

	"github.com/go-extras/godexer/diag"
)

var (
	posType  = reflect.TypeFor[diag.Pos]()
	spanType = reflect.TypeFor[diag.Span]()
)

// Erase sets every position of a tree to zero, so that two trees that differ
// in positions only are equal for reflect.DeepEqual. The names of files in
// spans are positions too, and so is every string equal to one of files. v
// is a pointer.
func Erase(v any, files ...string) {
	e := eraser{files: files, seen: make(map[uintptr]bool)}
	e.erase(reflect.ValueOf(v))
}

type eraser struct {
	files []string
	seen  map[uintptr]bool
}

func (e *eraser) erase(v reflect.Value) {
	seen := e.seen
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		e.erase(v.Elem())
	case reflect.Interface:
		if !v.IsNil() {
			e.erase(v.Elem())
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			e.erase(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			e.erase(v.MapIndex(k)) // a value of a map cannot be set; a pointer in it can
		}
	case reflect.String:
		if v.CanSet() && slices.Contains(e.files, v.String()) {
			v.SetString("")
		}
	case reflect.Struct:
		if (v.Type() == posType || v.Type() == spanType) && v.CanSet() {
			v.Set(reflect.Zero(v.Type()))
			return
		}
		for _, f := range v.Fields() {
			e.erase(f)
		}
	}
}
