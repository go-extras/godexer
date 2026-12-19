package syntax

import (
	"os"
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
)

// Example is a GDX example of the specification.
type Example struct {
	Line int
	Src  string
}

// SpecExamples returns the GDX examples of the specification.
func SpecExamples(t testing.TB) []Example {
	t.Helper()
	text, err := os.ReadFile("../spec/gdx.md")
	if err != nil {
		t.Fatal(err)
	}
	var out []Example
	var cur *Example
	for i, line := range strings.Split(string(text), "\n") {
		switch {
		case line == "```gdx":
			cur = &Example{Line: i + 2}
		case line == "```" && cur != nil:
			out = append(out, *cur)
			cur = nil
		case cur != nil:
			cur.Src += line + "\n"
		}
	}
	return out
}

// ParseProperties parses src as the properties of a command, a group, an
// include, a slot or a template. The specification shows many of them
// without the line that they belong to.
func ParseProperties(src string) diag.List {
	var last diag.List
	for _, head := range []string{"x:\n", "group \"g\":\n", "include \"g\":\n", "embed \"g\":\n", "slot s:\n", "template t:\n", "handler h:\n"} {
		if _, last = Parse("main.gdx", head+indent(src)); len(last) == 0 {
			return nil
		}
	}
	return last
}

func indent(src string) string {
	out := ""
	for _, line := range splitLines(src) {
		if line != "" {
			out += "    " + line
		}
		out += "\n"
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	from := 0
	for i := range len(s) {
		if s[i] == '\n' {
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return out
}
