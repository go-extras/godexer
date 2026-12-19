package engine

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// body is what an execution executes: an operation, a module or a group.
type body interface {
	// describe completes the events of the execution.
	describe(ev *Event)
	// prepare computes the arguments and returns them for the events.
	prepare(env *eval.Env) (map[string]any, error)
	// perform does the work and completes the result, which is a success
	// with an unknown effect at first.
	perform(ctx context.Context, env *eval.Env, res *result) error
	// module reports whether the body has steps that a deadline can end.
	module() bool
}

// execution is one execution of a step (execution.md, section 2).
type execution struct {
	*run
	*ir.Execution
	body     body
	env      *eval.Env
	event    *Event
	result   *result
	policies map[string]any
	// decoding says that the last try failed in a condition or in the output.
	decoding bool
	// began is called after the first event.
	began func()
	// started is the time when the guard was found true.
	started time.Time
}

// execute runs a step, for every element of its collection if it has one.
func (r *run) execute(ctx context.Context, x *ir.Execution, create func() body, env *eval.Env, began func()) done {
	if x.Each != nil {
		return r.repeat(ctx, x, create, env, began)
	}
	return r.once(ctx, x, create(), env, &Event{Index: -1}, began)
}

func (r *run) once(ctx context.Context, x *ir.Execution, b body, env *eval.Env, ev *Event, began func()) done {
	ev.Operation, ev.Span = x.Name, x.Span
	b.describe(ev)
	s := &execution{run: r, Execution: x, body: b, env: env, event: ev, result: newResult(), began: began}
	applies, err := s.guard()
	if err != nil {
		s.result.fail(err)
	}
	if !applies {
		s.finish()
		return done{result: s.result, err: err}
	}
	s.started = time.Now()
	tolerated, err := s.work(ctx)
	if err != nil {
		s.result.fail(err)
	}
	sum := s.result.effects()
	s.finish()
	if tolerated {
		err = nil
	}
	hooks, hookErr := s.hooks(ctx)
	lost := sum.lost
	sum.add(hooks)
	if err != nil || hookErr == nil {
		sum.lost = lost
		return done{result: s.result, effects: sum, err: err}
	}
	return done{result: s.result, effects: sum, err: hookErr}
}

func (s *execution) guard() (bool, error) {
	if s.When == nil {
		return true, nil
	}
	v, err := eval.Eval(s.When, s.env)
	applies, _ := v.(bool)
	return applies, err
}

func (s *execution) finish() {
	s.event.Attempt, s.event.Result = s.result.attempts, s.result.value()
	s.tell(Finished)
}

func (s *execution) tell(kind EventKind) {
	s.event.Kind = kind
	s.report(s.event)
	s.began()
}

// work does the steps 2 to 6 of an execution. It tells whether the sequence
// goes on after the failure.
func (s *execution) work(around context.Context) (tolerated bool, err error) {
	if err := s.bind(); err != nil {
		return false, err
	}
	ctx := around
	if limit, ok := s.policies["timeout"].(time.Duration); ok {
		var cancel, stop func()
		ctx, cancel = context.WithDeadlineCause(ctx, s.started.Add(limit), errDeadline)
		defer cancel()
		if s.body.module() {
			ctx, stop = s.cleanable(ctx, around)
			defer stop()
		}
	}
	err = s.tries(ctx)
	if around.Err() != nil && isInterruption(err) {
		return false, err
	}
	return policy[bool](s, "allowFail"), err
}

// bind computes the description, the policies and the arguments.
func (s *execution) bind() error {
	if s.Description != nil {
		text, err := eval.Eval(s.Description, s.env)
		if err != nil {
			return err
		}
		s.event.Description, _ = text.(string)
	}
	s.policies = map[string]any{
		"attempts": int64(1), "backoff": "constant", "recovery": "fail",
		"retryOn": []any{"connection", "execution", "timeout"},
	}
	for _, p := range s.Policies {
		rule := contract.FindPolicy(p.Name)
		if rule.Condition {
			continue
		}
		v, err := limited(p.Value, s.env, rule.Check)
		if err != nil {
			return err
		}
		s.policies[p.Name] = v
	}
	args, err := s.body.prepare(s.env)
	s.event.Args = args
	return err
}

// policy returns the value of a policy, or the zero value.
func policy[T any](s *execution, name string) T {
	v, _ := s.policies[name].(T)
	return v
}

// limited evaluates an expression whose value has limits.
func limited(x ir.Expr, env *eval.Env, check func(any) error) (any, error) {
	v, err := eval.Eval(x, env)
	if err != nil {
		return nil, err
	}
	if err := check(v); err != nil {
		return nil, failure(x.Base().Span, diag.InvalidArgument, err.Error())
	}
	return v, nil
}

// tries performs the step until it succeeds or cannot be tried again
// (execution.md, section 3.2).
func (s *execution) tries(ctx context.Context) error {
	start := time.Now()
	var earlier effects // of the tries before the last one
	defer func() {
		s.result.duration = time.Since(start)
		if s.result.attempts > 1 {
			earlier.add(s.result.effects())
			s.result.changed = earlier.aggregate()
		}
	}()
	for {
		if ctx.Err() != nil {
			return interrupted(ctx, s.Span)
		}
		s.result.enter()
		err := s.try(ctx)
		if err == nil || !s.again(ctx, err) {
			return err
		}
		earlier.add(s.result.effects())
		if wait := s.wait(); wait > 0 {
			s.event.Wait = wait
			s.tell(Waiting)
			s.event.Wait = 0
			if s.pause(ctx, wait) != nil {
				return interrupted(ctx, s.Span)
			}
		}
	}
}

func (s *execution) try(ctx context.Context) error {
	s.event.Attempt, s.decoding = s.result.attempts, false
	s.tell(Started)
	err := s.body.perform(ctx, s.env, s.result)
	if err == nil || codeOf(err) == diag.UnacceptedExitCode {
		err = s.judge(err)
	}
	if err == nil && errors.Is(context.Cause(ctx), errDeadline) { // it covers the output
		err = interrupted(ctx, s.Span)
	}
	if err != nil {
		s.result.output = rt.Missing
	}
	return err
}

// judge evaluates the conditions and the output of a try that did its work.
// err is the judgment of the operation.
func (s *execution) judge(err error) error {
	env := s.env
	if s.Result != nil {
		env = eval.NewEnv(s.env)
	}
	if x := s.condition("failedWhen"); x != nil {
		if err != nil {
			s.result.fail(err)
		}
		env.Set(s.Result, s.result.value())
		v, problem := eval.Eval(x, env)
		if problem != nil {
			s.decoding = true
			return problem
		}
		if failed, _ := v.(bool); failed {
			return failure(s.Span, diag.ConditionFailed, `the condition "failedWhen" is true`)
		}
		s.result.status, s.result.err, err = success, nil, nil
	}
	if err != nil {
		return err
	}
	if x := s.condition("changedWhen"); x != nil {
		env.Set(s.Result, s.result.value())
		v, problem := eval.Eval(x, env)
		if problem != nil {
			s.decoding = true
			return problem
		}
		changed, _ := v.(bool)
		readOnly, _ := s.event.Args["readOnly"].(bool)
		s.result.changed = new(changed && !readOnly)
	}
	if s.Output == nil || s.event.Group {
		return nil
	}
	env.Set(s.Result, s.result.value())
	s.result.output, err = eval.Eval(s.Output, env)
	s.decoding = err != nil
	return err
}

func (s *execution) condition(name string) ir.Expr {
	for _, p := range s.Policies {
		if p.Name == name {
			return p.Value
		}
	}
	return nil
}

// again tells whether a failed step is tried again.
func (s *execution) again(ctx context.Context, err error) bool {
	if int64(s.result.attempts) >= policy[int64](s, "attempts") || ctx.Err() != nil {
		return false
	}
	category := s.category(err)
	if category == "" || !slices.Contains(policy[[]any](s, "retryOn"), any(category)) {
		return false
	}
	if category == "decode" || s.result.outcome == unknown {
		return policy[string](s, "recovery") != "fail"
	}
	return true
}

// category returns the kind of a failure, or "" if it is never tried again.
func (s *execution) category(err error) string {
	switch {
	case s.decoding:
		return "decode"
	case codeOf(err) == diag.ExplicitFailure, codeOf(err) == diag.Canceled:
		return ""
	case codeOf(err) == diag.Timeout:
		return "timeout"
	}
	return "execution"
}

func codeOf(err error) string {
	if e, ok := errors.AsType[*eval.Error](err); ok {
		return e.Code
	}
	return ""
}

// wait returns the time before the next try.
func (s *execution) wait() time.Duration {
	d := policy[time.Duration](s, "delay")
	if policy[string](s, "backoff") == "exponential" {
		for range s.result.attempts - 1 {
			if d > math.MaxInt64/2 {
				d = math.MaxInt64
				break
			}
			d *= 2
			if d == 0 {
				break
			}
		}
	}
	if limit, ok := s.policies["maxDelay"].(time.Duration); ok {
		d = min(d, limit)
	}
	return d
}

// hooks runs the steps after an execution (execution.md, section 4).
func (s *execution) hooks(ctx context.Context) (effects, error) {
	var sum effects
	var first error
	hook := func(steps []ir.Step) {
		if len(steps) == 0 {
			return
		}
		env := eval.NewEnv(s.env)
		env.Set(s.Final, s.result.value())
		more, err := s.sequence(forHooks(ctx), steps, env)
		lost := sum.lost
		sum.add(more)
		if first != nil {
			sum.lost = lost
			return
		}
		first = err
	}
	if s.result.status == failed {
		hook(s.OnFailure)
	}
	hook(s.Always)
	return sum, first
}

// ---------------------------------------------------------------------------

// operation is the body of a step that performs an operation or runs a
// module.
type operation struct {
	*run
	op *ir.Op
	// args has the arguments, and inner the parameters of a module.
	args  map[string]any
	inner *eval.Env
}

func (o *operation) describe(ev *Event) {
	if o.op.Module != nil {
		ev.Module = o.op.Module.Name
	}
}

func (o *operation) module() bool { return o.op.Module != nil }

func (o *operation) prepare(env *eval.Env) (map[string]any, error) {
	v, err := eval.Eval(o.op.Args, env)
	if err != nil {
		return nil, err
	}
	o.args, _ = v.(map[string]any)
	if o.op.Module != nil {
		if o.inner, err = eval.Params(o.op.Module, o.args); err != nil {
			return o.args, o.within(err)
		}
		params, _ := o.inner.Get(o.op.Module.Params).(map[string]any)
		return params, nil
	}
	cmd := contract.Commands()[o.op.Name]
	for _, f := range o.op.Args.Fields {
		v, ok := o.args[f.Name]
		if !ok {
			continue
		}
		if err := cmd.Check(cmd.Arg(f.Name), v); err != nil {
			return o.args, failure(f.Value.Base().Span, diag.InvalidArgument, f.Name+": "+err.Error())
		}
	}
	return o.args, nil
}

// within adds this invocation to an error of the module that it runs.
func (o *operation) within(err error) error {
	if e, ok := errors.AsType[*eval.Error](err); ok {
		e.Frames = append(e.Frames, o.op.Span)
	}
	return err
}

func (o *operation) perform(ctx context.Context, _ *eval.Env, res *result) error {
	if o.op.Module != nil { // gdx.md, section 13.14
		sum, out, err := o.program(ctx, o.op.Module, o.inner)
		res.output = out
		res.of(sum, err)
		if err != nil {
			return o.within(err)
		}
		return nil
	}
	impl := operations[o.op.Name]
	if impl == nil {
		panic("the operation " + o.op.Name + " has no implementation") // a bug in the checker
	}
	err := impl(ctx, &call{Engine: o.Engine, args: o.args, result: res})
	if err == nil {
		return nil
	}
	if known, ok := errors.AsType[*host.Error](err); ok {
		if known.Code == diag.OperationFailed && res.outcome == completed {
			res.outcome = unknown
		}
		return failure(o.op.Span, known.Code, known.Error())
	}
	res.outcome = unknown
	if ctx.Err() == nil { // the host broke its contract
		return failure(o.op.Span, diag.OperationFailed, err.Error())
	}
	return interrupted(ctx, o.op.Span)
}

// group is the body of a group (execution.md, section 6).
type group struct {
	*run
	group *ir.Group
	// concurrency and maxFailures are those of the steps.
	concurrency, maxFailures int64
}

func (*group) describe(ev *Event) { ev.Group = true }

func (*group) module() bool { return false }

func (g *group) prepare(env *eval.Env) (args map[string]any, err error) {
	g.concurrency, g.maxFailures = 1, 1
	if g.group.Parallel {
		g.concurrency, g.maxFailures, err = limits(&g.group.Execution, env)
	}
	return nil, err
}

func (g *group) perform(ctx context.Context, env *eval.Env, res *result) error {
	inner := eval.NewEnv(env)
	var sum effects
	var err error
	if g.concurrency > 1 {
		sum, err = g.batches(ctx, g.group.Steps, inner, g.concurrency, g.maxFailures)
	} else {
		sum, err = g.sequence(ctx, g.group.Steps, inner)
	}
	if err == nil {
		res.output, err = sum.output(g.group.Output, inner)
	}
	res.of(sum, err)
	return err
}
