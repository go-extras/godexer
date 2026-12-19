// Package compilecmd implements the `godexer compile` command.
package compilecmd

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/gogen"
)

// Command implements `godexer compile`.
type Command struct {
	cmd         *cobra.Command
	projectRoot string
	output      string
	pkg         string
	main        bool
	check       bool
}

// New creates the compile command.
func New(*shared.Context) *Command {
	c := &Command{}
	c.cmd = &cobra.Command{
		Use:   "compile <scenario.gdx>",
		Short: "Write Go code that contains a .gdx scenario",
		Long: `Check a .gdx scenario and write a Go file that contains it with the files
that it uses.

By default the file has a function that runs the scenario, with a struct for
its parameters and a Go type for its output. With --main it is a program
with the command line of the scenario: build it with "go build".

The code needs the package github.com/go-extras/godexer/gdx of the same
version at build time, and nothing else at run time.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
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
	f.StringVarP(&c.output, "output", "o", "-", `The Go file to write, or "-" for standard output`)
	f.StringVar(&c.pkg, "package", "", `The Go package (default: "main" with --main, else the name of the directory of the output)`)
	f.BoolVar(&c.main, "main", false, "Write a program with the command line of the scenario")
	f.BoolVar(&c.check, "check", false, "Write nothing; exit with 1 if the output file is not up to date")
	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	path := args[0]
	if !shared.IsGDX(path) {
		return shared.NewExitErrorf(shared.ExitArguments, "%s is not a GDX scenario: a .gdx file, or a YAML or JSON file with the key \"version\"", path)
	}
	if c.check && c.output == "-" {
		return shared.NewExitErrorf(shared.ExitArguments, "--check needs --output")
	}
	pkg, err := c.packageName()
	if err != nil {
		return shared.NewExitError(shared.ExitArguments, err)
	}
	s, err := shared.LoadGDX(path, c.projectRoot)
	if err != nil {
		return err
	}
	src, err := gogen.Generate(gogen.Options{
		Program: s.Program, Entry: s.Entry, Files: s.Files(), Package: pkg, Main: c.main,
	})
	if err != nil {
		return shared.NewExitError(shared.ExitScenario, err)
	}
	switch {
	case c.output == "-":
		_, err = cmd.OutOrStdout().Write(src)
	case c.check:
		old, readErr := os.ReadFile(c.output)
		if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
			return shared.NewExitError(shared.ExitFailed, readErr)
		}
		if !bytes.Equal(old, src) {
			return shared.NewExitErrorf(shared.ExitFailed, "%s is not up to date; run godexer compile again", c.output)
		}
	default:
		err = os.WriteFile(c.output, src, 0o644) //nolint:gosec // Go source is not secret
	}
	if err != nil {
		return shared.NewExitError(shared.ExitFailed, err)
	}
	return nil
}

// packageName returns the name of the Go package.
func (c *Command) packageName() (string, error) {
	switch {
	case c.pkg != "":
		if !isIdentifier(c.pkg) {
			return "", fmt.Errorf("%q is not a Go package name", c.pkg)
		}
		return c.pkg, nil
	case c.main:
		return "main", nil
	}
	dir := "."
	if c.output != "-" {
		dir = filepath.Dir(c.output)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	name := strings.ToLower(strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return -1
	}, filepath.Base(abs)))
	if !isIdentifier(name) {
		return "", fmt.Errorf("no package name can be made of the directory %s; give --package", abs)
	}
	return name, nil
}

func isIdentifier(s string) bool {
	for i, r := range s {
		if !unicode.IsLetter(r) && r != '_' && (i == 0 || !unicode.IsDigit(r)) {
			return false
		}
	}
	return s != ""
}
