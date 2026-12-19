package debugger

// This test is white-box: the editor can read a scope after the hook has
// released the step only in a race, which a test of the protocol cannot
// time.

import (
	"context"
	"io"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
)

func TestHook_KeepsTheScopeOfTheStop(t *testing.T) {
	x := &ir.Var{Name: "x", Type: types.Of(types.Int)}
	y := &ir.Var{Name: "y", Type: types.Of(types.Int)}
	tests := []struct {
		name    string
		release func(a *adapter, cancel context.CancelFunc)
	}{
		{name: "the run is canceled", release: func(_ *adapter, cancel context.CancelFunc) { cancel() }},
		{name: "the editor ends the session", release: func(a *adapter, _ context.CancelFunc) { a.end() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			outer := eval.NewEnv(nil)
			outer.Set(x, int64(1))
			env := eval.NewEnv(outer)
			a := &adapter{out: io.Discard, ending: make(chan struct{}), stopOnEntry: true}
			ctx, cancel := context.WithCancel(c.Context())
			defer cancel()
			done := make(chan struct{})
			go func() {
				defer close(done)
				a.hook(ctx, &engine.Stop{Frames: []engine.Frame{{Kind: engine.FrameScenario, Name: "main.gdx"}}, Env: env})
			}()
			p := waitPaused(c, a)
			tt.release(a, cancel)
			<-done
			// What the run does after the hook returns.
			outer.Set(x, int64(2))
			env.Set(y, int64(3))

			f, ok := p.frameOf(1)
			c.Assert(ok, qt.IsTrue)
			got := make(map[string]any)
			for _, v := range values(f.env) {
				got[v.Name] = f.env.Get(v)
			}
			c.Assert(got, qt.DeepEquals, map[string]any{"x": int64(1)})
		})
	}
}

// waitPaused waits until the hook pauses the step.
func waitPaused(c *qt.C, a *adapter) *paused {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		p := a.paused
		a.mu.Unlock()
		if p != nil {
			return p
		}
		time.Sleep(time.Millisecond)
	}
	c.Fatal("the hook did not pause")
	return nil
}
