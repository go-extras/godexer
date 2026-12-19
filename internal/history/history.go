// Package history keeps a record of every run of a scenario in a directory,
// as spec/command-line.md describes: who ran what, when, on which machines,
// with which result, and what changed.
package history

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// Version is the version of the format of a record.
const Version = 1

// Record is the record of one run.
type Record struct {
	Version  int       `json:"version"`
	ID       string    `json:"id"`
	Scenario string    `json:"scenario"`
	User     string    `json:"user"`
	Host     string    `json:"host"` // the machine that ran godexer
	Started  time.Time `json:"started"`
	Ended    time.Time `json:"ended"`
	Status   string    `json:"status"` // "success" or "failed"
	Error    *Failure  `json:"error,omitempty"`
	Steps    []Step    `json:"steps"`
}

// Failure is the error that ended a run.
type Failure struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	At      string `json:"at,omitempty"` // file:line:column
}

// Step is an execution of an operation, a module or a group that ended.
type Step struct {
	Operation   string `json:"operation"`
	Module      string `json:"module,omitempty"`
	Group       bool   `json:"group,omitempty"`
	At          string `json:"at"`
	Machine     string `json:"machine,omitempty"`
	Index       *int   `json:"index,omitempty"`
	Key         string `json:"key,omitempty"`
	Description string `json:"description,omitempty"`
	// Args are in the notation of portability.md, section 16. Sensitive
	// values are {"$redacted": true}.
	Args     map[string]any `json:"args,omitempty"`
	Status   string         `json:"status"`
	Changed  *bool          `json:"changed"` // null if it is not known
	Attempts int            `json:"attempts"`
	Duration string         `json:"duration"`
	Error    *Failure       `json:"error,omitempty"`
}

// Changes counts the operations that changed something. Groups and module
// invocations are not counted, since their steps are.
func (r *Record) Changes() int {
	n := 0
	for _, s := range r.Steps {
		if !s.Group && s.Module == "" && s.Changed != nil && *s.Changed {
			n++
		}
	}
	return n
}

// Recorder collects the events of a run.
type Recorder struct {
	mu     sync.Mutex
	record Record
	place  func(diag.Span) diag.Span
	args   map[eventKey]map[string]any
}

type eventKey struct {
	at    diag.Span
	index int
	key   string
}

// Start begins the record of a run. place turns a position into the one
// that a person sees.
func Start(scenario, user, host string, place func(diag.Span) diag.Span) *Recorder {
	now := time.Now().UTC()
	return &Recorder{
		record: Record{Version: Version, ID: newID(now), Scenario: scenario, User: user, Host: host, Started: now},
		place:  place, args: make(map[eventKey]map[string]any),
	}
}

func newID(t time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return t.Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// Report takes an event of the engine.
func (r *Recorder) Report(ev engine.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := eventKey{ev.Span, ev.Index, ev.Key}
	switch ev.Kind {
	case engine.Started:
		r.args[key] = ev.Args
		return
	case engine.Finished:
	default:
		return
	}
	s := Step{
		Operation: ev.Operation, Module: ev.Module, Group: ev.Group, At: r.at(ev.Span), Machine: ev.Machine,
		Key: ev.Key, Description: ev.Description, Attempts: ev.Attempt,
	}
	if ev.Index >= 0 {
		s.Index = new(ev.Index)
	}
	if args := r.args[key]; len(args) > 0 {
		s.Args = make(map[string]any, len(args))
		for name, v := range args {
			s.Args[name] = rt.Notation(v, types.Type{})
		}
	}
	s.Status, _ = ev.Result["status"].(string)
	if changed, ok := ev.Result["changed"].(bool); ok {
		s.Changed = &changed
	}
	elapsed, _ := ev.Result["duration"].(time.Duration)
	s.Duration = rt.Format(elapsed)
	if e, ok := ev.Result["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		msg, _ := e["message"].(string)
		s.Error = &Failure{Code: code, Message: msg}
	}
	r.record.Steps = append(r.record.Steps, s)
}

func (r *Recorder) at(s diag.Span) string {
	if r.place != nil {
		s = r.place(s)
	}
	return fmt.Sprintf("%s:%d:%d", s.File, s.Start.Line, s.Start.Col)
}

// Finish ends the record. err is the error of the run, or nil.
func (r *Recorder) Finish(err error) Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.Ended = time.Now().UTC()
	r.record.Status = "success"
	if err != nil {
		r.record.Status = "failed"
		f := &Failure{Message: err.Error()}
		if e, ok := errors.AsType[*eval.Error](err); ok {
			f.Code, f.Message, f.At = e.Code, e.Message, r.at(e.Span)
		}
		r.record.Error = f
	}
	if r.record.Steps == nil {
		r.record.Steps = make([]Step, 0)
	}
	return r.record
}

// Write stores a record in dir, which it creates if needed. Only the owner
// can read it.
func Write(dir string, rec Record) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, rec.ID+".json")
	tmp, err := os.CreateTemp(dir, ".record-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck // gone after the rename
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close() //nolint:errcheck // the write failed already
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return path, os.Rename(tmp.Name(), path)
}

// List reads the records of dir, the oldest first. A file that is no record
// is skipped.
func List(dir string) ([]Record, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		rec, err := read(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		out = append(out, rec)
	}
	slices.SortFunc(out, func(a, b Record) int {
		return cmp.Or(a.Started.Compare(b.Started), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

func read(path string) (Record, error) {
	var rec Record
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, err
	}
	if rec.Version != Version || rec.ID == "" {
		return rec, fmt.Errorf("%s is no record of version %d", path, Version)
	}
	return rec, nil
}
