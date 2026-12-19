package eval_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

func TestConformance(t *testing.T) {
	name := func(c conformance.EvaluateCase) string { return c.Name }
	conformance.Run(t, "../../spec", "evaluate", name, func(t *testing.T, c conformance.EvaluateCase) {
		tree, diags := syntax.Parse("main.gdx", c.Source)
		if len(diags) > 0 {
			t.Fatal(diags)
		}
		p, diags := check.Check(tree)
		if len(diags) > 0 {
			t.Fatal(diags)
		}
		args := make(map[string]any)
		for k, v := range c.Args {
			var err error
			if args[k], err = rt.FromNotation(v); err != nil {
				t.Fatal(err)
			}
		}
		got, err := evaluate(p, args)
		if c.Error != nil {
			e, ok := errors.AsType[*eval.Error](err)
			if !ok {
				t.Fatalf("got %v and the error %v, want %s at %s", got, err, c.Error.Code, c.Error.At)
			}
			c.Error.Expect(t, e.Diagnostic)
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		typ := types.Of(types.Any)
		if p.Output != nil {
			typ = p.Output.Base().Type
		}
		compare(t, rt.Notation(got, typ), c.Output)
	})
}

// evaluate computes the output of a scenario that has no operations.
func evaluate(p *ir.Program, args map[string]any) (any, error) {
	env, err := eval.Bind(p, args)
	if err != nil {
		return nil, err
	}
	for _, s := range p.Steps {
		if err := eval.Let(s.(*ir.Let), env); err != nil {
			return nil, err
		}
	}
	if p.Output == nil {
		return rt.Missing, nil
	}
	return eval.Eval(p.Output, env)
}

func compare(t *testing.T, got, want any) {
	t.Helper()
	a, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Errorf("got  %s\nwant %s", a, b)
	}
}
