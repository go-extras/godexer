package engine_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

func TestConformance_Evaluate(t *testing.T) {
	name := func(c conformance.EvaluateCase) string { return c.Name }
	conformance.Run(t, "../../spec", "evaluate", name, func(t *testing.T, c conformance.EvaluateCase) {
		p := load(t, c.Program)
		got, err := evaluate(t, p, record(t, c.Args))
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
func evaluate(t *testing.T, p *ir.Program, args map[string]any) (any, error) {
	t.Helper()
	env, err := eval.Bind(p, args)
	if err != nil {
		return nil, err
	}
	return (&engine.Engine{}).Run(t.Context(), p, env)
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
