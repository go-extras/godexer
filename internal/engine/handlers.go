package engine

import (
	"context"
	"slices"
	"sync"

	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
)

// pending holds the handlers that were notified during one execution of a
// scope, in the order of their first notification (gdx.md, section 27). Each
// runs at most once.
type pending struct {
	mu   sync.Mutex
	list []*ir.Handler
	ran  []*ir.Handler
	// maybe has the handlers that may run in a dry run, in the order in
	// which they became possible (dry-run.md, section 7).
	maybe []*ir.Handler
}

// notify schedules the handlers of a step that changed something.
func notify(x *ir.Execution, env *eval.Env) {
	each(x, env, func(p *pending, h *ir.Handler) {
		if !slices.Contains(p.list, h) && !slices.Contains(p.ran, h) {
			p.list = append(p.list, h)
		}
	})
}

// notifyMaybe makes the handlers of a step possible in a dry run: changed
// of the step is unknown (dry-run.md, section 7).
func notifyMaybe(x *ir.Execution, env *eval.Env) {
	each(x, env, func(p *pending, h *ir.Handler) {
		if !slices.Contains(p.maybe, h) {
			p.maybe = append(p.maybe, h)
		}
	})
}

// each calls add for every handler that a step notifies.
func each(x *ir.Execution, env *eval.Env, add func(*pending, *ir.Handler)) {
	for _, h := range x.Notify {
		p, _ := env.Get(h.Pending).(*pending)
		if p == nil {
			continue
		}
		p.mu.Lock()
		add(p, h)
		p.mu.Unlock()
	}
}

func (p *pending) next() *ir.Handler {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return nil
	}
	h := p.list[0]
	p.list, p.ran = p.list[1:], append(p.ran, h)
	return h
}

// openHandlers prepares the handlers of a scope for one execution.
func openHandlers(hs *ir.Handlers, env *eval.Env) {
	if hs != nil {
		env.Set(hs.Pending, &pending{})
	}
}

// handlers runs the notified handlers of a scope whose steps succeeded.
// A handler that a handler notifies runs after it.
func (r *run) handlers(ctx context.Context, hs *ir.Handlers, env *eval.Env, sum *effects) error {
	if hs == nil {
		return nil
	}
	p, _ := env.Get(hs.Pending).(*pending)
	for h := p.next(); h != nil; h = p.next() {
		if sum.left {
			ctx = afterLeftOut(ctx)
		}
		at := r.enterFrame(ctx, &Frame{Kind: FrameHandler, Name: h.Name, Span: h.Span, Index: -1, Caller: env})
		more, err := r.sequence(at, h.Steps, eval.NewEnv(env))
		sum.add(more)
		if err != nil {
			return err
		}
	}
	for _, h := range p.maybe {
		if slices.Contains(p.ran, h) {
			continue
		}
		r.report(&Event{Kind: Finished, Operation: "handler", Handler: h.Name, Span: h.Span, Index: -1, Depth: depthOf(ctx), State: stateUnknown})
		sum.left, sum.maybe = true, true
	}
	return nil
}
