// Package gdx runs scenarios of the GDX language from a Go program. It is
// also the runtime of the code that godexer compile writes.
//
// A scenario is loaded from a file system, such as a directory, an
// embed.FS or Files, and checked once. Arguments and output are JSON in the
// notation of spec/portability.md, section 12.
package gdx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/progress"
	"github.com/go-extras/godexer/internal/project"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// API1 marks version 1 of the interface between generated code and this
// package. Generated code refers to it, so that code for another version
// does not compile.
const API1 = 1

// Scenario is a checked scenario.
type Scenario struct {
	s *project.Scenario
}

// Load reads the entry file of a scenario and the files that it uses from
// files, and checks them. Paths are slash-separated names in files. A file
// whose name ends in .yaml, .yml or .json is read in the YAML form
// (spec/yaml.md). The error lists every problem of the scenario with its
// position.
func Load(files fs.FS, entry string) (*Scenario, error) {
	s, err := project.Load(files, entry, nil)
	if err != nil {
		return nil, err
	}
	return &Scenario{s: s}, nil
}

// Options are the settings of a run.
type Options struct {
	// Secrets has the values of the secrets that the scenario declares, by
	// their names.
	Secrets map[string]string
	// Log receives the progress of the run as godexer run shows it: the
	// groups, the steps with a description and their status, the text of
	// message and the output of a process that failed. nil discards it.
	Log io.Writer
	// Abort ends the cleanup of a canceled run when it is closed.
	Abort <-chan struct{}
}

// Run runs the scenario on the local machine. args is a JSON object with
// the arguments; nil gives none. The result is the output of the scenario
// as JSON, or nil if the scenario has no output.
//
// An error of the arguments or of the secrets wraps ErrArguments. An error
// of the run is an *Error.
func (s *Scenario) Run(ctx context.Context, args []byte, opts Options) ([]byte, error) {
	p := s.s.Program
	given, err := rt.Document(string(args), "json")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrArguments, err)
	}
	env, err := eval.Bind(p, given)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrArguments, s.s.Explain(err))
	}
	values := make(map[string]any, len(opts.Secrets))
	for _, n := range p.Needs {
		if v, ok := opts.Secrets[n.Var.Name]; ok {
			values[n.Var.Name] = secret(v, n.Var.Type)
		}
	}
	if err := eval.Secrets(p, env, values); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrArguments, err)
	}
	e := &engine.Engine{Host: host.Local{}, Abort: opts.Abort}
	if opts.Log != nil {
		e.Report = progress.New(opts.Log, internallogger.InfoLevel, s.s.Place).Report
	}
	out, err := e.Run(ctx, p, env)
	if err != nil {
		return nil, s.wrap(err)
	}
	if out == rt.Missing {
		return nil, nil
	}
	return []byte(rt.JSON(out, p.Output.Base().Type)), nil
}

func secret(v string, t types.Type) any {
	if t.Kind == types.Bytes {
		return []byte(v)
	}
	return v
}

// HasOutput reports whether the scenario publishes an output.
func (s *Scenario) HasOutput() bool { return s.s.Program.Output != nil }

// ErrArguments says that the arguments or the secrets of a run are not
// valid. Nothing ran.
var ErrArguments = errors.New("invalid arguments")

// Error is an error of a run of a scenario.
type Error struct {
	Code    string // such as GDX5101
	Message string
	File    string // the name of the file in the project
	Line    int
	Column  int
	text    string
}

func (e *Error) Error() string { return e.text }

func (s *Scenario) wrap(err error) error {
	e, ok := errors.AsType[*eval.Error](err)
	if !ok {
		return err
	}
	at := e.Span.Start
	return &Error{
		Code: string(e.Code), Message: e.Message, File: e.Span.File, Line: at.Line, Column: at.Col,
		text: s.s.Explain(err).Error(),
	}
}
