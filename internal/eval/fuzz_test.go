package eval_test

import (
	"errors"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

var word = regexp.MustCompile(`"[^"\n]*"|'[^'\n]*'|[A-Za-z0-9_.]+|[^\sA-Za-z0-9_]+|\s+`)

// FuzzSoundness replaces words of the sources in the conformance suite by
// other words, and checks that the evaluation of an accepted program gives
// values of the types that the checker found.
func FuzzSoundness(f *testing.F) {
	sources := append(conformance.Sources(f, "../../spec", "check"), conformance.Sources(f, "../../spec", "evaluate")...)
	var pool []string
	for i, src := range sources {
		pool = append(pool, word.FindAllString(src, -1)...)
		f.Add(uint64(i), uint64(i))
	}
	f.Fuzz(func(t *testing.T, which, seed uint64) {
		r := rand.New(rand.NewPCG(which, seed)) //nolint:gosec // the test has to be repeatable
		words := word.FindAllString(sources[which%uint64(len(sources))], -1)
		for range r.IntN(4) {
			i := r.IntN(len(words))
			if strings.TrimSpace(words[i]) != "" {
				words[i] = pool[r.IntN(len(pool))]
			}
		}
		src := strings.Join(words, "")
		defer func() {
			if v := recover(); v != nil || t.Failed() {
				t.Fatalf("%v\nin the source\n%s", v, src)
			}
		}()
		tree, diags := syntax.Parse("main.gdx", src)
		if len(diags) > 0 {
			return
		}
		p, diags := check.Check(tree)
		if len(diags) == 0 {
			evaluate(t, p, r)
		}
	})
}

func evaluate(t *testing.T, p *ir.Program, r *rand.Rand) {
	args := make(map[string]any)
	for _, in := range p.Inputs {
		if in.Default == nil || r.IntN(2) == 0 {
			args[in.Var.Name] = sample(in.Var.Type, r)
		}
	}
	env, err := eval.Bind(p, args)
	if !expected(t, err) {
		return
	}
	for _, in := range p.Inputs {
		sound(t, in.Var.Name, env.Get(in.Var), in.Var.Type)
	}
	for _, s := range p.Steps {
		let, ok := s.(*ir.Let)
		if !ok {
			continue
		}
		if !expected(t, eval.Let(let, env)) {
			return
		}
		for _, v := range let.Vars {
			if value := env.Get(v); value != rt.Missing || !v.Maybe {
				sound(t, v.Name, value, v.Type)
			}
		}
	}
	if p.Output != nil {
		v, err := eval.Eval(p.Output, env)
		if expected(t, err) {
			sound(t, "output", v, p.Output.Base().Type)
		}
	}
}

// expected reports whether an evaluation succeeded. An error must be one that
// the specification has a code for.
func expected(t *testing.T, err error) bool {
	if err == nil {
		return true
	}
	if e, ok := errors.AsType[*eval.Error](err); !ok || e.Code == "" {
		t.Errorf("unexpected error: %v", err)
	}
	return false
}

func sound(t *testing.T, name string, v any, typ types.Type) {
	if typ.Has(types.Invalid, types.Never, types.Literal, types.Mixed, types.Var) {
		t.Errorf("%s has the type %s", name, typ)
	}
	if v == rt.Missing || !rt.Is(v, typ) {
		t.Errorf("%s is %v, which is no %s", name, v, typ)
	}
}

// sample returns a value of a type.
func sample(t types.Type, r *rand.Rand) any {
	pick := func(vs ...any) any { return vs[r.IntN(len(vs))] }
	if t.Nullable && r.IntN(3) == 0 {
		return nil
	}
	switch t.Kind {
	case types.Bool:
		return pick(true, false)
	case types.Int:
		return pick(int64(0), int64(1), int64(-1), int64(1<<62), int64(-1<<63))
	case types.Float:
		return pick(0.0, 1.5, -2.0, 1e308)
	case types.String:
		return pick("", "a", "b", "1", "a/b\n", "[1]")
	case types.Bytes:
		return pick([]byte(nil), []byte{0xFF})
	case types.Duration:
		return pick(time.Duration(0), time.Second, time.Duration(-1<<63))
	case types.Datetime:
		return pick(time.Unix(0, 0).UTC(), time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC))
	case types.List:
		out := make([]any, r.IntN(3))
		for i := range out {
			out[i] = sample(*t.Elem, r)
		}
		return out
	case types.Map:
		out := make(map[string]any)
		for range r.IntN(3) {
			key, _ := pick("a", "b", "x").(string)
			out[key] = sample(*t.Elem, r)
		}
		return out
	case types.Record:
		out := make(map[string]any)
		for _, f := range t.Fields {
			if f.Optional && r.IntN(2) == 0 {
				continue
			}
			out[f.Name] = sample(f.Type, r)
		}
		return out
	}
	return pick(nil, true, int64(1), "a", []any{int64(1), "b"}, map[string]any{"a": []any{nil}, "b": 1.5})
}
