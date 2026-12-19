// Package progress shows the events of a run of a scenario to a person.
package progress

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	internallogger "github.com/go-extras/godexer/internal/logger"
)

// New returns a Progress that writes to w what level allows. place gives
// the position that a person sees.
func New(w io.Writer, level internallogger.Level, place func(diag.Span) diag.Span) *Progress {
	return &Progress{w: w, level: level, place: place}
}

// Progress shows the events of a run to a person.
type Progress struct {
	w     io.Writer
	level internallogger.Level
	place func(diag.Span) diag.Span

	mu        sync.Mutex // steps can run at the same time
	described map[step]bool
}

// step is an execution of a step: its place, and the element of its
// collection.
type step struct {
	at    diag.Span
	index int
}

// Report shows an event. Steps can report at the same time.
func (p *Progress) Report(ev engine.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch ev.Kind {
	case engine.Started:
		p.started(ev)
		return
	case engine.Waiting:
		what := ev.Operation + " failed"
		if ev.Session != "" {
			what = "the session " + ev.Session + " cannot be opened"
		}
		p.printf(internallogger.InfoLevel, "%s: %s, trying again in %s", p.place(ev.Span), what, ev.Wait)
		return
	case engine.Opening:
		p.printf(internallogger.DebugLevel, "%s: opening the session %s", p.place(ev.Span), ev.Session)
		return
	case engine.Closed:
		if ev.Err != nil {
			p.printf(internallogger.WarnLevel, "the session %s (%s) could not be closed: %v", ev.Session, ev.Machine, ev.Err)
		} else {
			p.printf(internallogger.DebugLevel, "closed the session %s (%s)", ev.Session, ev.Machine)
		}
		return
	}
	status, _ := ev.Result["status"].(string)
	if ev.State != "" { // a dry run: "planned" or "unknown"
		status = ev.State
	}
	changed := "maybe changed"
	if v, known := ev.Result["changed"].(bool); known {
		changed = map[bool]string{true: "changed", false: "not changed"}[v]
	}
	elapsed, _ := ev.Result["duration"].(time.Duration)
	p.printf(internallogger.DebugLevel, "%s: %s: %s, %s, %s",
		p.place(ev.Span), ev.Operation, status, changed, elapsed.Round(time.Millisecond))
	level := internallogger.DebugLevel
	if status == "failed" {
		level = internallogger.ErrorLevel
	}
	for _, stream := range []string{"stdout", "stderr"} {
		if text, _ := ev.Result[stream].(string); text != "" {
			p.printf(level, "%s of %s:\n%s", stream, ev.Operation, indent(text))
		}
	}
}

func (p *Progress) started(ev engine.Event) {
	// The first try can fail before it starts, while a session is opened.
	if key := (step{ev.Span, ev.Index}); ev.Description != "" && (ev.Attempt == 1 || !p.described[key]) {
		if p.described == nil {
			p.described = make(map[step]bool)
		}
		p.described[key] = true
		p.printf(internallogger.InfoLevel, "%s", ev.Description)
	}
	if ev.Operation == "message" {
		p.printf(internallogger.InfoLevel, "%s", ev.Args["text"])
	}
}

func (p *Progress) printf(level internallogger.Level, format string, args ...any) {
	if p.level.Allows(level) {
		fmt.Fprintf(p.w, format+"\n", args...)
	}
}

func indent(text string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n    ")
}
