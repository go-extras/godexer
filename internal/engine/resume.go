package engine

import (
	"context"
	"slices"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// The decisions for a step whose outcome in the earlier run is unknown
// (resume.md, section 8.5).
const (
	Repeat = "repeat"
	Done   = "done"
)

// Resume continues an earlier run from its record (resume.md).
type Resume struct {
	Earlier Earlier
	// Decision is Repeat, Done, or "" for none.
	Decision string
}

// Earlier gives the entries of the record of the earlier run.
type Earlier interface {
	// Find returns the entry of an execution, or nil if the record has none.
	Find(p Place) *Entry
	// UnknownInside reports whether the record holds an operation with an
	// unknown outcome that is not safe to perform again inside an execution,
	// at any depth.
	UnknownInside(p Place) bool
}

// Location is an execution around a step, or the step itself.
type Location struct {
	Span  diag.Span
	Index int // -1 if the step is not repeated
	Key   string
}

// Place says which execution of a step an entry of a record belongs to
// (resume.md, section 3).
type Place struct {
	In []Location // from the outermost to the innermost
	Location
}

// Entry is an execution in the record of the earlier run.
type Entry struct {
	Status, Outcome string
	Description     string // as the earlier run computed it
	Changed         *bool  // nil if it is not known
	Attempts        int
	Duration        time.Duration
	Code, Message   string // of the error, if it failed
	Tolerated       bool
	Repeatable      bool
	// Result has the result fields of an operation and "output". A value
	// that the record does not hold is rt.NotKept.
	Result map[string]any
}

// scopeKey is the key of the scope of the steps in a context.
type scopeKey struct{}

// scope is what is around the steps that run in a context.
type scope struct {
	in []Location
	// fresh says that nothing is taken from the record (resume.md, section
	// 5): the steps are in the hooks of a performed operation, or in a group
	// or an invocation that starts again.
	fresh bool
}

func scopeOf(ctx context.Context) scope {
	sc, _ := ctx.Value(scopeKey{}).(scope)
	return sc
}

func within(ctx context.Context, sc scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, sc)
}

// never reports whether a failure is one that no policy tolerates or tries
// again (resume.md, section 13).
func never(err error) bool {
	code := codeOf(err)
	return code == diag.ValueNotKept || code == diag.UnknownOutcome
}

// isOperation reports whether the execution performs an operation, and so
// is neither a group nor a module invocation.
func (s *execution) isOperation() bool {
	o, ok := s.body.(*operation)
	return ok && o.op.Module == nil
}

// fromRecord applies the record of the earlier run to an execution
// (resume.md, sections 4, 5 and 8). It returns true if the execution is over:
// it was taken, counts as done, or failed with GDX5401.
func (s *execution) fromRecord(ctx context.Context, sc scope) (done, bool) {
	place := Place{In: sc.in, Location: Location{Span: s.Span, Index: s.event.Index, Key: s.event.Key}}
	prior := s.Resume.Earlier.Find(place)
	if prior == nil {
		return done{}, false
	}
	op := s.isOperation()
	if op {
		s.prior = prior // its change counts
	}
	if sc.fresh {
		if op {
			return s.ask(ctx, prior, sc)
		}
		return done{}, false
	}
	switch {
	case s.makesStream(prior):
		// A record keeps where a stream was, not how to read it. The
		// operation has no effect, so it is performed again (network.md,
		// section 10.5).
		s.guarded = true
		return done{}, false
	case prior.Status == skipped, op && (prior.Status == success || prior.Tolerated):
		return s.take(ctx, prior), true
	case !op && prior.Status == failed && prior.Tolerated:
		if _, group := s.body.(*group); !group { // a module invocation as a whole
			return s.take(ctx, prior), true
		}
	}
	s.guarded = prior.Attempts > 0 // the guard was true
	if op {
		return s.ask(ctx, prior, sc)
	}
	if prior.Status == failed && !prior.Tolerated && (len(s.OnFailure) > 0 || len(s.Always) > 0) {
		if s.Resume.Decision != Repeat && s.Resume.Earlier.UnknownInside(place) {
			return s.undecided(), true
		}
		s.restart = true
		s.event.Anew = true
	}
	return done{}, false
}

// makesStream reports whether the execution is an operation that
// succeeded in the earlier run and whose output is a stream.
func (s *execution) makesStream(prior *Entry) bool {
	cmd := s.command()
	return prior.Status == success && cmd != nil && cmd.Output != nil && cmd.Output.Has(types.Stream)
}

// ask decides about an operation that is performed again whose outcome in
// the earlier run is unknown (resume.md, section 8.1). sc is the scope of
// the execution.
func (s *execution) ask(ctx context.Context, prior *Entry, sc scope) (done, bool) {
	if prior.Status != failed || prior.Outcome != unknown || prior.Repeatable || prior.Tolerated && !sc.fresh {
		return done{}, false
	}
	switch s.Resume.Decision {
	case Repeat:
		return done{}, false
	case Done:
		return s.countDone(ctx, prior), true
	}
	return s.undecided(), true
}

// take publishes the result that the record holds and goes through the
// hooks (resume.md, sections 4 and 5.1).
func (s *execution) take(ctx context.Context, prior *Entry) done {
	s.result = takenResult(prior)
	s.event.Taken = true
	s.event.Description = prior.Description // nothing is evaluated (resume.md, section 4)
	return s.over(ctx)
}

// countDone makes the operation count as done (resume.md, section 8.3).
func (s *execution) countDone(ctx context.Context, prior *Entry) done {
	s.result = &result{status: success, outcome: completed, attempts: prior.Attempts, duration: prior.Duration, output: rt.Missing}
	cmd := s.command()
	s.result.fields = make(map[string]any, len(cmd.Result))
	for _, f := range cmd.Result {
		s.result.fields[f.Name] = rt.NotKept
	}
	if cmd.Output != nil || s.Output != nil {
		s.result.output = rt.NotKept
	}
	s.event.Done = true
	return s.over(ctx)
}

// over reports an execution whose result is known without performing it,
// notifies its handlers, and goes through its hooks.
func (s *execution) over(ctx context.Context) done {
	s.finish()
	if s.result.status == skipped {
		return done{result: s.result}
	}
	sum := s.result.effects()
	if s.result.status == success && sum.changed {
		notify(s.Execution, s.env)
	}
	hooks, err := s.hooks(ctx)
	lost := sum.lost
	sum.add(hooks)
	if err == nil {
		sum.lost = lost
	}
	return done{result: s.result, effects: sum, err: err}
}

// undecided fails an execution with GDX5401 (resume.md, section 8.4).
func (s *execution) undecided() done {
	err := failure(s.Span, diag.UnknownOutcome,
		"the outcome of an operation in the earlier run is unknown, it is not safe to perform it again, and nobody decided what to do")
	s.result = &result{status: failed, outcome: unknown, output: rt.Missing}
	s.result.fail(err)
	s.event.Undecided = true
	s.finish()
	return done{result: s.result, effects: s.result.effects(), err: err}
}

// takenResult is the result that an entry of the record holds (resume.md,
// section 7.1).
func takenResult(e *Entry) *result {
	if e.Status == skipped {
		return newResult()
	}
	res := &result{
		status: e.Status, outcome: e.Outcome, changed: e.Changed, attempts: e.Attempts, duration: e.Duration,
		output: rt.Missing,
	}
	if e.Code != "" {
		res.err = &eval.Error{Diagnostic: diag.Diagnostic{Code: e.Code, Message: e.Message}}
	}
	for name, v := range e.Result {
		if name == "output" {
			res.output = v
			continue
		}
		if res.fields == nil {
			res.fields = make(map[string]any, len(e.Result))
		}
		res.fields[name] = v
	}
	return res
}

// safe has the operations that change no machine, whatever their arguments
// are (resume.md, section 8.2).
var safe = []string{"message", "sleep", "fail", "password", "facts"}

// repeatable judges whether an operation that ended is safe to perform again
// (resume.md, section 8.2).
func (s *execution) repeatable() bool {
	if !s.isOperation() {
		return false
	}
	if cmd := contract.Commands()[s.Name]; cmd != nil && cmd.Reconciles || slices.Contains(safe, s.Name) {
		return true
	}
	if readOnly, _ := s.event.Args["readOnly"].(bool); readOnly {
		return true
	}
	if s.Skips { // exec with creates or removes checks again before it starts
		return true
	}
	recovery := policy[string](s, "recovery")
	return recovery == "retry" || recovery == "reconcile"
}
