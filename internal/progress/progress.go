// Package progress shows the events of a run of a scenario: as text for a
// person, or as a stream of JSON objects for a program.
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

// Reporter takes the events of a run, and its end.
type Reporter interface {
	Report(ev engine.Event)
	// Finish ends the output. err is the error of the run, or nil.
	Finish(err error)
}

// New returns a Progress that writes to w what level allows. place gives
// the position that a person sees.
func New(w io.Writer, level internallogger.Level, place func(diag.Span) diag.Span) *Progress {
	return &Progress{w: w, level: level, place: place, start: time.Now()}
}

// Progress shows the events of a run to a person.
//
// A group is a line of its own, and its steps are indented under it. A step
// with a description is a line that starts with "- " and ends with its
// status. The text of message starts with "> ". With the level debug, the
// steps without a description and the output of processes are shown too.
type Progress struct {
	w     io.Writer
	level internallogger.Level
	place func(diag.Span) diag.Span
	start time.Time

	mu        sync.Mutex // steps can run at the same time
	described map[step]bool
	// open is the step whose line waits for its status, if any.
	open  *step
	count counts
}

// step is an execution of a step: its place, and the element of its
// collection.
type step struct {
	at    diag.Span
	index int
}

// counts are the numbers of operations that ended, by their status.
type counts struct {
	ok, changed, done, taken, skipped, failed, planned, unknown int
}

// Report shows an event. Steps can report at the same time.
func (p *Progress) Report(ev engine.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch ev.Kind {
	case engine.Started:
		p.started(ev)
	case engine.Waiting:
		what := ev.Operation + " failed"
		if ev.Session != "" {
			what = "the session " + ev.Session + " cannot be opened"
		}
		p.linef(internallogger.InfoLevel, ev.Depth+1, "%s, trying again in %s", what, ev.Wait)
	case engine.Opening:
		p.linef(internallogger.DebugLevel, ev.Depth, "opening the session %s (%s)", ev.Session, p.at(ev.Span))
	case engine.Closed:
		if ev.Err != nil {
			p.linef(internallogger.WarnLevel, 0, "the session %s (%s) could not be closed: %v", ev.Session, ev.Machine, ev.Err)
		} else {
			p.linef(internallogger.DebugLevel, 0, "closed the session %s (%s)", ev.Session, ev.Machine)
		}
	case engine.Finished:
		p.finished(ev)
	}
}

func (p *Progress) started(ev engine.Event) {
	key := step{ev.Span, ev.Index}
	switch {
	case ev.Operation == "message":
		p.linef(internallogger.InfoLevel, ev.Depth, "> %s", ev.Args["text"])
	case ev.Attempt > 1 && p.described[key]:
		// The line was shown at the first try.
	case ev.Group || ev.Module != "":
		if ev.Description != "" {
			p.linef(internallogger.InfoLevel, ev.Depth, "%s", ev.Description)
		}
	case p.shows(ev):
		if p.described == nil {
			p.described = make(map[step]bool)
		}
		p.described[key] = true
		p.end()
		fmt.Fprintf(p.w, "%s- %s ...", strings.Repeat("  ", ev.Depth), p.name(ev))
		p.open = &key
	}
}

// shows tells whether a step has a line: a step with a description by
// default, every step with the level debug.
func (p *Progress) shows(ev engine.Event) bool {
	if ev.Description != "" {
		return p.level.Allows(internallogger.InfoLevel)
	}
	return p.level.Allows(internallogger.DebugLevel)
}

// name is what the line of a step shows.
func (p *Progress) name(ev engine.Event) string {
	if ev.Description != "" {
		return ev.Description
	}
	return ev.Operation + " (" + p.at(ev.Span) + ")"
}

func (p *Progress) finished(ev engine.Event) {
	status := statusOf(ev)
	if ev.Group || ev.Module != "" {
		if status == "failed" {
			p.linef(internallogger.DebugLevel, ev.Depth, "%s failed", p.name(ev))
		}
		return
	}
	if ev.Operation != "message" {
		p.count.add(status)
	}
	// A step that failed is shown with every level, with the output of its
	// process.
	level := internallogger.DebugLevel
	if status == "failed" {
		level = internallogger.ErrorLevel
	}
	key := step{ev.Span, ev.Index}
	switch {
	case p.open != nil && *p.open == key:
		fmt.Fprintf(p.w, " %s\n", p.detail(ev, status))
		p.open = nil
	case ev.Operation != "message" && (p.shows(ev) || status == "failed"):
		p.linef(internallogger.ErrorLevel, ev.Depth, "- %s ... %s", p.name(ev), p.detail(ev, status))
	}
	for _, stream := range []string{"stdout", "stderr"} {
		if text, _ := ev.Result[stream].(string); text != "" && !ev.Taken {
			p.linef(level, ev.Depth+1, "%s of %s:", stream, ev.Operation)
			for l := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
				p.linef(level, ev.Depth+1, "| %s", l)
			}
		}
	}
}

// statusOf names the status of a step that ended: ok, changed, done (changed
// is not known), skipped, failed, or the state of a dry run.
func statusOf(ev engine.Event) string {
	if ev.Taken { // a resumed run: the result is that of the earlier run
		return "taken"
	}
	if ev.State != "" {
		return ev.State
	}
	switch status, _ := ev.Result["status"].(string); status {
	case "success":
		switch changed, known := ev.Result["changed"].(bool); {
		case !known:
			return "done"
		case changed:
			return "changed"
		}
		return "ok"
	case "":
		return "done"
	default:
		return status
	}
}

// detail is the status with the number of tries, the error and the time.
func (p *Progress) detail(ev engine.Event, status string) string {
	out := status
	if e, ok := ev.Result["error"].(map[string]any); ok && status == "failed" {
		out += fmt.Sprintf(" (%v)", e["code"])
	}
	if ev.Attempt > 1 {
		out += fmt.Sprintf(", try %d", ev.Attempt)
	}
	d, _ := ev.Result["duration"].(time.Duration)
	if ev.Taken {
		d = 0
	}
	if d = d.Round(time.Millisecond); d >= time.Second || d > 0 && p.level.Allows(internallogger.DebugLevel) {
		out += ", " + d.String()
	}
	return out
}

func (c *counts) add(status string) {
	switch status {
	case "ok":
		c.ok++
	case "changed":
		c.changed++
	case "done":
		c.done++
	case "taken":
		c.taken++
	case "skipped":
		c.skipped++
	case "failed":
		c.failed++
	case "planned":
		c.planned++
	case "unknown":
		c.unknown++
	}
}

// Finish shows the summary of the run: how many operations ended with each
// status, and the time of the run.
func (p *Progress) Finish(error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.count
	total := c.ok + c.changed + c.done + c.taken + c.skipped + c.failed + c.planned + c.unknown
	parts := []string{plural(total, "operation")}
	for _, n := range []struct {
		n    int
		name string
	}{{c.changed, "changed"}, {c.ok, "ok"}, {c.done, "done"}, {c.taken, "taken"}, {c.skipped, "skipped"}, {c.planned, "planned"}, {c.unknown, "unknown"}, {c.failed, "failed"}} {
		if n.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n.n, n.name))
		}
	}
	p.linef(internallogger.InfoLevel, 0, "%s in %s", strings.Join(parts, ", "), time.Since(p.start).Round(time.Millisecond))
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func (p *Progress) at(s diag.Span) string {
	if p.place != nil {
		s = p.place(s)
	}
	return s.String()
}

// end finishes the open line of a step, before another line.
func (p *Progress) end() {
	if p.open != nil {
		fmt.Fprintln(p.w)
		p.open = nil
	}
}

func (p *Progress) linef(level internallogger.Level, depth int, format string, args ...any) {
	if p.level.Allows(level) {
		p.end()
		fmt.Fprintf(p.w, strings.Repeat("  ", depth)+format+"\n", args...)
	}
}
