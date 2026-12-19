package syntax_test

import (
	"testing"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/syntax"
)

func TestConformance(t *testing.T) {
	name := func(c conformance.SyntaxCase) string { return c.Name }
	conformance.Run(t, "../spec", "syntax", name, func(t *testing.T, c conformance.SyntaxCase) {
		tree, diags := syntax.Parse("main.gdx", c.Source)
		if c.Error != nil {
			if len(diags) == 0 {
				t.Fatalf("accepted, want %s at %s", c.Error.Code, c.Error.At)
			}
			c.Error.Expect(t, diags[0])
			return
		}
		if len(diags) > 0 {
			t.Fatal(diags)
		}
		checkFormat(t, c.Source, tree)
		if c.Formatted == nil {
			return
		}
		if got, _ := syntax.Format("main.gdx", c.Source); got != *c.Formatted {
			t.Errorf("got\n%s\nwant\n%s", got, *c.Formatted)
		}
	})
}
