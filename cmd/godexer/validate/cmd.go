// Package validatecmd implements the `godexer validate` command.
package validatecmd

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer"
	"github.com/go-extras/godexer/cmd/godexer/shared"
	godexerversion "github.com/go-extras/godexer/version"
)

// Command implements `godexer validate`.
type Command struct {
	ctx *shared.Context
	cmd *cobra.Command

	// varFiles is accepted for future template-level validation but currently unused.
	varFiles        []string
	includeBasePath string
	projectRoot     string
}

// New creates the validate command.
func New(ctx *shared.Context) *Command {
	c := &Command{ctx: ctx}
	c.cmd = &cobra.Command{
		Use:   "validate <scenario>",
		Short: "Validate a godexer scenario without executing it",
		Long: `Parse and validate a scenario file.

A .gdx scenario, and a YAML or JSON scenario that starts with "version: 2",
is checked completely: names, types, and the arguments of operations. The
exit code is 3 if it has errors.

For a YAML or JSON scenario of version 1 the check covers syntax errors, unknown
command types, requires expressions, nested commands, and included files.
Included files with a templated name are not checked. Use '-' as the scenario argument to read from stdin.`,
		Args: cobra.ExactArgs(1),
		RunE: c.run,
	}

	f := c.cmd.Flags()
	f.StringArrayVar(&c.varFiles, "var-file", nil, "Load variables from a YAML/JSON file (reserved for future use, repeatable)")

	f.StringVar(&c.includeBasePath, "include-base-path", "",
		"Base path for include commands (default: directory of the scenario file)")
	shared.AddProjectRoot(f, &c.projectRoot)

	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	if shared.IsGDX(args[0]) {
		if _, err := shared.LoadGDX(args[0], c.projectRoot); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Scenario is valid.")
		return nil
	}

	content, baseDir, err := shared.ReadScenario(args[0])
	if err != nil {
		return shared.NewExitError(3, fmt.Errorf("failed to read scenario: %w", err))
	}

	cmds, err := shared.CommandTypes(baseDir, c.includeBasePath)
	if err != nil {
		return shared.NewExitError(3, err)
	}

	ex, err := godexer.NewWithScenario(
		string(content),
		godexer.WithCommandTypes(cmds),
		godexer.WithDefaultEvaluatorFunctions(),
		godexerversion.WithVersionFuncs(),
	)
	if err == nil {
		err = ex.Validate()
	}
	if err != nil {
		return shared.NewExitError(2, fmt.Errorf("validation failed: %w", err))
	}

	fmt.Fprintln(cmd.OutOrStdout(), "Scenario is valid.")
	return nil
}
