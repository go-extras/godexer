package history

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// ErrRefused wraps the reason why a record cannot be continued.
var ErrRefused = errors.New("the record cannot be continued")

// Check tests whether a run of a program with these arguments and machines
// can continue a record (resume.md, section 2). It does not look for a
// record that continued it; the caller knows the other records.
//
// Every function of the standard library is deterministic, and this
// implementation has no functions from extensions, so the test of the
// functions always passes.
func Check(rec *Record, p Program, args map[string]any, sessions map[string]string) error {
	refuse := func(format string, a ...any) error {
		return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, a...))
	}
	switch {
	case rec.Version != Version:
		return refuse("the record %s has the version %d; only a record of version %d can be continued", rec.ID, rec.Version, Version)
	case rec.Status != Failed:
		return refuse("the run %s has the status %q; only a run that failed can be continued", rec.ID, rec.Status)
	case rec.Program == nil || rec.Program.Entry != p.Entry:
		return refuse("the run %s had another entry file", rec.ID)
	}
	for _, name := range slices.Sorted(maps.Keys(p.Files)) {
		if rec.Program.Files[name] != p.Files[name] {
			return refuse("the file %s is not the one of the run %s", name, rec.ID)
		}
	}
	for name := range rec.Program.Files {
		if _, ok := p.Files[name]; !ok {
			return refuse("the run %s used the file %s, which the program no longer uses", rec.ID, name)
		}
	}
	given := make(map[string]any, len(args))
	for name, v := range args {
		given[name] = rt.Notation(v, types.Type{})
	}
	if !sameJSON(given, rec.Args) {
		return refuse("the arguments are not those of the run %s", rec.ID)
	}
	for name, machine := range sessions {
		if rec.Sessions[name] != machine {
			return refuse("the session %s is bound to %s, not to %s as in the run %s", name, machine, rec.Sessions[name], rec.ID)
		}
	}
	return nil
}

// sameJSON reports whether two values have the same JSON text.
func sameJSON(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// Continued returns the id of a record among records that continued the
// record with the id, or "". The record with the id except is left out.
func Continued(records []Record, id, except string) string {
	for _, r := range records {
		if r.Resumes == id && r.ID != except {
			return r.ID
		}
	}
	return ""
}

// earlier finds the entries of a record for the engine.
type earlier struct {
	place   func(diag.Span) diag.Span
	entries map[string]*engine.Entry
	// unknown has the places of the executions with an operation inside
	// whose outcome is unknown and that is not safe to perform again.
	unknown map[string]bool
}

// Earlier gives the engine the entries of a record. place turns a position
// into the one that the record holds, as for Start.
func Earlier(rec *Record, place func(diag.Span) diag.Span) (engine.Earlier, error) {
	out := &earlier{place: place, entries: make(map[string]*engine.Entry, len(rec.Steps)), unknown: make(map[string]bool)}
	for i := range rec.Steps {
		s := &rec.Steps[i]
		e, err := entry(s)
		if err != nil {
			return nil, fmt.Errorf("%w: the step at %s: %w", ErrRefused, s.At, err)
		}
		out.entries[placeOf(s.In, s.At, s.Index, s.Key)] = e
		if s.operation() && s.Status == Failed && s.Outcome == "unknown" && !s.Repeatable {
			for j := range s.In {
				out.unknown[placeOf(s.In[:j], s.In[j].At, s.In[j].Index, s.In[j].Key)] = true
			}
		}
	}
	return out, nil
}

func entry(s *Step) (*engine.Entry, error) {
	e := &engine.Entry{
		Status: s.Status, Outcome: s.Outcome, Description: s.Description, Changed: s.Changed,
		Attempts: s.Attempts, Tolerated: s.Tolerated, Repeatable: s.Repeatable,
	}
	if s.Duration != "" {
		d, err := rt.Parse(s.Duration, types.Duration)
		if err != nil {
			return nil, err
		}
		e.Duration, _ = d.(time.Duration)
	}
	if s.Error != nil {
		e.Code, e.Message = s.Error.Code, s.Error.Message
	}
	if s.Result != nil {
		e.Result = make(map[string]any, len(s.Result))
	}
	for name, v := range s.Result {
		x, err := rt.FromNotation(integers(v))
		if err != nil {
			return nil, err
		}
		e.Result[name] = notKept(x)
	}
	return e, nil
}

// integers turns the numbers of a decoded JSON document into integers. The
// notation writes every float as $float.
func integers(v any) any {
	switch v := v.(type) {
	case float64:
		if v == math.Trunc(v) && math.Abs(v) <= 1<<53 {
			return int64(v)
		}
	case []any:
		out := make([]any, len(v))
		for i, el := range v {
			out[i] = integers(el)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, el := range v {
			out[k] = integers(el)
		}
		return out
	}
	return v
}

// notKept replaces the values that the record does not hold (resume.md,
// section 7.2).
func notKept(v any) any {
	switch v := v.(type) {
	case []any:
		for i, el := range v {
			v[i] = notKept(el)
		}
	case map[string]any:
		for k, el := range v {
			v[k] = notKept(el)
		}
	}
	if _, isStream := v.(rt.Stream); isStream || v == rt.Redacted {
		return rt.NotKept // a record keeps where a stream was, not how to read it
	}
	return v
}

func (e *earlier) key(p engine.Place) string {
	in := make([]Frame, len(p.In))
	for i, f := range p.In {
		in[i] = Frame{At: e.at(f.Span), Index: indexOf(f.Index), Key: f.Key}
	}
	return placeOf(in, e.at(p.Span), indexOf(p.Index), p.Key)
}

func (e *earlier) at(s diag.Span) string {
	if e.place != nil {
		s = e.place(s)
	}
	return fmt.Sprintf("%s:%d:%d", s.File, s.Start.Line, s.Start.Col)
}

func (e *earlier) Find(p engine.Place) *engine.Entry { return e.entries[e.key(p)] }

func (e *earlier) UnknownInside(p engine.Place) bool { return e.unknown[e.key(p)] }
