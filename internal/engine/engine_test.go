package engine_test

import (
	"context"
	"errors"
	"testing"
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
	}{
		{"deadline", 50 * time.Millisecond, diag.Timeout, []string{"message", "sleep"}},
		{"canceled", 0, diag.Canceled, []string{"message"}},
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
			c.Assert(last["status"], qt.Equals, "failed")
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
		{"deadline during the output", slow{}, diag.Timeout, "context deadline exceeded", "completed"},
		{"error without a code", slow{err: errors.New("broken")}, "", "broken", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			p := load(t, conformance.Program{Source: "readfile \"a\" as a:\n    output: len(result.output)\n"})
			env, err := eval.Bind(p, nil)
			c.Assert(err, qt.IsNil)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
			defer cancel()
			var last map[string]any
			e := &engine.Engine{Host: tt.machine, Report: func(ev engine.Event) { last = ev.Result }}
			_, err = e.Run(ctx, p, env)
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
