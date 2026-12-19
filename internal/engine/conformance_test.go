package engine_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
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
		synctest.Test(t, func(t *testing.T) { runCase(t, &c) }) // the clock of the case
	})
}

func runCase(t *testing.T, c *conformance.RunCase) {
	p := load(t, c.Program)
	env, err := eval.Bind(p, record(t, c.Args))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if c.CancelAt != nil {
		time.AfterFunc(duration(t, c.CancelAt), cancel)
	}
	w := &world{t: t, left: c.World}
	e := &engine.Engine{Host: w, Report: w.report}
	got, err := e.Run(ctx, p, env)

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
}

func duration(t *testing.T, v any) time.Duration {
	t.Helper()
	d, ok := value(t, v).(time.Duration)
	if !ok {
		t.Fatalf("%v is no duration", v)
	}
	return d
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
	t  *testing.T
	mu sync.Mutex
	// left has the entries of the script that were not used.
	left  []*conformance.Answer
	calls []*started
}

// started is an entry of the log: an operation that started, or a wait.
type started struct {
	engine.Event
	answered bool
}

func (w *world) report(ev engine.Event) {
	if ev.Kind == engine.Finished || ev.Group {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, &started{Event: ev})
}

// compare checks the operations that started.
func (w *world) compare(want []*conformance.Call) {
	w.t.Helper()
	got := w.calls
	for _, c := range want {
		if c.Interleaved != nil {
			got = w.interleaved(got, c.Interleaved)
			continue
		}
		if len(got) == 0 {
			w.t.Errorf("%s did not run", describe(c))
			continue
		}
		if problem := w.differs(got[0], c); problem != "" {
			w.t.Error(problem)
		}
		got = got[1:]
	}
	for _, ev := range got {
		w.t.Errorf("unexpected operation %s %v", ev.Operation, ev.Args)
	}
}

// interleaved takes the entries of sequences that ran at the same time from
// the start of the log.
func (w *world) interleaved(got []*started, sequences [][]*conformance.Call) []*started {
	w.t.Helper()
	sequences = slices.Clone(sequences)
	for len(got) > 0 {
		i := slices.IndexFunc(sequences, func(s []*conformance.Call) bool {
			return len(s) > 0 && w.differs(got[0], s[0]) == ""
		})
		if i < 0 {
			break
		}
		sequences[i] = sequences[i][1:]
		got = got[1:]
	}
	for _, s := range sequences {
		for _, c := range s {
			w.t.Errorf("%s did not run in its sequence", describe(c))
		}
	}
	return got
}

func describe(c *conformance.Call) string {
	if c.Wait != nil {
		return fmt.Sprintf("the wait %v", c.Wait)
	}
	return fmt.Sprintf("the operation %s %v", c.Operation+c.Module, c.Args)
}

// differs tells how an entry of the log differs from the expected one, or
// returns "".
func (w *world) differs(got *started, want *conformance.Call) string {
	w.t.Helper()
	if got.Kind == engine.Waiting || want.Wait != nil {
		if got.Kind != engine.Waiting || want.Wait == nil || got.Wait != duration(w.t, want.Wait) {
			return fmt.Sprintf("got %s %v with the wait %s, want %s", got.Operation, got.Args, got.Wait, describe(want))
		}
		return ""
	}
	name := cmp.Or(got.Module, got.Operation)
	if name != want.Operation+want.Module || !w.hasArgs(got, want.Args) {
		return fmt.Sprintf("got the operation %s %v, want %s", name, got.Args, describe(want))
	}
	if file := cmp.Or(want.File, conformance.Entry); got.Span.File != file {
		return fmt.Sprintf("%s ran in the file %s, want %s", name, got.Span.File, file)
	}
	if d := want.Description; d != nil && *d != got.Description {
		return fmt.Sprintf("got the description %q, want %q", got.Description, *d)
	}
	return ""
}

func (w *world) hasArgs(ev *started, want map[string]any) bool {
	for name, v := range record(w.t, want) {
		if !reflect.DeepEqual(ev.Args[name], v) {
			return false
		}
	}
	return true
}

// take returns the script entry for an operation that started. primary is
// the value of its first argument.
func (w *world) take(operation, name string, primary any) (*conformance.Answer, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := slices.IndexFunc(w.calls, func(c *started) bool {
		return !c.answered && c.Kind == engine.Started && c.Operation == operation && reflect.DeepEqual(c.Args[name], primary)
	})
	if i < 0 {
		return nil, fmt.Errorf("no event for %s %v", operation, primary)
	}
	ev := w.calls[i]
	ev.answered = true
	i = slices.IndexFunc(w.left, func(a *conformance.Answer) bool {
		return a.Machine == "local" && a.Operation == operation && w.hasArgs(ev, a.Args)
	})
	if i < 0 {
		return nil, fmt.Errorf("the script has no answer for %s %v", operation, ev.Args)
	}
	a := w.left[i]
	w.left = slices.Delete(slices.Clone(w.left), i, i+1)
	return a, nil
}

// answer lets the time of an operation pass and returns its script entry.
// The entry is nil if the operation was ended before.
func (w *world) answer(ctx context.Context, operation, name string, primary any) (*conformance.Answer, error) {
	a, err := w.take(operation, name, primary)
	if err != nil {
		return nil, err
	}
	if a.Duration != nil {
		select {
		case <-time.After(duration(w.t, a.Duration)):
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	if a.Failure != nil {
		return a, &host.Error{Code: a.Failure.Code, Msg: cmp.Or(a.Failure.Message, "the script says so")}
	}
	return a, nil
}

func (w *world) Exec(ctx context.Context, p host.Process) (host.Exit, error) {
	cmd := make([]any, len(p.Args))
	for i, arg := range p.Args {
		cmd[i] = arg
	}
	a, err := w.answer(ctx, "exec", "cmd", cmd)
	if a == nil {
		return host.Exit{Started: ctx.Err() != nil}, err
	}
	if a.Result == nil {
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

func (w *world) ReadFile(ctx context.Context, path string) (string, error) {
	a, err := w.answer(ctx, "readfile", "path", path)
	if err != nil {
		return "", err
	}
	text, _ := a.Result["output"].(string)
	return text, nil
}

func (w *world) WriteFile(ctx context.Context, f host.File) (bool, error) {
	a, err := w.answer(ctx, "writefile", "path", f.Path)
	if err != nil {
		return false, err
	}
	changed, _ := a.Result["changed"].(bool)
	return changed, nil
}

func (w *world) Stat(ctx context.Context, path string) (host.Info, bool, error) {
	a, err := w.answer(ctx, "fs.stat", "path", path)
	if err != nil || a.Result["output"] == nil {
		return host.Info{}, false, err
	}
	return w.info(a.Result["output"]), true, nil
}

func (w *world) List(ctx context.Context, path string) ([]host.Info, error) {
	a, err := w.answer(ctx, "fs.list", "path", path)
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
