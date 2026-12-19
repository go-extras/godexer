package engine

import (
	"context"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
)

// FrameKind names a logical execution frame (gdx.md, section 28.3).
type FrameKind string

// The kinds of frames that the engine reports.
const (
	FrameScenario   FrameKind = "scenario"   // the entry file
	FrameInvocation FrameKind = "invocation" // a module invocation
	FrameGroup      FrameKind = "group"
	FrameCase       FrameKind = "case"      // the chosen case of a match step
	FrameIteration  FrameKind = "iteration" // one element of a collection
	FrameHandler    FrameKind = "handler"
	FrameHook       FrameKind = "hook" // "on failure" or "always"
)

// Frame is a logical execution frame.
type Frame struct {
	Kind FrameKind
	// Name is the description or the head of a group or of an invocation,
	// the name of a handler or of a hook, or the name of the entry file.
	Name string
	// Span is the place that opened the frame: the head of the step, the
	// name of a handler, or the start of the entry file.
	Span diag.Span
	// Index and Key identify an iteration: Index is -1 for another frame,
	// Key is the key of a map element, or "".
	Index int
	Key   string
	// Caller is the scope at Span in the enclosing frame; nil for the
	// scenario. Read it only while the engine waits for Engine.Debug.
	Caller *eval.Env
}

// Stop is a place where a debugger can pause a run: just before a step.
type Stop struct {
	Span diag.Span // the head of the step, or the first name of a block of values
	// Frames are the logical frames around the step, the innermost first.
	// The last one is the scenario.
	Frames []Frame
	// Env is the scope of the step. Read it only while Engine.Debug runs;
	// the engine does not change it then.
	Env *eval.Env
	// Iteration is set before an iteration of a repeated step. Frames[0] is
	// then the frame of the iteration, and Env has its variables. A
	// repeated step stops before each iteration and not before the step.
	Iteration bool
}

// frames is a stack of frames in a context.
type frames struct {
	Frame
	outer *frames
}

type framesKey struct{}

// enterFrame returns a context with one more frame. Without a debugger it
// returns ctx.
func (r *run) enterFrame(ctx context.Context, f *Frame) context.Context {
	if r.Debug == nil {
		return ctx
	}
	outer, _ := ctx.Value(framesKey{}).(*frames)
	return context.WithValue(ctx, framesKey{}, &frames{Frame: *f, outer: outer})
}

// stop calls the debugger before a step. A repeated step stops before
// each iteration instead.
func (r *run) stop(ctx context.Context, s ir.Step, env *eval.Env) {
	if r.Debug == nil || repeated(s) {
		return
	}
	at := spanOf(s)
	if let, ok := s.(*ir.Let); ok && len(let.Vars) > 0 {
		at = let.Vars[0].Span
	}
	r.Debug(ctx, &Stop{Span: at, Frames: framesIn(ctx), Env: env})
}

// stopIteration calls the debugger before an iteration of a repeated step.
// ctx has the frame of the iteration and env its variables.
func (r *run) stopIteration(ctx context.Context, x *ir.Execution, env *eval.Env) {
	if r.Debug == nil {
		return
	}
	r.Debug(ctx, &Stop{Span: x.Span, Frames: framesIn(ctx), Env: env, Iteration: true})
}

// framesIn returns the frames of a context, the innermost first.
func framesIn(ctx context.Context) []Frame {
	var list []Frame
	for f, _ := ctx.Value(framesKey{}).(*frames); f != nil; f = f.outer {
		list = append(list, f.Frame)
	}
	return list
}

// repeated reports whether a step runs once for each element of a
// collection.
func repeated(s ir.Step) bool {
	switch s := s.(type) {
	case *ir.Op:
		return s.Each != nil
	case *ir.Group:
		return s.Each != nil
	}
	return false
}

// enter returns the context of the steps of a group or of a module.
func (s *execution) enter(ctx context.Context) context.Context {
	if s.Debug == nil {
		return ctx
	}
	f := &Frame{Kind: FrameGroup, Name: s.event.Description, Span: s.Span, Index: -1, Caller: s.env}
	if o, ok := s.body.(*operation); ok {
		if o.op.Module == nil {
			return ctx
		}
		f.Kind = FrameInvocation
	}
	if f.Name == "" {
		f.Name = s.Name
	}
	return s.enterFrame(ctx, f)
}

// iteration returns the context of one iteration of a repeated step.
func (r *run) iteration(ctx context.Context, x *ir.Execution, i int, key any, env *eval.Env) context.Context {
	if r.Debug == nil {
		return ctx
	}
	f := &Frame{Kind: FrameIteration, Name: x.Name, Span: x.Span, Index: i, Caller: env}
	f.Key, _ = key.(string)
	return r.enterFrame(ctx, f)
}
