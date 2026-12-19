package syntax_test

import (
	"testing"

	"github.com/go-extras/godexer/syntax"
)

// FuzzFormat checks that the parser does not panic, and that formatting
// keeps the meaning of every input that parses.
func FuzzFormat(f *testing.F) {
	for _, e := range specExamples(f) {
		f.Add(e.src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		tree, diags := syntax.Parse("spec", src)
		if len(diags) == 0 {
			checkFormat(t, src, tree)
		}
	})
}
