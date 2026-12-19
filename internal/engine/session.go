package engine

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// session is a session of a scenario (sessions.md). It opens its connection
// when an operation needs it.
type session struct {
	*run
	name string
	// fixed is a machine that needs no opening and is never closed here: the
	// one that runs the engine, or one that the program provides.
	fixed    host.Machine
	settings host.Settings
	via      *session

	mu      sync.Mutex
	machine host.Machine // nil while there is no connection
	opening *opening     // nil if nobody opens it now
	// unknown says that a setting is unknown in a dry run. The session is
	// never opened.
	unknown bool
	// notKept is the error of a setting that reads a value that a resumed
	// run did not keep. An operation that needs the session fails with it
	// (resume.md, section 7.2).
	notKept error
}

// opening is an attempt to open a session, which several operations can
// wait for.
type opening struct {
	done    chan struct{}
	machine host.Machine
	err     error
}

// enter evaluates the values and the sessions of a scope. The sessions are
// valid also with an error.
func (r *run) enter(head []ir.Step, env *eval.Env) ([]*session, error) {
	var out []*session
	for _, s := range head {
		switch s := s.(type) {
		case *ir.Let:
			if err := eval.Let(s, env); err != nil {
				return out, err
			}
		case *ir.Sessions:
			for _, item := range s.Items {
				one, err := r.session(item, env)
				if err != nil {
					return out, err
				}
				env.Set(item.Var, one)
				out = append(out, one)
			}
		}
	}
	return out, nil
}

// session evaluates the settings of a session.
func (r *run) session(item *ir.Session, env *eval.Env) (*session, error) {
	out := &session{run: r, name: item.Var.Name}
	if item.Type == "local" {
		out.fixed = r.Host
		return out, nil
	}
	values, err := eval.Eval(item.Settings, env)
	if errors.Is(err, eval.ErrUnknown) {
		out.unknown = true
		return out, nil
	}
	if eval.NotKept(err) {
		out.notKept = err
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	out.settings.Type = item.Type
	out.settings.Values, _ = values.(map[string]any)
	typ := contract.Sessions()[item.Type]
	for _, f := range item.Settings.Fields {
		if err := withinLimits(f, typ.Setting(f.Name), out.settings.Values[f.Name]); err != nil {
			return nil, err
		}
	}
	if item.Via != nil {
		out.via, _ = env.Get(item.Via).(*session)
	}
	return out, nil
}

// withinLimits tests the value of an argument or a setting.
func withinLimits(f *ir.Field, a *contract.CommandArg, v any) error {
	if rec, ok := f.Value.(*ir.Record); ok && a.Fields != nil {
		fields, _ := v.(map[string]any)
		for _, part := range rec.Fields {
			i := slices.IndexFunc(a.Fields, func(b *contract.CommandArg) bool { return b.Name == part.Name })
			if err := withinLimits(part, a.Fields[i], fields[part.Name]); err != nil {
				return err
			}
		}
		return nil
	}
	err := a.Check(v)
	if err == nil {
		return nil
	}
	msg := f.Name + ": " + err.Error()
	if ir.LevelOf(f.Value) != ir.Public {
		msg = eval.Hidden(diag.InvalidArgument)
	}
	return failure(f.Value.Base().Span, diag.InvalidArgument, msg)
}

// ready reports whether an operation can start without waiting for the
// connection.
func (s *session) ready() bool {
	if s.fixed != nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.machine != nil && s.machine.Alive()
}

// acquire returns the machine of the session, and opens the connection if
// there is none. ev describes the operation that needs it.
func (s *session) acquire(ctx context.Context, ev *Event) (host.Machine, error) {
	if s.fixed != nil {
		return s.fixed, nil
	}
	if s.notKept != nil {
		return nil, s.notKept
	}
	for {
		m, o, mine := s.current()
		if m != nil {
			return m, nil
		}
		if mine {
			o.machine, o.err = s.open(ctx, ev)
			s.mu.Lock()
			s.machine, s.opening = o.machine, nil
			s.mu.Unlock()
			close(o.done)
			return o.machine, o.err
		}
		select {
		case <-o.done:
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
		if _, ok := errors.AsType[*host.Error](o.err); ok {
			return nil, o.err
		}
		// It is open, or the operation that opened it was ended.
	}
}

// current returns the machine if the connection is alive. Otherwise it
// returns the opening to wait for, and mine is true if the caller has to
// open it.
func (s *session) current() (m host.Machine, o *opening, mine bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.machine != nil && s.machine.Alive() {
		return s.machine, nil, false
	}
	s.drop()
	if s.opening == nil {
		s.opening, mine = &opening{done: make(chan struct{})}, true
	}
	return nil, s.opening, mine
}

// open makes up to "reconnect.attempts" tries to open the connection
// (sessions.md, section 6.3).
func (s *session) open(ctx context.Context, ev *Event) (host.Machine, error) {
	reconnect, _ := s.settings.Values["reconnect"].(map[string]any)
	attempts, _ := reconnect["attempts"].(int64)
	for try := int64(1); ; try++ {
		settings := s.settings
		if s.via != nil {
			var err error
			if settings.Via, err = s.via.acquire(ctx, ev); err != nil {
				return nil, err
			}
		}
		s.tell(ev, Opening, 0)
		m, err := s.connect(ctx, settings)
		if err == nil {
			return m, nil
		}
		known, _ := errors.AsType[*host.Error](err)
		if known == nil || known.Code != diag.HostUnreachable || try >= attempts {
			return nil, err
		}
		if wait := backoff(reconnect, try); wait > 0 {
			s.tell(ev, Waiting, wait)
			if err := s.pause(ctx, wait); err != nil {
				return nil, err
			}
		}
	}
}

func (s *session) connect(ctx context.Context, settings host.Settings) (host.Machine, error) {
	if s.Open != nil {
		return s.Open(ctx, settings)
	}
	return host.Open(ctx, settings)
}

// tell reports something about the session while an operation waits for it.
func (s *session) tell(ev *Event, kind EventKind, wait time.Duration) {
	s.report(&Event{Kind: kind, Session: s.name, Span: ev.Span, Index: ev.Index, Key: ev.Key, Depth: ev.Depth, Wait: wait})
}

// drop forgets a machine whose connection was lost. The caller has the lock.
func (s *session) drop() {
	if s.machine != nil {
		_ = s.machine.Close() // the connection is gone
		s.machine = nil
	}
}

// lost tells the session that the connection broke during an operation.
func (s *session) lost(m host.Machine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fixed == nil && s.machine == m {
		s.drop()
	}
}

// leave closes the sessions of a scope, the last one first.
func (r *run) leave(sessions []*session) {
	for _, s := range slices.Backward(sessions) {
		s.mu.Lock()
		if s.machine != nil && s.machine.Alive() {
			ev := &Event{Kind: Closed, Session: s.name, Index: -1, Machine: s.machine.Name()}
			if err := s.machine.Close(); err != nil {
				ev.Err = err
			}
			s.machine = nil
			r.report(ev)
		}
		s.drop()
		s.mu.Unlock()
	}
}

// backoff returns the time before the next try (execution.md, section 3.2).
// rule has the fields "delay", "backoff" and "maxDelay", and tries is the
// number of tries that failed.
func backoff(rule map[string]any, tries int64) time.Duration {
	d, _ := rule["delay"].(time.Duration)
	if rule["backoff"] == "exponential" {
		for range tries - 1 {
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
	if limit, ok := rule["maxDelay"].(time.Duration); ok {
		d = min(d, limit)
	}
	return d
}

// hide returns a result without the fields that are sensitive.
func hide(result map[string]any, names []string) map[string]any {
	for _, name := range names {
		if _, ok := result[name]; ok {
			result[name] = rt.Redacted
		}
	}
	return result
}
