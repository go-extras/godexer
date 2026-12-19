// Package runcmd implements the `godexer run` command.
package runcmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer"
	"github.com/go-extras/godexer/cmd/godexer/shared"
	internallogger "github.com/go-extras/godexer/internal/logger"
	godexerversion "github.com/go-extras/godexer/version"
)

// Command implements `godexer run`.
type Command struct {
	ctx *shared.Context
	cmd *cobra.Command

	vars            []string
	varFiles        []string
	varFromEnv      bool
	varJSON         string
	logLevel        string
	timeout         time.Duration
	quiet           bool
	verbose         bool
	includeBasePath string
	load            shared.LoadOptions
	history         string
	dryRun          bool
	exitCode        bool
	events          string
	resume          string
	resumeUnknown   string
}

// New creates the run command.
func New(ctx *shared.Context) *Command {
	c := &Command{ctx: ctx}
	c.cmd = &cobra.Command{
		Use:   "run [flags] <scenario> [arguments]",
		Short: "Execute a godexer scenario",
		Long: `Execute a godexer scenario from a .gdx, YAML or JSON file.

	Everything after the path of a .gdx scenario belongs to the scenario:
	each of its parameters is an option. 'run scenario.gdx --help' lists them.

	Use '-' as the scenario argument to read YAML or JSON from stdin.

	Use --log-level to choose trace, debug, info, warn (or warning), or error. When set,
	--log-level overrides the legacy -q/--quiet and -v/--verbose flags.`,
		Args: cobra.MinimumNArgs(1),
		RunE: c.run,
	}

	f := c.cmd.Flags()
	f.SetInterspersed(false) // the arguments of a .gdx scenario are not flags
	f.StringArrayVar(&c.vars, "var", nil, "Set a variable (name=value, repeatable)")
	f.StringArrayVar(&c.varFiles, "var-file", nil, "Load variables from a YAML/JSON file (repeatable)")
	f.BoolVar(&c.varFromEnv, "var-from-env", false, "Load variables from environment variables")
	f.StringVar(&c.varJSON, "var-json", "", "Load variables from a JSON object string")
	f.StringVar(&c.logLevel, "log-level", "", "Set log level (trace, debug, info, warn/warning, error). Overrides legacy -q/--quiet and -v/--verbose")
	f.DurationVar(&c.timeout, "timeout", 0, "Execution timeout, e.g. 30m (0 = no timeout)")
	f.BoolVarP(&c.quiet, "quiet", "q", false, "Quiet mode: suppress info output")
	f.BoolVarP(&c.verbose, "verbose", "v", false, "Verbose mode: show debug/trace output (wins over --quiet when both are set)")
	f.StringVar(&c.includeBasePath, "include-base-path", "",
		"Base path for include commands (default: directory of the scenario file)")
	shared.AddLoadFlags(f, &c.load)
	f.StringVar(&c.history, "history", "", "Keep a record of the run of a .gdx scenario in this directory")
	f.BoolVar(&c.dryRun, "dry-run", false, "Change nothing and report what a run of a .gdx scenario would do")
	f.BoolVar(&c.exitCode, "exit-code", false, "With --dry-run: exit with 4 if a run would do something")
	f.StringVar(&c.events, "events", "text", "How a .gdx scenario shows its progress on standard error: text or json")
	f.StringVar(&c.resume, "resume", "", "Continue the failed run with this id, or the last one, from its record in --history")
	f.StringVar(&c.resumeUnknown, "resume-unknown", "",
		"With --resume: perform again (repeat) or count as done (done) the steps whose outcome is unknown")

	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	gdx := shared.IsGDX(args[0])
	if !gdx {
		if help, err := parseRest(cmd, args); help || err != nil {
			return err
		}
	}
	level, err := resolveLogLevel(
		logLevelInput{value: c.logLevel, set: cmd.Flags().Changed("log-level")},
		legacyLogFlags{quiet: c.quiet, verbose: c.verbose},
	)
	if err != nil {
		return shared.NewExitError(3, err)
	}

	scenarioPath := args[0]
	if gdx {
		return c.runGDX(cmd, scenarioPath, args[1:], level)
	}
	if c.history != "" || c.resume != "" || c.resumeUnknown != "" {
		return shared.NewExitErrorf(shared.ExitArguments, "--history and --resume are for .gdx scenarios")
	}
	if c.events != "text" {
		return shared.NewExitErrorf(shared.ExitArguments, "--events is for .gdx scenarios")
	}
	if c.dryRun || c.exitCode {
		return shared.NewExitErrorf(shared.ExitArguments, "--dry-run and --exit-code are for .gdx scenarios")
	}

	// Read scenario content and determine base directory for includes.
	content, baseDir, err := shared.ReadScenario(scenarioPath)
	if err != nil {
		return shared.NewExitError(3, fmt.Errorf("failed to read scenario: %w", err))
	}

	cmds, err := shared.CommandTypes(baseDir, c.includeBasePath)
	if err != nil {
		return shared.NewExitError(3, err)
	}

	// Load variables in merge order: var-file → env → var-json → --var.
	variables, err := c.loadVariables()
	if err != nil {
		return shared.NewExitError(3, err)
	}

	logger := newCLILogger(level, cmd.ErrOrStderr())

	ex, err := godexer.NewWithScenario(
		string(content),
		godexer.WithCommandTypes(cmds),
		godexer.WithDefaultEvaluatorFunctions(),
		godexerversion.WithVersionFuncs(),
		godexer.WithLogger(logger),
	)
	if err != nil {
		return shared.NewExitError(2, fmt.Errorf("failed to parse scenario: %w", err))
	}

	execErr := c.execute(cmd.Context(), ex, variables)
	if execErr != nil {
		return shared.NewExitError(1, fmt.Errorf("execution failed: %w", execErr))
	}

	return nil
}

// parseRest parses the flags behind the path of a YAML or JSON scenario. It
// reports whether it printed the help.
func parseRest(cmd *cobra.Command, args []string) (bool, error) {
	f := cmd.Flags()
	f.SetInterspersed(true)
	if err := f.Parse(args[1:]); err != nil {
		return false, err
	}
	if help, err := f.GetBool("help"); err == nil && help {
		return true, cmd.Help()
	}
	return false, cobra.ExactArgs(1)(cmd, append(args[:1:1], f.Args()...))
}

// stopGracePeriod limits how long the CLI waits for a command to stop
// after a timeout or an interrupt. Custom commands may ignore the context.
const stopGracePeriod = 5 * time.Second

// execute runs the executor until it finishes, the timeout expires, or ctx is done.
func (c *Command) execute(ctx context.Context, ex *godexer.Executor, variables map[string]any) error {
	ctx, cancel := c.withTimeout(ctx)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- ex.ExecuteContext(ctx, variables) }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}

	select {
	case err := <-done:
		return err
	case <-time.After(stopGracePeriod):
		return context.Cause(ctx)
	}
}

// loadVariables builds the variable map from all --var* flags in merge order.
func (c *Command) loadVariables() (map[string]any, error) {
	variables := make(map[string]any)

	// 1. --var-file files (in order given).
	for _, f := range c.varFiles {
		if err := mergeVarFile(f, variables); err != nil {
			return nil, fmt.Errorf("--var-file %q: %w", f, err)
		}
	}

	// 2. --var-from-env.
	if c.varFromEnv {
		for _, env := range os.Environ() {
			key, val, _ := strings.Cut(env, "=")
			variables[key] = val
		}
	}

	// 3. --var-json.
	if c.varJSON != "" {
		var jsonVars map[string]any
		if err := json.Unmarshal([]byte(c.varJSON), &jsonVars); err != nil {
			return nil, fmt.Errorf("--var-json: %w", err)
		}
		maps.Copy(variables, jsonVars)
	}

	// 4. --var name=value flags (in order given).
	for _, v := range c.vars {
		key, val, ok := strings.Cut(v, "=")
		if !ok {
			return nil, fmt.Errorf("--var %q: expected name=value format", v)
		}
		variables[key] = val
	}

	return variables, nil
}

// mergeVarFile reads a YAML or JSON file and merges its top-level keys into vars.
func mergeVarFile(path string, vars map[string]any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var fileVars map[string]any
	if err := yaml.Unmarshal(data, &fileVars); err != nil {
		return err
	}
	maps.Copy(vars, fileVars)
	return nil
}

// ---------------------------------------------------------------------------
// cliLogger implements godexer.Logger for the CLI.
// ---------------------------------------------------------------------------

type cliLogger struct {
	level  internallogger.Level
	stderr io.Writer
}

type legacyLogFlags struct {
	quiet   bool
	verbose bool
}

type logLevelInput struct {
	value string
	set   bool
}

func legacyLogLevel(flags legacyLogFlags) internallogger.Level {
	if flags.verbose {
		return internallogger.TraceLevel
	}
	if flags.quiet {
		return internallogger.WarnLevel
	}
	return internallogger.InfoLevel
}

func resolveLogLevel(explicit logLevelInput, legacy legacyLogFlags) (internallogger.Level, error) {
	if explicit.set {
		level, err := internallogger.ParseLevel(explicit.value)
		if err != nil {
			return "", fmt.Errorf("--log-level: %w", err)
		}
		return level, nil
	}

	return legacyLogLevel(legacy), nil
}

func newCLILogger(level internallogger.Level, stderr io.Writer) *cliLogger {
	if stderr == nil {
		stderr = os.Stderr
	}
	return &cliLogger{level: level, stderr: stderr}
}

func (l *cliLogger) stderrWriter() io.Writer {
	if l == nil || l.stderr == nil {
		return os.Stderr
	}
	return l.stderr
}

func (l *cliLogger) enabled(level internallogger.Level) bool {
	if l == nil {
		return internallogger.InfoLevel.Allows(level)
	}
	return l.level.Allows(level)
}

func (l *cliLogger) writef(level internallogger.Level, prefix, format string, args ...any) {
	if !l.enabled(level) {
		return
	}
	fmt.Fprintf(l.stderrWriter(), prefix+format+"\n", args...)
}

func (l *cliLogger) write(level internallogger.Level, prefix string, args ...any) {
	if !l.enabled(level) {
		return
	}
	writer := l.stderrWriter()
	fmt.Fprint(writer, prefix)
	fmt.Fprintln(writer, args...)
}

func (l *cliLogger) Debugf(format string, args ...any) {
	l.writef(internallogger.DebugLevel, "", format, args...)
}

func (l *cliLogger) Infof(format string, args ...any) {
	l.writef(internallogger.InfoLevel, "", format, args...)
}

func (l *cliLogger) Printf(format string, args ...any) {
	l.writef(internallogger.InfoLevel, "", format, args...)
}

func (l *cliLogger) Warnf(format string, args ...any) {
	l.writef(internallogger.WarnLevel, "Warning: ", format, args...)
}

func (l *cliLogger) Warningf(format string, args ...any) {
	l.writef(internallogger.WarnLevel, "Warning: ", format, args...)
}

func (l *cliLogger) Errorf(format string, args ...any) {
	l.writef(internallogger.ErrorLevel, "Error: ", format, args...)
}

func (l *cliLogger) Fatalf(format string, args ...any) {
	fmt.Fprintf(l.stderrWriter(), "Fatal: "+format+"\n", args...)
	os.Exit(1) //nolint:revive // Fatal is expected to exit
}

func (*cliLogger) Panicf(format string, args ...any) {
	panic(fmt.Sprintf(format, args...))
}

func (l *cliLogger) Tracef(format string, args ...any) {
	l.writef(internallogger.TraceLevel, "", format, args...)
}

func (l *cliLogger) Debug(args ...any) {
	l.write(internallogger.DebugLevel, "", args...)
}

func (l *cliLogger) Info(args ...any) {
	l.write(internallogger.InfoLevel, "", args...)
}

func (l *cliLogger) Print(args ...any) {
	l.write(internallogger.InfoLevel, "", args...)
}

func (l *cliLogger) Warn(args ...any) {
	l.write(internallogger.WarnLevel, "Warning: ", args...)
}

func (l *cliLogger) Warning(args ...any) {
	l.write(internallogger.WarnLevel, "Warning: ", args...)
}

func (l *cliLogger) Error(args ...any) {
	l.write(internallogger.ErrorLevel, "Error: ", args...)
}

func (l *cliLogger) Fatal(args ...any) {
	writer := l.stderrWriter()
	fmt.Fprint(writer, "Fatal: ")
	fmt.Fprintln(writer, args...)
	os.Exit(1) //nolint:revive // Fatal is expected to exit
}

func (*cliLogger) Panic(args ...any) {
	panic(fmt.Sprint(args...))
}

func (l *cliLogger) Trace(args ...any) {
	l.write(internallogger.TraceLevel, "", args...)
}
