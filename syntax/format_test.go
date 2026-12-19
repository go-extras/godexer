package syntax_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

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
			if f.Type == reflect.TypeFor[syntax.Range]() || v.Field(i).IsZero() {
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
	out, diags := syntax.Format("spec", src)
	if len(diags) > 0 {
		t.Errorf("format: %v\n%s", diags, src)
		return
	}
	f2, diags := syntax.Parse("spec", out)
	if len(diags) > 0 {
		t.Errorf("the formatted text does not parse: %v\n--- source\n%s\n--- formatted\n%s", diags, src, out)
		return
	}
	if a, b := dump(f), dump(f2); a != b {
		t.Errorf("formatting changed the meaning\n--- source\n%s\n--- formatted\n%s\n--- before\n%s\n--- after\n%s", src, out, a, b)
	}
	if again, _ := syntax.Format("spec", out); again != out {
		t.Errorf("formatting is not stable\n--- first\n%s\n--- second\n%s", out, again)
	}
}

func TestFormat(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"spacing", "exec   [ \"a\" , \"b\" ]   as x :\n  when :  not  ( a  ==  - 1 )\n",
			"exec [\"a\", \"b\"] as x:\n    when: not (a == -1)\n"},
		{"types", "param a : map [ list[ string ] ? ] = emptyMap ( )\n", "param a: map[list[string]?] = emptyMap()\n"},
		{"optional field", "type T [ A ] :\n a ? : A ?\n", "type T[A]:\n    a?: A?\n"},
		{"blank lines", "\n\nsleep 1s\n\n\n\nsleep 2s\n\n\n", "sleep 1s\n\nsleep 2s\n"},
		{"comments", "a:  # one\n  # two\n  b: 1\n  # three\n# four\nc\n",
			"a:    # one\n    # two\n    b: 1\n    # three\n# four\nc\n"},
		{"comment in brackets", "exec [\n  # first\n \"a\", # why\n  \"b\", \"c\",\n  ]\n",
			"exec [\n    # first\n    \"a\",    # why\n    \"b\", \"c\",\n]\n"},
		{"compact list", "values:\n a:\n  -   x: 1\n      y: |\n          text\n  - 2\n",
			"values:\n    a:\n        - x: 1\n          y: |\n              text\n        - 2\n"},
		{"block in list", "values:\n a:\n  - |\n      text\n", "values:\n    a:\n        - |\n            text\n"},
		{"block text is kept", "a:\n  b: |\n          x   \n\n      # y\n\n\nc\n",
			"a:\n    b: |\n            x   \n\n        # y\n\nc\n"},
		{"kept line breaks", "a:\n  b: |+\n      x\n\n\nc\n", "a:\n    b: |+\n        x\n\n\nc\n"},
		{"windows line endings", "a\r\nb:\r\n  c: |\r\n      x\r\n", "a\nb:\n    c: |\n        x\n"},
		{"no final line break", "a:\n  b: |\n      x", "a:\n    b: |\n        x\n"},
		{"match", "match  x  as r :\n  \"a\" , - 1 :\n    b :\n      description :  \"c\"\n  else :\n    d\n",
			"match x as r:\n    \"a\", -1:\n        b:\n            description: \"c\"\n    else:\n        d\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, diags := syntax.Parse("spec", c.src)
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			checkFormat(t, c.src, f)
			if got, _ := syntax.Format("spec", c.src); got != c.want {
				t.Errorf("got\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}
