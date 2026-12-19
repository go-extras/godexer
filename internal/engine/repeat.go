package engine

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// limits evaluates "concurrency" and "maxFailures". Each is 1 if it is not
// given.
func limits(x *ir.Execution, env *eval.Env) (concurrency, maxFailures int64, err error) {
	one := func(x ir.Expr) (int64, error) {
		if x == nil {
			return 1, nil
		}
		v, err := limited(x, env, contract.AtLeastOne)
		n, _ := v.(int64)
		return n, err
	}
	if concurrency, err = one(x.Concurrency); err != nil {
		return 0, 0, err
	}
	maxFailures, err = one(x.MaxFailures)
	return concurrency, maxFailures, err
}

// schedule starts jobs in their order, at most concurrency at the same time.
// None starts after maxFailures of them failed, or after the end of ctx. It
// returns what became of those that started, which are the first ones.
func schedule(ctx context.Context, n int, concurrency, maxFailures int64, job func(i int, began func()) done) []done {
	out := make([]done, n)
	slots := make(chan struct{}, min(concurrency, int64(max(n, 1))))
	started := 0
	var failures atomic.Int64
	var jobs sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		if failures.Load() >= maxFailures || ctx.Err() != nil {
			break
		}
		started++
		working := make(chan struct{})
		began := sync.OnceFunc(func() { close(working) })
		run := func() {
			defer began()
			if out[i] = job(i, began); out[i].err != nil {
				failures.Add(1)
			}
			<-slots
		}
		if concurrency > 1 {
			jobs.Go(run)
			<-working
		} else {
			run()
		}
	}
	jobs.Wait()
	return out[:started]
}

// firstFailure returns the error of the first job that failed, and tells
// whether its outcome is unknown.
func firstFailure(jobs []done) (lost bool, err error) {
	for _, d := range jobs {
		if d.err != nil {
			return d.effects.lost, d.err
		}
	}
	return false, nil
}

// element is an element of a collection with its index or key.
type element struct {
	key, value any
}

func elementsOf(collection any) []element {
	var out []element
	switch c := collection.(type) {
	case []any:
		for i, v := range c {
			out = append(out, element{int64(i), v})
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(c)) {
			out = append(out, element{k, c[k]})
		}
	}
	return out
}

// repeat executes a step for every element of a collection (execution.md,
// section 5).
func (r *run) repeat(ctx context.Context, x *ir.Execution, create func() body, env *eval.Env, began func()) done {
	start := time.Now()
	res := newResult()
	res.fields = map[string]any{"iterations": make([]any, 0)}
	if x.Items {
		res.fields["items"] = make([]any, 0)
	}
	collection, err := eval.Eval(x.Each.In, env)
	var concurrency, maxFailures int64
	if err == nil {
		concurrency, maxFailures, err = limits(x, env)
	}
	if r.dry && errors.Is(err, eval.ErrUnknown) {
		r.unknownStep(&Event{Operation: x.Name, Span: x.Span, Index: -1, Depth: depthOf(ctx)}, res)
		notifyMaybe(x, env)
		began()
		return done{result: res, effects: res.effects()}
	}
	if err != nil {
		res.fail(err)
		res.duration = time.Since(start)
		return done{result: res, err: err}
	}
	elements := elementsOf(collection)
	jobs := schedule(ctx, len(elements), concurrency, maxFailures, func(i int, started func()) done {
		inner := eval.NewEnv(env)
		ev := &Event{Index: i}
		if x.Each.Key != nil {
			inner.Set(x.Each.Key, elements[i].key)
		}
		inner.Set(x.Each.Value, elements[i].value)
		ev.Key, _ = elements[i].key.(string)
		at := r.iteration(ctx, x, i, elements[i].key, env)
		r.stopIteration(at, x, inner)
		return r.once(at, x, create(), inner, ev, func() { started(); began() })
	})
	lost, err := firstFailure(jobs)
	if err == nil && len(jobs) < len(elements) {
		err = interrupted(ctx, x.Span)
	}
	res.collect(jobs)
	if err != nil {
		res.fail(err)
	}
	res.duration = time.Since(start)
	var sum effects
	for _, d := range jobs {
		sum.add(d.effects)
	}
	sum.lost = lost
	return done{result: res, effects: sum, err: err}
}

// collect makes r the result of a repeated step whose iterations ended. It
// is a success or was skipped.
func (r *result) collect(jobs []done) {
	items, iterations := make([]any, 0, len(jobs)), make([]any, 0, len(jobs))
	var sum effects
	ran, lost := false, false
	for _, d := range jobs {
		one := d.result
		if one.state == stateUnknown { // dry-run.md, section 5.3
			iterations = append(iterations, rt.Unknown)
			r.unknownFields = []string{"status", "outcome", "succeeded", "skipped", "attempts"}
			if _, ok := r.fields["items"]; ok {
				r.unknownFields = append(r.unknownFields, "items")
			}
		} else {
			iterations = append(iterations, one.value())
		}
		if one.status == success && one.output != rt.Missing {
			items = append(items, one.output)
		}
		ran = ran || one.status != skipped
		lost = lost || d.err != nil && one.outcome == unknown
		r.attempts += one.attempts
		sum.add(one.effects())
	}
	r.fields["iterations"] = iterations
	if _, ok := r.fields["items"]; ok {
		r.fields["items"] = items
	}
	r.changed = sum.aggregate()
	r.changedUnknown = sum.maybe && !sum.changed
	if r.changedUnknown {
		r.changed = nil
	}
	if sum.left {
		r.state = statePlanned
	}
	if ran || len(jobs) == 0 {
		r.status = success
	}
	failedOne := slices.ContainsFunc(jobs, func(d done) bool { return d.err != nil })
	switch {
	case lost:
		r.outcome = unknown
	case sum.began, r.status == success && !failedOne:
		r.outcome = completed
	}
}

// batches runs the steps between two blocks of values at the same time
// (execution.md, section 6.1).
func (r *run) batches(ctx context.Context, steps []ir.Step, env *eval.Env, concurrency, maxFailures int64) (effects, error) {
	var sum effects
	for len(steps) > 0 {
		if let, ok := steps[0].(*ir.Let); ok {
			r.stop(ctx, let, env)
			if err := eval.Let(let, env); err != nil {
				return sum, err
			}
			steps = steps[1:]
			continue
		}
		n := slices.IndexFunc(steps, func(s ir.Step) bool { _, ok := s.(*ir.Let); return ok })
		if n < 0 {
			n = len(steps)
		}
		batch := steps[:n]
		steps = steps[n:]
		jobs := schedule(ctx, n, concurrency, maxFailures, func(i int, began func()) done {
			r.stop(ctx, batch[i], env)
			return r.step(ctx, batch[i], env, began)
		})
		for i, d := range jobs {
			sum.add(d.effects)
			publish(batch[i], d, env)
		}
		if sum.left {
			ctx = afterLeftOut(ctx)
		}
		lost, err := firstFailure(jobs)
		if err == nil && len(jobs) < n {
			err = interrupted(ctx, spanOf(batch[len(jobs)]))
		}
		sum.lost = lost
		if err != nil {
			return sum, err
		}
	}
	return sum, nil
}
