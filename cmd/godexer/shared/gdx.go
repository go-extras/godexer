package shared

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/syntax"
)

// The exit status of commands for .gdx scenarios (spec/command-line.md).
const (
	ExitFailed    = 1 // the scenario ran and failed, or was canceled
	ExitArguments = 2 // the command line or the arguments are not valid
	ExitScenario  = 3 // the scenario has errors
)

// IsGDX reports whether a path names a scenario in the GDX language.
func IsGDX(path string) bool { return filepath.Ext(path) == ".gdx" }

// Scenario is a checked .gdx scenario.
type Scenario struct {
	Path    string
	Source  string
	Program *ir.Program
}

// LoadGDX reads and checks a .gdx scenario.
func LoadGDX(path string) (*Scenario, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, NewExitErrorf(ExitArguments, "failed to read scenario: %w", err)
	}
	s := &Scenario{Path: path, Source: string(text)}
	file, diags := syntax.Parse(path, s.Source)
	if !diags.HasErrors() {
		s.Program, diags = check.Check(file)
	}
	if diags.HasErrors() {
		return nil, NewExitError(ExitScenario, &SourceError{Source: s.Source, List: diags})
	}
	return s, nil
}

// SourceError prints diagnostics together with the lines that they are
// about.
type SourceError struct {
	Source string
	List   diag.List
}

// Unwrap returns the diagnostics.
func (e *SourceError) Unwrap() error { return e.List }

func (e *SourceError) Error() string {
	var b strings.Builder
	lines := strings.Split(e.Source, "\n")
	for i, d := range e.List {
		if i > 0 {
			b.WriteString("\n\n")
		}
		writeDiagnostic(&b, d, lines)
	}
	return b.String()
}

func writeDiagnostic(w io.Writer, d diag.Diagnostic, lines []string) {
	plain := d
	plain.Span, plain.Severity = diag.Span{}, diag.Error
	_, message, _ := strings.Cut(plain.String(), ": ")
	fmt.Fprintf(w, "%s: %s[%s]: %s", d.Span, d.Severity, d.Code, message)
	if at := d.Span.Start; at.Line > 0 && at.Line <= len(lines) {
		line := strings.TrimRight(lines[at.Line-1], "\r")
		fmt.Fprintf(w, "\n    %s\n    %s^", line, strings.Repeat(" ", at.Col-1))
	}
	for _, r := range d.Related {
		fmt.Fprintf(w, "\n  %s: %s", r.Span, r.Message)
	}
}
