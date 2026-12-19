// Package debugcmd implements the `godexer debug` command, a debug adapter
// for .gdx scenarios that an editor starts (spec/command-line.md).
package debugcmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/debugger"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/progress"
)

// Command implements `godexer debug`.
type Command struct {
	cmd *cobra.Command
}

// New creates the debug command.
func New(*shared.Context) *Command {
	c := &Command{}
	c.cmd = &cobra.Command{
		Use:   "debug",
		Short: "Debug a .gdx scenario from an editor over the Debug Adapter Protocol",
		Long: `Speak the Debug Adapter Protocol on standard input and output. An editor
starts this command and sends a launch request with the path of a .gdx
scenario and its arguments. The scenario runs on this machine, as with
"godexer run", and pauses at breakpoints and between steps.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return debugger.Serve(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout(), Launch)
		},
	}
	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

// launchArgs are the arguments of a launch request.
type launchArgs struct {
	// Program is the path of the scenario.
	Program string `json:"program"`
	// Args is the command line of the scenario after its path, as for
	// "godexer run".
	Args        []string `json:"args"`
	ProjectRoot string   `json:"projectRoot"`
	// MaxFileSize and MaxProjectSize are the limits of size, as the
	// options of "godexer run" give them.
	MaxFileSize    *string `json:"maxFileSize"`
	MaxProjectSize *string `json:"maxProjectSize"`
	// Env has environment variables in which the secrets are looked up
	// before those of the process. The processes of the scenario do not
	// get them.
	Env map[string]string `json:"env"`
}

// Launch prepares a scenario from the arguments of a launch request.
func Launch(ctx context.Context, raw json.RawMessage, output io.Writer) (*debugger.Target, error) {
	var args launchArgs
	if err := json.Unmarshal(raw, &args); err != nil {
		return nil, fmt.Errorf("the arguments of the launch request are not valid: %w", err)
	}
	if !shared.IsGDX(args.Program) {
		return nil, fmt.Errorf("the program %q is not a .gdx scenario", args.Program)
	}
	s, err := shared.LoadGDX(args.Program, shared.LoadOptions{
		ProjectRoot: args.ProjectRoot, MaxFileSize: args.MaxFileSize, MaxProjectSize: args.MaxProjectSize,
	})
	if err != nil {
		return nil, err
	}
	line, err := cmdline.Parse(s.Program, args.Args, os.ReadFile)
	if errors.Is(err, cmdline.ErrHelp) {
		return nil, errors.New("--help is not an argument of a debugged scenario")
	}
	if err != nil {
		return nil, err
	}
	manifest, err := s.Manifest()
	if err != nil {
		return nil, err
	}
	secrets := &cmdline.Secrets{
		Options: line.Secrets, Manifest: manifest, Root: s.Root(),
		Getenv: getenv(args.Env), ReadFile: os.ReadFile, Run: cmdline.RunProgramContext(ctx),
	}
	values, err := secrets.Values(s.Program)
	if err != nil {
		return nil, err
	}
	env, err := eval.Bind(s.Program, line.Args)
	if err != nil {
		return nil, s.Explain(err)
	}
	if err := eval.Secrets(s.Program, env, values); err != nil {
		return nil, err
	}
	show := progress.New(output, internallogger.InfoLevel, s.Place)
	return &debugger.Target{
		Program: s.Program, Env: env, Engine: &engine.Engine{Host: host.Local{}, Report: show.Report},
		Path:    func(name string) string { return filepath.Join(s.Root(), filepath.FromSlash(name)) },
		Explain: s.Explain,
	}, nil
}

// getenv looks up a variable in env first, and then in the environment of
// the process.
func getenv(env map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		if v, ok := env[name]; ok {
			return v, true
		}
		return os.LookupEnv(name)
	}
}
