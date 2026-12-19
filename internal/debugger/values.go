package debugger

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// maxText is the length of the text of a value, after which it is cut.
const maxText = 200

// isValue reports whether a value of an Env is a value of the language and
// not a session or the state of the handlers.
func isValue(v any) bool {
	return v == rt.Missing || v == rt.Unknown || v == rt.Redacted || rt.KindOf(v) != types.Invalid
}

// values returns the variables of a scope that hold values of the language.
func values(env *eval.Env) []*ir.Var {
	var out []*ir.Var
	for _, v := range env.Visible() {
		if isValue(env.Get(v)) {
			out = append(out, v)
		}
	}
	return out
}

// shown is the value of a variable as a debugger shows it: sensitive values
// are rt.Redacted (gdx.md, section 24.4).
func shown(v *ir.Var, value any) any {
	if v.Level != ir.Public {
		return rt.Redacted
	}
	m, ok := value.(map[string]any)
	if !ok || len(v.Sensitive) == 0 {
		return value
	}
	out := maps.Clone(m)
	for _, name := range append([]string{"iterations"}, v.Sensitive...) {
		if _, ok := out[name]; ok {
			out[name] = rt.Redacted
		}
	}
	return out
}

// display returns the text of a value, cut after maxText bytes.
func display(v any) string {
	var b strings.Builder
	write(&b, v)
	s := b.String()
	if len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "") + "..."
	}
	return s
}

func write(b *strings.Builder, v any) {
	if b.Len() > maxText {
		return
	}
	switch v := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		b.WriteString(strconv.Quote(v))
	case []byte:
		fmt.Fprintf(b, "bytes(%d)", len(v))
	case rt.Stream:
		b.WriteString(v.String())
	case []any:
		b.WriteByte('[')
		for i, el := range v {
			if i > 0 {
				b.WriteString(", ")
			}
			write(b, el)
		}
		b.WriteByte(']')
	case map[string]any:
		b.WriteByte('{')
		for i, k := range rt.SortedKeys(v) {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(k + ": ")
			write(b, v[k])
		}
		b.WriteByte('}')
	default:
		switch {
		case rt.KindOf(v) != types.Invalid:
			b.WriteString(rt.Format(v))
		case v == rt.Missing:
			b.WriteString("missing")
		default: // rt.Redacted and rt.Unknown
			fmt.Fprint(b, v)
		}
	}
}

// child is an element of a list, or an entry of a map or a record.
type child struct {
	name  string
	value any
	typ   types.Type
}

// children returns the elements of a list or the entries of a map or a
// record, or nil for another value.
func children(v any, t types.Type) []child {
	elem := types.Of(types.Any)
	if t.Elem != nil {
		elem = *t.Elem
	}
	var out []child
	switch v := v.(type) {
	case []any:
		for i, el := range v {
			out = append(out, child{name: "[" + strconv.Itoa(i) + "]", value: el, typ: elem})
		}
	case map[string]any:
		for _, k := range rt.SortedKeys(v) {
			typ := elem
			if f, ok := t.Field(k); ok {
				typ = f.Type
			}
			out = append(out, child{name: k, value: v[k], typ: typ})
		}
	}
	return out
}

// typeName returns the name of a type, or "" if it is not known.
func typeName(t types.Type) string {
	if t.Kind == types.Invalid {
		return ""
	}
	return t.String()
}
