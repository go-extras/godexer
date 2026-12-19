package check_test

import (
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/syntax"
)

// Every argument of an invocation is checked on its own (gdx.md, section
// 12.9). The conformance suite compares only the first diagnostic.
func TestCheck_SeveralDiagnostics(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []string // code and position
	}{
		{"unknown operation", "nope a:\n    x: b\n", []string{"GDX2004 1:1", "GDX2001 1:6", "GDX2001 2:8"}},
		{"argument given twice", "exec [\"a\"]:\n    cmd: b\n    cmd: c\n", []string{
			"GDX2204 2:5", "GDX2001 2:10", "GDX2204 3:5", "GDX2001 3:10",
		}},
		{"limit and unknown argument", "exec []:\n    nope: 1\n", []string{"GDX4005 1:6", "GDX2202 2:5"}},
		{"limit and wrong type", "exec []:\n    workdir: 1\n", []string{"GDX4005 1:6", "GDX2301 2:14"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			f, diags := syntax.Parse("main.gdx", tt.source)
			c.Assert(diags, qt.HasLen, 0)
			_, diags = check.Check(f)
			var got []string
			for _, d := range diags {
				got = append(got, d.Code+" "+d.Span.Start.String())
			}
			c.Assert(got, qt.DeepEquals, tt.want)
		})
	}
}
