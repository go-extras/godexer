package validatecmd_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	validatecmd "github.com/go-extras/godexer/cmd/godexer/validate"
)

const validScenario = `commands:
  - type: message
    description: hello
`

const invalidScenario = `commands:
  - type: unknown_type
    description: oops
`

func TestValidateCmd_ValidScenario(t *testing.T) {
	c := qt.New(t)

	f := writeTempFile(t, validScenario)

	cmd := validatecmd.New(&shared.Context{})
	var out bytes.Buffer
	cmd.Cmd().SetOut(&out)
	cmd.Cmd().SetArgs([]string{f})

	err := cmd.Cmd().Execute()
	c.Assert(err, qt.IsNil)
	c.Assert(out.String(), qt.Equals, "Scenario is valid.\n")
}

func TestValidateCmd_InvalidScenario(t *testing.T) {
	c := qt.New(t)

	f := writeTempFile(t, invalidScenario)

	cmd := validatecmd.New(&shared.Context{})
	cmd.Cmd().SetArgs([]string{f})

	err := cmd.Cmd().Execute()
	c.Assert(err, qt.IsNotNil)

	var exitErr *shared.ExitError
	c.Assert(errors.As(err, &exitErr), qt.IsTrue)
	c.Assert(exitErr.Code, qt.Equals, 2)
}

func TestValidateCmd_MissingFile(t *testing.T) {
	c := qt.New(t)

	cmd := validatecmd.New(&shared.Context{})
	cmd.Cmd().SetArgs([]string{"/nonexistent/path/scenario.yaml"})

	err := cmd.Cmd().Execute()
	c.Assert(err, qt.IsNotNil)

	var exitErr *shared.ExitError
	c.Assert(errors.As(err, &exitErr), qt.IsTrue)
	c.Assert(exitErr.Code, qt.Equals, 3)
}

func TestValidateCmd_ValidJSON(t *testing.T) {
	c := qt.New(t)

	f := writeTempFile(t, `{"commands":[{"type":"message","description":"hello"}]}`)

	cmd := validatecmd.New(&shared.Context{})
	var out bytes.Buffer
	cmd.Cmd().SetOut(&out)
	cmd.Cmd().SetArgs([]string{f})

	err := cmd.Cmd().Execute()
	c.Assert(err, qt.IsNil)
}

func TestValidateCmd_NestedProblems(t *testing.T) {
	tests := []struct {
		name     string
		scenario string
		want     string
	}{
		{
			name:     "unknown type in foreach",
			scenario: `commands: [{type: foreach, iterable: [1], commands: [{type: nope}]}]`,
			want:     `(?s).*invalid command type: "nope"`,
		},
		{
			name:     "unknown type in nested commands",
			scenario: `commands: [{type: commands, commands: [{type: foreach, variable: v, commands: [{type: nope}]}]}]`,
			want:     `(?s).*invalid command type: "nope"`,
		},
		{
			name:     "broken requires",
			scenario: `commands: [{type: message, requires: "a =="}]`,
			want:     `(?s).*commandId=1.*invalid requires expression.*`,
		},
		{
			name:     "broken requires with expr",
			scenario: "meta: {experiments: [expr]}\ncommands: [{type: commands, commands: [{type: message, requires: 'a =='}]}]",
			want:     `(?s).*invalid requires expression.*`,
		},
		{
			name:     "missing include",
			scenario: `commands: [{type: include, file: missing.yaml}]`,
			want:     `(?s).*unable to load included script.*missing.yaml.*`,
		},
		{
			name:     "all problems are reported",
			scenario: `commands: [{type: message, requires: "a =="}, {type: foreach, iterable: [1], commands: [{type: nope}]}]`,
			want:     `(?s).*commandId=1.*commandId=2.*`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			cmd := validatecmd.New(&shared.Context{})
			cmd.Cmd().SetArgs([]string{writeTempFile(t, tt.scenario)})

			err := cmd.Cmd().Execute()
			c.Assert(err, qt.ErrorMatches, tt.want)

			var exitErr *shared.ExitError
			c.Assert(errors.As(err, &exitErr), qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, 2)
		})
	}
}

func TestValidateCmd_Include(t *testing.T) {
	tests := []struct {
		name     string
		included string
		wantErr  string
	}{
		{name: "valid", included: `commands: [{type: message}]`},
		{name: "recursive", included: `commands: [{type: include, file: child.yaml, requires: "n > 0"}]`},
		{name: "broken", included: `commands: [{type: nope}]`, wantErr: `(?s).*child.yaml.*invalid command type: "nope"`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			f := writeTempFile(t, `commands: [{type: include, file: child.yaml}, {type: include, file: "{{ .name }}.yaml"}]`)
			c.Assert(os.WriteFile(filepath.Join(filepath.Dir(f), "child.yaml"), []byte(tt.included), 0o600), qt.IsNil)

			cmd := validatecmd.New(&shared.Context{})
			cmd.Cmd().SetOut(&bytes.Buffer{})
			cmd.Cmd().SetArgs([]string{f})

			err := cmd.Cmd().Execute()
			if tt.wantErr == "" {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.wantErr)
		})
	}
}

// writeTempFile creates a temporary file with the given content and returns its path.
func writeTempFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scenario.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("failed to write temp file: %v", err)
	}
	return path
}

func TestValidateCmd_GDX(t *testing.T) {
	tests := []struct {
		name   string
		file   string
		source string
		code   int
		err    string
	}{
		{"valid", "main.gdx", "param a: int\n\nmessage \"$a\"\n", 0, ""},
		{"syntax error", "main.gdx", "param\n", 3, `(?s).*main.gdx:1:6: error\[GDX1101\].*`},
		{"type error", "main.gdx", "message 1\n", 3, `(?s).*main.gdx:1:9: error\[GDX2301\].*\n    message 1\n            \^`},
		{"YAML form", "main.yaml", "version: 2\nparams:\n  a: {type: int}\nsteps:\n  - message: Value ${{ a }}\n", 0, ""},
		{"JSON", "main.json", `{"version": 2, "steps": [{"message": "hi"}]}`, 0, ""},
		{"error in the YAML form", "main.yaml", "version: 2\nsteps:\n  - message: ${{ 1 }}\n", 3, `(?s).*main.yaml:3:18: error\[GDX2301\].*\n      - message: \$\{\{ 1 \}\}\n                     \^`},
		{"strict YAML", "main.yaml", "version: 2\nsteps:\n  - message: hi\n  - message: hi\n    message: ho\n", 3, `(?s).*main.yaml:5:5: error\[GDX1303\].*`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			path := filepath.Join(t.TempDir(), tt.file)
			c.Assert(os.WriteFile(path, []byte(tt.source), 0o600), qt.IsNil)
			cmd := validatecmd.New(&shared.Context{}).Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs([]string{path})
			err := cmd.Execute()
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				c.Assert(out.String(), qt.Equals, "Scenario is valid.\n")
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}

// TestValidateCmd_Limits checks the limits of size of a project
// (spec/command-line.md, "The project"). The resource is a sparse file, so
// that its size costs no disk.
func TestValidateCmd_Limits(t *testing.T) {
	tests := []struct {
		name     string
		manifest string // godexer.yaml, "" for none
		flags    []string
		code     int
		err      string
	}{
		{name: "17 MiB with the defaults"},
		{name: "option", flags: []string{"--max-file-size", "10MiB"}, code: 3, err: `(?s).*main.gdx:2:\d+: error\[GDX2107\].*`},
		{name: "option in bytes", flags: []string{"--max-file-size=17825792"}},
		{name: "project option", flags: []string{"--max-project-size", "17MiB"}, code: 3, err: `(?s).*error\[GDX2107\].*`},
		{name: "godexer.yaml", manifest: "limits:\n  file: 10MiB\n", code: 3, err: `(?s).*main.gdx:2:\d+: error\[GDX2107\].*`},
		{name: "option wins over godexer.yaml", manifest: "limits:\n  file: 10MiB\n", flags: []string{"--max-file-size", "1GiB"}},
		{name: "lower option wins", manifest: "limits:\n  file: 1GiB\n", flags: []string{"--max-file-size", "10MiB"}, code: 3, err: `(?s).*error\[GDX2107\].*`},
		{name: "bad option", flags: []string{"--max-file-size", "10MB"}, code: 2, err: `--max-file-size: "10MB" is not a size.*`},
		{name: "zero option", flags: []string{"--max-project-size", "0"}, code: 2, err: `--max-project-size: the size "0" is zero`},
		{name: "empty option", flags: []string{"--max-file-size="}, code: 2, err: `--max-file-size: .*`},
		{name: "bad godexer.yaml", manifest: "limits:\n  file: big\n", code: 2, err: `.*godexer.yaml: limits.file: "big" is not a size.*`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			main := filepath.Join(dir, "main.gdx")
			c.Assert(os.WriteFile(main, []byte("resources:\n    app: bytes \"./app\"\n\noutput: len(resources.app)\n"), 0o600), qt.IsNil)
			app, err := os.Create(filepath.Join(dir, "app"))
			c.Assert(err, qt.IsNil)
			c.Assert(app.Truncate(17<<20), qt.IsNil)
			c.Assert(app.Close(), qt.IsNil)
			if tt.manifest != "" {
				c.Assert(os.WriteFile(filepath.Join(dir, "godexer.yaml"), []byte(tt.manifest), 0o600), qt.IsNil)
			}
			cmd := validatecmd.New(&shared.Context{}).Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs(append(tt.flags, main))
			err = cmd.Execute()
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				c.Assert(out.String(), qt.Equals, "Scenario is valid.\n")
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}
