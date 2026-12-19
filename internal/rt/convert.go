package rt

import (
	"math"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

// Convert implements convert[T] (portability.md, section 10.2).
func Convert(v any, t types.Type) (any, error) {
	if v == nil {
		if Is(v, t) {
			return nil, nil
		}
		return nil, fault(diag.ConversionFailed, "null cannot be converted to "+t.String())
	}
	if Is(v, t) {
		return v, nil
	}
	switch x := v.(type) {
	case []any:
		if t.Kind == types.List {
			return convertList(x, *t.Elem)
		}
	case map[string]any:
		if t.Kind == types.Map {
			return convertMap(x, *t.Elem)
		}
	}
	if out, ok := convertScalar(v, t.Kind); ok {
		return out, nil
	}
	return nil, fault(diag.ConversionFailed, Describe(v)+" cannot be converted to "+t.String())
}

func convertScalar(v any, k types.Kind) (any, bool) {
	switch x := v.(type) {
	case int64:
		if f := float64(x); k == types.Float && f < 1<<63 && int64(f) == x {
			return f, true
		}
	case float64:
		if k == types.Int && x == math.Trunc(x) && x >= -(1<<63) && x < 1<<63 {
			return int64(x), true
		}
	case string:
		if k == types.Bytes {
			return []byte(x), true
		}
	case []byte:
		if k == types.String && utf8.Valid(x) {
			return string(x), true
		}
	}
	s := Format(v)
	return s, k == types.String && s != ""
}

func convertList(list []any, elem types.Type) (any, error) {
	out := make([]any, len(list))
	for i, el := range list {
		c, err := Convert(el, elem)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func convertMap(m map[string]any, elem types.Type) (any, error) {
	out := make(map[string]any, len(m))
	for _, k := range SortedKeys(m) {
		c, err := Convert(m[k], elem)
		if err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, nil
}
