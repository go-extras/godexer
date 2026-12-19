package engine

import (
	"context"
	"errors"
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
	// connect makes the machine ready that the work needs.
	connect(ctx context.Context, s *execution) error
	// perform does the work and completes the result, which is a success
	// with an unknown effect at first.
	perform(ctx context.Context, env *eval.Env, res *result) error
	// module reports whether the body has steps that a deadline can end.
	module() bool
	// end releases what the body acquired, when the execution is over.
	end()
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
	// leftOut says that a dry run leaves the operation out, because one of
	// its policies is unknown.
	leftOut bool
	// inner is the scope of the steps inside the execution and of its
	// hooks.
	inner scope
	// In a resumed run: the entry of the record for the execution, if it
	// is an operation; guarded says that the guard is not evaluated again,
	// and restart that a group or a module invocation starts again
	// (resume.md, sections 4 and 5.2).
	prior   *Entry
	guarded bool
	restart bool
}

// execute runs a step, for every element of its collection if it has one.
func (r *run) execute(ctx context.Context, x *ir.Execution, create func() body, env *eval.Env, began func()) done {
	if x.Each != nil {
		return r.repeat(ctx, x, create, env, began)
	}
	return r.once(ctx, x, create(), env, &Event{Index: -1}, began)
}

func (r *run) once(ctx context.Context, x *ir.Execution, b body, env *eval.Env, ev *Event, began func()) done {
	ev.Operation, ev.Span, ev.Depth = x.Name, x.Span, depthOf(ctx)
	b.describe(ev)
	s := &execution{run: r, Execution: x, body: b, env: env, event: ev, result: newResult(), began: began}
	sc := scopeOf(ctx)
	ev.In = sc.in
	s.inner = scope{in: append(slices.Clip(sc.in), Location{Span: x.Span, Index: ev.Index, Key: ev.Key}), fresh: sc.fresh}
	if r.Resume != nil {
		if d, over := s.fromRecord(ctx, sc); over {
			return d
		}
		s.inner.fresh = s.inner.fresh || s.restart
	}
	applies, err := true, error(nil)
	if !s.guarded {
		applies, err = s.guard()
	}
	if r.dry && errors.Is(err, eval.ErrUnknown) {
		return s.unknown()
	}
	if err != nil {
		s.result.fail(err)
	}
	if !applies {
		s.finish()
		return done{result: s.result, err: err}
	}
	s.started = time.Now()
	tolerated, err := s.work(within(ctx, s.inner))
	if s.result.state == stateUnknown {
		return s.unknown()
	}
	if err != nil {
		s.result.fail(err)
	}
	ev.Tolerated, ev.Repeatable = tolerated && err != nil, s.repeatable()
	ev.Anew = ev.Anew || s.isOperation()
	sum := s.result.effects()
	switch {
	case err != nil:
	case sum.changed:
		notify(x, env)
	case sum.maybe:
		notifyMaybe(x, env)
	}
	s.finish()
	if tolerated {
		err = nil
	}
	if s.result.state != "" {
		ctx = afterLeftOut(ctx)
	}
	if s.result.status == skipped { // by creates or removes, like a guard
		b.end()
		return done{result: s.result, err: err}
	}
	hooks, hookErr := s.hooks(ctx)
	b.end()
	lost := sum.lost
	sum.add(hooks)
	if err != nil || hookErr == nil {
		sum.lost = lost
		return done{result: s.result, effects: sum, err: err}
	}
	return done{result: s.result, effects: sum, err: hookErr}
}

// unknown ends a step in the state unknown (dry-run.md, section 4).
func (s *execution) unknown() done {
	s.body.end()
	s.unknownStep(s.event, s.result)
	notifyMaybe(s.Execution, s.env)
	s.began()
	return done{result: s.result, effects: s.result.effects()}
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
	s.event.Attempt = s.result.attempts
	s.event.Result, _ = rt.BareStreams(hide(s.result.value(), s.Sensitive)).(map[string]any)
	s.event.State, s.event.Failure = s.result.state, s.result.passed
	if len(s.Sensitive) == 0 { // the operation is not sensitive
		s.event.Diff = s.result.diff
	}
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
		if s.dry && errors.Is(err, eval.ErrUnknown) { // the limits of a group
			s.result.state = stateUnknown
			return false, nil
		}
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
	if s.dry && err != nil && passes(around, s.command(), err) {
		return false, s.pass(err)
	}
	if around.Err() != nil && isInterruption(err) || never(err) {
		return false, err
	}
	return policy[bool](s, "allowFail"), err
}

// bind computes the description, the policies and the arguments.
func (s *execution) bind() error {
	if s.Description != nil {
		text, err := eval.Eval(s.Description, s.env)
		if err != nil && !errors.Is(err, eval.ErrUnknown) {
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
		if errors.Is(err, eval.ErrUnknown) {
			s.leftOut = !s.body.module() // a module goes on without the policy
			continue
		}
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
	if s.prior != nil { // the earlier run counts like a try (resume.md, section 4)
		earlier.add(takenResult(s.prior).effects())
	}
	defer func() {
		if s.result.state != statePlanned || s.event.Machine != "" {
			s.result.duration = time.Since(start)
		}
		if s.result.attempts > 1 || s.prior != nil {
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
		if wait := backoff(s.policies, int64(s.result.attempts)); wait > 0 {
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
	if s.dry && s.leavesOut() && s.checked() == nil {
		return s.planned()
	}
	if err := s.body.connect(ctx, s); err != nil {
		s.result.outcome, s.result.changed = notStarted, new(false)
		return err
	}
	if skip, err := s.check(ctx); err != nil || skip {
		return err
	}
	if s.dry && s.leavesOut() {
		return s.planned()
	}
	s.tell(Started)
	err := s.body.perform(s.enter(ctx), s.env, s.result)
	if s.dry && err == nil && s.command() != nil && dryMode(s.command(), s.event.Args) == compared &&
		(s.result.changed == nil || *s.result.changed) {
		s.result.state = statePlanned
	}
	if err == nil || codeOf(err) == diag.UnacceptedExitCode || codeOf(err) == diag.UnacceptedStatus {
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
		if errors.Is(problem, eval.ErrUnknown) { // the judgment of the operation stands
			v, problem = err != nil, nil
		}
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
	return s.conclude(env)
}

// conclude evaluates changedWhen and the output of a try that succeeded.
func (s *execution) conclude(env *eval.Env) error {
	if x := s.condition("changedWhen"); x != nil {
		env.Set(s.Result, s.result.value())
		v, problem := eval.Eval(x, env)
		if errors.Is(problem, eval.ErrUnknown) {
			v, problem = rt.Unknown, nil
		}
		if problem != nil {
			s.decoding = true
			return problem
		}
		if readOnly, _ := s.event.Args["readOnly"].(bool); readOnly {
			v = false
		}
		s.result.setChanged(v)
	}
	if s.Output == nil || s.event.Group {
		return nil
	}
	env.Set(s.Result, s.result.value())
	var err error
	s.result.output, err = eval.Eval(s.Output, env)
	switch {
	case errors.Is(err, eval.ErrUnknown):
		s.result.output, err = rt.Unknown, nil
	case eval.NotKept(err): // resume.md, section 7.2
		s.result.output, err = rt.NotKept, nil
	}
	s.decoding = err != nil
	return err
}

// planned leaves out an operation in a dry run.
func (s *execution) planned() error {
	s.tell(Started)
	leaveOut(s.command(), s.event.Args, s.result)
	return s.judgePlanned()
}

// checked returns the operation if it checks a path before its process
// (operations.md, section 3.6), and nil otherwise.
func (s *execution) checked() *operation {
	o, _ := s.body.(*operation)
	if o == nil || !s.Skips || o.unknown || o.session != nil && o.session.unknown {
		return nil
	}
	return o
}

// check makes the check of creates and removes. A skipped step has no
// start, as with a guard.
func (s *execution) check(ctx context.Context) (skip bool, err error) {
	o := s.checked()
	if o == nil {
		return false, nil
	}
	if skip, err = o.skips(ctx); err != nil {
		s.result.outcome, s.result.changed = notStarted, new(false)
		return false, err
	}
	if skip {
		*s.result = result{status: skipped, outcome: notStarted, changed: new(false), attempts: s.result.attempts, output: rt.Missing}
	}
	return skip, nil
}

// judgePlanned completes the result of an operation that a dry run left
// out (dry-run.md, section 5.1). failedWhen is not evaluated.
func (s *execution) judgePlanned() error {
	env := s.env
	if s.Result != nil {
		env = eval.NewEnv(s.env)
	}
	return s.conclude(env)
}

// command returns the contract of the operation, or nil for a module
// invocation and a group.
func (s *execution) command() *contract.Command {
	if o, ok := s.body.(*operation); ok && o.op.Module == nil {
		return contract.Commands()[o.op.Name]
	}
	return nil
}

// leavesOut tells whether a dry run leaves the operation out.
func (s *execution) leavesOut() bool {
	o, ok := s.body.(*operation)
	if !ok || o.op.Module != nil {
		return false
	}
	unknownSession := o.session != nil && o.session.unknown
	return s.leftOut || o.unknown || unknownSession || dryMode(s.command(), s.event.Args) == leftOut
}

// pass makes an operation that failed after left-out work a planned one
// (dry-run.md, section 6).
func (s *execution) pass(err error) error {
	leaveOut(s.command(), s.event.Args, s.result)
	if dryMode(s.command(), s.event.Args) == compared {
		s.result.changedUnknown = true
		s.result.output = rt.Unknown
	}
	s.result.passed = err
	return s.judgePlanned()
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
	if s.dry && passes(ctx, s.command(), err) { // another try would only wait (dry-run.md, section 6)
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
	case never(err):
		return ""
	case s.decoding:
		return "decode"
	case slices.Contains(final, codeOf(err)):
		return ""
	case codeOf(err) == diag.Timeout:
		return "timeout"
	case codeOf(err) == diag.HostUnreachable, codeOf(err) == diag.ConnectionLost,
		codeOf(err) == diag.ServerUnreachable, codeOf(err) == diag.TransferInterrupted:
		return "connection"
	}
	return "execution"
}

// final has the codes of failures that another try cannot help.
var final = []string{
	diag.ExplicitFailure, diag.Canceled, diag.HostKeyRejected, diag.AuthenticationFailed, diag.ElevationFailed,
	diag.NoPrivateDelivery, diag.ServerNotTrusted, diag.DigestMismatch, diag.DataTooLarge,
}

func codeOf(err error) string {
	if e, ok := errors.AsType[*eval.Error](err); ok {
		return e.Code
	}
	return ""
}

// hooks runs the steps after an execution (execution.md, section 4).
func (s *execution) hooks(ctx context.Context) (effects, error) {
	var sum effects
	var first error
	sc := s.inner
	if s.isOperation() && !s.event.Taken && !s.event.Done {
		sc.fresh = true // the hooks of a performed operation (resume.md, section 5.1)
	}
	hook := func(name string, steps []ir.Step) {
		if len(steps) == 0 {
			return
		}
		env := eval.NewEnv(s.env)
		env.Set(s.Final, s.result.value())
		inner := s.enterFrame(within(deeper(forHooks(ctx)), sc), &Frame{Kind: FrameHook, Name: name, Span: s.Span, Index: -1, Caller: s.env})
		more, err := s.sequence(inner, steps, env)
		lost := sum.lost
		sum.add(more)
		if first != nil {
			sum.lost = lost
			return
		}
		first = err
	}
	if s.result.status == failed {
		hook("on failure", s.OnFailure)
	}
	hook("always", s.Always)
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
	// session performs the operation; nil for the machine of the engine.
	session *session
	// unknown says that an argument is unknown in a dry run.
	unknown bool
	machine host.Machine
	event   *Event
}

func (o *operation) describe(ev *Event) {
	if o.op.Module != nil {
		ev.Module = o.op.Module.Name
	}
}

func (o *operation) module() bool { return o.op.Module != nil }

func (o *operation) prepare(env *eval.Env) (map[string]any, error) {
	if err := o.evaluate(env); err != nil {
		return nil, err
	}
	if o.op.Module != nil {
		return o.prepareModule(env)
	}
	if o.op.Session != nil {
		o.session, _ = env.Get(o.op.Session).(*session)
	}
	shown, _ := rt.BareStreams(eval.Redact(o.args, o.op.Mask)).(map[string]any)
	cmd := contract.Commands()[o.op.Name]
	for _, f := range o.op.Args.Fields {
		v, ok := o.args[f.Name]
		if !ok || v == rt.Unknown {
			continue
		}
		if err := withinLimits(f, cmd.Arg(f.Name), v); err != nil {
			return shown, err
		}
	}
	if o.unknown {
		return shown, nil
	}
	return shown, o.checkState()
}

// prepareModule gives a module its parameters, secrets and sessions. All
// parameters are public.
func (o *operation) prepareModule(env *eval.Env) (map[string]any, error) {
	given := make([]any, len(o.op.Using))
	for i, b := range o.op.Using {
		if b.Session != nil {
			given[i] = env.Get(b.Session)
			continue
		}
		var err error
		given[i], err = eval.Eval(b.Value, env)
		switch {
		case errors.Is(err, eval.ErrUnknown):
			given[i] = rt.Unknown
		case eval.NotKept(err):
			given[i] = rt.NotKept
		case err != nil:
			return o.args, err
		}
	}
	var err error
	if o.inner, err = eval.Params(o.op.Module, o.args); err != nil {
		return o.args, o.within(err)
	}
	if o.dry {
		o.inner.AllowUnknown()
	}
	if o.Resume != nil {
		o.inner.AllowNotKept()
	}
	for i, b := range o.op.Using {
		o.inner.Set(b.Need, given[i])
	}
	params, _ := o.inner.Get(o.op.Module.Params).(map[string]any)
	return params, nil
}

// skips makes the check of the arguments creates and removes of exec, and
// tells whether the process is skipped (operations.md, section 3.6).
func (o *operation) skips(ctx context.Context) (bool, error) {
	for _, name := range []string{"creates", "removes"} {
		path, ok := o.args[name].(string)
		if !ok {
			continue
		}
		_, found, err := o.machine.Stat(ctx, path)
		if known, ok := errors.AsType[*host.Error](err); ok {
			return false, failure(o.op.Span, known.Code, known.Error())
		}
		if err != nil {
			return false, o.stopped(ctx, err)
		}
		if found == (name == "creates") {
			return true, nil
		}
	}
	return false, nil
}

// evaluate computes the arguments. In a dry run an argument can be unknown
// on its own (dry-run.md, section 3.3). In a resumed run an argument of a
// module can be not kept (resume.md, section 7.2).
func (o *operation) evaluate(env *eval.Env) error {
	if !o.dry && (o.Resume == nil || o.op.Module == nil) {
		v, err := eval.Eval(o.op.Args, env)
		o.args, _ = v.(map[string]any)
		return err
	}
	o.args = make(map[string]any, len(o.op.Args.Fields))
	for _, f := range o.op.Args.Fields {
		v, err := eval.Eval(f.Value, env)
		switch {
		case errors.Is(err, eval.ErrUnknown):
			o.args[f.Name], o.unknown = rt.Unknown, true
		case eval.NotKept(err):
			o.args[f.Name] = rt.NotKept
		case err != nil:
			return err
		case v != rt.Missing:
			o.args[f.Name] = v
		}
	}
	return nil
}

func (o *operation) connect(ctx context.Context, s *execution) error {
	if o.op.Module != nil {
		return nil
	}
	o.event = s.event // read opens the session of its source with it
	if contract.Commands()[o.op.Name].Interface == "" {
		return nil
	}
	o.machine = o.Host
	if o.op.Name == "fs.stream" { // it does not open the session (network.md, section 10.1)
		switch {
		case o.session == nil:
			s.event.Machine = o.Host.Name()
		case o.session.fixed != nil:
			s.event.Machine = o.session.fixed.Name()
		}
		return nil
	}
	if o.session != nil {
		if !o.session.ready() {
			s.began() // other steps do not wait for this connection
		}
		if err := o.acquire(ctx); err != nil {
			return err
		}
	}
	s.event.Machine = o.machine.Name()
	return nil
}

func (o *operation) acquire(ctx context.Context) error {
	var err error
	if o.machine, err = o.session.acquire(ctx, o.event); err == nil {
		return nil
	}
	if known, ok := errors.AsType[*host.Error](err); ok {
		return failure(o.op.Span, known.Code, known.Error())
	}
	if eval.NotKept(err) {
		return err
	}
	return o.stopped(ctx, err)
}

func (*operation) end() {}

// within adds this invocation to an error of the module that it runs.
func (o *operation) within(err error) error {
	if e, ok := errors.AsType[*eval.Error](err); ok {
		e.Frames = append(e.Frames, o.op.Span)
	}
	return err
}

func (o *operation) perform(ctx context.Context, _ *eval.Env, res *result) error {
	if o.op.Module != nil { // gdx.md, section 13.14
		sum, out, err := o.program(deeper(ctx), o.op.Module, o.inner, false)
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
	before := *res
	run := func() error {
		return impl(ctx, &call{
			Engine: o.Engine, dry: o.dry, host: o.machine, args: o.args, mask: o.op.Mask, result: res,
			session: o.session, event: o.event,
		})
	}
	err := run()
	if failed := o.fromSource(ctx, err); failed != nil {
		return failed
	}
	if known, ok := errors.AsType[*host.Error](err); ok && known.Code == diag.HostUnreachable && o.session != nil {
		// The connection was lost before the operation, and nobody knew it.
		o.session.lost(o.machine)
		*res = before
		if err := o.acquire(ctx); err != nil {
			res.outcome, res.changed = notStarted, new(false)
			return err
		}
		err = run()
	}
	if err == nil {
		return nil
	}
	if known, ok := errors.AsType[*host.Error](err); ok {
		switch {
		case known.Code == diag.HostUnreachable:
			res.outcome = notStarted
		case known.Code == diag.ConnectionLost:
			res.outcome = unknown
			if o.session != nil {
				o.session.lost(o.machine)
			}
		case known.Code == diag.OperationFailed && res.outcome == completed:
			res.outcome = unknown
		}
		return failure(o.op.Span, known.Code, known.Error())
	}
	res.outcome = unknown
	return o.stopped(ctx, err)
}

// stopped is the failure of an operation that the end of ctx stopped.
func (o *operation) stopped(ctx context.Context, err error) error {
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
	sessions                 []*session
}

func (*group) describe(ev *Event) { ev.Group = true }

func (*group) module() bool { return false }

func (*group) connect(context.Context, *execution) error { return nil }

func (g *group) end() { g.leave(g.sessions) }

func (g *group) prepare(env *eval.Env) (args map[string]any, err error) {
	g.concurrency, g.maxFailures = 1, 1
	if g.group.Parallel {
		g.concurrency, g.maxFailures, err = limits(&g.group.Execution, env)
	}
	return nil, err
}

func (g *group) perform(ctx context.Context, env *eval.Env, res *result) error {
	ctx = deeper(ctx)
	inner := eval.NewEnv(env)
	var sum effects
	var err error
	if g.sessions, err = g.enter(g.group.Head, inner); err != nil {
		res.of(sum, err)
		return err
	}
	openHandlers(g.group.Handlers, inner)
	if g.concurrency > 1 {
		sum, err = g.batches(ctx, g.group.Steps, inner, g.concurrency, g.maxFailures)
	} else {
		sum, err = g.sequence(ctx, g.group.Steps, inner)
	}
	if err == nil {
		err = g.handlers(ctx, g.group.Handlers, inner, &sum)
	}
	if err == nil {
		res.output, err = sum.output(g.group.Output, inner, true)
	}
	res.of(sum, err)
	return err
}
