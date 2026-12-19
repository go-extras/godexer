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
}

// notify schedules the handlers of a step that changed something.
func notify(x *ir.Execution, env *eval.Env) {
	for _, h := range x.Notify {
		p, _ := env.Get(h.Pending).(*pending)
		if p == nil {
			continue
		}
		p.mu.Lock()
		if !slices.Contains(p.list, h) && !slices.Contains(p.ran, h) {
			p.list = append(p.list, h)
		}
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
		more, err := r.sequence(ctx, h.Steps, eval.NewEnv(env))
		sum.add(more)
		if err != nil {
			return err
		}
	}
	return nil
}
