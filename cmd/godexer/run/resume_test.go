//go:build unix

package runcmd_test

import (
	"bytes"
	"errors"
	"os"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/history"
)

// resumable fails at its second step until the file "ok" exists. Each step
// that runs leaves a line in the file "log".
const resumable = `exec ["sh", "-c", "echo first >> log"]

exec ["test", "-e", "ok"]

exec ["sh", "-c", "echo third >> log"]
`

// execute runs the command and returns its exit status and standard error.
func execute(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := newRunCmd().Cmd()
	cmd.SilenceErrors, cmd.SilenceUsage = true, true
	var stderr bytes.Buffer
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	if err == nil {
		return 0, stderr.String()
	}
	exit, ok := errors.AsType[*shared.ExitError](err)
	if !ok {
		t.Fatalf("got the error %v, want an exit status", err)
	}
	return exit.Code, stderr.String() + err.Error()
}

func TestRunCmd_Resume(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	c.Assert(os.WriteFile("main.gdx", []byte(resumable), 0o600), qt.IsNil)

	code, _ := execute(t, "--quiet", "--history", "runs", "main.gdx")
	c.Assert(code, qt.Equals, shared.ExitFailed)
	c.Assert(os.WriteFile("ok", nil, 0o600), qt.IsNil) // the person repairs the machine

	code, stderr := execute(t, "--quiet", "--history", "runs", "--resume", "last", "main.gdx")
	c.Assert(code, qt.Equals, 0, qt.Commentf("%s", stderr))
	log, err := os.ReadFile("log")
	c.Assert(err, qt.IsNil)
	c.Check(string(log), qt.Equals, "first\nthird\n") // the first step ran once

	list, err := history.List("runs")
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	first, second := list[0], list[1]
	c.Check(first.Status, qt.Equals, history.Failed)
	c.Check(second.Status, qt.Equals, history.Success)
	c.Check(second.Resumes, qt.Equals, first.ID)
	c.Assert(second.Steps, qt.HasLen, 3)
	c.Check(second.Steps[0].Taken, qt.IsTrue)
	c.Check(second.Steps[0].At, qt.Equals, "main.gdx:1:1")
	c.Check(second.Steps[1].Taken, qt.IsFalse)
	c.Check(second.Steps[0].Result["stdout"], qt.Equals, "")
	c.Check(second.Program.Files, qt.HasLen, 1)

	// A record that was continued, and one that succeeded, cannot be used.
	code, _ = execute(t, "--quiet", "--history", "runs", "--resume", first.ID, "main.gdx")
	c.Check(code, qt.Equals, shared.ExitArguments)
	code, _ = execute(t, "--quiet", "--history", "runs", "--resume", "last", "main.gdx")
	c.Check(code, qt.Equals, shared.ExitArguments)
	log, err = os.ReadFile("log")
	c.Assert(err, qt.IsNil)
	c.Check(string(log), qt.Equals, "first\nthird\n")
}

func TestRunCmd_ResumeProgress(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	scenario := `exec ["sh", "-c", "echo first >> log"]:
    description: "First " + "step"

exec ["test", "-e", "ok"]:
    description: "Needs ok"
`
	c.Assert(os.WriteFile("main.gdx", []byte(scenario), 0o600), qt.IsNil)
	code, _ := execute(t, "--history", "runs", "main.gdx")
	c.Assert(code, qt.Equals, shared.ExitFailed)
	c.Assert(os.WriteFile("ok", nil, 0o600), qt.IsNil)

	code, stderr := execute(t, "--history", "runs", "--resume", "last", "main.gdx")
	c.Assert(code, qt.Equals, 0, qt.Commentf("%s", stderr))
	// A taken step shows the description of the earlier run.
	c.Check(stderr, qt.Matches, `- First step \.\.\. taken\n- Needs ok \.\.\. done\n2 operations, 1 done, 1 taken in [0-9.]+[µm]?s\n`)
	list, err := history.List("runs")
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	c.Check(list[1].Steps[0].Description, qt.Equals, "First step")
}

func TestRunCmd_ResumeRefused(t *testing.T) {
	tests := []struct {
		name string
		// change is done between the two runs.
		change func(c *qt.C)
		args   []string
		code   int
		stderr string
	}{
		{
			name: "no history", args: []string{"--resume", "last", "main.gdx"},
			code: shared.ExitArguments, stderr: "(?s).*--resume needs --history.*",
		},
		{
			name: "dry run", args: []string{"--history", "runs", "--dry-run", "--resume", "last", "main.gdx"},
			code: shared.ExitArguments, stderr: "(?s).*--resume cannot be given together with --dry-run.*",
		},
		{
			name: "decision without resume", args: []string{"--history", "runs", "--resume-unknown=done", "main.gdx"},
			code: shared.ExitArguments, stderr: "(?s).*--resume-unknown needs --resume.*",
		},
		{
			name: "invalid decision", args: []string{"--history", "runs", "--resume", "last", "--resume-unknown=maybe", "main.gdx"},
			code: shared.ExitArguments, stderr: `(?s).*--resume-unknown is repeat or done.*`,
		},
		{
			name: "no such run", args: []string{"--history", "runs", "--resume", "20990101T000000Z-000000", "main.gdx"},
			code: shared.ExitArguments, stderr: "(?s).*there is no run.*",
		},
		{
			name: "changed scenario",
			change: func(c *qt.C) {
				c.Assert(os.WriteFile("main.gdx", []byte(resumable+"\nmessage \"more\"\n"), 0o600), qt.IsNil)
			},
			args: []string{"--history", "runs", "--resume", "last", "main.gdx"},
			code: shared.ExitArguments, stderr: "(?s).*the file main.gdx is not the one of the run.*",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.gdx", []byte(resumable), 0o600), qt.IsNil)
			code, _ := execute(t, "--quiet", "--history", "runs", "main.gdx")
			c.Assert(code, qt.Equals, shared.ExitFailed)
			if tt.change != nil {
				tt.change(c)
			}
			code, stderr := execute(t, append([]string{"--quiet"}, tt.args...)...)
			c.Check(code, qt.Equals, tt.code)
			c.Check(stderr, qt.Matches, tt.stderr)
			list, err := history.List("runs")
			c.Assert(err, qt.IsNil)
			c.Check(list, qt.HasLen, 1) // nothing ran
		})
	}
}

func TestRunCmd_ResumeUnknown(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	scenario := "exec [\"sh\", \"-c\", \"echo once >> log; exec sleep 5\"]\n\nexec [\"sh\", \"-c\", \"echo after >> log\"]\n"
	c.Assert(os.WriteFile("main.gdx", []byte(scenario), 0o600), qt.IsNil)

	code, _ := execute(t, "--quiet", "--history", "runs", "--timeout", "300ms", "main.gdx")
	c.Assert(code, qt.Equals, shared.ExitFailed)

	// Without a decision the step is not performed again.
	code, stderr := execute(t, "--quiet", "--history", "runs", "--resume", "last", "main.gdx")
	c.Check(code, qt.Equals, shared.ExitFailed)
	c.Check(stderr, qt.Matches, `(?s).*main.gdx:1:1\n.*--resume-unknown=repeat.*--resume-unknown=done.*GDX5401.*`)
	list, err := history.List("runs")
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	c.Assert(list[1].Steps, qt.HasLen, 1) // the entry of the earlier run is kept
	c.Check(list[1].Steps[0].Outcome, qt.Equals, "unknown")
	c.Check(list[1].Steps[0].Taken, qt.IsTrue)

	// The person says that it did its work.
	code, stderr = execute(t, "--quiet", "--history", "runs", "--resume", "last", "--resume-unknown=done", "main.gdx")
	c.Check(code, qt.Equals, 0, qt.Commentf("%s", stderr))
	log, err := os.ReadFile("log")
	c.Assert(err, qt.IsNil)
	c.Check(string(log), qt.Equals, "once\nafter\n")
	list, err = history.List("runs")
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 3)
	c.Check(list[2].Steps[0].Done, qt.IsTrue)
	c.Check(list[2].Steps[0].Status, qt.Equals, history.Success)
	c.Check(list[2].Steps[0].Result["stdout"], qt.DeepEquals, map[string]any{"$redacted": true})
}
