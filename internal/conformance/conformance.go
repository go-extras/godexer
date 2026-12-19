// Package conformance reads the conformance suite of the language, which is
// described in spec/conformance/README.md.
package conformance

import (
	"bytes"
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
	// Message is compared for the operation "fail" only.
	Message string `yaml:"message"`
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

// Sources returns the sources of all cases of a stage.
func Sources(t testing.TB, root, stage string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "conformance", stage, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, path := range files {
		for _, c := range load[map[string]any](t, path) {
			source, _ := c["source"].(string)
			out = append(out, source)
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

// CheckCase is a case of the check stage.
type CheckCase struct {
	Name   string `yaml:"name"`
	Source string `yaml:"source"`
	OK     bool   `yaml:"ok"`
	Error  *Error `yaml:"error"`
}

// EvaluateCase is a case of the evaluate stage. Args and Output are in the
// notation of spec/portability.md, section 16.
type EvaluateCase struct {
	Name   string         `yaml:"name"`
	Source string         `yaml:"source"`
	Args   map[string]any `yaml:"args"`
	Output any            `yaml:"output"`
	Error  *Error         `yaml:"error"`
}

// RunCase is a case of the run stage.
type RunCase struct {
	Name   string         `yaml:"name"`
	Source string         `yaml:"source"`
	Args   map[string]any `yaml:"args"`
	World  []*Answer      `yaml:"world"`
	Status string         `yaml:"status"`
	Output any            `yaml:"output"`
	Error  *Error         `yaml:"error"`
	Calls  []*Call        `yaml:"calls"`
}

// Call is an operation that a run performs.
type Call struct {
	Machine     string         `yaml:"machine"`
	Operation   string         `yaml:"operation"`
	Args        map[string]any `yaml:"args"`
	Description *string        `yaml:"description"`
}

// Answer is what a scripted machine returns for an operation.
type Answer struct {
	Call    `yaml:",inline"`
	Result  map[string]any `yaml:"result"`
	Failure *Error         `yaml:"failure"`
}

// Expect compares the first diagnostic with the one that a case requires.
func (e *Error) Expect(t *testing.T, d diag.Diagnostic) {
	t.Helper()
	if d.Code != e.Code || d.Span.Start.String() != e.At {
		t.Errorf("got %s %s, want %s at %s", d.Code, d, e.Code, e.At)
	}
	if e.Message != "" && d.Message != e.Message {
		t.Errorf("got the message %q, want %q", d.Message, e.Message)
	}
}
