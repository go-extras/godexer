package shared

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/pflag"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
)

// The exit status of commands for .gdx scenarios (spec/command-line.md).
const (
	ExitFailed    = 1 // the scenario ran and failed, or was canceled
	ExitArguments = 2 // the command line or the arguments are not valid
	ExitScenario  = 3 // the scenario has errors
)

// IsGDX reports whether a path names a scenario in the GDX language.
func IsGDX(path string) bool { return filepath.Ext(path) == ".gdx" }

// projectFile marks the root of a project (spec/command-line.md).
const projectFile = "godexer.yaml"

// AddProjectRoot adds the flag that names the root of a project.
func AddProjectRoot(f *pflag.FlagSet, dir *string) {
	f.StringVar(dir, "project-root", "",
		"Directory that a .gdx scenario can import files from (default: the nearest directory above the scenario with a "+
			projectFile+", or else the directory of the scenario)")
}

// Scenario is a checked .gdx scenario with the files that it uses.
type Scenario struct {
	Program *ir.Program
	root    string // the directory of the project
	dir     string // the directory of the entry file
	shown   string // dir as the user wrote it
	texts   map[string]string
}

// LoadGDX reads and checks a .gdx scenario. root is the root of its project,
// or "" to find it.
func LoadGDX(path, root string) (*Scenario, error) {
	s := &Scenario{texts: make(map[string]string)}
	entry, err := s.locate(path, root)
	if err != nil {
		return nil, NewExitError(ExitArguments, err)
	}
	if _, err := s.read(entry); err != nil {
		return nil, NewExitErrorf(ExitArguments, "failed to read scenario: %w", err)
	}
	program, diags := check.Check(entry, s.read)
	if !diags.HasErrors() {
		diags = append(diags, check.EntryOutput(program)...)
	}
	if diags.HasErrors() {
		return nil, NewExitError(ExitScenario, s.explain(diags))
	}
	s.Program = program
	return s, nil
}

// locate finds the root of the project, and returns the name of the entry
// file.
func (s *Scenario) locate(path, root string) (string, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	s.dir, s.shown = filepath.Dir(file), filepath.Dir(path)
	if root == "" {
		s.root = findRoot(s.dir)
	} else if s.root, err = filepath.Abs(root); err != nil {
		return "", err
	}
	name, err := filepath.Rel(s.root, file)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("the scenario %s is not in the project root %s", path, s.root)
	}
	return filepath.ToSlash(name), nil
}

func findRoot(dir string) string {
	for at := dir; ; at = filepath.Dir(at) {
		if info, err := os.Stat(filepath.Join(at, projectFile)); err == nil && !info.IsDir() {
			return at
		}
		if at == filepath.Dir(at) {
			return dir
		}
	}
}

func (s *Scenario) read(name string) (string, error) {
	// On Windows a part such as "..\x" could leave the project root.
	native, err := filepath.Localize(name)
	if err != nil {
		return "", fs.ErrNotExist
	}
	text, err := os.ReadFile(filepath.Join(s.root, native))
	if err != nil {
		if cause, ok := errors.AsType[*fs.PathError](err); ok {
			err = cause.Err // the path is that of the machine
		}
		return "", err
	}
	s.texts[name] = string(text)
	return s.texts[name], nil
}

// Text returns the text of a file of the scenario.
func (s *Scenario) Text(name string) string { return s.texts[name] }

// Root returns the directory of the project.
func (s *Scenario) Root() string { return s.root }

// Manifest returns the sources of secrets of godexer.yaml, if the project
// has one.
func (s *Scenario) Manifest() (map[string]cmdline.Source, error) {
	data, err := os.ReadFile(filepath.Join(s.root, projectFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := cmdline.ReadManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(s.root, projectFile), err)
	}
	return out, nil
}

// Place returns a position for a person: the path of its file starts where
// the path of the scenario on the command line does.
func (s *Scenario) Place(at diag.Span) diag.Span {
	if file, err := filepath.Rel(s.dir, filepath.Join(s.root, filepath.FromSlash(at.File))); err == nil {
		at.File = filepath.Join(s.shown, file)
	}
	return at
}

// Explain adds the lines of the source to an error of a run. It returns
// other errors unchanged.
func (s *Scenario) Explain(err error) error {
	e, ok := errors.AsType[*eval.Error](err)
	if !ok {
		return err
	}
	d := e.Diagnostic
	for _, at := range e.Frames {
		d.Related = append(d.Related, diag.Related{Span: at, Message: "in this invocation"})
	}
	return s.explain(diag.List{d})
}

func (s *Scenario) explain(list diag.List) *SourceError {
	return &SourceError{scenario: s, List: list}
}

// SourceError prints diagnostics together with the lines that they are
// about.
type SourceError struct {
	scenario *Scenario
	List     diag.List
}

// Unwrap returns the diagnostics.
func (e *SourceError) Unwrap() error { return e.List }

func (e *SourceError) Error() string {
	var b strings.Builder
	for i, d := range e.List {
		if i > 0 {
			b.WriteString("\n\n")
		}
		e.scenario.write(&b, d)
	}
	return b.String()
}

func (s *Scenario) write(w io.Writer, d diag.Diagnostic) {
	plain := d
	plain.Span, plain.Severity = diag.Span{}, diag.Error
	_, message, _ := strings.Cut(plain.String(), ": ")
	fmt.Fprintf(w, "%s: %s[%s]: %s", s.Place(d.Span), d.Severity, d.Code, message)
	lines := strings.Split(s.texts[d.Span.File], "\n")
	if at := d.Span.Start; at.Line > 0 && at.Line <= len(lines) {
		line := strings.TrimRight(lines[at.Line-1], "\r")
		fmt.Fprintf(w, "\n    %s\n    %s^", line, strings.Repeat(" ", at.Col-1))
	}
	for _, r := range d.Related {
		fmt.Fprintf(w, "\n  %s: %s", s.Place(r.Span), r.Message)
	}
}
