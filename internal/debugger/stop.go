package debugger

import (
	"context"
	"path/filepath"
	"strconv"

	"github.com/google/go-dap"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// mode says where the run stops next, besides breakpoints and pauses.
type mode uint8

const (
	run  mode = iota // at a breakpoint only
	into             // at the next step
	over             // at the next step in the same frame or an outer one
	out              // at the next step in an outer frame
)

// paused is a step that waits for the editor.
type paused struct {
	frames []frame
	resume chan mode
}

// frame is a frame of the stack trace that the editor sees.
type frame struct {
	name string
	span diag.Span
	env  *eval.Env
}

// ref is what a variable reference stands for: the values of a scope, or
// the elements of a value.
type ref struct {
	env   *eval.Env // nil for a value
	value any
	typ   types.Type
}

// hook is Engine.Debug. It pauses the step if a breakpoint, a pause or the
// stepping asks for it, and waits until the editor resumes the run.
func (a *adapter) hook(ctx context.Context, s *engine.Stop) {
	a.gate.Lock()
	defer a.gate.Unlock()
	reason, hit := a.decide(s)
	if reason == "" {
		return
	}
	p := &paused{frames: framesOf(s), resume: make(chan mode, 1)}
	a.mu.Lock()
	a.paused, a.refs = p, nil
	a.mu.Unlock()
	a.send(&dap.StoppedEvent{Event: event("stopped"), Body: dap.StoppedEventBody{
		Reason: reason, ThreadId: threadID, AllThreadsStopped: true, HitBreakpointIds: hit,
	}})
	next := run
	select {
	case next = <-p.resume:
	case <-ctx.Done():
	case <-a.ending:
	}
	a.mu.Lock()
	a.paused, a.refs = nil, nil
	a.mode, a.depth = next, depthOf(s)
	a.mu.Unlock()
}

// decide tells why the run stops before a step, or "" if it does not.
func (a *adapter) decide(s *engine.Stop) (reason string, hit []int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	select {
	case <-a.ending:
		return "", nil
	default:
	}
	if a.pauseNext {
		a.pauseNext = false
		return "pause", nil
	}
	if a.stopOnEntry {
		a.stopOnEntry, a.mode = false, run
		return "entry", nil
	}
	if hit = a.hits(s); len(hit) > 0 {
		return "breakpoint", hit
	}
	depth := depthOf(s)
	if a.mode == into || a.mode == over && depth <= a.depth || a.mode == out && depth < a.depth {
		return "step", nil
	}
	return "", nil
}

// hits returns the breakpoints on the line of a step whose conditions are
// true. A condition that cannot be evaluated counts as true, and the
// editor is told why.
func (a *adapter) hits(s *engine.Stop) []int {
	file, ok := a.paths[s.Span.File]
	if !ok {
		file = canonical(a.target.Path(s.Span.File))
		a.paths[s.Span.File] = file
	}
	var out []int
	for _, b := range a.breakpoints[file] {
		if b.line != s.Span.Start.Line {
			continue
		}
		if b.condition != "" {
			v, err := evaluate(b.condition, s.Env, &boolType)
			if err != nil {
				a.console("stderr", "the condition of the breakpoint at "+s.Span.String()+": "+err.Error()+"\n")
			} else if yes, _ := v.(bool); !yes {
				continue
			}
		}
		out = append(out, b.id)
	}
	return out
}

var boolType = types.Of(types.Bool)

// depthOf returns the depth of a stop for the stepping. A stop before an
// iteration belongs to the frame of the repeated step, so that step over
// goes from one iteration to the next and from the step before to the
// first iteration.
func depthOf(s *engine.Stop) int {
	if s.Iteration {
		return len(s.Frames) - 1
	}
	return len(s.Frames)
}

// resume lets the paused step go on.
func (a *adapter) resume(next mode) {
	a.mu.Lock()
	p := a.paused
	a.mu.Unlock()
	if p == nil {
		return
	}
	select {
	case p.resume <- next:
	default: // already resumed
	}
}

// framesOf returns the stack trace of a stop, the innermost frame first.
// Each logical frame shows the place where it is: the step for the
// innermost one, and the step that opened the next inner one for the
// others. The scopes are copies: the engine changes its own after the
// hook returns, while the editor can still read them.
func framesOf(s *engine.Stop) []frame {
	out := make([]frame, len(s.Frames))
	at, env := s.Span, s.Env
	for i, f := range s.Frames {
		out[i] = frame{name: frameName(&f), span: at, env: env.Copy()}
		at, env = f.Span, f.Caller
	}
	return out
}

func frameName(f *engine.Frame) string {
	switch f.Kind {
	case engine.FrameScenario:
		return "scenario " + f.Name
	case engine.FrameIteration:
		if f.Key != "" {
			return "iteration [" + strconv.Quote(f.Key) + "]"
		}
		return "iteration [" + strconv.Itoa(f.Index) + "]"
	case engine.FrameGroup:
		if f.Name == "group" {
			return "group"
		}
		return "group " + strconv.Quote(f.Name)
	case engine.FrameHandler:
		return "handler " + f.Name
	}
	return f.Name // an invocation by its head, a case, a hook
}

// current returns the paused step, or answers the request with an error.
func (a *adapter) current(r *dap.Request) *paused {
	a.mu.Lock()
	p := a.paused
	a.mu.Unlock()
	if p == nil {
		a.fail(r, "the scenario is running")
	}
	return p
}

func (a *adapter) stackTrace(r *dap.StackTraceRequest) {
	p := a.current(&r.Request)
	if p == nil {
		return
	}
	list := make([]dap.StackFrame, len(p.frames))
	for i, f := range p.frames {
		path := a.target.Path(f.span.File)
		list[i] = dap.StackFrame{
			Id: i + 1, Name: f.name, Line: f.span.Start.Line, Column: f.span.Start.Col,
			Source: &dap.Source{Name: filepath.Base(path), Path: path},
		}
	}
	a.send(&dap.StackTraceResponse{Response: response(&r.Request), Body: dap.StackTraceResponseBody{
		StackFrames: list, TotalFrames: len(list),
	}})
}

// frameOf returns the frame of an identifier, or the innermost one for 0.
func (p *paused) frameOf(id int) (frame, bool) {
	if id == 0 {
		id = 1
	}
	if id < 1 || id > len(p.frames) {
		return frame{}, false
	}
	return p.frames[id-1], true
}

func (a *adapter) scopes(r *dap.ScopesRequest) {
	p := a.current(&r.Request)
	if p == nil {
		return
	}
	f, ok := p.frameOf(r.Arguments.FrameId)
	if !ok || f.env == nil {
		a.fail(&r.Request, "there is no frame "+strconv.Itoa(r.Arguments.FrameId))
		return
	}
	id := a.reference(ref{env: f.env})
	a.send(&dap.ScopesResponse{Response: response(&r.Request), Body: dap.ScopesResponseBody{
		Scopes: []dap.Scope{{Name: "Values", PresentationHint: "locals", VariablesReference: id}},
	}})
}

// reference returns a new variable reference.
func (a *adapter) reference(x ref) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.refs = append(a.refs, x)
	return len(a.refs)
}

// expandable returns a reference for the elements of a value, or 0 if it
// has none.
func (a *adapter) expandable(v any, t types.Type) int {
	if len(children(v, t)) == 0 {
		return 0
	}
	return a.reference(ref{value: v, typ: t})
}

func (a *adapter) variables(r *dap.VariablesRequest) {
	if a.current(&r.Request) == nil {
		return
	}
	a.mu.Lock()
	id := r.Arguments.VariablesReference
	var x ref
	ok := id >= 1 && id <= len(a.refs)
	if ok {
		x = a.refs[id-1]
	}
	a.mu.Unlock()
	if !ok {
		a.fail(&r.Request, "the variable reference "+strconv.Itoa(id)+" is not valid")
		return
	}
	list := make([]dap.Variable, 0)
	if x.env != nil {
		for _, v := range values(x.env) {
			value := shown(v, x.env.Get(v))
			list = append(list, dap.Variable{
				Name: v.Name, Value: display(value), Type: typeName(v.Type), EvaluateName: v.Name,
				VariablesReference: a.expandable(value, v.Type),
			})
		}
	} else {
		for _, c := range children(x.value, x.typ) {
			list = append(list, dap.Variable{
				Name: c.name, Value: display(c.value), Type: typeName(c.typ),
				VariablesReference: a.expandable(c.value, c.typ),
			})
		}
	}
	a.send(&dap.VariablesResponse{Response: response(&r.Request), Body: dap.VariablesResponseBody{Variables: list}})
}

func (a *adapter) evaluate(r *dap.EvaluateRequest) {
	p := a.current(&r.Request)
	if p == nil {
		return
	}
	f, ok := p.frameOf(r.Arguments.FrameId)
	if !ok || f.env == nil {
		a.fail(&r.Request, "there is no frame "+strconv.Itoa(r.Arguments.FrameId))
		return
	}
	x, v, err := compute(r.Arguments.Expression, f.env, nil)
	if err != nil {
		a.fail(&r.Request, err.Error())
		return
	}
	t := x.Base().Type
	if ir.LevelOf(x) != ir.Public {
		v = rt.Redacted
	}
	a.send(&dap.EvaluateResponse{Response: response(&r.Request), Body: dap.EvaluateResponseBody{
		Result: display(v), Type: typeName(t), VariablesReference: a.expandable(v, t),
	}})
}

// evaluate checks and evaluates an expression in a scope.
func evaluate(src string, env *eval.Env, want *types.Type) (any, error) {
	_, v, err := compute(src, env, want)
	return v, err
}

// compute checks an expression in a scope and evaluates it. The evaluation
// has no effect outside: an expression performs no operation.
func compute(src string, env *eval.Env, want *types.Type) (ir.Expr, any, error) {
	x, diags := check.Expr("expression", src, values(env), want)
	if err := diags.Err(); err != nil {
		return nil, nil, err
	}
	v, err := eval.Eval(x, env)
	if err != nil {
		return nil, nil, err
	}
	return x, v, nil
}
