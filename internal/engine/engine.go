// Package engine runs checked scenarios (gdx.md, sections 12 to 16 and 27,
// and operations.md).
package engine

import (
	"context"
	"errors"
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
	Host host.Host
	// Report gets the events of a run in their order. It can be nil.
	Report func(Event)
	// Sleep waits. If it is nil, the engine uses the clock of the system.
	Sleep func(ctx context.Context, d time.Duration) error
}

// EventKind says what happened.
type EventKind uint8

// The kinds of events.
const (
	Started  EventKind = iota // an operation starts
	Finished                  // an operation ended or was skipped
)

// Event is something that happened during a run.
type Event struct {
	Kind EventKind
	// Operation is the name of the operation, or the head of a module
	// invocation.
	Operation string
	// Module is the name of the file that a module invocation runs, or "".
	Module      string
	Span        diag.Span // the head of the operation
	Description string    // "" if the operation has none
	// Args has the arguments, or the parameters of a module.
	Args   map[string]any
	Result map[string]any // Finished only
}

// Run runs a scenario. env has the values of its parameters, which eval.Bind
// returns. The result is the output of the scenario, or rt.Missing if it
// publishes nothing. An error is an *eval.Error.
func (e *Engine) Run(ctx context.Context, p *ir.Program, env *eval.Env) (any, error) {
	return (&run{Engine: e}).program(ctx, p, env)
}

func (e *Engine) report(ev *Event) {
	if e.Report != nil {
		e.Report(*ev)
	}
}

// run is the execution of one scenario: of the entry file or of a module.
type run struct {
	*Engine
	began   bool // an operation had an effect, or could have had one
	changed bool // an operation changed something
	unknown bool // it is not known whether an operation changed something
	lost    bool // the outcome of the last operation is not known
	ended   bool // every step ended, and the output is next
}

func (r *run) program(ctx context.Context, p *ir.Program, env *eval.Env) (any, error) {
	for _, s := range p.Steps {
		var err error
		switch s := s.(type) {
		case *ir.Let:
			err = eval.Let(s, env)
		case *ir.Op:
			err = r.operation(ctx, s, env)
		}
		if err != nil {
			return nil, err
		}
	}
	r.ended = true
	if p.Output == nil {
		return rt.Missing, nil
	}
	return eval.Eval(p.Output, env)
}

// operation performs an operation and publishes its result.
func (r *run) operation(ctx context.Context, op *ir.Op, env *eval.Env) error {
	s := &operation{run: r, Op: op, env: env, event: &Event{Operation: op.Name, Span: op.Span}}
	if op.Module != nil {
		s.event.Module = op.Module.Name
	}
	s.result = &result{status: skipped, outcome: notStarted, changed: new(false), output: rt.Missing}
	applies, err := s.guard()
	if applies {
		if err = s.prepare(); err == nil {
			err = s.perform(ctx)
		}
	}
	if err != nil {
		s.result.fail(err)
	}
	s.finish()
	return err
}

// operation is a step that runs.
type operation struct {
	*run
	*ir.Op
	env    *eval.Env
	event  *Event
	result *result
	// inner has the values of the parameters of a module.
	inner *eval.Env
}

func (s *operation) guard() (bool, error) {
	if s.When == nil {
		return true, nil
	}
	v, err := eval.Eval(s.When, s.env)
	applies, _ := v.(bool)
	return applies, err
}

// prepare computes the description and the arguments.
func (s *operation) prepare() error {
	if s.Description != nil {
		text, err := eval.Eval(s.Description, s.env)
		if err != nil {
			return err
		}
		s.event.Description, _ = text.(string)
	}
	v, err := eval.Eval(s.Op.Args, s.env)
	if err != nil {
		return err
	}
	args, _ := v.(map[string]any)
	s.event.Args = args
	if s.Module != nil {
		if s.inner, err = eval.Params(s.Module, args); err != nil {
			return s.within(err)
		}
		s.event.Args, _ = s.inner.Get(s.Module.Params).(map[string]any)
		return nil
	}
	cmd := contract.Commands()[s.Name]
	for _, f := range s.Op.Args.Fields {
		v, ok := args[f.Name]
		if !ok {
			continue
		}
		if err := cmd.Check(cmd.Arg(f.Name), v); err != nil {
			return &eval.Error{Diagnostic: diag.Diagnostic{
				Span: f.Value.Base().Span, Code: diag.InvalidArgument, Message: f.Name + ": " + err.Error(),
			}}
		}
	}
	return nil
}

// within adds this invocation to an error of the module that it runs.
func (s *operation) within(err error) error {
	if e, ok := errors.AsType[*eval.Error](err); ok {
		e.Frames = append(e.Frames, s.Span)
	}
	return err
}

// perform runs the operation and computes its output.
func (s *operation) perform(ctx context.Context) error {
	if ctx.Err() != nil {
		return canceled(ctx, s.Op)
	}
	s.report(s.event)
	start := time.Now()
	s.result.status, s.result.outcome, s.result.changed, s.result.attempts = success, completed, nil, 1
	var err error
	if s.Module != nil {
		err = s.module(ctx)
	} else {
		err = s.call(ctx)
	}
	if err == nil && s.Op.Output != nil {
		err = s.publish()
	}
	if err == nil && ctx.Err() != nil && (s.Op.Output != nil || s.Module != nil) { // the deadline covers the outputs
		err = canceled(ctx, s.Op)
	}
	if err != nil {
		s.result.output = rt.Missing
	}
	s.result.duration = time.Since(start)
	return err
}

// call runs the implementation of an operation.
func (s *operation) call(ctx context.Context) error {
	impl := operations[s.Name]
	if impl == nil {
		panic("the operation " + s.Name + " has no implementation") // a bug in the checker
	}
	err := impl(ctx, &call{Engine: s.Engine, args: s.event.Args, result: s.result})
	if err == nil {
		return nil
	}
	if known, ok := errors.AsType[*host.Error](err); ok {
		return failure(s.Op, known.Code, known)
	}
	s.result.outcome = unknown
	if ctx.Err() == nil { // the host broke its contract
		return failure(s.Op, "", err)
	}
	return canceled(ctx, s.Op)
}

// module runs a module (gdx.md, section 13.14).
func (s *operation) module(ctx context.Context) error {
	inner := &run{Engine: s.Engine}
	out, err := inner.program(ctx, s.Module, s.inner)
	s.result.output = out
	s.result.changed = inner.effect()
	if err == nil {
		return nil
	}
	switch {
	case inner.lost:
		s.result.outcome = unknown
	case !inner.began && !inner.ended:
		s.result.outcome = notStarted
	}
	return s.within(err)
}

// effect tells whether the operations of a run changed something, or nil if
// that is not known.
func (r *run) effect() *bool {
	if r.unknown && !r.changed {
		return nil
	}
	return new(r.changed)
}

// publish computes the output of an operation from its result.
func (s *operation) publish() error {
	inner := eval.NewEnv(s.env)
	inner.Set(s.Result, s.result.value())
	out, err := eval.Eval(s.Op.Output, inner)
	s.result.output = out
	return err
}

// finish publishes the result of the step, and adds it to that of the run.
func (s *operation) finish() {
	s.event.Kind, s.event.Result = Finished, s.result.value()
	if s.Var != nil {
		s.env.Set(s.Var, s.event.Result)
	}
	s.began = s.began || s.result.outcome != notStarted
	s.lost = s.result.outcome == unknown
	switch changed := s.result.changed; {
	case changed == nil:
		s.unknown = true
	case *changed:
		s.changed = true
	}
	s.report(s.event)
}

// failure is the error of an operation that failed itself.
func failure(op *ir.Op, code string, err error) error {
	return &eval.Error{Diagnostic: diag.Diagnostic{Span: op.Span, Code: code, Message: err.Error()}}
}
func canceled(ctx context.Context, op *ir.Op) error {
	code := diag.Canceled
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = diag.Timeout
	}
	return failure(op, code, context.Cause(ctx))
}
