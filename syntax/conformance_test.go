package syntax_test

import (
	"testing"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/syntax"
)

func TestConformance(t *testing.T) {
	name := func(c conformance.SyntaxCase) string { return c.Name }
	conformance.Run(t, "../spec", "syntax", name, func(t *testing.T, c conformance.SyntaxCase) {
		tree, diags := syntax.Parse("spec", c.Source)
		if c.Error != nil {
			if len(diags) == 0 {
				t.Fatalf("accepted, want %s at %s", c.Error.Code, c.Error.At)
			}
			if d := diags[0]; d.Code != c.Error.Code || d.Span.Start.String() != c.Error.At {
				t.Errorf("got %s %s, want %s at %s", d.Code, d, c.Error.Code, c.Error.At)
			}
			return
		}
		if len(diags) > 0 {
			t.Fatal(diags)
		}
		checkFormat(t, c.Source, tree)
		if c.Formatted == nil {
			return
		}
		if got, _ := syntax.Format("spec", c.Source); got != *c.Formatted {
			t.Errorf("got\n%s\nwant\n%s", got, *c.Formatted)
		}
	})
}
