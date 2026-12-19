package contract_test

import (
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/rt"
)

func TestFunctionsAreImplemented(t *testing.T) {
	special := map[string]bool{"default": true, "render": true} // handled by the checker and the evaluator
	for name := range contract.Functions() {
		if !special[name] && !rt.Implemented(name) {
			t.Errorf("%s has a contract, but no implementation", name)
		}
	}
}

func TestCommands(t *testing.T) {
	exec := contract.Commands()["exec"]
	if exec == nil || exec.Primary != "cmd" || exec.Interface != "host" {
		t.Fatalf("got %+v", exec)
	}
	codes := exec.Arg("okCodes")
	if codes == nil || codes.Type.String() != "list[int]" || codes.Default == nil {
		t.Fatalf("got %+v", codes)
	}
	if got, ok := codes.Default.Value.([]any); !ok || len(got) != 1 || got[0] != int64(0) {
		t.Errorf("got the default %v", codes.Default.Value)
	}
	if stat := contract.Commands()["fs.stat"]; stat.Output == nil || stat.Output.String() != "FileInfo?" {
		t.Errorf("got %+v", stat.Output)
	}
}

func TestParse_Literal(t *testing.T) {
	tests := []struct {
		name, arg string
		want      string // the value of Literal
		err       string // a pattern
	}{
		{name: "command line", arg: "{type: \"list[string]\", literal: command}", want: contract.LiteralCommand},
		{name: "script", arg: "{type: string, literal: script}", want: contract.LiteralScript},
		{name: "none", arg: "{type: string}"},
		{name: "command line of a string", arg: "{type: string, literal: command}", err: `.*literal: command does not fit the type string`},
		{name: "script of a list", arg: "{type: \"list[string]\", literal: script}", err: `.*literal: script does not fit the type list\[string\]`},
		{name: "unknown", arg: "{type: string, literal: text}", err: `.*literal: unknown value "text"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			lib, err := contract.Parse([]byte("name: ext\nlanguage: 2\ncommands:\n  run:\n    arguments:\n      x: " + tt.arg + "\n"))
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Check(lib.Commands["run"].Arg("x").Literal, qt.Equals, tt.want)
		})
	}
}

func TestParse_ResultLevel(t *testing.T) {
	tests := []struct {
		name, field string
		always      []string          // Sensitive
		follows     map[string]string // SensitiveIf
		err         string            // a pattern
	}{
		{name: "public", field: "{type: bytes}"},
		{name: "always", field: "{type: bytes, sensitive: true}", always: []string{"output"}},
		{name: "of an argument", field: "{type: bytes, sensitive: x}", follows: map[string]string{"output": "x"}},
		{name: "of an unknown argument", field: "{type: bytes, sensitive: y}", err: `.*argument y that does not exist`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			lib, err := contract.Parse([]byte("name: ext\nlanguage: 2\ncommands:\n  run:\n    arguments:\n      x: {type: string}\n" +
				"    result:\n      output: " + tt.field + "\n"))
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Check(lib.Commands["run"].Sensitive, qt.DeepEquals, tt.always)
			c.Check(lib.Commands["run"].SensitiveIf, qt.DeepEquals, tt.follows)
		})
	}
}
