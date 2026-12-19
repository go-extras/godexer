package engine_test

import (
	"context"
	"errors"
	"io"
	"maps"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

var word = regexp.MustCompile(`"[^"\n]*"|'[^'\n]*'|[A-Za-z0-9_.]+|[^\sA-Za-z0-9_]+|\s+`)

// FuzzSoundness replaces words of the sources in the conformance suite by
// other words, and checks that the evaluation of an accepted program gives
// values of the types that the checker found.
func FuzzSoundness(f *testing.F) {
	var programs []conformance.Program
	for _, stage := range []string{"check", "evaluate", "run"} {
		programs = append(programs, conformance.Programs(f, "../../spec", stage)...)
	}
	var pool []string
	for i, p := range programs {
		for _, name := range files(p) {
			text, _ := p.Read(name)
			pool = append(pool, word.FindAllString(text, -1)...)
		}
		f.Add(uint64(i), uint64(i))
	}
	f.Fuzz(func(t *testing.T, which, seed uint64) {
		r := rand.New(rand.NewPCG(which, seed)) //nolint:gosec // the test has to be repeatable
		source := programs[which%uint64(len(programs))]
		names := files(source)
		changed := names[r.IntN(len(names))]
		text, _ := source.Read(changed)
		words := word.FindAllString(text, -1)
		for range min(r.IntN(4), len(words)) { // the file can be empty
			i := r.IntN(len(words))
			if strings.TrimSpace(words[i]) != "" {
				words[i] = pool[r.IntN(len(pool))]
			}
		}
		src := strings.Join(words, "")
		defer func() {
			if v := recover(); v != nil || t.Failed() {
				t.Fatalf("%v\nin %s\n%s", v, changed, src)
			}
		}()
		p, diags := check.Check(conformance.Entry, func(name string) (string, error) {
			if name == changed {
				return src, nil
			}
			return source.Read(name)
		})
		if len(diags) == 0 {
			exercise(t, p, r)
		}
	})
}

// files returns the names of the files of a case in a fixed order.
func files(p conformance.Program) []string {
	if len(p.Files) == 0 {
		return []string{conformance.Entry}
	}
	return slices.Sorted(maps.Keys(p.Files))
}

// exercise runs a program and checks the types of its values.
func exercise(t *testing.T, p *ir.Program, r *rand.Rand) {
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
	secrets := make(map[string]any)
	for _, n := range p.Needs {
		if n.Session == "" {
			secrets[n.Var.Name] = sample(n.Var.Type, r)
		}
	}
	if err := eval.Secrets(p, env, secrets); err != nil {
		t.Fatal(err)
	}
	// A program can ask for any number of tries.
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	m := &random{r: r}
	e := &engine.Engine{
		Host: m, Sessions: make(map[string]host.Machine),
		Open:  func(context.Context, host.Settings) (host.Machine, error) { return m, m.draw(func() {}) },
		Sleep: func(context.Context, time.Duration) error { return nil },
	}
	for _, n := range p.Needs {
		e.Sessions[n.Var.Name] = m
	}
	run := e.Run
	if r.IntN(4) == 0 { // a dry run, whose values can be unknown
		run = func(ctx context.Context, p *ir.Program, env *eval.Env) (any, error) {
			out, _, err := e.DryRun(ctx, p, env)
			return out, err
		}
	}
	for _, s := range p.Steps {
		if _, err := run(ctx, &ir.Program{Needs: p.Needs, Head: p.Head, Steps: []ir.Step{s}, Handlers: p.Handlers}, env); !expected(t, err) {
			if _, isLet := s.(*ir.Let); !isLet && context.Cause(ctx) == nil {
				for _, v := range declared(s) {
					sound(t, v.Name, env.Get(v), v.Type)
				}
			}
			return
		}
		for _, v := range declared(s) {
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

func declared(s ir.Step) []*ir.Var {
	switch s := s.(type) {
	case *ir.Let:
		return s.Vars
	case *ir.Op:
		return present(s.Var)
	case *ir.Group:
		return present(s.Var)
	case *ir.Choice:
		return present(s.Var)
	}
	return nil
}

func present(v *ir.Var) []*ir.Var {
	if v == nil {
		return nil
	}
	return []*ir.Var{v}
}

// random is a machine that answers by chance.
type random struct {
	mu sync.Mutex
	r  *rand.Rand
}

// draw calls fn, or returns an error in some cases.
func (m *random) draw(fn func()) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
	switch m.r.IntN(16) {
	case 0:
		return &host.Error{Code: diag.FileError, Msg: "bad luck"}
	case 1:
		return &host.Error{Code: diag.ConnectionLost, Msg: "bad luck"}
	case 2:
		return &host.Error{Code: diag.HostUnreachable, Msg: "bad luck"}
	}
	return nil
}

func (*random) Name() string { return "random" }

func (*random) Alive() bool { return true }

func (*random) Close() error { return nil }

func (m *random) text() string {
	s, _ := sample(types.Of(types.String), m.r).(string)
	return s
}

func (m *random) Exec(context.Context, host.Process) (out host.Exit, err error) {
	ended := false
	err = m.draw(func() {
		out = host.Exit{Started: true, Stdout: m.text(), Stderr: m.text()}
		if ended = m.r.IntN(8) == 0; !ended {
			out.Code = new(m.r.IntN(2) * m.r.IntN(2))
		}
	})
	switch {
	case err != nil:
		return host.Exit{}, err
	case ended:
		return out, &host.Error{Code: diag.EndedBySignal, Msg: "bad luck"}
	}
	return out, nil
}

func (m *random) ReadFile(context.Context, string) (text string, err error) {
	err = m.draw(func() { text = m.text() })
	return text, err
}

func (m *random) OpenFile(context.Context, string) (r io.ReadCloser, err error) {
	err = m.draw(func() { r = io.NopCloser(strings.NewReader(m.text())) })
	return r, err
}

func (m *random) WriteFile(context.Context, host.File) (changed bool, err error) {
	err = m.draw(func() { changed = m.r.IntN(2) == 0 })
	return changed, err
}

func (m *random) Stat(_ context.Context, path string) (out host.Info, found bool, err error) {
	err = m.draw(func() {
		out, found = host.Info{Name: m.text(), Path: path, Kind: "file"}, m.r.IntN(3) > 0
	})
	return out, found, err
}

func (m *random) List(context.Context, string) (out []host.Info, err error) {
	err = m.draw(func() { out = make([]host.Info, m.r.IntN(3)) })
	return out, err
}

// expected reports whether an evaluation succeeded. An error must be one that
// the specification has a code for.
func expected(t *testing.T, err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, eval.ErrUnknown) {
		return false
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
	if rt.HasUnknown(v) { // in a dry run
		return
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
	case types.String, types.Scalar:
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
