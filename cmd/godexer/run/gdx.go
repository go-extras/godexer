package runcmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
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
	args, err := cmdline.Parse(s.Program, argv, os.ReadFile)
	if errors.Is(err, cmdline.ErrHelp) {
		cmdline.Help(cmd.OutOrStdout(), s.Program, cmd.CommandPath()+" "+path, s.Text)
		return nil
	}
	if err != nil {
		return shared.NewExitErrorf(shared.ExitArguments, "%w\nRun '%s %s --help' for the parameters.", err, cmd.CommandPath(), path)
	}
	env, err := eval.Bind(s.Program, args)
	if err != nil {
		return shared.NewExitError(shared.ExitArguments, s.Explain(err))
	}

	ctx, cancel := c.withTimeout(cmd.Context())
	defer cancel()
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM)
	defer stop()
	show := &progress{w: cmd.ErrOrStderr(), level: level, place: s.Place}
	e := &engine.Engine{Host: host.Local{}, Report: show.report, Abort: secondSignal(ctx)}
	out, err := e.Run(ctx, s.Program, env)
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
}

func (p *progress) report(ev engine.Event) {
	switch ev.Kind {
	case engine.Started:
		p.started(ev)
		return
	case engine.Waiting:
		p.printf(internallogger.InfoLevel, "%s: %s failed, trying again in %s", p.place(ev.Span), ev.Operation, ev.Wait)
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
	if ev.Description != "" && ev.Attempt == 1 {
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
