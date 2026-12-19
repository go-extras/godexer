package engine_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

func TestConformance_Run(t *testing.T) {
	name := func(c conformance.RunCase) string { return c.Name }
	conformance.Run(t, "../../spec", "run", name, func(t *testing.T, c conformance.RunCase) {
		p := load(t, c.Program)
		env, err := eval.Bind(p, record(t, c.Args))
		if err != nil {
			t.Fatal(err)
		}
		w := &world{t: t, left: c.World}
		e := &engine.Engine{Host: w, Report: w.report, Sleep: func(context.Context, time.Duration) error { return nil }}
		got, err := e.Run(t.Context(), p, env)

		w.compare(c.Calls)
		for _, a := range w.left {
			t.Errorf("the operation %s %v did not run", a.Operation, a.Args)
		}
		if c.Error != nil {
			failure, ok := errors.AsType[*eval.Error](err)
			if !ok || c.Status != "failed" {
				t.Fatalf("got %v and the error %v, want %s", got, err, c.Error.Code)
			}
			c.Error.Expect(t, failure.Diagnostic)
			var frames []string
			for _, f := range failure.Frames {
				frames = append(frames, f.String())
			}
			if !slices.Equal(frames, c.Error.Frames) {
				t.Errorf("got the frames %v, want %v", frames, c.Error.Frames)
			}
			return
		}
		if err != nil || c.Status != "success" {
			t.Fatalf("got the error %v, want the status %s", err, c.Status)
		}
		if want := optional(t, c.Output, p); !reflect.DeepEqual(got, want) {
			t.Errorf("got the output %v, want %v", got, want)
		}
	})
}

func load(t *testing.T, source conformance.Program) *ir.Program {
	t.Helper()
	p, diags := check.Check(conformance.Entry, source.Read)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	return p
}

// optional reads the expected output. A scenario without an output gives
// rt.Missing.
func optional(t *testing.T, v any, p *ir.Program) any {
	t.Helper()
	if p.Output == nil {
		return rt.Missing
	}
	out, err := rt.Bind(value(t, v), p.Output.Base().Type, "")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func value(t *testing.T, v any) any {
	t.Helper()
	out, err := rt.FromNotation(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func record(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = value(t, v)
	}
	return out
}

// world is a scripted machine.
type world struct {
	t     *testing.T
	left  []*conformance.Answer
	calls []engine.Event
}

func (w *world) report(ev engine.Event) {
	if ev.Kind == engine.Started {
		w.calls = append(w.calls, ev)
	}
}

// compare checks the operations that started.
func (w *world) compare(want []*conformance.Call) {
	w.t.Helper()
	for i, got := range w.calls {
		if i >= len(want) {
			w.t.Errorf("unexpected operation %s %v", got.Operation, got.Args)
			continue
		}
		name := got.Operation
		if got.Module != "" {
			name = got.Module
		}
		if name != want[i].Operation+want[i].Module || !w.hasArgs(got, want[i].Args) {
			w.t.Errorf("got the operation %s %v, want %s %v", name, got.Args, want[i].Operation+want[i].Module, want[i].Args)
		}
		if file := cmp.Or(want[i].File, conformance.Entry); got.Span.File != file {
			w.t.Errorf("%s ran in the file %s, want %s", name, got.Span.File, file)
		}
		if d := want[i].Description; d != nil && *d != got.Description {
			w.t.Errorf("got the description %q, want %q", got.Description, *d)
		}
	}
	for _, c := range want[min(len(w.calls), len(want)):] {
		w.t.Errorf("the operation %s did not run", c.Operation+c.Module)
	}
}

func (w *world) hasArgs(ev engine.Event, want map[string]any) bool {
	for name, v := range record(w.t, want) {
		if !reflect.DeepEqual(ev.Args[name], v) {
			return false
		}
	}
	return true
}

// answer returns the script entry for the operation that started last.
func (w *world) answer() (*conformance.Answer, error) {
	ev := w.calls[len(w.calls)-1]
	i := slices.IndexFunc(w.left, func(a *conformance.Answer) bool {
		return a.Machine == "local" && a.Operation == ev.Operation && w.hasArgs(ev, a.Args)
	})
	if i < 0 {
		return nil, fmt.Errorf("the script has no answer for %s %v", ev.Operation, ev.Args)
	}
	a := w.left[i]
	w.left = slices.Delete(slices.Clone(w.left), i, i+1)
	if a.Failure != nil {
		return a, &host.Error{Code: a.Failure.Code, Msg: cmp.Or(a.Failure.Message, "the script says so")}
	}
	return a, nil
}

func (w *world) Exec(context.Context, host.Process) (host.Exit, error) {
	a, err := w.answer()
	if a == nil || a.Result == nil {
		return host.Exit{}, err
	}
	out := host.Exit{Started: true}
	out.Stdout, _ = a.Result["stdout"].(string)
	out.Stderr, _ = a.Result["stderr"].(string)
	if code, ok := a.Result["exitCode"].(int); ok {
		out.Code = &code
	}
	return out, err
}

func (w *world) ReadFile(context.Context, string) (string, error) {
	a, err := w.answer()
	if err != nil {
		return "", err
	}
	text, _ := a.Result["output"].(string)
	return text, nil
}

func (w *world) WriteFile(context.Context, host.File) (bool, error) {
	a, err := w.answer()
	if err != nil {
		return false, err
	}
	changed, _ := a.Result["changed"].(bool)
	return changed, nil
}

func (w *world) Stat(context.Context, string) (host.Info, bool, error) {
	a, err := w.answer()
	if err != nil || a.Result["output"] == nil {
		return host.Info{}, false, err
	}
	return w.info(a.Result["output"]), true, nil
}

func (w *world) List(context.Context, string) ([]host.Info, error) {
	a, err := w.answer()
	if err != nil {
		return nil, err
	}
	var out []host.Info
	for _, v := range a.Result["output"].([]any) {
		out = append(out, w.info(v))
	}
	return out, nil
}

func (w *world) info(v any) host.Info {
	m := value(w.t, v).(map[string]any)
	out := host.Info{Permissions: int(m["permissions"].(int64))}
	out.Name, _ = m["name"].(string)
	out.Path, _ = m["path"].(string)
	out.Kind, _ = m["kind"].(string)
	out.Size, _ = m["size"].(int64)
	out.Modified, _ = m["modified"].(time.Time)
	return out
}
