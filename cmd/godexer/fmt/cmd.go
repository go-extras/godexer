// Package fmtcmd implements the `godexer fmt` command.
package fmtcmd

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/syntax"
)

// Command implements `godexer fmt`.
type Command struct {
	cmd *cobra.Command

	write bool
	check bool
}

// New creates the fmt command.
func New(_ *shared.Context) *Command {
	c := &Command{}
	c.cmd = &cobra.Command{
		Use:   "fmt <scenario>...",
		Short: "Format .gdx scenarios",
		Long:  "Format .gdx scenarios and print the result. Use '-' to read from stdin.",
		Args:  cobra.MinimumNArgs(1),
		RunE:  c.run,
	}

	f := c.cmd.Flags()
	f.BoolVarP(&c.write, "write", "w", false, "Write the result to the file instead of stdout")
	f.BoolVar(&c.check, "check", false, "Print the names of unformatted files and exit with code 1 if there are any")
	c.cmd.MarkFlagsMutuallyExclusive("write", "check")

	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	unformatted := false
	for _, path := range args {
		changed, err := c.file(cmd, path)
		if err != nil {
			return err
		}
		unformatted = unformatted || changed
	}

	if c.check && unformatted {
		return shared.NewExitErrorf(1, "some files are not formatted")
	}
	return nil
}

// file formats one file and reports whether its text changes.
func (c *Command) file(cmd *cobra.Command, path string) (changed bool, err error) {
	if path != "-" && filepath.Ext(path) != ".gdx" {
		return false, shared.NewExitErrorf(3, "%s: only .gdx files can be formatted", path)
	}
	src, err := read(cmd.InOrStdin(), path)
	if err != nil {
		return false, shared.NewExitErrorf(3, "failed to read scenario: %w", err)
	}
	out, diags := syntax.Format(path, string(src))
	if diags.HasErrors() {
		return false, shared.NewExitError(2, diags)
	}
	changed = out != string(src)

	switch {
	case c.check:
		if changed {
			fmt.Fprintln(cmd.OutOrStdout(), path)
		}
	case c.write && path != "-":
		if changed {
			err = save(path, out)
		}
	default:
		fmt.Fprint(cmd.OutOrStdout(), out)
	}
	return changed, err
}

// save replaces the text of a file and keeps its mode.
func save(path, text string) error {
	info, err := os.Stat(path)
	if err != nil {
		return shared.NewExitError(3, err)
	}
	if err := os.WriteFile(path, []byte(text), info.Mode().Perm()); err != nil {
		return shared.NewExitErrorf(3, "failed to write scenario: %w", err)
	}
	return nil
}

func read(stdin io.Reader, path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(path)
}
