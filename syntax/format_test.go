package syntax_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/syntax"
)

// dump prints a tree without positions and documentation.
func dump(v any) string {
	var b strings.Builder
	dumpValue(&b, reflect.ValueOf(v), 0)
	return b.String()
}

func dumpValue(b *strings.Builder, v reflect.Value, depth int) {
	pad := strings.Repeat(" ", depth)
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			b.WriteString("nil\n")
			return
		}
		dumpValue(b, v.Elem(), depth)
	case reflect.Struct:
		b.WriteString(v.Type().Name() + "\n")
		for i := range v.NumField() {
			f := v.Type().Field(i)
			if f.Type == reflect.TypeFor[syntax.Range]() || f.Type == reflect.TypeFor[diag.Pos]() ||
				f.Type == reflect.TypeFor[[]diag.Pos]() || v.Field(i).IsZero() {
				continue
			}
			b.WriteString(pad + " " + f.Name + ": ")
			dumpValue(b, v.Field(i), depth+1)
		}
	case reflect.Slice:
		b.WriteString("\n")
		for i := range v.Len() {
			b.WriteString(pad + " - ")
			dumpValue(b, v.Index(i), depth+1)
		}
	default:
		fmt.Fprintf(b, "%#v\n", v.Interface())
	}
}

// checkFormat checks that formatting keeps the meaning and the comments, and
// that the result is stable.
func checkFormat(t *testing.T, src string, f *syntax.File) {
	t.Helper()
	out, diags := syntax.Format("main.gdx", src)
	if len(diags) > 0 {
		t.Errorf("format: %v\n%s", diags, src)
		return
	}
	f2, diags := syntax.Parse("main.gdx", out)
	if len(diags) > 0 {
		t.Errorf("the formatted text does not parse: %v\n--- source\n%s\n--- formatted\n%s", diags, src, out)
		return
	}
	if a, b := dump(f), dump(f2); a != b {
		t.Errorf("formatting changed the meaning\n--- source\n%s\n--- formatted\n%s\n--- before\n%s\n--- after\n%s", src, out, a, b)
	}
	if again, _ := syntax.Format("main.gdx", out); again != out {
		t.Errorf("formatting is not stable\n--- first\n%s\n--- second\n%s", out, again)
	}
}
