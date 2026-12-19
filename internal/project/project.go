// Package project loads a scenario of the GDX language together with the
// files that it uses, and shows diagnostics with the lines of the source.
package project

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
)

// The limits of size of a project (spec/portability.md, section 18).
const (
	MaxFileSize    = 16 << 20 // one file
	MaxProjectSize = 64 << 20 // all files together
)

// Scenario is a checked scenario with the files that it uses.
type Scenario struct {
	Program *ir.Program
	Entry   string // the name of the entry file in the project
	files   fs.FS
	texts   map[string]string
	shown   func(name string) string
	// counted has the files that count in the size of the project, and size
	// is the sum of their sizes.
	counted []fs.FileInfo
	size    int64
}

// ErrRead wraps the error of reading the entry file.
var ErrRead = errors.New("failed to read scenario")

// Load reads the entry file and the files that it uses from files, and
// checks them. shown gives the path of a file that a person sees; nil keeps
// the name in the project. The error is a *SourceError if the scenario has
// errors, and wraps ErrRead if the entry file cannot be read.
func Load(files fs.FS, entry string, shown func(name string) string) (*Scenario, error) {
	s := &Scenario{Entry: entry, files: files, texts: make(map[string]string), shown: shown}
	if _, err := s.read(entry); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRead, err)
	}
	program, diags := check.Check(entry, s.read)
	if !diags.HasErrors() {
		diags = append(diags, check.EntryOutput(program)...)
	}
	if diags.HasErrors() {
		return nil, s.explain(diags)
	}
	s.Program = program
	return s, nil
}

func (s *Scenario) read(name string) (string, error) {
	if text, ok := s.texts[name]; ok {
		return text, nil
	}
	if !fs.ValidPath(name) {
		return "", fs.ErrNotExist
	}
	data, err := s.readLimited(name)
	if err != nil {
		if cause, ok := errors.AsType[*fs.PathError](err); ok {
			err = cause.Err // the path is that of the machine
		}
		if errors.Is(err, fs.ErrInvalid) {
			err = fs.ErrNotExist
		}
		return "", err
	}
	s.texts[name] = string(data)
	return s.texts[name], nil
}

// readLimited reads a file, but not more than the limits of size allow. A
// file that several names reach counts once in the size of the project.
func (s *Scenario) readLimited(name string) ([]byte, error) {
	f, err := s.files.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	counted := slices.ContainsFunc(s.counted, func(other fs.FileInfo) bool { return os.SameFile(info, other) })
	limit, tooLarge := int64(MaxFileSize), fmt.Errorf("%w: it has more than %d bytes", check.ErrTooLarge, MaxFileSize)
	if left := MaxProjectSize - s.size; !counted && left < limit {
		limit = left
		tooLarge = fmt.Errorf("%w: the files of the project have more than %d bytes together", check.ErrTooLarge, MaxProjectSize)
	}
	if info.Size() > limit {
		return nil, tooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1)) // the size can change while it is read
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, tooLarge
	}
	if !counted {
		s.counted = append(s.counted, info)
		s.size += int64(len(data))
	}
	return data, nil
}

// Text returns the text of a file of the scenario.
func (s *Scenario) Text(name string) string { return s.texts[name] }

// Files returns every file that the check has read, by its name in the
// project.
func (s *Scenario) Files() map[string]string { return maps.Clone(s.texts) }

// Place returns the position that a person sees.
func (s *Scenario) Place(at diag.Span) diag.Span {
	if s.shown != nil && at.File != "" {
		at.File = s.shown(at.File)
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
