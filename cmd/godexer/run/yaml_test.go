//go:build unix

package runcmd_test

import (
	"bytes"
	"errors"
	"os"
	"regexp"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
)

// yamlScenario is gdxScenario in the YAML form (spec/yaml.md).
const yamlScenario = `version: 2
params:
  name:
    description: Who is greeted.
    type: string
    default: world
  fail:
    type: bool
    default: false
steps:
  - exec: [echo, "hello ${{ name }}"]
    as: hello
    description: Greeting ${{ name }}
    output: ${{ trim(result.stdout) }}
  - message: "done: ${{ hello.output }}"
  - exec: [sh, -c, "echo broken >&2; exit 4"]
    when: fail
outputs:
  text: ${{ hello.output }}
`

// position is the place of a step in an event, or the duration of a run
// in the summary of the progress.
var position = regexp.MustCompile(`main\.(gdx|yaml):\d+:\d+| in [0-9.]+[µm]?s\n`)

// TestRunCmd_YAMLForm runs a scenario in both forms. They give the same
// output; positions point into the file that was run.
func TestRunCmd_YAMLForm(t *testing.T) {
	tests := []struct {
		name  string
		flags []string
		args  []string
		code  int
		gdx   string // the pattern of the error of the GDX form
		yaml  string // the pattern of the error of the YAML form
	}{
		{name: "defaults"},
		{name: "option", args: []string{"--name", "Ann"}},
		{name: "dry run", flags: []string{"--dry-run"}},
		{name: "help", args: []string{"--help"}},
		{
			name: "failure", flags: []string{"--quiet"}, args: []string{"--fail"}, code: 1,
			gdx:  `main.gdx:11:1: error\[GDX5101\]: sh ended with the exit code 4(?s).*`,
			yaml: `main.yaml:16:5: error\[GDX5101\]: sh ended with the exit code 4(?s).*`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.gdx", []byte(gdxScenario), 0o600), qt.IsNil)
			c.Assert(os.WriteFile("main.yaml", []byte(yamlScenario), 0o600), qt.IsNil)
			run := func(path string) (string, string, error) {
				cmd := newRunCmd().Cmd()
				cmd.SilenceErrors, cmd.SilenceUsage = true, true
				var stdout, stderr bytes.Buffer
				cmd.SetOut(&stdout)
				cmd.SetErr(&stderr)
				cmd.SetArgs(append(append(append([]string(nil), tt.flags...), path), tt.args...))
				err := cmd.Execute()
				return stdout.String(), stderr.String(), err
			}
			gdxOut, gdxErr, gdxFailure := run("main.gdx")
			yamlOut, yamlErr, yamlFailure := run("main.yaml")

			if tt.name == "help" {
				c.Check(yamlOut, qt.Contains, "run main.yaml [options]")
				c.Check(yamlOut, qt.Contains, "--name  (string, default world)\n      Who is greeted.") // the text of the file
				return
			}
			c.Check(position.ReplaceAllString(yamlOut, "P"), qt.Equals, position.ReplaceAllString(gdxOut, "P"))
			c.Check(position.ReplaceAllString(yamlErr, "P"), qt.Equals, position.ReplaceAllString(gdxErr, "P"))
			if tt.code == 0 {
				c.Assert(gdxFailure, qt.IsNil)
				c.Assert(yamlFailure, qt.IsNil)
				return
			}
			c.Assert(gdxFailure, qt.ErrorMatches, tt.gdx)
			c.Assert(yamlFailure, qt.ErrorMatches, tt.yaml)
			exitErr, ok := errors.AsType[*shared.ExitError](yamlFailure)
			c.Assert(ok, qt.IsTrue)
			c.Assert(exitErr.Code, qt.Equals, tt.code)
		})
	}
}

// A YAML file without the key "version" is a scenario of version 1.
func TestRunCmd_YAMLVersions(t *testing.T) {
	tests := []struct {
		name     string
		scenario string
		code     int
		err      string
	}{
		{name: "version 1", scenario: "commands:\n  - type: message\n    stepName: s\n    message: hi\n"},
		{
			name: "version 2 with an error", scenario: "version: 2\nsteps:\n  - mesage: a\n", code: shared.ExitScenario,
			err: `(?s)main.yaml:3:5: error\[GDX2004\]: unknown operation "mesage".*`,
		},
		{
			name: "strict YAML", scenario: "version: 2\nsteps:\n  - values:\n      a: yes\n", code: shared.ExitScenario,
			err: `(?s)main.yaml:4:10: error\[GDX1306\].*`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			t.Chdir(t.TempDir())
			c.Assert(os.WriteFile("main.yaml", []byte(tt.scenario), 0o600), qt.IsNil)
			cmd := newRunCmd().Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			cmd.SetOut(&bytes.Buffer{})
			cmd.SetErr(&bytes.Buffer{})
			cmd.SetArgs([]string{"main.yaml"})
			err := cmd.Execute()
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
