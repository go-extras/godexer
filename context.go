package godexer

import (
	"context"
	"time"
)

// Context returns the context of the current execution.
// It is never nil. Long-running commands should stop when it is done.
func (c *ExecutorContext) Context() context.Context {
	if c == nil || c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

// SleepContext calls sleep for the given duration and returns early
// with the context error if ctx is done first.
func SleepContext(ctx context.Context, d time.Duration, sleep func(time.Duration)) error {
	if ctx.Done() == nil {
		sleep(d)
		return nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		sleep(d)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// withContext makes a child executor inherit the context of its parent.
func withContext(ctx context.Context) func(ex *Executor) {
	return func(ex *Executor) {
		ex.ectx.ctx = ctx
	}
}
