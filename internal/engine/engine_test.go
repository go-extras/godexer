package engine_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
)

// The checker accepts an operation only if the engine can run it.
func TestEngine_HasEveryOperation(t *testing.T) {
	for name := range contract.Commands() {
		_, diags := check.Check(conformance.Entry, conformance.Program{Source: name + " \"a\"\n"}.Read)
		rejected := len(diags) > 0 && diags[0].Code == diag.NotSupported
		if engine.Supports(name) == rejected {
			t.Errorf("%s: the engine supports it: %t, the checker rejects it: %t", name, engine.Supports(name), rejected)
		}
	}
}

func TestEngine_Canceled(t *testing.T) {
	const source = "message \"a\"\n\nsleep 1h as pause\n\nmessage \"b\"\n"
	tests := []struct {
		name  string
		limit time.Duration // 0 to cancel at the first message
		code  string
		ran   []string
		last  string // the status of the last operation
	}{
		{"time limit of the run", 50 * time.Millisecond, diag.Canceled, []string{"message", "sleep"}, "failed"},
		{"canceled", 0, diag.Canceled, []string{"message"}, "success"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p := load(t, conformance.Program{Source: source})
			env, err := eval.Bind(p, nil)
			c.Assert(err, qt.IsNil)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			if tt.limit > 0 {
				var stop context.CancelFunc
				ctx, stop = context.WithTimeout(ctx, tt.limit)
				defer stop()
			}
			var ran []string
			var last map[string]any
			e := &engine.Engine{Host: host.Local{}, Report: func(ev engine.Event) {
				if ev.Kind == engine.Finished {
					last = ev.Result
					return
				}
				ran = append(ran, ev.Operation)
				if tt.limit == 0 {
					cancel(errors.New("stop"))
				}
			}}
			_, err = e.Run(ctx, p, env)
			failure, ok := errors.AsType[*eval.Error](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(failure.Code, qt.Equals, tt.code)
			c.Assert(failure.Span.Start.String(), qt.Equals, "3:1")
			c.Assert(ran, qt.DeepEquals, tt.ran)
			c.Assert(last["status"], qt.Equals, tt.last)
			c.Assert(last["changed"], qt.Equals, false)
		})
	}
}

// A module that fails at its output has ended its steps, and the deadline
// covers the output too.
func TestEngine_ModuleOutput(t *testing.T) {
	tests := []struct{ name, module, code, at string }{
		{"error", "param n: int = 0\n\noutput: 1 / n\n", diag.DivisionByZero, "3:11"},
		{"canceled", "message \"a\"\n\noutput: 1\n", diag.Canceled, "3:1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p := load(t, conformance.Program{Files: map[string]string{
				conformance.Entry: "import \"./lib.gdx\" as lib\n\nlib as r\n", "lib.gdx": tt.module,
			}})
			env, err := eval.Bind(p, nil)
			c.Assert(err, qt.IsNil)
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			var last map[string]any
			e := &engine.Engine{Host: host.Local{}, Report: func(ev engine.Event) {
				last = ev.Result
				if ev.Kind == engine.Finished && ev.Operation == "message" {
					cancel(errors.New("stop"))
				}
			}}
			_, err = e.Run(ctx, p, env)
			failure, ok := errors.AsType[*eval.Error](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(failure.Code, qt.Equals, tt.code)
			c.Assert(failure.Span.Start.String(), qt.Equals, tt.at)
			c.Assert(last["outcome"], qt.Equals, "completed")
			_, published := last["output"]
			c.Assert(published, qt.IsFalse)
		})
	}
}

// slow is a machine that ends an operation after the deadline.
type slow struct {
	host.Local
	err error
}

func (m slow) ReadFile(ctx context.Context, _ string) (string, error) {
	if m.err == nil {
		<-ctx.Done()
	}
	return "text", m.err
}

func TestEngine_Failures(t *testing.T) {
	tests := []struct {
		name    string
		machine host.Host
		code    string
		msg     string
		outcome string
	}{
		{"deadline during the output", slow{}, diag.Timeout, "the deadline has passed", "completed"},
		{"error without a code", slow{err: errors.New("broken")}, diag.OperationFailed, "broken", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p := load(t, conformance.Program{Source: "readfile \"a\":\n    policy:\n        timeout: 20ms\n    output: len(result.output)\n"})
			env, err := eval.Bind(p, nil)
			c.Assert(err, qt.IsNil)
			var last map[string]any
			e := &engine.Engine{Host: tt.machine, Report: func(ev engine.Event) { last = ev.Result }}
			_, err = e.Run(t.Context(), p, env)
			failure, ok := errors.AsType[*eval.Error](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(failure.Code, qt.Equals, tt.code)
			c.Assert(failure.Message, qt.Equals, tt.msg)
			c.Assert(last["outcome"], qt.Equals, tt.outcome)
			_, published := last["output"]
			c.Assert(published, qt.IsFalse)
		})
	}
}

// Iterations start in the order of the collection, also if they run at the
// same time.
func TestEngine_StartOrder(t *testing.T) {
	c := qt.New(t)
	p := load(t, conformance.Program{Source: "message \"x\":\n    each: n in split(\"a b c d e f g h i j k l\", \" \")\n    concurrency: 4\n"})
	env, err := eval.Bind(p, nil)
	c.Assert(err, qt.IsNil)
	var got, want []int
	e := &engine.Engine{Report: func(ev engine.Event) {
		if ev.Kind == engine.Started {
			want = append(want, len(got))
			got = append(got, ev.Index)
		}
	}}
	_, err = e.Run(t.Context(), p, env)
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.HasLen, 12)
	c.Assert(got, qt.DeepEquals, want)
}

// A second request to cancel ends the hooks that clean up.
func TestEngine_Abort(t *testing.T) {
	const source = "sleep 1h:\n    always:\n        sleep 20s\n        message \"never\"\n"
	synctest.Test(t, func(t *testing.T) {
		c := qt.New(t)
		p := load(t, conformance.Program{Source: source})
		env, err := eval.Bind(p, nil)
		c.Assert(err, qt.IsNil)
		ctx, cancel := context.WithCancel(t.Context())
		abort := make(chan struct{})
		time.AfterFunc(time.Second, cancel)
		time.AfterFunc(3*time.Second, func() { close(abort) })
		var ran []string
		e := &engine.Engine{Abort: abort, Report: func(ev engine.Event) {
			if ev.Kind == engine.Started {
				ran = append(ran, ev.Operation)
			}
		}}
		start := time.Now()
		_, err = e.Run(ctx, p, env)
		failure, ok := errors.AsType[*eval.Error](err)
		c.Assert(ok, qt.IsTrue)
		c.Assert(failure.Code, qt.Equals, diag.Canceled)
		c.Assert(failure.Span.Start.String(), qt.Equals, "1:1")
		c.Assert(ran, qt.DeepEquals, []string{"sleep", "sleep"})
		c.Assert(time.Since(start), qt.Equals, 3*time.Second)
	})
}
