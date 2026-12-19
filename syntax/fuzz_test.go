package syntax_test

import (
	"testing"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/syntax"
)

// FuzzFormat checks that the parser does not panic, and that formatting
// keeps the meaning of every input that parses.
func FuzzFormat(f *testing.F) {
	for _, e := range syntax.SpecExamples(f) {
		f.Add(e.Src)
	}
	f.Fuzz(func(t *testing.T, src string) {
		tree, diags := syntax.Parse("main.gdx", src)
		if len(diags) == 0 {
			checkFormat(t, src, tree)
		}
	})
}

// FuzzParseYAML checks that the reader of the YAML form does not panic, and
// that every diagnostic points into the file.
func FuzzParseYAML(f *testing.F) {
	for _, p := range conformance.Programs(f, "../spec", "yaml") {
		f.Add(p.Source)
		for _, text := range p.Files {
			f.Add(text)
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		_, diags := syntax.ParseYAML("main.yaml", src)
		for _, d := range diags {
			if d.Span.Start.Offset < 0 || d.Span.Start.Offset > len(src) || d.Span.End.Offset < d.Span.Start.Offset {
				t.Errorf("%v has the span %d..%d in a file of %d bytes", d, d.Span.Start.Offset, d.Span.End.Offset, len(src))
			}
		}
	})
}
