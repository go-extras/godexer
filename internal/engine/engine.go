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
	Kind        EventKind
	Operation   string
	Span        diag.Span // the head of the operation
	Description string    // "" if the operation has none
	Args        map[string]any
	Result      map[string]any // Finished only
}

// Run runs a scenario. env has the values of its parameters, which eval.Bind
// returns. The result is the output of the scenario, or rt.Missing if it
// publishes nothing. An error is an *eval.Error.
func (e *Engine) Run(ctx context.Context, p *ir.Program, env *eval.Env) (any, error) {
	for _, s := range p.Steps {
		var err error
		switch s := s.(type) {
		case *ir.Let:
			err = eval.Let(s, env)
		case *ir.Op:
			err = e.operation(ctx, s, env)
		}
		if err != nil {
			return nil, err
		}
	}
	if p.Output == nil {
		return rt.Missing, nil
	}
	return eval.Eval(p.Output, env)
}

func (e *Engine) report(ev *Event) {
	if e.Report != nil {
		e.Report(*ev)
	}
}

// operation performs an operation and publishes its result.
func (e *Engine) operation(ctx context.Context, op *ir.Op, env *eval.Env) error {
	ev := &Event{Operation: op.Name, Span: op.Span}
	r := &result{status: skipped, outcome: notStarted, changed: new(false), output: rt.Missing}
	if op.When != nil {
		guard, err := eval.Eval(op.When, env)
		if err != nil {
			return err
		}
		if applies, _ := guard.(bool); !applies {
			e.finish(op, env, ev, r)
			return nil
		}
	}
	err := prepare(op, env, ev)
	if err == nil && ctx.Err() != nil {
		err = canceled(ctx, op)
	}
	if err == nil {
		e.report(ev)
		start := time.Now()
		r, err = e.perform(ctx, op, ev.Args)
		if err == nil && op.Output != nil {
			err = publish(op, env, r)
			if err == nil && ctx.Err() != nil { // the deadline covers the output
				r.output = rt.Missing
				err = canceled(ctx, op)
			}
		}
		r.duration = time.Since(start)
	}
	if err != nil {
		r.fail(err)
	}
	e.finish(op, env, ev, r)
	return err
}

func (e *Engine) finish(op *ir.Op, env *eval.Env, ev *Event, r *result) {
	ev.Kind, ev.Result = Finished, r.value()
	if op.Var != nil {
		env.Set(op.Var, ev.Result)
	}
	e.report(ev)
}

// prepare computes the description and the arguments.
func prepare(op *ir.Op, env *eval.Env, ev *Event) error {
	if op.Description != nil {
		text, err := eval.Eval(op.Description, env)
		if err != nil {
			return err
		}
		ev.Description, _ = text.(string)
	}
	args, err := eval.Eval(op.Args, env)
	if err != nil {
		return err
	}
	ev.Args, _ = args.(map[string]any)
	cmd := contract.Commands()[op.Name]
	for _, f := range op.Args.Fields {
		v, ok := ev.Args[f.Name]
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

// perform runs the implementation of an operation.
func (e *Engine) perform(ctx context.Context, op *ir.Op, args map[string]any) (*result, error) {
	r := &result{status: success, outcome: completed, attempts: 1, output: rt.Missing}
	impl := operations[op.Name]
	if impl == nil {
		panic("the operation " + op.Name + " has no implementation") // a bug in the checker
	}
	err := impl(ctx, &call{Engine: e, args: args, result: r})
	if err == nil {
		return r, nil
	}
	r.output = rt.Missing
	if known, ok := errors.AsType[*host.Error](err); ok {
		return r, failure(op, known.Code, known)
	}
	r.outcome = unknown
	if ctx.Err() == nil { // the host broke its contract
		return r, failure(op, "", err)
	}
	return r, canceled(ctx, op)
}

func canceled(ctx context.Context, op *ir.Op) error {
	code := diag.Canceled
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = diag.Timeout
	}
	return failure(op, code, context.Cause(ctx))
}

// failure is the error of an operation that failed itself.
func failure(op *ir.Op, code string, err error) error {
	return &eval.Error{Diagnostic: diag.Diagnostic{Span: op.Span, Code: code, Message: err.Error()}}
}

// publish computes the output of an operation from its result.
func publish(op *ir.Op, env *eval.Env, r *result) error {
	inner := eval.NewEnv(env)
	inner.Set(op.Result, r.value())
	out, err := eval.Eval(op.Output, inner)
	r.output = out
	if err != nil {
		r.output = rt.Missing
	}
	return err
}
