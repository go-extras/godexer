// Package conformance reads the conformance suite of the language, which is
// described in spec/conformance/README.md.
package conformance

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// Error is the first error that a source must produce.
type Error struct {
	Code string `yaml:"code"`
	At   string `yaml:"at"` // line:column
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

func load[T any](t *testing.T, path string) []T {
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
