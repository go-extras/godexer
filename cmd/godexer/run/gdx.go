package runcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/history"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/rt"
)

// yamlOnly has the flags that version 1 scenarios use and .gdx scenarios
// replace with options for their parameters.
var yamlOnly = []string{"var", "var-file", "var-from-env", "var-json", "include-base-path"}

// runGDX runs a .gdx scenario (spec/command-line.md).
func (c *Command) runGDX(cmd *cobra.Command, path string, argv []string, level internallogger.Level) error {
	for _, name := range yamlOnly {
		if cmd.Flags().Changed(name) {
			return shared.NewExitErrorf(shared.ExitArguments,
				"--%s is for YAML and JSON scenarios; give the parameters of a .gdx scenario after its path", name)
		}
	}
	s, err := shared.LoadGDX(path, c.projectRoot)
	if err != nil {
		return err
	}
	line, err := cmdline.Parse(s.Program, argv, os.ReadFile)
	if errors.Is(err, cmdline.ErrHelp) {
		cmdline.Help(cmd.OutOrStdout(), s.Program, cmd.CommandPath()+" "+path, s.Text)
		return nil
	}
	values, ask, problem := secretsOf(cmd, s, line)
	if err != nil {
		return shared.NewExitErrorf(shared.ExitArguments, "%w\nRun '%s %s --help' for the parameters.",
			errors.Join(err, problem), cmd.CommandPath(), path)
	}
	env, err := eval.Bind(s.Program, line.Args)
	if err != nil {
		return shared.NewExitError(shared.ExitArguments, errors.Join(s.Explain(err), problem))
	}
	if problem != nil {
		return shared.NewExitError(shared.ExitArguments, problem)
	}
	if ask != nil { // only now, when the arguments are valid
		if values, err = ask(); err != nil {
			return shared.NewExitError(shared.ExitArguments, err)
		}
	}
	if err := eval.Secrets(s.Program, env, values); err != nil {
		return shared.NewExitError(shared.ExitArguments, err)
	}

	ctx, cancel := c.withTimeout(cmd.Context())
	defer cancel()
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stop()
	show := &progress{w: cmd.ErrOrStderr(), level: level, place: s.Place}
	e := &engine.Engine{Host: host.Local{}, Report: show.report, Abort: secondSignal(ctx)}
	var record *history.Recorder
	if c.history != "" {
		record = history.Start(path, currentUser(), hostName(), s.Place)
		e.Report = func(ev engine.Event) { show.report(ev); record.Report(ev) }
	}
	out, err := e.Run(ctx, s.Program, env)
	if record != nil {
		if _, problem := history.Write(c.history, record.Finish(err)); problem != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "the record of the run could not be written: %v\n", problem)
		}
	}
	if err != nil {
		return shared.NewExitError(shared.ExitFailed, s.Explain(err))
	}
	if out != rt.Missing {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), rt.JSON(out, s.Program.Output.Base().Type)); err != nil {
			return shared.NewExitErrorf(shared.ExitFailed, "the scenario succeeded, but its output cannot be written: %w", err)
		}
	}
	return nil
}

// currentUser names the user who runs godexer, for the history.
func currentUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return os.Getenv("USER")
}

// hostName names the machine that runs godexer, for the history.
func hostName() string {
	name, _ := os.Hostname()
	return name
}

// secretsOf finds the secrets of a scenario without asking anybody. If some
// are missing and the program runs on a terminal, ask asks a person for them.
func secretsOf(cmd *cobra.Command, s *shared.Scenario, line *cmdline.Line) (
	values map[string]any, ask func() (map[string]any, error), err error,
) {
	manifest, err := s.Manifest()
	if err != nil {
		return nil, nil, err
	}
	secrets := &cmdline.Secrets{
		Options: line.Secrets, Manifest: manifest, Root: s.Root(),
		Getenv: os.LookupEnv, ReadFile: os.ReadFile, Run: runProgram,
	}
	values, err = secrets.Values(s.Program)
	stdin := int(os.Stdin.Fd())
	if err == nil || !term.IsTerminal(stdin) {
		return values, nil, err
	}
	secrets.Prompt = func(n *ir.Need) (string, error) {
		fmt.Fprintf(cmd.ErrOrStderr(), "The secret %s (%s): ", n.Var.Name, n.Var.Type)
		value, err := term.ReadPassword(stdin)
		fmt.Fprintln(cmd.ErrOrStderr())
		return string(value), err
	}
	return nil, func() (map[string]any, error) { return secrets.Values(s.Program) }, nil
}

// runProgram runs the program of a secret source with an empty input. What
// it writes to its standard error is not shown: it can contain the secret.
func runProgram(args []string) ([]byte, error) {
	return exec.Command(args[0], args[1:]...).Output() //nolint:gosec,noctx // the manifest names the program
}

// secondSignal returns a channel that is closed by a signal that arrives
// after the end of ctx. It ends the cleanup of a canceled run.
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

// withTimeout applies the flag --timeout.
func (c *Command) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeoutCause(ctx, c.timeout, fmt.Errorf("timed out after %s", c.timeout))
}

// progress shows the events of a run to a person.
type progress struct {
	w     io.Writer
	level internallogger.Level
	place func(diag.Span) diag.Span

	mu        sync.Mutex // steps can run at the same time
	described map[step]bool
}

// step is an execution of a step: its place, and the element of its
// collection.
type step struct {
	at    diag.Span
	index int
}

func (p *progress) report(ev engine.Event) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch ev.Kind {
	case engine.Started:
		p.started(ev)
		return
	case engine.Waiting:
		what := ev.Operation + " failed"
		if ev.Session != "" {
			what = "the session " + ev.Session + " cannot be opened"
		}
		p.printf(internallogger.InfoLevel, "%s: %s, trying again in %s", p.place(ev.Span), what, ev.Wait)
		return
	case engine.Opening:
		p.printf(internallogger.DebugLevel, "%s: opening the session %s", p.place(ev.Span), ev.Session)
		return
	case engine.Closed:
		if ev.Err != nil {
			p.printf(internallogger.WarnLevel, "the session %s (%s) could not be closed: %v", ev.Session, ev.Machine, ev.Err)
		} else {
			p.printf(internallogger.DebugLevel, "closed the session %s (%s)", ev.Session, ev.Machine)
		}
		return
	}
	status, _ := ev.Result["status"].(string)
	changed := "maybe changed"
	if v, known := ev.Result["changed"].(bool); known {
		changed = map[bool]string{true: "changed", false: "not changed"}[v]
	}
	elapsed, _ := ev.Result["duration"].(time.Duration)
	p.printf(internallogger.DebugLevel, "%s: %s: %s, %s, %s",
		p.place(ev.Span), ev.Operation, status, changed, elapsed.Round(time.Millisecond))
	level := internallogger.DebugLevel
	if status == "failed" {
		level = internallogger.ErrorLevel
	}
	for _, stream := range []string{"stdout", "stderr"} {
		if text, _ := ev.Result[stream].(string); text != "" {
			p.printf(level, "%s of %s:\n%s", stream, ev.Operation, indent(text))
		}
	}
}

func (p *progress) started(ev engine.Event) {
	// The first try can fail before it starts, while a session is opened.
	if key := (step{ev.Span, ev.Index}); ev.Description != "" && (ev.Attempt == 1 || !p.described[key]) {
		if p.described == nil {
			p.described = make(map[step]bool)
		}
		p.described[key] = true
		p.printf(internallogger.InfoLevel, "%s", ev.Description)
	}
	if ev.Operation == "message" {
		p.printf(internallogger.InfoLevel, "%s", ev.Args["text"])
	}
}

func (p *progress) printf(level internallogger.Level, format string, args ...any) {
	if p.level.Allows(level) {
		fmt.Fprintf(p.w, format+"\n", args...)
	}
}

func indent(text string) string {
	return "    " + strings.ReplaceAll(strings.TrimRight(text, "\n"), "\n", "\n    ")
}
