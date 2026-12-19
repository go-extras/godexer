// Package history keeps a record of every run of a scenario in a directory,
// as spec/command-line.md describes: who ran what, when, on which machines,
// with which result, and what changed. A resumed run continues a run from
// its record (spec/resume.md).
package history

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// Version is the version of the format of a record that a run writes.
const Version = 2

// The values of the field "status" of a record.
const (
	Running = "running"
	Success = "success"
	Failed  = "failed"
)

// Record is the record of one run.
type Record struct {
	Version  int        `json:"version"`
	ID       string     `json:"id"`
	Scenario string     `json:"scenario"`
	User     string     `json:"user"`
	Host     string     `json:"host"` // the machine that ran godexer
	Started  time.Time  `json:"started"`
	Ended    *time.Time `json:"ended,omitempty"` // nil while the run goes on
	Status   string     `json:"status"`          // Running, Success or Failed
	Error    *Failure   `json:"error,omitempty"`
	// Resumes is the id of the record that the run continued.
	Resumes string   `json:"resumes,omitempty"`
	Program *Program `json:"program,omitempty"`
	// Args are the arguments of the entry scenario in the notation of
	// portability.md, section 16.
	Args map[string]any `json:"args,omitempty"`
	// Sessions names the machine of each required session.
	Sessions map[string]string `json:"sessions,omitempty"`
	Steps    []Step            `json:"steps"`
}

// Program has the digests of the files of a program.
type Program struct {
	Entry string `json:"entry"`
	// Files has the SHA-256 of every file, by its name in the project.
	Files map[string]string `json:"files"`
}

// Failure is the error that ended a run, or that of a step.
type Failure struct {
	Code    string `json:"code,omitempty"`
	Name    string `json:"name,omitempty"`
	Message string `json:"message"`
	At      string `json:"at,omitempty"` // file:line:column
}

// Frame is an execution around a step.
type Frame struct {
	At    string `json:"at"`
	Index *int   `json:"index,omitempty"`
	Key   string `json:"key,omitempty"`
}

// Step is an execution of an operation, a module or a group that ended.
type Step struct {
	Operation   string  `json:"operation"`
	Module      string  `json:"module,omitempty"`
	Group       bool    `json:"group,omitempty"`
	At          string  `json:"at"`
	In          []Frame `json:"in,omitempty"`
	Machine     string  `json:"machine,omitempty"`
	Index       *int    `json:"index,omitempty"`
	Key         string  `json:"key,omitempty"`
	Description string  `json:"description,omitempty"`
	// Args are in the notation of portability.md, section 16. Sensitive
	// values are {"$redacted": true}.
	Args       map[string]any `json:"args,omitempty"`
	Status     string         `json:"status"`
	Outcome    string         `json:"outcome,omitempty"`
	Changed    *bool          `json:"changed"` // null if it is not known
	Attempts   int            `json:"attempts"`
	Duration   string         `json:"duration"`
	Error      *Failure       `json:"error,omitempty"`
	Tolerated  bool           `json:"tolerated,omitempty"`
	Repeatable bool           `json:"repeatable,omitempty"`
	// Result has the result fields of an operation and its output, in the
	// same notation as Args.
	Result map[string]any `json:"result,omitempty"`
	Taken  bool           `json:"taken,omitempty"`
	Done   bool           `json:"done,omitempty"`
}

// operation reports whether the step performs an operation.
func (s *Step) operation() bool { return !s.Group && s.Module == "" }

// Changes counts the operations that changed something. Groups and module
// invocations are not counted, since their steps are, and neither are the
// steps that a resumed run took from the record.
func (r *Record) Changes() int {
	n := 0
	for _, s := range r.Steps {
		if s.operation() && !s.Taken && s.Changed != nil && *s.Changed {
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
	args   map[string]map[string]any
	// For a resumed run: the earlier record and its steps by their places,
	// the places that the run reached, those of the executions in which
	// nothing was taken, and the steps that failed with GDX5401.
	earlier   *Record
	steps     map[string]*Step
	reached   map[string]bool
	anew      map[string]bool
	undecided []string
}

// Start begins the record of a run. place turns a position into the one
// that the record holds; nil keeps the name of the file in the project.
func Start(scenario, user, host string, place func(diag.Span) diag.Span) *Recorder {
	now := time.Now().UTC()
	return &Recorder{
		record: Record{
			Version: Version, ID: newID(now), Scenario: scenario, User: user, Host: host, Started: now,
			Status: Running, Args: make(map[string]any),
		},
		place: place, args: make(map[string]map[string]any),
	}
}

func newID(t time.Time) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return t.Format("20060102T150405Z") + "-" + hex.EncodeToString(b)
}

// Describe adds what a resumed run compares: the program, the arguments of
// the entry scenario, and the machines of its required sessions.
func (r *Recorder) Describe(p Program, args map[string]any, sessions map[string]string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.Program = &p
	for name, v := range args {
		r.record.Args[name] = rt.Notation(v, types.Type{})
	}
	r.record.Sessions = sessions
}

// Continue makes the record that of a run that continues an earlier one.
func (r *Recorder) Continue(earlier *Record) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.Resumes = earlier.ID
	r.earlier, r.steps = earlier, make(map[string]*Step, len(earlier.Steps))
	r.reached, r.anew = make(map[string]bool), make(map[string]bool)
	for i := range earlier.Steps {
		s := &earlier.Steps[i]
		r.steps[placeOf(s.In, s.At, s.Index, s.Key)] = s
	}
}

// ID returns the id of the record.
func (r *Recorder) ID() string { return r.record.ID }

// Snapshot returns the record as it is while the run goes on: with the status
// "running" and without steps.
func (r *Recorder) Snapshot() Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.record
	out.Steps = make([]Step, 0)
	return out
}

// Undecided returns the places of the steps that failed with GDX5401.
func (r *Recorder) Undecided() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.undecided)
}

// Report takes an event of the engine.
func (r *Recorder) Report(ev engine.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	in := r.frames(ev.In)
	at := r.at(ev.Span)
	index := indexOf(ev.Index)
	key := placeOf(in, at, index, ev.Key)
	switch ev.Kind {
	case engine.Started:
		r.args[key] = ev.Args
		return
	case engine.Finished:
	default:
		return
	}
	if ev.Undecided { // the run did not come to it (resume.md, section 10)
		r.undecided = append(r.undecided, at)
		return
	}
	if r.earlier != nil {
		r.reached[key] = true
		if ev.Anew {
			r.anew[key] = true
		}
		if prior := r.steps[key]; prior != nil && (ev.Taken || ev.Done) {
			r.record.Steps = append(r.record.Steps, taken(*prior, ev))
			return
		}
	}
	s := Step{
		Operation: ev.Operation, Module: ev.Module, Group: ev.Group, At: at, In: in, Machine: ev.Machine,
		Index: index, Key: ev.Key, Description: ev.Description, Attempts: ev.Attempt,
		Tolerated: ev.Tolerated, Repeatable: ev.Repeatable,
	}
	if args := r.args[key]; len(args) > 0 {
		s.Args = make(map[string]any, len(args))
		for name, v := range args {
			s.Args[name] = rt.Notation(v, types.Type{})
		}
	}
	common(&s, ev.Result)
	if s.operation() {
		s.Result = results(ev.Result)
	}
	r.record.Steps = append(r.record.Steps, s)
}

// taken is the entry of a step that a resumed run took from the record, or
// that counts as done.
func taken(prior Step, ev engine.Event) Step {
	if !ev.Done {
		prior.Taken = true
		return prior
	}
	common(&prior, ev.Result)
	prior.Attempts = ev.Attempt
	prior.Result, prior.Done, prior.Taken, prior.Tolerated = results(ev.Result), true, false, false
	return prior
}

// common sets the fields of a step that every result has.
func common(s *Step, result map[string]any) {
	s.Status, _ = result["status"].(string)
	s.Outcome, _ = result["outcome"].(string)
	s.Changed = nil
	if changed, ok := result["changed"].(bool); ok {
		s.Changed = &changed
	}
	elapsed, _ := result["duration"].(time.Duration)
	s.Duration = rt.Format(elapsed)
	s.Error = nil
	if e, ok := result["error"].(map[string]any); ok {
		code, _ := e["code"].(string)
		msg, _ := e["message"].(string)
		s.Error = &Failure{Code: code, Name: diag.Name(code), Message: msg}
	}
}

// fields has the names of the fields that every result has.
var fields = []string{"status", "outcome", "succeeded", "failed", "skipped", "changed", "attempts", "duration", "error"}

// results returns the result fields of an operation and its output.
func results(result map[string]any) map[string]any {
	out := make(map[string]any)
	for name, v := range result {
		if !slices.Contains(fields, name) {
			out[name] = rt.Notation(v, types.Type{})
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func indexOf(i int) *int {
	if i < 0 {
		return nil
	}
	return new(i)
}

func (r *Recorder) frames(in []engine.Location) []Frame {
	if len(in) == 0 {
		return nil
	}
	out := make([]Frame, len(in))
	for i, f := range in {
		out[i] = Frame{At: r.at(f.Span), Index: indexOf(f.Index), Key: f.Key}
	}
	return out
}

func (r *Recorder) at(s diag.Span) string {
	if r.place != nil {
		s = r.place(s)
	}
	return fmt.Sprintf("%s:%d:%d", s.File, s.Start.Line, s.Start.Col)
}

// placeOf returns a key for the place of an execution.
func placeOf(in []Frame, at string, index *int, key string) string {
	var b strings.Builder
	for _, f := range append(slices.Clip(in), Frame{At: at, Index: index, Key: key}) {
		b.WriteString(f.At)
		b.WriteByte(0)
		if f.Index != nil {
			b.WriteString(strconv.Itoa(*f.Index))
		}
		b.WriteByte(0)
		b.WriteString(f.Key)
		b.WriteByte(1)
	}
	return b.String()
}

// Finish ends the record. err is the error of the run, or nil.
func (r *Recorder) Finish(err error) Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	ended := time.Now().UTC()
	r.record.Ended = &ended
	r.record.Status = Success
	if err != nil {
		r.record.Status = Failed
		f := &Failure{Message: err.Error()}
		if e, ok := errors.AsType[*eval.Error](err); ok {
			f.Code, f.Message, f.At = e.Code, e.Message, r.at(e.Span)
		}
		r.record.Error = f
	}
	if r.earlier != nil {
		r.keep()
	}
	if r.record.Steps == nil {
		r.record.Steps = make([]Step, 0)
	}
	return r.record
}

// keep copies the entries of the earlier record that the resumed run did not
// come to (resume.md, section 10).
func (r *Recorder) keep() {
	for _, s := range r.earlier.Steps {
		key := placeOf(s.In, s.At, s.Index, s.Key)
		if r.reached[key] || s.Outcome != "unknown" && r.inAnew(s.In) {
			continue
		}
		s.Taken = true
		r.record.Steps = append(r.record.Steps, s)
	}
}

// inAnew reports whether one of the executions around a step is one in which
// nothing was taken.
func (r *Recorder) inAnew(in []Frame) bool {
	for i := range in {
		if r.anew[placeOf(in[:i], in[i].At, in[i].Index, in[i].Key)] {
			return true
		}
	}
	return false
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

// Remove deletes the record with an id from dir.
func Remove(dir, id string) error {
	return os.Remove(filepath.Join(dir, id+".json"))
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
	return rec, Decode(data, &rec)
}

// Decode reads a record of version 1 or 2 from JSON.
func Decode(data []byte, rec *Record) error {
	if err := json.Unmarshal(data, rec); err != nil {
		return err
	}
	if rec.Version != 1 && rec.Version != Version || rec.ID == "" {
		return errors.New("the data is no record of version 1 or 2")
	}
	return nil
}

// Digest returns the digests of the files of a program, by their names in
// the project.
func Digest(entry string, files map[string]string) Program {
	p := Program{Entry: entry, Files: make(map[string]string, len(files))}
	for name, text := range files {
		sum := sha256.Sum256([]byte(text))
		p.Files[name] = hex.EncodeToString(sum[:])
	}
	return p
}
