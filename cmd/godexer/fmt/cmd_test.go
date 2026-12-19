package fmtcmd_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	qt "github.com/frankban/quicktest"

	fmtcmd "github.com/go-extras/godexer/cmd/godexer/fmt"
	"github.com/go-extras/godexer/cmd/godexer/shared"
)

const (
	unformatted = "exec ['a' , 'b']\n"
	formatted   = "exec ['a', 'b']\n"
)

func execute(stdin string, args ...string) (string, error) {
	cmd := fmtcmd.New(&shared.Context{}).Cmd()
	cmd.SilenceUsage = true // set on the root command in the CLI
	var out bytes.Buffer
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func exitCode(err error) int {
	if exitErr, ok := errors.AsType[*shared.ExitError](err); ok {
		return exitErr.Code
	}
	return 0
}

func writeFile(c *qt.C, name, text string) string {
	path := filepath.Join(c.TempDir(), name)
	c.Assert(os.WriteFile(path, []byte(text), 0o600), qt.IsNil)
	return path
}

func TestFmt(t *testing.T) {
	t.Run("prints stdin", func(t *testing.T) {
		c := qt.New(t)
		out, err := execute(unformatted, "-")
		c.Assert(err, qt.IsNil)
		c.Assert(out, qt.Equals, formatted)
	})

	t.Run("writes the file", func(t *testing.T) {
		c := qt.New(t)
		path := writeFile(c, "a.gdx", unformatted)
		out, err := execute("", "-w", path)
		c.Assert(err, qt.IsNil)
		c.Assert(out, qt.Equals, "")
		got, err := os.ReadFile(path)
		c.Assert(err, qt.IsNil)
		c.Assert(string(got), qt.Equals, formatted)
	})

	t.Run("check lists unformatted files only", func(t *testing.T) {
		c := qt.New(t)
		bad, good := writeFile(c, "bad.gdx", unformatted), writeFile(c, "good.gdx", formatted)
		out, err := execute("", "--check", bad, good)
		c.Assert(exitCode(err), qt.Equals, 1)
		c.Assert(out, qt.Equals, bad+"\n")
		_, err = execute("", "--check", good)
		c.Assert(err, qt.IsNil)
	})
}

func TestFmt_Errors(t *testing.T) {
	c := qt.New(t)

	_, err := execute("x = 1\n", "-")
	c.Assert(exitCode(err), qt.Equals, 2)

	_, err = execute("", writeFile(c, "a.yaml", "commands: []\n"))
	c.Assert(exitCode(err), qt.Equals, 3)

	_, err = execute("", filepath.Join(c.TempDir(), "missing.gdx"))
	c.Assert(exitCode(err), qt.Equals, 3)
}
