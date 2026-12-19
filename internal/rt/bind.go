package rt

import (
	"encoding/base64"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

// A decoded document consists of nil, bool, string, []any and these types.
// They keep what the conversion to a target type needs.
type (
	// object is a mapping with its keys in the order of the document.
	object struct {
		keys   []string
		values map[string]any
	}

	// number is a JSON number.
	number string

	// plain is a plain scalar of YAML.
	plain string
)

// Bind builds a value of a type from data that is already decoded: a value,
// or a document of decodeJSON or decodeYAML. It follows portability.md,
// sections 10.3 and 12.3. path is the JSON Pointer of v.
func Bind(v any, t types.Type, path string) (any, error) {
	fail := func(msg string) (any, error) {
		return nil, &Fault{Code: diag.InvalidExternalData, Msg: msg, Path: path}
	}
	out, ok := v, true
	switch x := v.(type) {
	case number:
		out, ok = bindNumber(string(x), t)
	case plain:
		out, ok = bindPlain(string(x), t)
	case string:
		out, ok = bindString(x, t)
	case int64:
		if t.Kind == types.Float {
			f, err := Convert(x, types.Of(types.Float))
			out, ok = f, err == nil
		}
	case []any:
		if t.Kind == types.List || t.Kind == types.Any {
			return bindList(x, t, path)
		}
	case map[string]any:
		return bindObject(object{SortedKeys(x), x}, t, path)
	case object:
		return bindObject(x, t, path)
	}
	if !ok || !Is(out, t) {
		return fail("expected " + t.String() + ", found " + found(v))
	}
	return out, nil
}

func found(v any) string {
	switch v := v.(type) {
	case number:
		return "the number " + string(v)
	case plain:
		return strconv.Quote(string(v))
	case object:
		return "a mapping"
	case []any:
		return "a list"
	case nil:
		return "null"
	}
	return Describe(v)
}

func elem(t types.Type) types.Type {
	if t.Elem != nil {
		return *t.Elem
	}
	return types.Of(types.Any)
}

func bindList(list []any, t types.Type, path string) (any, error) {
	out := make([]any, len(list))
	for i, el := range list {
		x, err := Bind(el, elem(t), path+"/"+strconv.Itoa(i))
		if err != nil {
			return nil, err
		}
		out[i] = x
	}
	return out, nil
}

func bindObject(o object, t types.Type, path string) (any, error) {
	if t.Kind == types.Record {
		return bindRecord(o, t, path)
	}
	if t.Kind != types.Map && t.Kind != types.Any {
		return nil, &Fault{Code: diag.InvalidExternalData, Msg: "expected " + t.String() + ", found a mapping", Path: path}
	}
	out := make(map[string]any, len(o.keys))
	for _, k := range o.keys {
		x, err := Bind(o.values[k], elem(t), path+"/"+pointer(k))
		if err != nil {
			return nil, err
		}
		out[k] = x
	}
	return out, nil
}

func bindRecord(o object, t types.Type, path string) (any, error) {
	out := make(map[string]any, len(t.Fields))
	for _, k := range o.keys {
		f, ok := t.Field(k)
		if !ok {
			return nil, &Fault{
				Code: diag.InvalidExternalData, Path: path + "/" + pointer(k),
				Msg: "unknown field; the fields are " + strings.Join(t.FieldNames(), ", "),
			}
		}
		x, err := Bind(o.values[k], f.Type, path+"/"+pointer(k))
		if err != nil {
			return nil, err
		}
		out[k] = x
	}
	for _, f := range t.Fields {
		if _, ok := out[f.Name]; ok {
			continue
		}
		if f.Default != nil {
			out[f.Name] = f.Default.Value
		} else if !f.Optional {
			return nil, &Fault{Code: diag.InvalidExternalData, Path: path, Msg: "the required field " + f.Name + " is missing"}
		}
	}
	return out, nil
}

func pointer(key string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
}

// bindString reads the types that a document holds as text. In a value that
// is not a document a duration is never text, but the target type decides
// there as well, so the cases do not mix.
func bindString(s string, t types.Type) (any, bool) {
	switch t.Kind {
	case types.Duration, types.Datetime:
		v, err := Parse(s, t.Kind)
		return v, err == nil
	case types.Bytes:
		v, err := base64.StdEncoding.Strict().DecodeString(s)
		return v, err == nil && !strings.ContainsAny(s, "\r\n")
	}
	return s, true
}

func bindNumber(s string, t types.Type) (any, bool) {
	if t.Kind == types.Float || strings.ContainsAny(s, ".eE") {
		v, err := Parse(s, types.Float)
		return v, err == nil
	}
	v, err := Parse(s, types.Int)
	return v, err == nil
}

// The plain scalars of the core schema (portability.md, section 13.2).
var (
	yamlNull    = []string{"null", "Null", "NULL", "~", ""}
	yamlBool    = map[string]bool{"true": true, "True": true, "TRUE": true, "false": false, "False": false, "FALSE": false}
	yamlInt     = regexp.MustCompile(`^([-+]?[0-9]+|0o[0-7]+|0x[0-9a-fA-F]+)$`)
	yamlFloat   = regexp.MustCompile(`^[-+]?(\.[0-9]+|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?$`)
	yamlNoFloat = regexp.MustCompile(`^([-+]?\.(inf|Inf|INF)|\.(nan|NaN|NAN))$`)
)

func bindPlain(s string, t types.Type) (any, bool) {
	null := slices.Contains(yamlNull, s)
	switch t.Kind {
	case types.String, types.Scalar, types.Duration, types.Datetime, types.Bytes:
		if !null {
			return bindString(s, t)
		}
	}
	b, isBool := yamlBool[s]
	switch {
	case null:
		return nil, true
	case isBool:
		return b, true
	case yamlInt.MatchString(s) && t.Kind != types.Float:
		// Base 0 would read 010 as an octal number.
		base := 10
		if len(s) > 1 && s[0] == '0' && s[1] > '9' {
			base = 0
		}
		n, err := strconv.ParseInt(s, base, 64)
		return n, err == nil
	case yamlInt.MatchString(s) && strings.ContainsAny(s, "ox"):
		n, err := strconv.ParseUint(s, 0, 64)
		return float64(n), err == nil
	case yamlFloat.MatchString(s):
		f, err := strconv.ParseFloat(s, 64)
		return f + 0, err == nil
	case yamlNoFloat.MatchString(s):
		return nil, false
	}
	return s, true
}

func (o *object) set(key string, v any) bool {
	if _, dup := o.values[key]; dup {
		return false
	}
	if o.values == nil {
		o.values = make(map[string]any)
	}
	o.keys = append(o.keys, key)
	o.values[key] = v
	return true
}
