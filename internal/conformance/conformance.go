// Package conformance reads the conformance suite of the language, which is
// described in spec/conformance/README.md.
package conformance

import (
	"bytes"
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// Error is the first error that a source must produce.
type Error struct {
	Code string `yaml:"code"`
	At   string `yaml:"at"` // line:column
	// File is the name of the file if it is not the entry file.
	File string `yaml:"file"`
	// Message is compared for the operation "fail" only.
	Message string `yaml:"message"`
	// Frames has the invocations that led to the failure of a run.
	Frames []string `yaml:"frames"`
}

// SyntaxCase is a case of the syntax stage.
type SyntaxCase struct {
	Name      string  `yaml:"name"`
	Source    string  `yaml:"source"`
	Formatted *string `yaml:"formatted"`
	Error     *Error  `yaml:"error"`
}

// Run calls fn in a subtest for every case in the files of a stage. root is
// the path to the spec directory.
func Run[T any](t *testing.T, root, stage string, name func(T) string, fn func(*testing.T, T)) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "conformance", stage, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no conformance cases for the stage %q", stage)
	}
	for _, path := range files {
		for _, c := range load[T](t, path) {
			t.Run(filepath.Base(path)+"/"+name(c), func(t *testing.T) { fn(t, c) })
		}
	}
}

// Programs returns the scenarios of all cases of a stage.
func Programs(t testing.TB, root, stage string) []Program {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "conformance", stage, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var out []Program
	for _, path := range files {
		for _, c := range load[struct {
			Program `yaml:",inline"`
			Rest    map[string]any `yaml:",inline"`
		}](t, path) {
			out = append(out, c.Program)
		}
	}
	return out
}

func load[T any](t testing.TB, path string) []T {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Cases []T `yaml:"cases"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(&file); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return file.Cases
}

// Program is the scenario of a case: an entry file, and the files that it
// uses by their names.
type Program struct {
	Name   string            `yaml:"name"`
	Source string            `yaml:"source"`
	Files  map[string]string `yaml:"files"`
}

// Entry is the name of the entry file of every case.
const Entry = "main.gdx"

// Read returns the text of a file of a case.
func (p Program) Read(name string) (string, error) {
	if name == Entry && p.Files == nil { // the source can be empty
		return p.Source, nil
	}
	if text, ok := p.Files[name]; ok {
		return text, nil
	}
	return "", fs.ErrNotExist
}

// YAMLCase is a case of the yaml stage (spec/yaml.md, section 12).
type YAMLCase struct {
	Name   string            `yaml:"name"`
	Source string            `yaml:"source"`
	GDX    *string           `yaml:"gdx"`
	Error  *Error            `yaml:"error"`
	Files  map[string]string `yaml:"files"`
	OK     bool              `yaml:"ok"`
}

// The entry files of a case of the yaml stage.
const (
	YAMLEntry = "main.yaml"
	GDXEntry  = Entry
)

// Entry returns the name of the entry file of a case with files.
func (c YAMLCase) Entry() string {
	if _, ok := c.Files[YAMLEntry]; ok || c.Files == nil {
		return YAMLEntry
	}
	return GDXEntry
}

// Read returns the text of a file of a case.
func (c YAMLCase) Read(name string) (string, error) {
	if c.Files == nil && name == YAMLEntry {
		return c.Source, nil
	}
	if text, ok := c.Files[name]; ok {
		return text, nil
	}
	return "", fs.ErrNotExist
}

// ReadGDX returns the text of the GDX twin of a case with a source.
func (c YAMLCase) ReadGDX(name string) (string, error) {
	if name == GDXEntry && c.GDX != nil {
		return *c.GDX, nil
	}
	return "", fs.ErrNotExist
}

// CheckCase is a case of the check stage.
type CheckCase struct {
	Program `yaml:",inline"`
	OK      bool   `yaml:"ok"`
	Error   *Error `yaml:"error"`
}

// EvaluateCase is a case of the evaluate stage. Args and Output are in the
// notation of spec/portability.md, section 16.
type EvaluateCase struct {
	Program `yaml:",inline"`
	Args    map[string]any `yaml:"args"`
	Output  any            `yaml:"output"`
	Error   *Error         `yaml:"error"`
}

// RunCase is a case of the run stage.
type RunCase struct {
	Program `yaml:",inline"`
	Args    map[string]any `yaml:"args"`
	// Secrets has the values of the secrets, and Sessions the names of the
	// machines for the required sessions.
	Secrets  map[string]any      `yaml:"secrets"`
	Sessions map[string]string   `yaml:"sessions"`
	Machines map[string]*Machine `yaml:"machines"`
	World    []*Answer           `yaml:"world"`
	// CancelAt is the time at which the run is canceled, or nil.
	CancelAt any     `yaml:"cancelAt"`
	Status   string  `yaml:"status"`
	Output   any     `yaml:"output"`
	Error    *Error  `yaml:"error"`
	Calls    []*Call `yaml:"calls"`
	// DryRun makes the case a dry run (spec/dry-run.md, section 10).
	DryRun bool `yaml:"dryRun"`
	// Earlier makes the case a resumed run, and Unknown is its decision
	// for steps with an unknown outcome (spec/resume.md, section 12).
	Earlier *Earlier `yaml:"earlier"`
	Unknown string   `yaml:"unknown"`
}

// Earlier is the run that a resumed run continues.
type Earlier struct {
	World    []*Answer `yaml:"world"`
	CancelAt any       `yaml:"cancelAt"`
	// Error is compared if it is given.
	Error *Error `yaml:"error"`
	// Args replaces the arguments of the case if it is given.
	Args map[string]any `yaml:"args"`
	// Earlier makes the earlier run a resumed run itself.
	Earlier *Earlier `yaml:"earlier"`
	Unknown string   `yaml:"unknown"`
}

// Machine is a scripted machine (spec/sessions.md, section 9).
type Machine struct {
	Type     string         `yaml:"type"`
	Settings map[string]any `yaml:"settings"`
	Via      string         `yaml:"via"`
	// Open has an entry for each try to open a session.
	Open []struct {
		Failure *Error `yaml:"failure"`
	} `yaml:"open"`
}

// Call is an operation that a run performs.
type Call struct {
	Machine     string         `yaml:"machine"`
	Operation   string         `yaml:"operation"`
	Module      string         `yaml:"module"` // instead of an operation
	File        string         `yaml:"file"`   // of the step, if it is not the entry file
	Args        map[string]any `yaml:"args"`
	Description *string        `yaml:"description"`
	// Wait is a wait between two tries. Interleaved has sequences that run
	// at the same time. Open and Close have the name of a machine whose
	// session is opened or closed. Each is the only key of its entry.
	Wait        any       `yaml:"wait"`
	Open        string    `yaml:"open"`
	Close       string    `yaml:"close"`
	Interleaved [][]*Call `yaml:"interleaved"`
	// The keys of a dry run (spec/dry-run.md, section 10). State is
	// "planned" or "unknown", or "" for an operation that was performed.
	State string `yaml:"state"`
	// Changed has the kind 0 if the case does not compare it.
	Changed yaml.Node `yaml:"changed"`
	Diff    *Diff     `yaml:"diff"`
	// Failure is the failure of an answer, or in a dry run the failure
	// that the dry run let pass.
	Failure *Error `yaml:"failure"`
	At      string `yaml:"at"`
	Handler string `yaml:"handler"`
}

// Diff is the diff of a writefile in a dry run.
type Diff struct {
	Before *string `yaml:"before"` // nil if a run creates the file
	After  string  `yaml:"after"`
}

// Answer is what a scripted machine returns for an operation.
type Answer struct {
	Call   `yaml:",inline"`
	Result map[string]any `yaml:"result"`
	// Duration is the time that the operation takes.
	Duration any `yaml:"duration"`
}

// Expect compares the first diagnostic with the one that a case requires.
func (e *Error) Expect(t *testing.T, d diag.Diagnostic) {
	t.Helper()
	e.ExpectIn(t, d, Entry)
}

// ExpectIn is Expect for a case whose entry file is entry. A position "" is
// not compared (spec/yaml.md, section 9.4).
func (e *Error) ExpectIn(t *testing.T, d diag.Diagnostic, entry string) {
	t.Helper()
	if d.Code != e.Code || e.At != "" && d.Span.Start.String() != e.At || d.Span.File != cmp.Or(e.File, entry) {
		t.Errorf("got %s %s, want %s at %s:%s", d.Code, d, e.Code, cmp.Or(e.File, entry), e.At)
	}
	if e.Message != "" && d.Message != e.Message {
		t.Errorf("got the message %q, want %q", d.Message, e.Message)
	}
}
