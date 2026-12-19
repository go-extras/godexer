// Package testcmd implements the `godexer test` command.
package testcmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// Command implements `godexer test`.
type Command struct {
	cmd         *cobra.Command
	projectRoot string
	verbose     bool
}

// New creates the test command.
func New(*shared.Context) *Command {
	c := &Command{}
	c.cmd = &cobra.Command{
		Use:   "test <scenario.gdx>...",
		Short: "Run the tests of the templates in .gdx files",
		Long: `Run every "test" declaration in the given files. A test renders a template
and compares the result with the expected one. No operation is performed.

The exit code is 1 if a test fails, and 3 if a file has errors.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.MinimumNArgs(1)(cmd, args); err != nil {
				return shared.NewExitError(shared.ExitArguments, err)
			}
			return nil
		},
		RunE: c.run,
	}
	c.cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return shared.NewExitError(shared.ExitArguments, err)
	})
	f := c.cmd.Flags()
	shared.AddProjectRoot(f, &c.projectRoot)
	f.BoolVarP(&c.verbose, "verbose", "v", false, "Also list the tests that pass")
	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

// run runs the tests. A test that fails is named on standard error
// (command-line.md); the rest of the report goes to standard output.
func (c *Command) run(cmd *cobra.Command, args []string) error {
	out := cmd.OutOrStdout()
	passed, failed := 0, 0
	for _, path := range args {
		if !shared.IsGDX(path) {
			return shared.NewExitErrorf(shared.ExitArguments, "%s is not a GDX scenario: a .gdx file, or a YAML or JSON file with the key \"version\"", path)
		}
		s, err := shared.LoadGDX(path, c.projectRoot)
		if err != nil {
			return err
		}
		for _, t := range s.Program.Tests {
			problem := check(s, t)
			switch {
			case problem != "":
				failed++
				fmt.Fprintf(cmd.ErrOrStderr(), "FAIL %s: %s\n%s", s.Place(t.Span), t.Name, problem)
			case c.verbose:
				fmt.Fprintf(out, "ok   %s: %s\n", s.Place(t.Span), t.Name)
				fallthrough
			default:
				passed++
			}
		}
	}
	fmt.Fprintf(out, "%d passed, %d failed\n", passed, failed)
	if failed > 0 {
		return shared.NewExitErrorf(shared.ExitFailed, "tests failed")
	}
	return nil
}

// check runs a test. It returns what is wrong, or "".
func check(s *shared.Scenario, t *ir.Test) string {
	var values [2]any
	for i, x := range []ir.Expr{t.Got, t.Want} {
		v, err := eval.Eval(x, eval.Resources(s.Program))
		if err != nil {
			return indent(s.Explain(err).Error())
		}
		values[i] = v
	}
	if rt.Equal(values[0], values[1]) {
		return ""
	}
	typ := t.Got.Base().Type
	got, want := indent(show(values[0], typ)), indent(show(values[1], typ))
	if got == want { // texts that differ in a line break at the end
		got, want = indent(rt.JSON(values[0], typ)), indent(rt.JSON(values[1], typ))
	}
	return "  got:\n" + got + "  want:\n" + want
}

func show(v any, typ types.Type) string {
	if text, ok := v.(string); ok && strings.Contains(strings.TrimSuffix(text, "\n"), "\n") {
		return text
	}
	return rt.JSON(v, typ)
}

func indent(text string) string {
	return "    " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n    ") + "\n"
}
