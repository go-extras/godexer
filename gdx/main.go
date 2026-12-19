package gdx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/progress"
	"github.com/go-extras/godexer/internal/project"
	"github.com/go-extras/godexer/internal/rt"
)

// Exit statuses of a program (spec/command-line.md).
const (
	ExitFailed    = 1
	ExitArguments = 2
)

// Main runs a program that consists of one scenario: it reads the command
// line of the scenario (spec/command-line.md), runs it on the local machine
// and exits. The first interrupt cancels the run, the second one ends its
// cleanup.
func Main(files fs.FS, entry string) {
	os.Exit(run(files, entry)) //nolint:revive // Main is the main function of a generated program
}

func run(files fs.FS, entry string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	p := &Program{
		Files: files, Entry: entry, Name: filepath.Base(os.Args[0]),
		Stdout: os.Stdout, Stderr: os.Stderr, Abort: secondSignal(ctx),
	}
	return p.Run(ctx, os.Args[1:])
}

// Program is a scenario with the command line of spec/command-line.md.
type Program struct {
	Files  fs.FS
	Entry  string
	Name   string // of the program, for its help
	Stdout io.Writer
	Stderr io.Writer
	Abort  <-chan struct{} // see Options
}

// Run runs the scenario with the arguments of its command line, and returns
// the exit status.
func (p *Program) Run(ctx context.Context, argv []string) int {
	s, err := project.Load(p.Files, p.Entry, nil, LoadOptions{}.limits(p.Files))
	if err != nil {
		fmt.Fprintln(p.Stderr, err)
		return ExitFailed
	}
	line, err := cmdline.Parse(s.Program, argv, os.ReadFile)
	if errors.Is(err, cmdline.ErrHelp) {
		cmdline.Help(p.Stdout, s.Program, p.Name, s.Text)
		return 0
	}
	secrets := &cmdline.Secrets{Getenv: os.LookupEnv, ReadFile: os.ReadFile, Run: cmdline.RunProgram}
	var values map[string]any
	var problem error
	if line != nil {
		secrets.Options = line.Secrets
		values, problem = secrets.Values(s.Program)
	}
	if err != nil {
		return p.usage(errors.Join(err, problem))
	}
	env, err := eval.Bind(s.Program, line.Args)
	if err != nil {
		return p.usage(errors.Join(s.Explain(err), problem))
	}
	if problem != nil {
		if secrets.Prompt = cmdline.Terminal(p.Stderr); secrets.Prompt == nil {
			return p.usage(problem)
		}
		if values, err = secrets.Values(s.Program); err != nil {
			return p.usage(err)
		}
	}
	if err := eval.Secrets(s.Program, env, values); err != nil {
		return p.usage(err)
	}
	show := progress.New(p.Stderr, internallogger.InfoLevel, s.Place)
	e := &engine.Engine{Host: host.Local{}, Report: show.Report, Abort: p.Abort}
	out, err := e.Run(ctx, s.Program, env)
	show.Finish(err)
	if err != nil {
		fmt.Fprintln(p.Stderr, s.Explain(err))
		return ExitFailed
	}
	if out != rt.Missing {
		if _, err := fmt.Fprintln(p.Stdout, rt.JSON(out, s.Program.Output.Base().Type)); err != nil {
			fmt.Fprintf(p.Stderr, "the scenario succeeded, but its output cannot be written: %v\n", err)
			return ExitFailed
		}
	}
	return 0
}

func (p *Program) usage(err error) int {
	fmt.Fprintf(p.Stderr, "%v\nRun '%s --help' for the parameters.\n", err, p.Name)
	return ExitArguments
}

// secondSignal returns a channel that is closed by a signal that arrives
// after the end of ctx.
func secondSignal(ctx context.Context) <-chan struct{} {
	out := make(chan struct{})
	context.AfterFunc(ctx, func() {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
		<-signals
		close(out)
	})
	return out
}
