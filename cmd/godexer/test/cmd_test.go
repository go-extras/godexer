package testcmd_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	testcmd "github.com/go-extras/godexer/cmd/godexer/test"
)

const template = `template greeting:
    param name: string

    text: "Hello, $name!"

template count:
    param text: string

    data:
        n: parse[int](text)

`

const passing = `test "Greeting":
    template: greeting

    input:
        name: "Ada"

    expect: "Hello, Ada!"
`

func TestTestCmd(t *testing.T) {
	tests := []struct {
		name   string
		file   string // t.gdx if it is empty
		source string
		args   []string
		out    string
		errOut string
		code   int
		noFile bool
	}{
		{
			name: "pass", source: template + passing,
			out: "1 passed, 0 failed\n",
		},
		{
			name: "verbose", source: template + passing, args: []string{"-v"},
			out: "ok   t.gdx:12:6: Greeting\n1 passed, 0 failed\n",
		},
		{
			name: "fail", code: shared.ExitFailed,
			source: template + passing + "\ntest \"Wrong\":\n    template: greeting\n    input:\n        name: \"Ben\"\n    expect: \"Hello\\nBen\"\n",
			errOut: "FAIL t.gdx:20:6: Wrong\n  got:\n    \"Hello, Ben!\"\n  want:\n    Hello\n    Ben\n",
			out:    "1 passed, 1 failed\n",
		},
		{
			name: "error in a template", code: shared.ExitFailed,
			source: template + "test \"Count\":\n    template: count\n    input:\n        text: \"x\"\n    expect:\n        n: 1\n",
			errOut: "FAIL t.gdx:12:6: Count\n" +
				"    t.gdx:10:12: error[GDX4006]: \"x\" is not a valid int\n                n: parse[int](text)\n                   ^\n" +
				"      t.gdx:13:15: in this invocation\n",
			out: "0 passed, 1 failed\n",
		},
		{name: "scenario with errors", source: "message text\n", code: shared.ExitScenario},
		{name: "other file", file: "t.yaml", source: "commands: []\n", code: shared.ExitArguments},
		{
			name: "YAML form", file: "t.yaml", args: []string{"-v"}, code: shared.ExitFailed,
			source: "version: 2\ntemplates:\n  greeting:\n    params:\n      name: {type: string}\n    text: Hello, ${{ name }}!\n" +
				"tests:\n  Greeting:\n    template: greeting\n    input: {name: Ada}\n    expect: Hello, Ada!\n" +
				"  Wrong:\n    template: greeting\n    input: {name: Ben}\n    expect: Hello\n",
			out:    "ok   t.yaml:8:3: Greeting\n1 passed, 1 failed\n",
			errOut: "FAIL t.yaml:12:3: Wrong\n  got:\n    \"Hello, Ben!\"\n  want:\n    \"Hello\"\n",
		},
		{name: "unknown flag", source: template + passing, args: []string{"--nope"}, code: shared.ExitArguments},
		{name: "no file", noFile: true, code: shared.ExitArguments},
		{
			name: "line break at the end", code: shared.ExitFailed,
			source: template + "test \"Wrong\":\n    template: greeting\n    input:\n        name: \"Ben\\nX\"\n    expect: f|\n        Hello, Ben\n        X!\n",
			errOut: "FAIL t.gdx:12:6: Wrong\n  got:\n    \"Hello, Ben\\nX!\"\n  want:\n    \"Hello, Ben\\nX!\\n\"\n",
			out:    "0 passed, 1 failed\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			if tt.file == "" {
				tt.file = "t.gdx"
			}
			args := tt.args
			if !tt.noFile {
				c.Assert(os.WriteFile(filepath.Clean(tt.file), []byte(tt.source), 0o600), qt.IsNil)
				args = append(args, tt.file)
			}
			cmd := testcmd.New(&shared.Context{}).Cmd()
			var out, errOut bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errOut)
			cmd.SilenceErrors, cmd.SilenceUsage = true, true // as the root command does
			cmd.SetArgs(args)
			err := cmd.Execute()
			code := 0
			if exit, ok := errors.AsType[*shared.ExitError](err); ok {
				code = exit.Code
			} else {
				c.Assert(err, qt.IsNil)
			}
			c.Assert(code, qt.Equals, tt.code)
			if tt.out != "" {
				c.Assert(out.String(), qt.Equals, tt.out)
				c.Assert(errOut.String(), qt.Equals, tt.errOut)
			}
		})
	}
}
