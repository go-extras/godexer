package progress

import (
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// Version is the version of the format of the event stream
// (spec/events.md).
const Version = 1

// NewStream returns a Stream that writes to w. place gives the position
// that a person sees.
func NewStream(w io.Writer, place func(diag.Span) diag.Span) *Stream {
	return &Stream{enc: json.NewEncoder(w), place: place, start: time.Now()}
}

// Stream writes the events of a run as JSON, one object per line
// (spec/events.md).
type Stream struct {
	enc   *json.Encoder
	place func(diag.Span) diag.Span
	start time.Time
	mu    sync.Mutex
}

var kinds = map[engine.EventKind]string{
	engine.Started: "started", engine.Waiting: "waiting", engine.Finished: "finished",
	engine.Opening: "opening", engine.Closed: "closed",
}

// Report writes an event.
func (s *Stream) Report(ev engine.Event) {
	out := map[string]any{"version": Version, "event": kinds[ev.Kind], "time": time.Now().UTC().Format(time.RFC3339Nano)}
	if ev.Span != (diag.Span{}) {
		out["at"] = s.at(ev.Span)
	}
	if ev.Session != "" {
		out["session"] = ev.Session
	}
	if ev.Machine != "" {
		out["machine"] = ev.Machine
	}
	switch ev.Kind {
	case engine.Opening:
	case engine.Closed:
		if ev.Err != nil {
			out["error"] = map[string]any{"message": ev.Err.Error()}
		}
	default:
		s.step(out, ev)
	}
	s.write(out)
}

// step adds the fields of the event of a step.
func (s *Stream) step(out map[string]any, ev engine.Event) {
	out["depth"] = ev.Depth
	if ev.Operation != "" {
		out["operation"] = ev.Operation
	}
	set := func(name string, v any, present bool) {
		if present {
			out[name] = v
		}
	}
	set("module", ev.Module, ev.Module != "")
	set("group", true, ev.Group)
	set("description", ev.Description, ev.Description != "")
	set("index", ev.Index, ev.Index >= 0)
	set("key", ev.Key, ev.Key != "")
	set("attempt", ev.Attempt, ev.Attempt > 0)
	set("handler", ev.Handler, ev.Handler != "")
	set("state", ev.State, ev.State != "")
	set("taken", true, ev.Taken)
	set("wait", rt.Format(ev.Wait), ev.Kind == engine.Waiting)
	set("args", notation(ev.Args), ev.Kind == engine.Started && len(ev.Args) > 0)
	set("result", notation(ev.Result), ev.Result != nil)
	if ev.Diff != nil {
		out["diff"] = map[string]any{"before": ev.Diff.Before, "after": ev.Diff.After}
	}
	if ev.Failure != nil {
		out["failure"] = s.failure(ev.Failure)
	}
}

// notation writes the values of a map in the notation of data files.
func notation(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for name, v := range m {
		if e, ok := v.(map[string]any); ok && name == "error" { // the fields of an error
			out[name] = e
			continue
		}
		out[name] = rt.Notation(v, types.Type{})
	}
	return out
}

func (s *Stream) failure(err error) map[string]any {
	out := map[string]any{"message": err.Error()}
	if e, ok := errors.AsType[*eval.Error](err); ok {
		out["code"], out["message"], out["at"] = e.Code, e.Message, s.at(e.Span)
	}
	return out
}

// Finish writes the last event, "end", with the status of the run.
func (s *Stream) Finish(err error) {
	out := map[string]any{
		"version": Version, "event": "end", "time": time.Now().UTC().Format(time.RFC3339Nano),
		"status": "success", "duration": rt.Format(time.Since(s.start)),
	}
	if err != nil {
		out["status"], out["error"] = "failed", s.failure(err)
	}
	s.write(out)
}

func (s *Stream) write(v map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.enc.Encode(v) //nolint:errcheck // a broken stream does not stop the run
}

func (s *Stream) at(span diag.Span) string {
	if s.place != nil {
		span = s.place(span)
	}
	return span.String()
}
