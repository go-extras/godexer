package check_test

import (
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/ir"
)

// An invocation of sh becomes the exec of its shell, and its script has a
// fixed text (gdx.md, section 12.11). The run cases of the conformance suite
// show the values; these cases show the plan.
func TestCheck_Script(t *testing.T) {
	tests := []struct {
		name   string
		source string
		text   string // the script
		env    string // the kind of the value of env: "" if there is none, "record" or "merge"
	}{
		{name: "comment", source: "param x: string\nsh \"a #$x\"\n", text: "a #${gdx_1}", env: "record"},
		{name: "hash inside a word", source: "param x: string\nsh \"a\\\\ #$x\"\n", text: `a\ #"${gdx_1}"`, env: "record"},
		{name: "operator between quotes", source: "param x: string\nsh \"cat '<<' $x\"\n", text: `cat '<<' "${gdx_1}"`, env: "record"},
		{name: "computed env", source: "param e: map[string]\nparam x: string\nsh \"echo $x\":\n    env: e\n", text: `echo "${gdx_1}"`, env: "merge"},
		{name: "computed env without variables", source: "param e: map[string]\nsh \"echo\":\n    env: e\n", text: "echo", env: "ref"},
		{name: "no variables", source: "sh \"echo\"\n", text: "echo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p, diags := check.Check("main.gdx", func(string) (string, error) { return tt.source, nil })
			c.Assert(diags, qt.HasLen, 0)
			op, ok := p.Steps[len(p.Steps)-1].(*ir.Op)
			c.Assert(ok, qt.IsTrue)
			c.Check(op.Name, qt.Equals, "exec")
			args := fields(op.Args)
			cmd, ok := args["cmd"].(*ir.List)
			c.Assert(ok, qt.IsTrue)
			c.Assert(cmd.Elems, qt.HasLen, 4)
			text, _ := cmd.Elems[3].(*ir.Lit)
			c.Check(text.Value, qt.Equals, tt.text)
			c.Check(kindOf(args["env"]), qt.Equals, tt.env)
		})
	}
}

// A word of a command line is redacted on its own. A list in the line
// redacts the whole line if a word is not public.
func TestCheck_CommandLineMask(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []bool // which words are redacted; nil for the whole line
	}{
		{name: "words", source: "secret s: string\nexec \"a $(expose(s)) b\"\n", want: []bool{false, true, false}},
		{name: "list", source: "secret s: string\nparam l: list[string]\nexec \"a $l $(expose(s))\"\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p, diags := check.Check("main.gdx", func(string) (string, error) { return tt.source, nil })
			c.Assert(diags, qt.HasLen, 0)
			op, _ := p.Steps[len(p.Steps)-1].(*ir.Op)
			m := op.Mask.Field("cmd")
			c.Assert(m, qt.IsNotNil)
			var got []bool
			for _, el := range m.Elems {
				got = append(got, el != nil)
			}
			c.Check(got, qt.DeepEquals, tt.want)
		})
	}
}

func fields(r *ir.Record) map[string]ir.Expr {
	out := make(map[string]ir.Expr)
	for _, f := range r.Fields {
		out[f.Name] = f.Value
	}
	return out
}

func kindOf(x ir.Expr) string {
	switch x := x.(type) {
	case nil:
		return ""
	case *ir.Record:
		return "record"
	case *ir.Call:
		return x.Func
	case *ir.Ref:
		return "ref"
	}
	return "other"
}
