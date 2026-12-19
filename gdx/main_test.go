//go:build unix

package gdx_test

import (
	"bytes"
	"context"
	"os"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/gdx"
)

func TestProgram(t *testing.T) {
	tests := []struct {
		name   string
		files  gdx.Files
		argv   []string
		env    map[string]string
		code   int
		stdout string
		stderr string // a pattern
	}{
		{
			name: "success", files: gdx.Files{"main.gdx": scenario}, argv: []string{"--name", "Ann"},
			env: map[string]string{"GDX_SECRET_token": "t"}, stdout: `{"text":"hello Ann"}` + "\n", stderr: "- Greeting Ann ... done\n2 operations, 1 done, 1 skipped in [0-9.]+[mµn]?s\n",
		},
		{
			name: "secret from an option", files: gdx.Files{"main.gdx": scenario}, argv: []string{"--secret-env", "token=TOKEN"},
			env: map[string]string{"TOKEN": "t"}, stdout: `{"text":"hello world"}` + "\n", stderr: "- Greeting world ... done\n2 operations, 1 done, 1 skipped in [0-9.]+[mµn]?s\n",
		},
		{
			name: "help", files: gdx.Files{"main.gdx": scenario}, argv: []string{"--help"},
			stdout: "Usage:\n  prog [options]\n\nOptions:\n  --name  (string, default \"world\")\n  --fail  (bool, default false)\n" +
				"  --args-file path\n      Read arguments from a YAML or JSON file.\n" +
				"  --secret-env name=VARIABLE\n      Take a secret from an environment variable.\n" +
				"  --secret-file name=path\n      Take a secret from a file.\n" +
				"  -h, --help\n      Print this text.\n\nSecrets:\n  token  (string)\n",
		},
		{
			name: "unknown option", files: gdx.Files{"main.gdx": scenario}, argv: []string{"--nme", "x"},
			env: map[string]string{"GDX_SECRET_token": "t"}, code: gdx.ExitArguments,
			stderr: "unknown option --nme; did you mean --name\\?\nRun 'prog --help' for the parameters.\n",
		},
		{
			name: "missing secret", files: gdx.Files{"main.gdx": scenario}, code: gdx.ExitArguments,
			stderr: "the secret token: no value; .*\nRun 'prog --help' for the parameters.\n",
		},
		{
			name: "failure", files: gdx.Files{"main.gdx": scenario}, argv: []string{"--fail"},
			env: map[string]string{"GDX_SECRET_token": "t"}, code: gdx.ExitFailed,
			stderr: `(?s)- Greeting world ... done\n- fail \(main.gdx:12:1\) ... failed \(GDX5001\)\n2 operations, 1 done, 1 failed in .*\nmain.gdx:12:1: error\[GDX5001\]: asked to fail.*`,
		},
		{
			name: "errors in the files", files: gdx.Files{"main.gdx": "mesage \"a\"\n"}, code: gdx.ExitFailed,
			stderr: `(?s)main.gdx:1:1: error\[GDX2004\].*`,
		},
		{name: "no output", files: gdx.Files{"main.gdx": "sleep 0s\n"}, stderr: "1 operation, 1 ok in .*\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			// t.Setenv restores the variable at the end of the test.
			t.Setenv("GDX_SECRET_token", "")
			c.Assert(os.Unsetenv("GDX_SECRET_token"), qt.IsNil)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			var stdout, stderr bytes.Buffer
			p := &gdx.Program{Files: tt.files, Entry: "main.gdx", Name: "prog", Stdout: &stdout, Stderr: &stderr}
			code := p.Run(context.Background(), tt.argv)
			c.Check(stdout.String(), qt.Equals, tt.stdout)
			c.Check(stderr.String(), qt.Matches, tt.stderr)
			c.Check(code, qt.Equals, tt.code)
		})
	}
}
