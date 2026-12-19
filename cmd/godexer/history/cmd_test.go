package historycmd_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	historycmd "github.com/go-extras/godexer/cmd/godexer/history"
	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/history"
)

// records writes two runs into a new directory: a success and a failure.
func records(t *testing.T) (dir string, ids []string) {
	t.Helper()
	dir = t.TempDir()
	at := diag.Span{File: "main.gdx", Start: diag.Pos{Line: 2, Col: 1}}
	ok := history.Start("main.gdx", "ann", "box", nil)
	ok.Report(engine.Event{
		Kind: engine.Finished, Operation: "writefile", Span: at, Index: -1, Machine: "local", Attempt: 1,
		Result: map[string]any{"status": "success", "changed": true, "duration": time.Millisecond},
	})
	time.Sleep(5 * time.Millisecond)
	failed := history.Start("main.gdx", "ann", "box", nil)
	failed.Report(engine.Event{
		Kind: engine.Finished, Operation: "exec", Span: at, Index: 1, Machine: "web", Attempt: 2,
		Result: map[string]any{
			"status": "failed", "changed": nil, "duration": time.Millisecond,
			"error": map[string]any{"code": "GDX5101", "message": "false ended with the exit code 1"},
		},
	})
	err := &eval.Error{Diagnostic: diag.Diagnostic{Span: at, Code: "GDX5101", Message: "false ended with the exit code 1"}}
	for _, rec := range []history.Record{ok.Finish(nil), failed.Finish(err)} {
		if _, err := history.Write(dir, rec); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rec.ID)
	}
	return dir, ids
}

func TestHistoryCmd(t *testing.T) {
	dir, ids := records(t)
	tests := []struct {
		name string
		args []string
		out  string // a pattern
		code int
	}{
		{
			name: "list", args: []string{dir},
			out: ids[0] + `  \S+ \S+  ann      success   1 changed  main.gdx\n` +
				ids[1] + `  \S+ \S+  ann      failed    0 changed  main.gdx\n`,
		},
		{
			name: "last", args: []string{"--last", dir},
			out: `run ` + ids[1] + ` of main.gdx
by ann on box, \S+ \S+, took \S+
failed, 0 changed
error: GDX5101: false ended with the exit code 1 at main.gdx:2:1
  main.gdx:2:1  exec: failed, maybe changed \(on web, item 1, GDX5101: false ended with the exit code 1\)
`,
		},
		{
			name: "by id", args: []string{dir, ids[0]},
			out: `(?s)run ` + ids[0] + ` of main.gdx\n.*success, 1 changed\n  main.gdx:2:1  writefile: success, changed \(on local\)\n`,
		},
		{name: "unknown id", args: []string{dir, "nope"}, code: shared.ExitArguments},
		{name: "no directory", code: shared.ExitArguments},
		{name: "empty directory", args: []string{t.TempDir()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			cmd := historycmd.New(&shared.Context{}).Cmd()
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs(tt.args)
			err := cmd.Execute()
			if tt.code != 0 {
				exit, ok := errors.AsType[*shared.ExitError](err)
				c.Assert(ok, qt.IsTrue)
				c.Check(exit.Code, qt.Equals, tt.code)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Check(out.String(), qt.Matches, tt.out)
		})
	}
}

func TestHistoryCmd_JSON(t *testing.T) {
	c := qt.New(t)
	dir, ids := records(t)
	cmd := historycmd.New(&shared.Context{}).Cmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--json", dir})
	c.Assert(cmd.Execute(), qt.IsNil)
	var list []history.Record
	c.Assert(json.Unmarshal(out.Bytes(), &list), qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	c.Check(list[1].ID, qt.Equals, ids[1])
	c.Check(list[1].Error.Code, qt.Equals, "GDX5101")
}
