package syntax_test

import (
	"os"
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/syntax"
)

type example struct {
	line int
	src  string
}

// specExamples returns the GDX examples of the specification.
func specExamples(t testing.TB) []example {
	t.Helper()
	text, err := os.ReadFile("../docs/design/gdx-spec.md")
	if err != nil {
		t.Fatal(err)
	}
	var out []example
	var cur *example
	for i, line := range strings.Split(string(text), "\n") {
		switch {
		case line == "```gdx":
			cur = &example{line: i + 2}
		case line == "```" && cur != nil:
			out = append(out, *cur)
			cur = nil
		case cur != nil:
			cur.src += line + "\n"
		}
	}
	return out
}

// invalidExamples are shown in the specification as mistakes, or are not GDX
// on their own.
var invalidExamples = map[string]string{
	"param x?: string\n":                   "a parameter cannot be optional",
	"0 < port < 65536\n":                   "expected a step",
	"$name\n$(expression)\n$[fragments]\n": "unexpected character '$'",
}

// TestSpecExamples parses every GDX example of the specification. An example
// is a file, the properties of a step, an expression or a type.
func TestSpecExamples(t *testing.T) {
	examples := specExamples(t)
	if len(examples) < 150 {
		t.Fatalf("found only %d examples", len(examples))
	}
	for _, e := range examples {
		f, diags := syntax.Parse("spec", e.src)
		if want, ok := invalidExamples[e.src]; ok {
			if len(diags) == 0 || !strings.Contains(diags.Error(), want) {
				t.Errorf("line %d: got %v, want an error with %q", e.line, diags, want)
			}
			continue
		}
		if len(diags) == 0 {
			checkFormat(t, e.src, f)
			continue
		}
		if len(syntax.ParseProperties(e.src)) == 0 || eachLine(e.src, func(s string) diag.List {
			_, d := syntax.ParseExpr("spec", s, diag.Pos{})
			return d
		}) || eachLine(e.src, func(s string) diag.List {
			_, d := syntax.ParseType("spec", s, diag.Pos{})
			return d
		}) {
			continue
		}
		t.Errorf("line %d:\n%s\n%v", e.line, e.src, diags)
	}
}

func eachLine(src string, parse func(string) diag.List) bool {
	if len(parse(src)) == 0 {
		return true
	}
	for line := range strings.SplitSeq(strings.TrimSpace(src), "\n") {
		if len(parse(line)) > 0 {
			return false
		}
	}
	return true
}
