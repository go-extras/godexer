package diag_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// TestCodes compares the constants with the registry of the specification.
func TestCodes(t *testing.T) {
	text, err := os.ReadFile("../spec/diagnostics.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var registry map[string]struct {
		Name  string `yaml:"name"`
		Title string `yaml:"title"`
		At    string `yaml:"at"`
	}
	if err := yaml.Unmarshal(text, &registry); err != nil {
		t.Fatal(err)
	}
	want := make(map[string]string, len(registry))
	for code, d := range registry {
		want[d.Name] = code
		if got := diag.Name(code); got != d.Name {
			t.Errorf("%s has the name %q, want %q", code, got, d.Name)
		}
		if d.Title == "" || d.At == "" {
			t.Errorf("%s has no title or no position", code)
		}
	}

	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	ast.Inspect(file, func(n ast.Node) bool {
		if spec, ok := n.(*ast.ValueSpec); ok {
			for i, name := range spec.Names {
				lit, ok := spec.Values[i].(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s is not a literal", name.Name)
				}
				got[name.Name], err = strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		return true
	})
	if !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}
