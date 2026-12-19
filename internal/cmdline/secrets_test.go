package cmdline_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/ir"
)

const withSecrets = `## The token of the registry.
secret token: string
secret key: bytes

session target: host

message "x"
`

func TestParse_Secrets(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want map[string]cmdline.Source
		err  string
	}{
		{"none", nil, make(map[string]cmdline.Source), ""},
		{"both", []string{"--secret-env", "token=TOKEN", "--secret-file=key=/k"}, map[string]cmdline.Source{
			"token": {Env: "TOKEN"}, "key": {File: "/k"},
		}, ""},
		{"unknown", []string{"--secret-env", "tokn=T"}, nil, `the scenario has no secret "tokn"; did you mean token\?`},
		{"twice", []string{"--secret-env", "token=A", "--secret-file", "token=b"}, nil, "the secret token has two sources on the command line"},
		{"no name", []string{"--secret-env", "TOKEN"}, nil, "the option --secret-env needs the form name=VARIABLE"},
		{"no value", []string{"--secret-file"}, nil, "the option --secret-file needs a value"},
		{"misspelled", []string{"--secret-envv", "token=A"}, nil, `unknown option --secret-envv; did you mean --secret-env\?`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := cmdline.Parse(program(t, withSecrets), tt.argv, nil)
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(got.Secrets, qt.DeepEquals, tt.want)
		})
	}
}

func TestHelp_Secrets(t *testing.T) {
	c := qt.New(t)
	var out strings.Builder
	cmdline.Help(&out, program(t, withSecrets), "run main.gdx", nil)
	c.Assert(out.String(), qt.Equals, `Usage:
  run main.gdx [options]

Options:
  --args-file path
      Read arguments from a YAML or JSON file.
  --secret-env name=VARIABLE
      Take a secret from an environment variable.
  --secret-file name=path
      Take a secret from a file.
  -h, --help
      Print this text.

Secrets:
  token  (string)
      The token of the registry.
  key  (bytes)

Sessions:
  target  (host)
`)
}

func TestSecrets_Values(t *testing.T) {
	env := map[string]string{"TOKEN": "from env\n", "GDX_SECRET_token": "fallback", "GDX_SECRET_key": "k"}
	files := map[string]string{"/r": "a\r", "/t": "from file\r\n", "/root/t": "manifest\n\n", "/k": "\xff\n", "/bad": "\xff"}
	tests := []struct {
		name     string
		options  map[string]cmdline.Source
		manifest map[string]cmdline.Source
		prompt   bool
		unset    bool // no variables GDX_SECRET_
		want     map[string]any
		err      string
	}{
		{name: "variables of the tool", want: map[string]any{"token": "fallback", "key": []byte("k")}},
		{name: "option first", options: map[string]cmdline.Source{"token": {Env: "TOKEN"}}, manifest: map[string]cmdline.Source{"token": {File: "t"}},
			want: map[string]any{"token": "from env\n", "key": []byte("k")}},
		{name: "file without its line end", options: map[string]cmdline.Source{"token": {File: "/t"}, "key": {File: "/k"}},
			want: map[string]any{"token": "from file", "key": []byte("\xff\n")}},
		{name: "carriage return without a line end", options: map[string]cmdline.Source{"token": {File: "/r"}},
			want: map[string]any{"token": "a\r", "key": []byte("k")}},
		{name: "manifest relative to the root", manifest: map[string]cmdline.Source{"token": {File: "t"}},
			want: map[string]any{"token": "manifest\n", "key": []byte("k")}},
		{name: "command", manifest: map[string]cmdline.Source{"token": {Command: []string{"pass", "show"}}},
			want: map[string]any{"token": "pass show", "key": []byte("k")}},
		{name: "prompt", unset: true, prompt: true, want: map[string]any{"token": "typed token", "key": []byte("typed key")}},
		{name: "missing", unset: true, err: "the secret token: no value; .*\nthe secret key: no value; .*"},
		{name: "variable not set", options: map[string]cmdline.Source{"token": {Env: "NOPE"}},
			err: "the secret token: the environment variable NOPE is not set"},
		{name: "not text", options: map[string]cmdline.Source{"token": {File: "/bad"}},
			err: "the secret token: the value is not valid UTF-8"},
		{name: "no file", options: map[string]cmdline.Source{"token": {File: "/none"}}, err: "the secret token: .*file does not exist"},
		{name: "command that fails", options: map[string]cmdline.Source{"token": {Command: []string{"false"}}},
			err: "the secret token: false failed: exit status 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			s := &cmdline.Secrets{
				Options: tt.options, Manifest: tt.manifest, Root: "/root",
				Getenv: func(name string) (string, bool) {
					if tt.unset && strings.HasPrefix(name, "GDX_SECRET_") {
						return "", false
					}
					v, ok := env[name]
					return v, ok
				},
				ReadFile: func(path string) ([]byte, error) {
					if text, ok := files[path]; ok {
						return []byte(text), nil
					}
					return nil, fs.ErrNotExist
				},
				Run: func(args []string) ([]byte, error) {
					if args[0] == "false" {
						return nil, errors.New("exit status 1")
					}
					return []byte(strings.Join(args, " ") + "\n"), nil
				},
			}
			if tt.prompt {
				s.Prompt = func(n *ir.Need) (string, error) { return "typed " + n.Var.Name, nil }
			}
			got, err := s.Values(program(t, withSecrets))
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.DeepEquals, tt.want)
		})
	}
}

func TestReadManifest(t *testing.T) {
	tests := []struct {
		name, text string
		want       map[string]cmdline.Source
		err        string
	}{
		{"sources", "extensions: {}\nsecrets:\n  a: {env: A}\n  b: {file: keys/b}\n  c:\n    command: [pass, show, c]\n",
			map[string]cmdline.Source{"a": {Env: "A"}, "b": {File: "keys/b"}, "c": {Command: []string{"pass", "show", "c"}}}, ""},
		{"no secrets", "name: x\n", make(map[string]cmdline.Source), ""},
		{"two sources", "secrets:\n  a: {env: A, file: a}\n", nil, "secrets.a: an entry has exactly one of env, file and command"},
		{"unknown source", "secrets:\n  a: {vault: x}\n", nil, `secrets.a: unknown source "vault"; use env, file or command`},
		{"empty command", "secrets:\n  a: {command: []}\n", nil, "secrets.a: command is a list of strings, the program first"},
		{"variable that is no text", "secrets:\n  a: {env: 1}\n", nil, "secrets.a: env is a string that is not empty"},
		{"not YAML", "secrets: [", nil, "yaml: .*"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := cmdline.ReadManifest([]byte(tt.text))
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.DeepEquals, tt.want)
		})
	}
}
