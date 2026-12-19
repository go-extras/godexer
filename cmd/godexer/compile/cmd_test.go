package compilecmd_test

import (
	"bytes"
	"cmp"
	"errors"
	"os"
	"path/filepath"
	"testing"

	qt "github.com/frankban/quicktest"

	compilecmd "github.com/go-extras/godexer/cmd/godexer/compile"
	"github.com/go-extras/godexer/cmd/godexer/shared"
)

func execute(args ...string) (string, error) {
	cmd := compilecmd.New(&shared.Context{}).Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

// workDir changes to a new directory whose name can be a Go package.
func workDir(t *testing.T) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
}

func TestCompileCmd(t *testing.T) {
	tests := []struct {
		name   string
		input  string // the name of the source; main.gdx if empty
		source string
		args   []string
		stdout string // a pattern
		file   string // a pattern for the file out/x_gen.go
		code   int
		err    string
	}{
		{name: "standard output", source: "message \"hi\"\n", args: []string{"main.gdx"}, stdout: `(?s)// Code generated.*\npackage work\n.*func Main\(.*`},
		{name: "file", source: "message \"hi\"\n", args: []string{"main.gdx", "-o", "out/x_gen.go"}, file: `(?s).*\npackage out\n.*func Main\(.*`},
		{name: "package", source: "message \"hi\"\n", args: []string{"main.gdx", "-o", "out/x_gen.go", "--package", "steps"}, file: `(?s).*\npackage steps\n.*`},
		{name: "program", source: "message \"hi\"\n", args: []string{"main.gdx", "--main"}, stdout: `(?s).*\npackage main\n.*func main\(\) \{.*`},
		{name: "not a GDX scenario", source: "", args: []string{"other.yaml"}, code: shared.ExitArguments, err: "other.yaml is not a GDX scenario: .*"},
		{name: "YAML form", input: "main.yaml", source: "version: 2\nsteps:\n  - message: hi\n", args: []string{"main.yaml"}, stdout: `(?s).*"main.yaml": ` + "`version: 2\n.*"},
		{
			name: "errors in the YAML form", input: "main.yaml", source: "version: 2\nsteps:\n  - mesage: a\n", args: []string{"main.yaml"},
			code: shared.ExitScenario, err: `(?s)main.yaml:3:5: error\[GDX2004\].*`,
		},
		{name: "no file", args: make([]string, 0), code: shared.ExitArguments, err: ".*"},
		{name: "invalid package", source: "message \"hi\"\n", args: []string{"main.gdx", "--package", "a-b"}, code: shared.ExitArguments, err: `"a-b" is not a Go package name`},
		{
			name: "directory without a package name", source: "message \"hi\"\n", args: []string{"main.gdx", "-o", "../1st/x_gen.go"},
			code: shared.ExitArguments, err: "no package name can be made of the directory .*; give --package",
		},
		{name: "check without output", source: "message \"hi\"\n", args: []string{"main.gdx", "--check"}, code: shared.ExitArguments, err: "--check needs --output"},
		{name: "errors in the scenario", source: "mesage \"a\"\n", args: []string{"main.gdx"}, code: shared.ExitScenario, err: `(?s)main.gdx:1:1: error\[GDX2004\].*`},
		{
			name: "scenario that cannot be compiled", source: "session target: ssh\n\ntarget.exec [\"true\"]\n",
			args: []string{"main.gdx"}, code: shared.ExitScenario, err: ".*cannot get one yet",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			workDir(t)
			c.Assert(os.WriteFile(cmp.Or(tt.input, "main.gdx"), []byte(tt.source), 0o600), qt.IsNil)
			c.Assert(os.Mkdir("out", 0o700), qt.IsNil)
			out, err := execute(tt.args...)
			if tt.code != 0 {
				c.Assert(err, qt.ErrorMatches, tt.err)
				exit, ok := errors.AsType[*shared.ExitError](err)
				c.Assert(ok, qt.IsTrue)
				c.Check(exit.Code, qt.Equals, tt.code)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Check(out, qt.Matches, tt.stdout)
			if tt.file != "" {
				data, err := os.ReadFile(filepath.Join("out", "x_gen.go"))
				c.Assert(err, qt.IsNil)
				c.Check(string(data), qt.Matches, tt.file)
			}
		})
	}
}

func TestCompileCmd_Check(t *testing.T) {
	c := qt.New(t)
	workDir(t)
	c.Assert(os.WriteFile("main.gdx", []byte("message \"hi\"\n"), 0o600), qt.IsNil)
	_, err := execute("main.gdx", "-o", "main_gen.go", "--check")
	c.Assert(err, qt.ErrorMatches, "main_gen.go is not up to date; run godexer compile again")
	_, err = execute("main.gdx", "-o", "main_gen.go")
	c.Assert(err, qt.IsNil)
	_, err = execute("main.gdx", "-o", "main_gen.go", "--check")
	c.Assert(err, qt.IsNil)
	c.Assert(os.WriteFile("main.gdx", []byte("message \"hello\"\n"), 0o600), qt.IsNil)
	_, err = execute("main.gdx", "-o", "main_gen.go", "--check")
	exit, ok := errors.AsType[*shared.ExitError](err)
	c.Assert(ok, qt.IsTrue)
	c.Check(exit.Code, qt.Equals, shared.ExitFailed)
}

// TestExample keeps the generated code of the example up to date.
func TestExample(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "example", "compiled")
	_, err := execute(filepath.Join(dir, "hello.gdx"), "-o", filepath.Join(dir, "hello_gen.go"), "--check")
	qt.Assert(t, err, qt.IsNil)
}
