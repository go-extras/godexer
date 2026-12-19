package runcmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"os/user"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/history"
	"github.com/go-extras/godexer/internal/host"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/progress"
	"github.com/go-extras/godexer/internal/rt"
)

// yamlOnly has the flags that version 1 scenarios use and .gdx scenarios
// replace with options for their parameters.
var yamlOnly = []string{"var", "var-file", "var-from-env", "var-json", "include-base-path"}

// runGDX runs a .gdx scenario (spec/command-line.md).
func (c *Command) runGDX(cmd *cobra.Command, path string, argv []string, level internallogger.Level) error {
	if err := c.checkFlags(cmd); err != nil {
		return err
	}
	if err := c.checkResume(); err != nil {
		return err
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
	ctx, stop := signal.NotifyContext(ctx, cancels()...)
	defer stop()
	var show progress.Reporter = progress.New(cmd.ErrOrStderr(), level, s.Place)
	if c.events == "json" {
		show = progress.NewStream(cmd.ErrOrStderr(), s.Place)
	}
	e := &engine.Engine{Host: host.Local{}, Report: show.Report, Abort: secondSignal(ctx)}
	if c.dryRun {
		return c.dryRunGDX(ctx, cmd, s, env, e, show)
	}
	record, err := c.recording(cmd.ErrOrStderr(), path, s, line.Args, e)
	if err != nil {
		return err
	}
	if record != nil {
		e.Report = func(ev engine.Event) { show.Report(ev); record.Report(ev) }
	}
	out, err := e.Run(ctx, s.Program, env)
	show.Finish(err)
	if record != nil {
		if _, problem := history.Write(c.history, record.Finish(err)); problem != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "the record of the run could not be written: %v\n", problem)
		}
		nameUndecided(cmd.ErrOrStderr(), record)
	}
	if err != nil {
		if c.events == "json" { // the stream has the error
			return shared.NewExitError(shared.ExitFailed, nil)
		}
		return shared.NewExitError(shared.ExitFailed, s.Explain(err))
	}
	if out != rt.Missing {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), rt.JSON(out, s.Program.Output.Base().Type)); err != nil {
			return shared.NewExitErrorf(shared.ExitFailed, "the scenario succeeded, but its output cannot be written: %w", err)
		}
	}
	return nil
}

// checkFlags rejects the flags that a run of a .gdx scenario does not take.
func (c *Command) checkFlags(cmd *cobra.Command) error {
	for _, name := range yamlOnly {
		if cmd.Flags().Changed(name) {
			return shared.NewExitErrorf(shared.ExitArguments,
				"--%s is for YAML and JSON scenarios; give the parameters of a .gdx scenario after its path", name)
		}
	}
	if c.exitCode && !c.dryRun {
		return shared.NewExitErrorf(shared.ExitArguments, "--exit-code needs --dry-run")
	}
	if c.events != "text" && c.events != "json" {
		return shared.NewExitErrorf(shared.ExitArguments, "--events is text or json, not %q", c.events)
	}
	return nil
}

// dryRunGDX makes a dry run and writes its report (spec/command-line.md,
// "Dry run").
func (c *Command) dryRunGDX(ctx context.Context, cmd *cobra.Command, s *shared.Scenario, env *eval.Env,
	e *engine.Engine, show progress.Reporter,
) error {
	report := &dryReport{place: s.Place}
	e.Report = func(ev engine.Event) { show.Report(ev); report.report(ev) }
	_, left, err := e.DryRun(ctx, s.Program, env)
	if stream, ok := show.(*progress.Stream); ok { // the report has the summary of the text
		stream.Finish(err)
		if err != nil { // the stream has the error
			return shared.NewExitError(shared.ExitFailed, nil)
		}
	}
	if err != nil {
		return shared.NewExitError(shared.ExitFailed, s.Explain(err))
	}
	if err := report.write(cmd.OutOrStdout()); err != nil {
		return shared.NewExitErrorf(shared.ExitFailed, "the report of the dry run cannot be written: %w", err)
	}
	if left && c.exitCode {
		return shared.NewExitError(shared.ExitWorkLeft, nil)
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
		Getenv: os.LookupEnv, ReadFile: os.ReadFile, Run: cmdline.RunProgram,
	}
	values, err = secrets.Values(s.Program)
	if err == nil {
		return values, nil, nil
	}
	if secrets.Prompt = cmdline.Terminal(cmd.ErrOrStderr()); secrets.Prompt == nil {
		return values, nil, err
	}
	return nil, func() (map[string]any, error) { return secrets.Values(s.Program) }, nil
}

// secondSignal returns a channel that is closed by a signal that arrives
// after the end of ctx. It ends the cleanup of a canceled run.
func secondSignal(ctx context.Context) <-chan struct{} {
	out := make(chan struct{})
	context.AfterFunc(ctx, func() {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, append(cancels(), os.Interrupt)...)
		<-signals
		close(out)
	})
	return out
}

// cancels returns the signals that cancel a run besides the interrupt, which
// main handles: the termination signal, and the hang-up signal unless the
// tool was started with it ignored. A run whose terminal went away then ends
// in order and leaves its record.
func cancels() []os.Signal {
	out := []os.Signal{syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		out = append(out, syscall.SIGHUP)
	}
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
