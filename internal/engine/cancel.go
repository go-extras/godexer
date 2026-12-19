package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
)

// errDeadline ends the context of an execution whose deadline has passed.
var errDeadline = errors.New("the deadline has passed")

// failure is an error at a place of a scenario.
func failure(at diag.Span, code, message string) error {
	return &eval.Error{Diagnostic: diag.Diagnostic{Span: at, Code: code, Message: message}}
}

// interrupted is the error of a step that the end of ctx stopped.
func interrupted(ctx context.Context, at diag.Span) error {
	cause := context.Cause(ctx)
	if errors.Is(cause, errDeadline) {
		return failure(at, diag.Timeout, cause.Error())
	}
	return failure(at, diag.Canceled, cause.Error())
}

// isInterruption reports whether an error is one that interrupted returns.
func isInterruption(err error) bool {
	e, ok := errors.AsType[*eval.Error](err)
	return ok && (e.Code == diag.Timeout || e.Code == diag.Canceled)
}

// cleanupKey is the key of the function in a context that returns the
// context of the cleanup.
type cleanupKey struct{}

// forHooks returns the context in which hooks run: ctx, or that of the
// cleanup if ctx has ended (execution.md, section 8).
func forHooks(ctx context.Context) context.Context {
	if ctx.Err() == nil {
		return ctx
	}
	if cleanup, ok := ctx.Value(cleanupKey{}).(func() context.Context); ok {
		return cleanup()
	}
	return ctx
}

// cleanable gives a context a limited time for hooks after its end. around is
// the context of the invocation around it, or nil for a run. The caller calls
// stop when nothing runs in the context any more.
func (e *Engine) cleanable(ctx, around context.Context) (out context.Context, stop func()) {
	parent := around
	if parent == nil {
		parent = context.WithoutCancel(ctx)
	}
	life, stop := context.WithCancel(parent)
	var get func() context.Context
	begin := sync.OnceValue(func() context.Context {
		limit := e.Cleanup
		if limit == 0 {
			limit = 30 * time.Second
		}
		c, cancel := context.WithTimeoutCause(life, limit, errors.New("the time for the cleanup has passed"))
		context.AfterFunc(life, cancel)
		if around == nil && e.Abort != nil {
			go func() {
				select {
				case <-e.Abort:
					cancel()
				case <-c.Done():
				}
			}()
		}
		return context.WithValue(c, cleanupKey{}, get)
	})
	get = func() context.Context {
		if around != nil && around.Err() != nil { // the run was canceled too
			return forHooks(around)
		}
		return begin()
	}
	return context.WithValue(ctx, cleanupKey{}, get), stop
}

// pause waits for a time or for the end of ctx.
func (e *Engine) pause(ctx context.Context, d time.Duration) error {
	if e.Sleep != nil {
		return e.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}
