//go:build unix

package runcmd_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/history"
)

const gdxScenario = `## Who is greeted.
param name: string = "world"
param fail: bool = false

exec ["echo", "hello $name"] as hello:
    description: "Greeting $name"
    output: trim(result.stdout)

message "done: $(hello.output)"

exec ["sh", "-c", "echo broken >&2; exit 4"]:
    when: fail

outputs:
    text: hello.output
`

// shellScenario passes a value with a space and a ";" through a command
// line and through a script with a pipeline. Neither runs the "echo".
const shellScenario = `param note: string = "two words; echo injected"

exec "printf '<%s>' $note" as words:
    output: result.stdout

sh "printf '%s' $note | tr a-z A-Z" as shouted:
    output: result.stdout

sh as counted:
    script: f|
        printf '%s\n' "first" $note | wc -l | tr -d ' '
    output: trim(result.stdout)

outputs:
    words: words.output
    shouted: shouted.output
    lines: counted.output
`

func TestRunCmd_GDX(t *testing.T) {
	const failed = `- exec \(main.gdx:11:1\) \.\.\. failed \(GDX5101\)
  stderr of exec:
  \| broken
`
	tests := []struct {
		name     string
		scenario string
		flags    []string
		args     []string
		stdout   string
		stderr   string // a pattern
		code     int
		err      string // a pattern
	}{
		{
			name: "defaults", scenario: gdxScenario,
			stdout: `{"text":"hello world"}` + "\n", stderr: "- Greeting world ... done\n> done: hello world\n2 operations, 1 done, 1 skipped in [0-9.]+[mµn]?s\n",
		},
		{
			name: "option", scenario: gdxScenario, args: []string{"--name", "Ann"},
			stdout: `{"text":"hello Ann"}` + "\n", stderr: "- Greeting Ann ... done\n> done: hello Ann\n2 operations, 1 done, 1 skipped in [0-9.]+[mµn]?s\n",
		},
		{
			name: "quiet", scenario: gdxScenario, flags: []string{"--quiet"},
			stdout: `{"text":"hello world"}` + "\n",
		},
		{
			name: "verbose", scenario: gdxScenario, flags: []string{"-v"},
			stdout: `{"text":"hello world"}` + "\n",
			stderr: `- Greeting world \.\.\. done, [0-9.]+[mµn]?s\n  stdout of exec:\n  \| hello world\n> done: hello world\n` +
				`- exec \(main.gdx:11:1\) \.\.\. skipped\n2 operations, 1 done, 1 skipped in .*\n`,
		},
		{
			name: "failure", scenario: gdxScenario, flags: []string{"--quiet"}, args: []string{"--fail"},
			stderr: failed, code: 1,
			err: `main.gdx:11:1: error\[GDX5101\]: sh ended with the exit code 4
    exec \["sh", "-c", "echo broken >&2; exit 4"\]:
    \^`,
		},
		{
			name: "timeout", scenario: "exec [\"sleep\", \"30\"]\n", flags: []string{"--timeout", "100ms"}, code: 1,
			stderr: `- exec \(main.gdx:1:1\) \.\.\. failed \(GDX5004\)\n1 operation, 1 failed in .*\n`,
			err:    `(?s)main.gdx:1:1: error\[GDX5004\]: timed out after 100ms.*`,
		},
		{
			name: "no output", scenario: "sleep 0s\n", stderr: "1 operation, 1 ok in .*\n",
		},
		{
			name: "command line and script", scenario: shellScenario, flags: []string{"--quiet"},
			stdout: `{"words":"<two words; echo injected>","shouted":"TWO WORDS; ECHO INJECTED","lines":"2"}` + "\n",
		},
		{
			name: "invalid arguments", scenario: gdxScenario, args: []string{"--nme=x", "y"}, code: 2,
			err: `unknown option --nme; did you mean --name\?
unexpected argument "y"; this scenario takes only options
Run 'run main.gdx --help' for the parameters.`,
		},
		{
			name: "default that cannot be computed", scenario: "param a: int\nparam b: int = 1 / a\n",
			args: []string{"--a=0"}, code: 2,
			err: `(?s)main.gdx:2:18: error\[GDX4002\].*`,
		},
		{
			name: "flag of version 1", scenario: gdxScenario, flags: []string{"--var", "name=x"}, code: 2,
			err: `--var is for YAML and JSON scenarios; .*`,
		},
		{
			name: "errors in the scenario", scenario: "mesage \"a\"\n", code: 3,
			err: `main.gdx:1:1: error\[GDX2004\]: unknown operation "mesage"; did you mean "message"\?
    mesage "a"
    \^`,
		},
		{
			name: "help", scenario: gdxScenario, args: []string{"--help"},
			stdout: `Usage:
  run main.gdx [options]

Options:
  --name  (string, default "world")
      Who is greeted.
  --fail  (bool, default false)
  --args-file path
      Read arguments from a YAML or JSON file.
  -h, --help
      Print this text.
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.gdx", []byte(tt.scenario), 0o600), qt.IsNil)
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs(append(append(tt.flags, "main.gdx"), tt.args...))

			err := cmd.Execute()

			c.Check(stdout.String(), qt.Equals, tt.stdout)
			c.Check(stderr.String(), qt.Matches, tt.stderr)
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}

// A scenario can import files from the whole project. The root does not
// depend on the working directory.
func TestRunCmd_GDXProject(t *testing.T) {
	files := map[string]string{
		"godexer.yaml": "",
		"sites/blog/main.gdx": `## Prepares the blog.

import "../../lib/check.gdx" as check

params:
    embed check.Params

check:
    forward params
`,
		"lib/check.gdx": `import "./stop.gdx" as stop

## Where it looks.
param dir: string = "/srv"

stop dir
`,
		"lib/stop.gdx": "primary param what: string\n\nfail \"stop at $what\"\n",
	}
	tests := []struct {
		name   string
		from   string // the working directory
		args   []string
		remove string
		stdout string
		code   int
		err    string // a pattern
	}{
		{
			name: "from the root", from: ".", args: []string{"sites/blog/main.gdx"}, code: 1,
			err: `lib/stop.gdx:3:1: error\[GDX5001\]: stop at /srv
    fail "stop at \$what"
    \^
  lib/check.gdx:6:1: in this invocation
  sites/blog/main.gdx:8:1: in this invocation`,
		},
		{
			name: "from the directory of the scenario", from: "sites/blog", args: []string{"main.gdx", "--dir=/x"}, code: 1,
			err: `(?s)../../lib/stop.gdx:3:1: error\[GDX5001\]: stop at /x\n.*\n  ../../lib/check.gdx:6:1: in this invocation\n  main.gdx:8:1: in this invocation`,
		},
		{
			name: "root without a project file", from: ".", args: []string{"sites/blog/main.gdx"}, remove: "godexer.yaml", code: 3,
			err: `sites/blog/main.gdx:3:8: error\[GDX2106\]: the path leaves the root of the project
    import "../../lib/check.gdx" as check
           \^`,
		},
		{
			name: "root from the command line", from: "sites", args: []string{"--project-root=..", "blog/main.gdx"}, remove: "godexer.yaml", code: 1,
			err: `(?s)../lib/stop.gdx:3:1: .*`,
		},
		{
			name: "scenario outside the root", from: ".", args: []string{"--project-root=lib", "sites/blog/main.gdx"}, code: 2,
			err: `the scenario sites/blog/main.gdx is not in the project root .*lib`,
		},
		{
			name: "module that cannot be read", from: ".", args: []string{"sites/blog/main.gdx"}, remove: "lib/stop.gdx", code: 3,
			err: `(?s)lib/check.gdx:1:8: error\[GDX2101\]: the file lib/stop.gdx cannot be read: no such file or directory\n.*`,
		},
		{
			name: "help", from: ".", args: []string{"sites/blog/main.gdx", "--help"},
			stdout: `Prepares the blog.

Usage:
  run sites/blog/main.gdx [options]

Options:
  --dir  (string, default "/srv")
      Where it looks.
  --args-file path
      Read arguments from a YAML or JSON file.
  -h, --help
      Print this text.
`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			root := t.TempDir()
			for name, text := range files {
				if name == tt.remove {
					continue
				}
				path := filepath.Join(root, name)
				c.Assert(os.MkdirAll(filepath.Dir(path), 0o700), qt.IsNil)
				c.Assert(os.WriteFile(path, []byte(text), 0o600), qt.IsNil)
			}
			t.Chdir(filepath.Join(root, tt.from))
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs(tt.args)

			err := cmd.Execute()

			c.Check(stdout.String(), qt.Equals, tt.stdout)
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}

type closed struct{}

func (closed) Write([]byte) (int, error) { return 0, errors.New("closed pipe") }

func TestRunCmd_GDXOutputCannotBeWritten(t *testing.T) {
	c := qt.New(t)
	path := filepath.Join(t.TempDir(), "main.gdx")
	c.Assert(os.WriteFile(path, []byte("output: 1\n"), 0o600), qt.IsNil)
	cmd := newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetOut(closed{})
	cmd.SetArgs([]string{path})
	err := cmd.Execute()
	c.Assert(err, qt.ErrorMatches, `.*its output cannot be written: closed pipe`)
	exitErr, ok := errors.AsType[*shared.ExitError](err)
	c.Assert(ok, qt.IsTrue)
	c.Assert(exitErr.Code, qt.Equals, shared.ExitFailed)
}

// Flags of a YAML scenario can stand before and after its path.
func TestRunCmd_FlagsAfterThePath(t *testing.T) {
	c := qt.New(t)
	path := filepath.Join(t.TempDir(), "main.yaml")
	c.Assert(os.WriteFile(path, []byte("commands:\n- type: message\n  description: hello {{ index . \"name\" }}\n"), 0o600), qt.IsNil)
	cmd := newRunCmd().Cmd()
	var stderr bytes.Buffer
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--var=name=a", path, "--var", "name=b"})
	c.Assert(cmd.Execute(), qt.IsNil)
	c.Assert(stderr.String(), qt.Contains, "hello b")

	cmd = newRunCmd().Cmd()
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetArgs([]string{path, "--help"})
	c.Assert(cmd.Execute(), qt.IsNil)
	c.Assert(stdout.String(), qt.Contains, "--var-file")

	cmd = newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{path, "other"})
	c.Assert(cmd.Execute(), qt.ErrorMatches, `accepts 1 arg\(s\), received 2`)
}

func TestRunCmd_GDXSecrets(t *testing.T) {
	const scenario = `secret token: string

exec ["sh", "-c", 'test "$T" = abc']:
    env:
        T: token
`
	tests := []struct {
		name   string
		files  map[string]string
		env    map[string]string
		args   []string
		stdout string
		code   int
		err    string // a pattern
	}{
		{name: "variable of the tool", env: map[string]string{"GDX_SECRET_token": "abc"}},
		{name: "wrong value", env: map[string]string{"GDX_SECRET_token": "abd"}, code: 1, err: `(?s)main.gdx:3:1: error\[GDX5101\].*`},
		{name: "file", files: map[string]string{"token.txt": "abc\n"}, args: []string{"--secret-file", "token=token.txt"}},
		{name: "option before the variable", files: map[string]string{"token.txt": "abc\n"},
			env: map[string]string{"GDX_SECRET_token": "abd"}, args: []string{"--secret-file", "token=token.txt"}},
		{name: "manifest", files: map[string]string{"godexer.yaml": "secrets:\n  token: {env: MY_TOKEN}\n"},
			env: map[string]string{"MY_TOKEN": "abc"}},
		{name: "manifest that is not valid", files: map[string]string{"godexer.yaml": "secrets:\n  token: {}\n"},
			code: 2, err: `(?s).*godexer.yaml: secrets.token: an entry has exactly one of env, file and command.*`},
		{name: "missing", code: 2, err: `(?s)the secret token: no value; give it with --secret-env or --secret-file, in godexer.yaml, or in GDX_SECRET_token.*`},
		{name: "missing, and an argument that is not valid", args: []string{"--nope"}, code: 2,
			err: `(?s)unknown option --nope.*\nthe secret token: no value.*`},
		{name: "sensitive output", files: map[string]string{"main.gdx": "secret token: string\n\noutput: token\n"},
			env: map[string]string{"GDX_SECRET_token": "abc"}, code: 3, err: `(?s)main.gdx:3:9: error\[GDX2401\].*`},
		{name: "help", args: []string{"--help"}, stdout: `(?s).*\nSecrets:\n  token  \(string\)\n`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			t.Setenv("GDX_SECRET_token", "")
			os.Unsetenv("GDX_SECRET_token") //nolint:errcheck // Setenv restores it
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			files := map[string]string{"main.gdx": scenario}
			maps.Copy(files, tt.files)
			for name, text := range files {
				c.Assert(os.WriteFile(name, []byte(text), 0o600), qt.IsNil)
			}
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs(append([]string{"--quiet", "main.gdx"}, tt.args...))

			err := cmd.Execute()

			c.Check(stdout.String(), qt.Matches, tt.stdout)
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}

func TestRunCmd_GDXHistory(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	c.Assert(os.WriteFile("main.gdx", []byte(gdxScenario), 0o600), qt.IsNil)
	for _, args := range [][]string{{"--history", "runs", "main.gdx"}, {"--history", "runs", "main.gdx", "--fail"}} {
		cmd := newRunCmd().Cmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs(args)
		_ = cmd.Execute() // the second run fails
	}
	list, err := history.List("runs")
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	c.Check(list[0].Status, qt.Equals, "success")
	c.Check(list[0].Steps, qt.HasLen, 3)
	c.Check(list[1].Status, qt.Equals, "failed")
	c.Check(*list[1].Error, qt.DeepEquals, history.Failure{
		Code: "GDX5101", Message: "sh ended with the exit code 4", At: "main.gdx:11:1",
	})
}

func TestRunCmd_HistoryOfYAML(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	c.Assert(os.WriteFile("s.yaml", []byte("commands: []\n"), 0o600), qt.IsNil)
	cmd := newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"--history", "runs", "s.yaml"})
	exit, ok := errors.AsType[*shared.ExitError](cmd.Execute())
	c.Assert(ok, qt.IsTrue)
	c.Check(exit.Code, qt.Equals, shared.ExitArguments)
}

func TestRunCmd_GDXEvents(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		events []string // the field event of each line
		status string
		err    error
	}{
		{name: "success", events: []string{"started", "finished", "started", "finished", "finished", "end"}, status: "success"},
		{
			name: "failure", args: []string{"--fail"}, err: shared.NewExitError(shared.ExitFailed, nil),
			events: []string{"started", "finished", "started", "finished", "started", "finished", "end"}, status: "failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.gdx", []byte(gdxScenario), 0o600), qt.IsNil)
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs(append([]string{"--events", "json", "main.gdx"}, tt.args...))
			err := cmd.Execute()
			if tt.err == nil {
				c.Assert(err, qt.IsNil)
			} else {
				exit, ok := errors.AsType[*shared.ExitError](err)
				c.Assert(ok, qt.IsTrue)
				c.Check(exit.Code, qt.Equals, shared.ExitFailed)
				c.Check(exit.Error(), qt.Equals, "") // the stream has the error
			}
			var kinds []string
			var last map[string]any
			for line := range strings.SplitSeq(strings.TrimSpace(stderr.String()), "\n") {
				last = nil
				c.Assert(json.Unmarshal([]byte(line), &last), qt.IsNil, qt.Commentf("%s", line))
				kind, _ := last["event"].(string)
				kinds = append(kinds, kind)
			}
			c.Check(kinds, qt.DeepEquals, tt.events)
			c.Check(last["status"], qt.Equals, tt.status)
		})
	}
}

func TestRunCmd_GDXEventsInvalid(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	c.Assert(os.WriteFile("main.gdx", []byte(gdxScenario), 0o600), qt.IsNil)
	c.Assert(os.WriteFile("s.yaml", []byte("commands: []\n"), 0o600), qt.IsNil)
	for _, args := range [][]string{{"--events", "xml", "main.gdx"}, {"--events", "json", "s.yaml"}} {
		cmd := newRunCmd().Cmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(args)
		exit, ok := errors.AsType[*shared.ExitError](cmd.Execute())
		c.Assert(ok, qt.IsTrue)
		c.Check(exit.Code, qt.Equals, shared.ExitArguments)
	}
}

func TestRunCmd_GDXDryRun(t *testing.T) {
	const scenario = `param keep: bool = false

writefile "app.conf":
    description: "Writing the configuration"
    content: "port = 8080\nworkers = 2\n" if not keep else "port = 80\nworkers = 2\n"

writefile "new.conf":
    content: "a\n"
    when: not keep

directory "data":
    when: not keep

exec ["false"] as broken:
    when: not keep

exec ["true"]:
    when: (broken.stdout ?? "") != ""
`
	const report = `main.gdx:3:1: writefile: planned, changes something, app.conf: Writing the configuration
    -port = 80
    +port = 8080
     workers = 2
main.gdx:7:1: writefile: planned, changes something, new.conf
    new file
    +a
main.gdx:11:1: directory: planned, changes something, data
main.gdx:14:1: exec: planned, may change something, [false]
main.gdx:17:1: exec: unknown, depends on a value that only a run gives
4 operations planned, 1 step unknown.
`
	tests := []struct {
		name   string
		source string
		flags  []string
		args   []string
		stdout string
		code   int
		err    string
	}{
		{name: "work left", source: scenario, flags: []string{"--dry-run", "-q"}, stdout: report},
		{name: "exit code", source: scenario, flags: []string{"--dry-run", "--exit-code", "-q"}, stdout: report, code: 4},
		{
			name: "nothing to do", source: scenario, flags: []string{"--dry-run", "--exit-code", "-q"},
			args: []string{"--keep"}, stdout: "Nothing to do: a run would change nothing.\n",
		},
		{
			name: "read that fails", source: "readfile \"missing.conf\"\n", flags: []string{"--dry-run", "-q"},
			code: 1, err: `(?s)main.gdx:1:1: error\[GDX5201\].*`,
		},
		{
			name: "exit code without a dry run", source: scenario, flags: []string{"--exit-code"},
			code: 2, err: "--exit-code needs --dry-run",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.gdx", []byte(tt.source), 0o600), qt.IsNil)
			c.Assert(os.WriteFile("app.conf", []byte("port = 80\nworkers = 2\n"), 0o600), qt.IsNil)
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs(append(append(tt.flags, "main.gdx"), tt.args...))

			err := cmd.Execute()

			c.Check(stdout.String(), qt.Equals, tt.stdout)
			text, problem := os.ReadFile("app.conf")
			c.Assert(problem, qt.IsNil)
			c.Check(string(text), qt.Equals, "port = 80\nworkers = 2\n")
			for _, name := range []string{"new.conf", "data"} {
				_, problem := os.Stat(name)
				c.Check(errors.Is(problem, os.ErrNotExist), qt.IsTrue, qt.Commentf("%s exists", name))
			}
			if tt.code == 0 {
				c.Assert(err, qt.IsNil)
				return
			}
			exitErr, ok := errors.AsType[*shared.ExitError](err)
			c.Assert(ok, qt.IsTrue)
			c.Check(exitErr.Code, qt.Equals, tt.code)
			c.Check(exitErr.Error(), qt.Matches, tt.err)
		})
	}
}

func TestRunCmd_DryRunOfYAML(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	c.Assert(os.WriteFile("s.yaml", []byte("commands: []\n"), 0o600), qt.IsNil)
	cmd := newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetArgs([]string{"--dry-run", "s.yaml"})
	exit, ok := errors.AsType[*shared.ExitError](cmd.Execute())
	c.Assert(ok, qt.IsTrue)
	c.Check(exit.Code, qt.Equals, shared.ExitArguments)
}

func TestRunCmd_GDXBackup(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	const scenario = `writefile "app.conf" as conf:
    content: "new"
    backup: "app.conf.bak"

exec ["false"]:
    on failure:
        exec ["mv", "app.conf.bak", "app.conf"]:
            when: conf.changed == true
`
	c.Assert(os.WriteFile("main.gdx", []byte(scenario), 0o600), qt.IsNil)
	c.Assert(os.WriteFile("app.conf", []byte("old"), 0o600), qt.IsNil)
	cmd := newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"main.gdx"})
	c.Assert(cmd.Execute(), qt.ErrorMatches, `(?s).*GDX5101.*`)
	data, err := os.ReadFile("app.conf")
	c.Assert(err, qt.IsNil)
	c.Check(string(data), qt.Equals, "old") // put back from the backup
	info, err := os.Stat("app.conf")
	c.Assert(err, qt.IsNil)
	c.Check(info.Mode().Perm(), qt.Equals, os.FileMode(0o600))
	_, err = os.Stat("app.conf.bak")
	c.Check(err, qt.ErrorIs, fs.ErrNotExist)

	// Without a failure the backup stays.
	c.Assert(os.WriteFile("main.gdx", []byte("writefile \"app.conf\":\n    content: \"new\"\n    backup: \"app.conf.bak\"\n"), 0o600), qt.IsNil)
	cmd = newRunCmd().Cmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"main.gdx"})
	c.Assert(cmd.Execute(), qt.IsNil)
	data, err = os.ReadFile("app.conf.bak")
	c.Assert(err, qt.IsNil)
	c.Check(string(data), qt.Equals, "old")
	info, err = os.Stat("app.conf.bak")
	c.Assert(err, qt.IsNil)
	c.Check(info.Mode().Perm(), qt.Equals, os.FileMode(0o600))
}
