// Package engine runs checked scenarios (execution.md and operations.md).
package engine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// Engine runs scenarios.
type Engine struct {
	// Host is the machine that runs the engine.
	Host host.Machine
	// Sessions has machines for the sessions that the scenario requires. A
	// session that has none gets Host if its type accepts that.
	Sessions map[string]host.Machine
	// Open opens the connection of a session. If it is nil, the engine uses
	// host.Open.
	Open func(ctx context.Context, s host.Settings) (host.Machine, error)
	// Report gets the events of a run, one at a time. It can be nil.
	Report func(Event)
	// Sleep waits. If it is nil, the engine uses the clock of the system.
	Sleep func(ctx context.Context, d time.Duration) error
	// Cleanup is the time that hooks have after the run was canceled, or
	// after the deadline of an invocation around them. Zero means 30 seconds.
	Cleanup time.Duration
	// Abort ends the cleanup of a canceled run when it is closed. It can be
	// nil.
	Abort <-chan struct{}
	// Debug is called before every step, by the goroutine that runs the
	// step, which waits until Debug returns (gdx.md, section 28.7). Steps
	// that run at the same time can call it at the same time. It can be nil;
	// a run without it has no frames to keep.
	Debug func(ctx context.Context, s *Stop)
	// Resume continues an earlier run from its record; nil for a run from the
	// beginning (resume.md). A dry run cannot continue a run.
	Resume *Resume
}

// EventKind says what happened.
type EventKind uint8

// The kinds of events.
const (
	Started  EventKind = iota // a try of an operation starts, or a group
	Waiting                   // the engine waits before the next try
	Finished                  // an operation or a group ended or was skipped
	Opening                   // a try to open a session starts
	Closed                    // a session was closed
)

// Event is something that happened during a run.
type Event struct {
	Kind EventKind
	// Operation is the name of the operation, the head of a module
	// invocation, or "group".
	Operation string
	// Module is the name of the file that a module invocation runs, or "".
	Module string
	// Group marks the events of a group.
	Group       bool
	Span        diag.Span // the head of the step
	Description string    // "" if the step has none
	// Index is the place of the iteration in the collection, or -1 if the
	// step is not repeated. Key is the key if the collection is a map.
	Index int
	Key   string
	// Depth is the number of groups, module invocations and hooks around
	// the step: 0 for a step of the scenario itself.
	Depth int
	// Attempt is the number of the try, starting at 1, or 0 if there was none.
	Attempt int
	Wait    time.Duration // Waiting only
	// Args has the arguments, or the parameters of a module. Sensitive values
	// in Args and Result are rt.Redacted.
	Args   map[string]any
	Result map[string]any // Finished only
	// Session is the name of the session that is opened or closed, or whose
	// opening is tried again. It is "" for the events of a step.
	Session string
	// Machine names the machine that an operation of "host" works on, or that
	// of a closed session.
	Machine string
	Err     error // Closed only: why the session could not be closed

	// The fields of a dry run (dry-run.md, section 9.1). State is "planned"
	// or "unknown" at the end of a step in that state, and "" otherwise.
	// Handler names a handler in the state unknown. Failure is the failure
	// of an operation that the dry run let pass.
	State   string
	Diff    *Diff
	Handler string
	Failure error

	// In has the executions around the step (resume.md, section 3).
	In []Location
	// At the end of a step: Tolerated says that allowFail covered its
	// failure, and Repeatable that the operation is safe to perform again
	// (resume.md, section 8.2).
	Tolerated, Repeatable bool
	// The fields of a resumed run (resume.md, section 10). Taken says that
	// the result came from the record, and Done that a step with an unknown
	// outcome counts as done. Undecided says that the step failed with
	// GDX5401 itself. Anew says that nothing inside the execution was taken:
	// it is a performed operation, or a group or a module invocation that
	// started again.
	Taken, Done, Undecided, Anew bool
}

// Diff is the old and the new content of a file that a dry run compared.
type Diff struct {
	Before *string // nil if a run creates the file
	After  string
}

// Run runs a scenario. env has the values of its parameters and its secrets,
// which eval.Bind and eval.Secrets set. The result is the output of the
// scenario, or rt.Missing if it publishes nothing. An error is an
// *eval.Error, or says that a required session has no machine.
func (e *Engine) Run(ctx context.Context, p *ir.Program, env *eval.Env) (any, error) {
	out, _, err := e.run(ctx, p, env, false)
	return out, err
}

// DryRun goes through a scenario without changing a machine (dry-run.md). It
// tells whether work is left: whether a step is planned or unknown. The
// output can be rt.Unknown or hold it.
func (e *Engine) DryRun(ctx context.Context, p *ir.Program, env *eval.Env) (out any, left bool, err error) {
	if e.Resume != nil {
		return rt.Missing, false, errors.New("a dry run cannot continue an earlier run")
	}
	env.AllowUnknown()
	return e.run(ctx, p, env, true)
}

func (e *Engine) run(ctx context.Context, p *ir.Program, env *eval.Env, dry bool) (any, bool, error) {
	r := &run{Engine: e, dry: dry}
	if e.Resume != nil {
		env.AllowNotKept()
	}
	if err := r.bindSessions(p, env); err != nil {
		return rt.Missing, false, err
	}
	ctx = r.enterFrame(ctx, &Frame{Kind: FrameScenario, Name: p.Name, Span: diag.Span{File: p.Name}, Index: -1})
	ctx, stop := e.cleanable(ctx, nil)
	defer stop()
	sum, out, err := r.program(ctx, p, env, true)
	return out, sum.left, err
}

// Machines names the machines of the required sessions of the entry
// scenario, by the names of the sessions (command-line.md, "History").
func (e *Engine) Machines(p *ir.Program) map[string]string {
	out := make(map[string]string)
	for _, n := range p.Needs {
		if n.Session == "" {
			continue
		}
		if m := e.Sessions[n.Var.Name]; m != nil {
			out[n.Var.Name] = m.Name()
		} else if e.Host != nil {
			out[n.Var.Name] = e.Host.Name()
		}
	}
	return out
}

// bindSessions gives the required sessions of the entry scenario their
// machines (sessions.md, section 3).
func (r *run) bindSessions(p *ir.Program, env *eval.Env) error {
	for _, n := range p.Needs {
		if n.Session == "" {
			continue
		}
		m := r.Sessions[n.Var.Name]
		if m == nil {
			if !contract.Sessions()[n.Session].Accepts(contract.Sessions()["local"]) {
				return fmt.Errorf("the scenario requires the session %q of the type %s, and nothing provides it", n.Var.Name, n.Session)
			}
			m = r.Host
		}
		env.Set(n.Var, &session{run: r, name: n.Var.Name, fixed: m})
	}
	return nil
}

// run is the execution of an entry file with the modules that it invokes.
type run struct {
	*Engine
	dry       bool // a dry run
	reporting sync.Mutex
}

type depthKey struct{}

// deeper marks the steps inside a group, a module or a hook.
func deeper(ctx context.Context) context.Context {
	return context.WithValue(ctx, depthKey{}, depthOf(ctx)+1)
}

func depthOf(ctx context.Context) int {
	d, _ := ctx.Value(depthKey{}).(int)
	return d
}

func (r *run) report(ev *Event) {
	if r.Report != nil {
		r.reporting.Lock()
		defer r.reporting.Unlock()
		r.Report(*ev)
	}
}

// program runs an entry file, or a module if entry is false.
func (r *run) program(ctx context.Context, p *ir.Program, env *eval.Env, entry bool) (effects, any, error) {
	sessions, err := r.enter(p.Head, env)
	defer func() { r.leave(sessions) }()
	if err != nil {
		return effects{}, rt.Missing, err
	}
	openHandlers(p.Handlers, env)
	sum, err := r.sequence(ctx, p.Steps, env)
	if err == nil {
		err = r.handlers(ctx, p.Handlers, env, &sum)
	}
	if err != nil {
		return sum, rt.Missing, err
	}
	out, err := sum.output(p.Output, env, !entry)
	return sum, out, err
}

// effects sums up what the operations of a sequence did.
type effects struct {
	began   bool // an operation had an effect, or could have had one
	changed bool // an operation changed something
	unknown bool // it is not known whether an operation changed something
	lost    bool // the outcome of the operation that failed is not known
	// In a dry run: a step is planned or unknown, and a step has a changed
	// that is unknown (dry-run.md, sections 4 and 5.3).
	left, maybe bool
}

func (e *effects) add(more effects) {
	e.began = e.began || more.began
	e.changed = e.changed || more.changed
	e.unknown = e.unknown || more.unknown
	e.lost = more.lost
	e.left = e.left || more.left
	e.maybe = e.maybe || more.maybe
}

// output evaluates the output of a sequence that has ended. A failure of it
// does not mean that the sequence was not started. If waits is true, a value
// that a resumed run did not keep makes the output not kept, instead of an
// error (resume.md, section 7.2).
func (e *effects) output(x ir.Expr, env *eval.Env, waits bool) (any, error) {
	if x == nil {
		return rt.Missing, nil
	}
	out, err := eval.Eval(x, env)
	switch {
	case errors.Is(err, eval.ErrUnknown):
		return rt.Unknown, nil
	case waits && eval.NotKept(err):
		return rt.NotKept, nil
	}
	if err != nil {
		e.began, e.lost = true, false
	}
	return out, err
}

// aggregate tells whether something changed, or nil if that is not known
// (gdx.md, section 16.3).
func (e *effects) aggregate() *bool {
	if e.unknown && !e.changed {
		return nil
	}
	return new(e.changed)
}

// done is a step that ended.
type done struct {
	result  *result // nil if the step did not start
	effects effects // those of the step and of its hooks
	err     error   // it ends the sequence; nil for a tolerated failure
}

// sequence runs steps one after the other (execution.md, section 1).
func (r *run) sequence(ctx context.Context, steps []ir.Step, env *eval.Env) (effects, error) {
	var sum effects
	for i, s := range steps {
		if sum.left {
			ctx = afterLeftOut(ctx)
		}
		if ctx.Err() != nil {
			if next := nextStep(steps[i:]); next != nil {
				sum.lost = false
				return sum, interrupted(ctx, spanOf(next))
			}
		}
		r.stop(ctx, s, env)
		if let, ok := s.(*ir.Let); ok {
			if err := eval.Let(let, env); err != nil {
				sum.lost = false
				return sum, err
			}
			continue
		}
		d := r.step(ctx, s, env, func() {})
		sum.add(d.effects)
		publish(s, d, env)
		if d.err != nil {
			return sum, d.err
		}
	}
	sum.lost = false
	return sum, nil
}

// nextStep returns the first step that is not a block of values.
func nextStep(steps []ir.Step) ir.Step {
	for _, s := range steps {
		if _, ok := s.(*ir.Let); !ok {
			return s
		}
	}
	return nil
}

func spanOf(s ir.Step) diag.Span {
	switch s := s.(type) {
	case *ir.Op:
		return s.Span
	case *ir.Group:
		return s.Span
	case *ir.Choice:
		return s.Span
	}
	return diag.Span{}
}

// publish gives the steps that follow the result of a step.
func publish(s ir.Step, d done, env *eval.Env) {
	var v *ir.Var
	switch s := s.(type) {
	case *ir.Op:
		v = s.Var
	case *ir.Group:
		v = s.Var
	case *ir.Choice:
		v = s.Var
	}
	switch {
	case v == nil || d.result == nil:
	case d.result.state == stateUnknown:
		env.Set(v, rt.Unknown)
	default:
		env.Set(v, d.result.value())
	}
}

// step runs a step. It calls began when the work has begun, so that steps
// which run at the same time start in their order.
func (r *run) step(ctx context.Context, s ir.Step, env *eval.Env, began func()) done {
	switch s := s.(type) {
	case *ir.Op:
		return r.execute(ctx, &s.Execution, func() body { return &operation{run: r, op: s} }, env, began)
	case *ir.Group:
		return r.execute(ctx, &s.Execution, func() body { return &group{run: r, group: s} }, env, began)
	case *ir.Choice:
		return r.choice(ctx, s, env, began)
	}
	panic("unknown kind of step")
}

// choice runs the steps of a case (execution.md, section 7).
func (r *run) choice(ctx context.Context, s *ir.Choice, env *eval.Env, began func()) done {
	res := newResult()
	sum, err := r.branch(ctx, s, env, res, began)
	if res.state == stateUnknown {
		return done{result: res, effects: sum}
	}
	if err != nil {
		res.fail(err)
	}
	res.of(sum, err)
	return done{result: res, effects: res.effects(), err: err}
}

func (r *run) branch(ctx context.Context, s *ir.Choice, env *eval.Env, res *result, began func()) (effects, error) {
	x, err := eval.Eval(s.X, env)
	if errors.Is(err, eval.ErrUnknown) {
		r.unknownStep(&Event{Operation: "match", Span: s.Span, Index: -1, Depth: depthOf(ctx)}, res)
		began()
		return res.effects(), nil
	}
	if err != nil {
		return effects{}, err
	}
	for _, b := range s.Cases {
		if b.Patterns != nil && !slices.Contains(b.Patterns, x) {
			continue
		}
		res.enter()
		began()
		start := time.Now()
		inner := eval.NewEnv(env)
		ctx = r.enterFrame(ctx, &Frame{Kind: FrameCase, Name: "match", Span: s.Span, Index: -1, Caller: env})
		sum, err := r.sequence(ctx, b.Steps, inner)
		if err == nil {
			res.output, err = sum.output(b.Output, inner, true)
		}
		res.duration = time.Since(start)
		return sum, err
	}
	msg := "no case for " + rt.Describe(x)
	if ir.LevelOf(s.X) != ir.Public {
		msg = eval.Hidden(diag.NoMatchingCase)
	}
	return effects{}, failure(s.At, diag.NoMatchingCase, msg)
}
