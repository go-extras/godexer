package cmdline_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/syntax"
)

const source = `type Server:
    host: string
    port: int = 22

type Style:
    sign: string = "a  b"
    ports: list[int] = [80,
        443]

## The directory to clean.
## It has to exist.
primary param dir: string
## How many releases stay.
param keep: int = len([
    2, 3])
param dryRun: bool = false
param timeout: duration? = null
param ratio: float = 0.5
param names: list[string] = []
param limits: map[int]? = null
param server: Server? = null

params:
    embed Style
`

func program(t *testing.T, source string) *ir.Program {
	t.Helper()
	f, diags := syntax.Parse("main.gdx", source)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	p, diags := check.Check(f)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	return p
}

var files = map[string]string{
	"args.yaml":  "dir: /file\nkeep: 7\nserver: {host: a}\nnames: [x, y]\n",
	"args.json":  `{"dir": "/json", "timeout": null}`,
	"empty.yaml": "",
	"empty.json": "\n",
	"null.json":  "null",
	"bad.yaml":   "dir: /file\nkeep: many\nkep: 1\n",
	"list.yaml":  "- 1\n",
}

func read(path string) ([]byte, error) {
	text, ok := files[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(text), nil
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want map[string]any
	}{
		{"positional", []string{"/opt"}, map[string]any{"dir": "/opt"}},
		{"primary as an option", []string{"--dir", "/opt"}, map[string]any{"dir": "/opt"}},
		{"value after a space", []string{"/opt", "--keep", "3"}, map[string]any{"dir": "/opt", "keep": int64(3)}},
		{"value after an equals sign", []string{"--keep=3", "/opt"}, map[string]any{"dir": "/opt", "keep": int64(3)}},
		{"a negative value", []string{"/opt", "--keep", "-3"}, map[string]any{"dir": "/opt", "keep": int64(-3)}},
		{"a flag takes no value", []string{"--dryRun", "/opt"}, map[string]any{"dir": "/opt", "dryRun": true}},
		{"a flag that is off", []string{"--dryRun=false", "/opt"}, map[string]any{"dir": "/opt", "dryRun": false}},
		{"a nullable type", []string{"/opt", "--timeout=1m30s"}, map[string]any{"dir": "/opt", "timeout": 90 * time.Second}},
		{"float", []string{"/opt", "--ratio=2"}, map[string]any{"dir": "/opt", "ratio": 2.0}},
		{"an empty string", []string{"--dir="}, map[string]any{"dir": ""}},
		{"list", []string{"/opt", "--names=a", "--names", "b=c"}, map[string]any{"dir": "/opt", "names": []any{"a", "b=c"}}},
		{"map", []string{"/opt", "--limits", "a=1", "--limits=b=2"}, map[string]any{
			"dir": "/opt", "limits": map[string]any{"a": int64(1), "b": int64(2)},
		}},
		{"end of the options", []string{"--keep=1", "--", "--dir"}, map[string]any{"dir": "--dir", "keep": int64(1)}},
		{"a single hyphen", []string{"-"}, map[string]any{"dir": "-"}},
		{"file", []string{"--args-file=args.yaml"}, map[string]any{
			"dir": "/file", "keep": int64(7), "names": []any{"x", "y"},
			"server": map[string]any{"host": "a", "port": int64(22)},
		}},
		{"options win over the file", []string{"--args-file", "args.yaml", "--names=z", "/opt", "--keep=1"}, map[string]any{
			"dir": "/opt", "keep": int64(1), "names": []any{"z"},
			"server": map[string]any{"host": "a", "port": int64(22)},
		}},
		{"json file", []string{"--args-file", "args.json"}, map[string]any{"dir": "/json", "timeout": nil}},
		{"empty file", []string{"--args-file", "empty.yaml", "/opt"}, map[string]any{"dir": "/opt"}},
		{"empty json file", []string{"--args-file", "empty.json", "/opt"}, map[string]any{"dir": "/opt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := cmdline.Parse(program(t, source), tt.argv, read)
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.DeepEquals, tt.want)
		})
	}
}

func TestParse_PrimaryList(t *testing.T) {
	c := qt.New(t)
	p := program(t, "primary param ports: list[int]\n")
	got, err := cmdline.Parse(p, []string{"1", "2"}, read)
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.DeepEquals, map[string]any{"ports": []any{int64(1), int64(2)}})
}

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want []string
	}{
		{"missing", nil, []string{`the argument "dir" is required`}},
		{"unknown option", []string{"/opt", "--kep=1"}, []string{`unknown option --kep; did you mean --keep\?`}},
		{"other case", []string{"/opt", "--dry-run"}, []string{`unknown option --dry-run.*`}},
		{"short option", []string{"/opt", "-k"}, []string{`unknown option -k; put -- before .*`}},
		{"no value", []string{"/opt", "--keep"}, []string{`the option --keep needs a value`}},
		{"twice", []string{"/opt", "--keep=1", "--keep=2"}, []string{`the option --keep is given twice`}},
		{"both ways", []string{"/opt", "--dir=/opt"}, []string{`"dir" is given as an argument and as the option --dir`}},
		{"both ways, option first", []string{"--dir=/opt", "/opt"}, []string{`"dir" is given as an argument and as the option --dir`}},
		{"two positional", []string{"/opt", "/srv"}, []string{`unexpected argument "/srv" after the value of "dir"`}},
		{"flag with a space", []string{"--dryRun", "false", "/opt"}, []string{`unexpected argument "/opt" .*`}},
		{"other text for a flag", []string{"/opt", "--dryRun=yes"}, []string{`--dryRun: expected true or false, found "yes"`}},
		{"a type that needs the file", []string{"/opt", "--server=a"}, []string{`--server: a value of the type Server\? can only be given with --args-file`}},
		{"an entry without a key", []string{"/opt", "--limits=1"}, []string{`--limits: expected key=value, found "1"`}},
		{"the same key twice", []string{"/opt", "--limits=a=1", "--limits=a=2"}, []string{`--limits: the key "a" is given twice`}},
		{"no such file", []string{"--args-file=none", "/opt"}, []string{`--args-file: file does not exist`}},
		{"a file without a name", []string{"--args-file=", "/opt"}, []string{`--args-file: file does not exist`}},
		{"two files, the first without a name", []string{"--args-file=", "--args-file=args.json"}, []string{`the option --args-file is given twice`}},
		{"json null", []string{"--args-file=null.json", "/opt"}, []string{`null.json: expected a mapping, found null`}},
		{"two files", []string{"--args-file=args.yaml", "--args-file=args.json"}, []string{`the option --args-file is given twice`}},
		{"a file without a mapping", []string{"--args-file=list.yaml", "/opt"}, []string{`list.yaml: expected a mapping, found a list`}},
		{"all errors", []string{"--args-file=bad.yaml", "--ratio=x", "--foo"}, []string{
			`--ratio: expected float, found "x"`,
			`unknown option --foo`,
			`bad.yaml: /keep: expected int, found "many"`,
			`bad.yaml: /kep: the scenario has no such parameter; did you mean "keep"\?`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			_, err := cmdline.Parse(program(t, source), tt.argv, read)
			c.Assert(err, qt.ErrorMatches, strings.Join(tt.want, "\n"))
		})
	}
}

// The option --help belongs to the tool.
func TestParse_ParameterHelp(t *testing.T) {
	c := qt.New(t)
	p := program(t, "primary param help: string\n")
	for _, arg := range []string{"--help=x", "x"} {
		_, err := cmdline.Parse(p, []string{arg}, read)
		c.Check(err, qt.ErrorMatches, `.*: this parameter can only be given with --args-file`)
	}
	got, err := cmdline.Parse(p, []string{"--args-file=x.yaml"}, func(string) ([]byte, error) { return []byte("help: a"), nil })
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.DeepEquals, map[string]any{"help": "a"})
	var out strings.Builder
	cmdline.Help(&out, p, "run", "")
	c.Assert(out.String(), qt.Contains, "help  (string, required, only with --args-file)")
}

func TestParse_Help(t *testing.T) {
	for _, arg := range []string{"-h", "--help"} {
		_, err := cmdline.Parse(program(t, source), []string{"--foo", arg}, read)
		if !errors.Is(err, cmdline.ErrHelp) {
			t.Errorf("%s: got %v", arg, err)
		}
	}
}

func TestHelp(t *testing.T) {
	c := qt.New(t)
	var out strings.Builder
	cmdline.Help(&out, program(t, source), "godexer run main.gdx", source)
	c.Assert(out.String(), qt.Equals, `Usage:
  godexer run main.gdx [options] dir

Argument:
  dir  (string, required)
      The directory to clean.
      It has to exist.

Options:
  --keep  (int, default len([ 2, 3]))
      How many releases stay.
  --dryRun  (bool, default false)
  --timeout  (duration?, default null)
  --ratio  (float, default 0.5)
  --names  (list[string], default [])
  --limits key=value  (map[int]?, default null)
  --server  (Server?, default null, only with --args-file)
  --sign  (string, default "a  b")
  --ports  (list[int], default [80, 443])
  --args-file path
      Read arguments from a YAML or JSON file.
  -h, --help
      Print this text.
`)
}
