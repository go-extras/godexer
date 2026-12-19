package engine_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gopkg.in/yaml.v3"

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
	if err := eval.Secrets(p, env, record(t, c.Secrets)); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, left: c.World, machines: c.Machines, opened: make(map[string]int), dry: c.DryRun}
	e := &engine.Engine{Host: &machine{world: w, name: "local"}, Report: w.report, Open: w.open, Sessions: make(map[string]host.Machine)}
	for name, on := range c.Sessions {
		e.Sessions[name] = &machine{world: w, name: on}
	}
	var got any
	if c.DryRun {
		got, _, err = e.DryRun(ctx, p, env)
	} else {
		got, err = e.Run(ctx, p, env)
	}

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
	if p.Output != nil && got != rt.Unknown {
		got = eval.Redact(got, ir.MaskOf(p.Output))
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
	if want := value(t, v); ir.LevelOf(p.Output) != ir.Public || rt.HasUnknown(want) {
		return want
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

// world has the scripted machines of a case.
type world struct {
	t        *testing.T
	machines map[string]*conformance.Machine
	mu       sync.Mutex
	// left has the entries of the script that were not used.
	left   []*conformance.Answer
	opened map[string]int // how often a session of a machine was opened
	calls  []*conformance.Call
	// dry says that the case is a dry run. Its log has an entry at the end
	// of each operation (dry-run.md, section 10).
	dry bool
}

// report writes the events into the log, in the form of the cases.
func (w *world) report(ev engine.Event) {
	if ev.Group {
		return
	}
	switch {
	case ev.Kind == engine.Waiting:
		w.log(&conformance.Call{Wait: ev.Wait})
	case ev.Kind == engine.Started && (!w.dry || ev.Module != ""),
		ev.Kind == engine.Finished && w.dry && ev.Module == "" && ev.Result["status"] != "skipped":
		c := &conformance.Call{Machine: ev.Machine, Args: ev.Args, File: ev.Span.File, Description: &ev.Description}
		if c.Module = ev.Module; c.Module == "" {
			c.Operation = ev.Operation
		}
		if w.dry {
			w.dryRun(c, ev)
		}
		w.log(c)
	}
}

// dryRun adds the fields of a dry run to an entry of the log.
func (w *world) dryRun(c *conformance.Call, ev engine.Event) {
	c.State, c.Handler = ev.State, ev.Handler
	if ev.Handler != "" {
		c.Operation = ""
	}
	if ev.State == "unknown" {
		c.At = fmt.Sprintf("%d:%d", ev.Span.Start.Line, ev.Span.Start.Col)
	}
	if ev.Diff != nil {
		c.Diff = &conformance.Diff{Before: ev.Diff.Before, After: ev.Diff.After}
	}
	if failure, ok := errors.AsType[*eval.Error](ev.Failure); ok {
		c.Failure = &conformance.Error{Code: failure.Code}
	}
	if changed, ok := ev.Result["changed"]; ok {
		if err := c.Changed.Encode(rt.Notation(changed, types.Type{})); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *world) log(c *conformance.Call) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, c)
}

// compare checks the log.
func (w *world) compare(want []*conformance.Call) {
	w.t.Helper()
	got := w.calls
	for _, c := range want {
		if c.Interleaved != nil {
			got = w.interleaved(got, c.Interleaved)
			continue
		}
		if len(got) == 0 {
			w.t.Errorf("%s did not happen", describe(c))
			continue
		}
		if !w.fits(got[0], c) {
			w.t.Errorf("got %s, want %s", describe(got[0]), describe(c))
		}
		got = got[1:]
	}
	for _, c := range got {
		w.t.Errorf("unexpected: %s", describe(c))
	}
}

// interleaved takes the entries of sequences that ran at the same time from
// the start of the log.
func (w *world) interleaved(got []*conformance.Call, sequences [][]*conformance.Call) []*conformance.Call {
	w.t.Helper()
	sequences = slices.Clone(sequences)
	for len(got) > 0 {
		i := slices.IndexFunc(sequences, func(s []*conformance.Call) bool { return len(s) > 0 && w.fits(got[0], s[0]) })
		if i < 0 {
			break
		}
		sequences[i] = sequences[i][1:]
		got = got[1:]
	}
	for _, s := range sequences {
		for _, c := range s {
			w.t.Errorf("%s did not happen in its sequence", describe(c))
		}
	}
	return got
}

func describe(c *conformance.Call) string {
	switch {
	case c.Wait != nil:
		return fmt.Sprintf("the wait %v", c.Wait)
	case c.Open != "":
		return "open " + c.Open
	case c.Close != "":
		return "close " + c.Close
	}
	text := ""
	if c.Description != nil {
		text = *c.Description
	}
	var changed any
	_ = c.Changed.Decode(&changed)
	dry := fmt.Sprintf(" state=%q changed=%v at=%q handler=%q", c.State, changed, c.At, c.Handler)
	if c.Diff != nil {
		dry += fmt.Sprintf(" diff=%v/%q", c.Diff.Before, c.Diff.After)
	}
	if c.Failure != nil {
		dry += " failure=" + c.Failure.Code
	}
	return fmt.Sprintf("%s %v on %q in %q (%s)%s", c.Operation+c.Module, c.Args, c.Machine, c.File, text, dry)
}

// fits reports whether an entry of the log is the expected one.
func (w *world) fits(got, want *conformance.Call) bool {
	w.t.Helper()
	if want.Wait != nil || got.Wait != nil {
		return want.Wait != nil && got.Wait == duration(w.t, want.Wait)
	}
	if want.Machine != "" && want.Machine != got.Machine || want.Description != nil && *want.Description != *got.Description {
		return false
	}
	if got.Open != want.Open || got.Close != want.Close || got.Operation != want.Operation || got.Module != want.Module {
		return false
	}
	if w.dry && !w.fitsDryRun(got, want) {
		return false
	}
	return got.File == "" || got.File == cmp.Or(want.File, conformance.Entry) && includes(got.Args, record(w.t, want.Args))
}

// fitsDryRun compares the keys of a dry run (dry-run.md, section 10).
func (w *world) fitsDryRun(got, want *conformance.Call) bool {
	if got.Module != "" {
		return true // the state of a module invocation is not compared
	}
	if got.State != want.State || got.Handler != want.Handler || want.At != "" && got.At != want.At {
		return false
	}
	if want.Changed.Kind != 0 && !reflect.DeepEqual(w.node(&got.Changed), w.node(&want.Changed)) {
		return false
	}
	if (got.Failure == nil) != (want.Failure == nil) || got.Failure != nil && got.Failure.Code != want.Failure.Code {
		return false
	}
	return got.Operation != "writefile" || reflect.DeepEqual(got.Diff, want.Diff)
}

// node reads a value of the notation from a node.
func (w *world) node(n *yaml.Node) any {
	var v any
	if n.Kind == 0 {
		return rt.Missing
	}
	if err := n.Decode(&v); err != nil {
		w.t.Fatal(err)
	}
	return value(w.t, v)
}

// includes reports whether got has all the values of want.
func includes(got, want map[string]any) bool {
	for name, v := range want {
		if !reflect.DeepEqual(got[name], v) {
			return false
		}
	}
	return true
}

// open opens a session to the scripted machine with these settings.
func (w *world) open(_ context.Context, s host.Settings) (host.Machine, error) {
	for name, m := range w.machines {
		via := ""
		if s.Via != nil {
			via = s.Via.Name()
		}
		if m.Type != s.Type || m.Via != via || !includes(s.Values, record(w.t, m.Settings)) {
			continue
		}
		w.log(&conformance.Call{Open: name})
		return w.opening(name, m)
	}
	w.t.Errorf("no machine has the settings %v", s)
	return nil, &host.Error{Code: diag.HostUnreachable, Msg: "no machine"}
}

// opening is the next try to open a scripted machine.
func (w *world) opening(name string, m *conformance.Machine) (host.Machine, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := w.opened[name]
	w.opened[name]++
	if i < len(m.Open) && m.Open[i].Failure != nil {
		return nil, &host.Error{Code: m.Open[i].Failure.Code, Msg: "the script says so"}
	}
	return &machine{world: w, name: name}, nil
}

// machine is a session to a scripted machine.
type machine struct {
	*world
	name string
	dead bool // the script broke the connection
}

func (m *machine) Name() string { return m.name }

func (m *machine) Alive() bool { return !m.dead }

func (m *machine) Close() error {
	if !m.dead {
		m.log(&conformance.Call{Close: m.name})
	}
	return nil
}

// take returns the script entry for an operation. args has the arguments
// that reached the machine.
func (m *machine) take(operation string, args map[string]any) (*conformance.Answer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.left, func(a *conformance.Answer) bool {
		want := record(m.t, a.Args)
		maps.DeleteFunc(want, func(name string, _ any) bool { // the engine keeps some arguments to itself
			_, sent := args[name]
			return !sent
		})
		return a.Machine == m.name && a.Operation == operation && includes(args, want)
	})
	if i < 0 {
		return nil, fmt.Errorf("the script has no answer for %s %v on %s", operation, args, m.name)
	}
	a := m.left[i]
	m.left = slices.Delete(slices.Clone(m.left), i, i+1)
	return a, nil
}

// answer lets the time of an operation pass and returns its script entry.
// The entry is nil if the operation was ended before.
func (m *machine) answer(ctx context.Context, operation string, args map[string]any) (*conformance.Answer, error) {
	a, err := m.take(operation, args)
	if err != nil {
		return nil, err
	}
	if a.Duration != nil {
		select {
		case <-time.After(duration(m.t, a.Duration)):
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
	}
	if a.Failure != nil {
		m.dead = a.Failure.Code == diag.ConnectionLost
		return a, &host.Error{Code: a.Failure.Code, Msg: cmp.Or(a.Failure.Message, "the script says so")}
	}
	return a, nil
}

func (m *machine) Exec(ctx context.Context, p host.Process) (host.Exit, error) {
	cmd, env := make([]any, len(p.Args)), make(map[string]any)
	for i, arg := range p.Args {
		cmd[i] = arg
	}
	for name, v := range p.Env {
		env[name] = v
	}
	a, err := m.answer(ctx, "exec", map[string]any{"cmd": cmd, "env": env, "stdin": p.Stdin, "workdir": p.Dir})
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

func (m *machine) ReadFile(ctx context.Context, path string) (string, error) {
	a, err := m.answer(ctx, "readfile", map[string]any{"path": path})
	if err != nil {
		return "", err
	}
	text, _ := a.Result["output"].(string)
	return text, nil
}

func (m *machine) WriteFile(ctx context.Context, f host.File) (bool, error) {
	args := map[string]any{"path": f.Path, "content": f.Content, "permissions": nil}
	if f.Permissions != nil {
		args["permissions"] = int64(*f.Permissions)
	}
	a, err := m.answer(ctx, "writefile", args)
	if err != nil {
		return false, err
	}
	changed, _ := a.Result["changed"].(bool)
	return changed, nil
}

func (m *machine) Stat(ctx context.Context, path string) (host.Info, bool, error) {
	a, err := m.answer(ctx, "fs.stat", map[string]any{"path": path})
	if err != nil || a.Result["output"] == nil {
		return host.Info{}, false, err
	}
	return m.info(a.Result["output"]), true, nil
}

func (m *machine) List(ctx context.Context, path string) ([]host.Info, error) {
	a, err := m.answer(ctx, "fs.list", map[string]any{"path": path})
	if err != nil {
		return nil, err
	}
	var out []host.Info
	for _, v := range a.Result["output"].([]any) {
		out = append(out, m.info(v))
	}
	return out, nil
}

func (m *machine) info(v any) host.Info {
	fields := value(m.t, v).(map[string]any)
	out := host.Info{Permissions: int(fields["permissions"].(int64))}
	out.Name, _ = fields["name"].(string)
	out.Path, _ = fields["path"].(string)
	out.Kind, _ = fields["kind"].(string)
	out.Size, _ = fields["size"].(int64)
	out.Modified, _ = fields["modified"].(time.Time)
	return out
}
