package syntax_test

import (
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/syntax"
)

// invalidExamples are shown in the specification as mistakes, or are not GDX
// on their own.
var invalidExamples = map[string]string{
	"param x?: string    # Invalid\n":                      "a parameter cannot be optional",
	"primary param dir: string\nprimary param keep: int\n": "at most one primary parameter",
	"primary session remote: ssh\n":                        "only a parameter can be primary",
	"primary secret token: string\n":                       "only a parameter can be primary",
	"retention(dir)     # Invalid command invocation\n\nretention (dir)    # Valid parenthesized primary argument\n": "a space must separate",
	"$name\n$(expression)\n$[fragments]\n": "unexpected character '$'",
}

// TestSpecExamples parses every GDX example of the specification. An example
// is a file, the properties of a step, an expression or a type.
func TestSpecExamples(t *testing.T) {
	examples := syntax.SpecExamples(t)
	if len(examples) < 150 {
		t.Fatalf("found only %d examples", len(examples))
	}
	for _, e := range examples {
		f, diags := syntax.Parse("main.gdx", e.Src)
		if want, ok := invalidExamples[e.Src]; ok {
			if len(diags) == 0 || !strings.Contains(diags.Error(), want) {
				t.Errorf("line %d: got %v, want an error with %q", e.Line, diags, want)
			}
			continue
		}
		if len(diags) == 0 {
			checkFormat(t, e.Src, f)
			continue
		}
		if len(syntax.ParseProperties(e.Src)) == 0 || eachLine(e.Src, func(s string) diag.List {
			_, d := syntax.ParseExpr("main.gdx", s, diag.Pos{})
			return d
		}) || eachLine(e.Src, func(s string) diag.List {
			_, d := syntax.ParseType("main.gdx", s, diag.Pos{})
			return d
		}) {
			continue
		}
		t.Errorf("line %d:\n%s\n%v", e.Line, e.Src, diags)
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
