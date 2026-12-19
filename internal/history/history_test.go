package history_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/history"
	"github.com/go-extras/godexer/internal/rt"
)

func at(line int) diag.Span {
	return diag.Span{File: "main.gdx", Start: diag.Pos{Line: line, Col: 1}}
}

func TestRecorder(t *testing.T) {
	failure := &eval.Error{Diagnostic: diag.Diagnostic{Span: at(3), Code: "GDX5101", Message: "false ended with the exit code 1"}}
	tests := []struct {
		name    string
		events  []engine.Event
		err     error
		status  string
		error   *history.Failure
		steps   []history.Step
		changes int
	}{
		{
			name: "success",
			events: []engine.Event{
				{
					Kind: engine.Started, Operation: "exec", Span: at(1), Index: -1, Attempt: 1, Machine: "local",
					Args: map[string]any{"cmd": []any{"a"}, "env": map[string]any{"TOKEN": rt.Redacted}},
				},
				{
					Kind: engine.Finished, Operation: "exec", Span: at(1), Index: -1, Attempt: 1, Machine: "local",
					Result: map[string]any{"status": "success", "changed": true, "duration": 2 * time.Second},
				},
				{
					Kind: engine.Finished, Operation: "message", Span: at(2), Index: 0,
					Result: map[string]any{"status": "skipped", "changed": false, "duration": time.Duration(0)},
				},
				{Kind: engine.Finished, Operation: "group", Group: true, Span: at(4), Index: -1, Result: map[string]any{"status": "success", "changed": true}},
			},
			status: "success", changes: 1,
			steps: []history.Step{
				{
					Operation: "exec", At: "main.gdx:1:1", Machine: "local", Status: "success", Changed: new(true), Attempts: 1, Duration: "2s",
					Args: map[string]any{
						"cmd": []any{"a"}, "env": map[string]any{"$map": map[string]any{"TOKEN": map[string]any{"$redacted": true}}},
					},
				},
				{Operation: "message", At: "main.gdx:2:1", Index: new(0), Status: "skipped", Changed: new(false), Duration: "0s"},
				{Operation: "group", Group: true, At: "main.gdx:4:1", Status: "success", Changed: new(true), Duration: "0s"},
			},
		},
		{
			name: "failure",
			events: []engine.Event{{
				Kind: engine.Finished, Operation: "exec", Span: at(3), Index: -1, Attempt: 1,
				Result: map[string]any{
					"status": "failed", "changed": nil, "duration": time.Millisecond,
					"error": map[string]any{"code": "GDX5101", "message": "false ended with the exit code 1"},
				},
			}},
			err: failure, status: "failed",
			error: &history.Failure{Code: "GDX5101", Message: "false ended with the exit code 1", At: "main.gdx:3:1"},
			steps: []history.Step{{
				Operation: "exec", At: "main.gdx:3:1", Status: "failed", Attempts: 1, Duration: "1ms",
				Error: &history.Failure{Code: "GDX5101", Message: "false ended with the exit code 1"},
			}},
		},
		{name: "nothing ran", status: "success", steps: make([]history.Step, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			r := history.Start("main.gdx", "ann", "box", nil)
			for _, ev := range tt.events {
				r.Report(ev)
			}
			rec := r.Finish(tt.err)
			c.Check(rec.Version, qt.Equals, history.Version)
			c.Check(rec.Scenario, qt.Equals, "main.gdx")
			c.Check(rec.Status, qt.Equals, tt.status)
			c.Check(rec.Error, qt.DeepEquals, tt.error)
			c.Check(rec.Steps, qt.DeepEquals, tt.steps)
			c.Check(rec.Changes(), qt.Equals, tt.changes)

			dir := filepath.Join(t.TempDir(), "runs")
			path, err := history.Write(dir, rec)
			c.Assert(err, qt.IsNil)
			info, err := os.Stat(path)
			c.Assert(err, qt.IsNil)
			c.Check(info.Mode().Perm(), qt.Equals, os.FileMode(0o600))
			list, err := history.List(dir)
			c.Assert(err, qt.IsNil)
			c.Assert(list, qt.HasLen, 1)
			c.Check(list[0].ID, qt.Equals, rec.ID)
			c.Check(list[0].Steps, qt.DeepEquals, tt.steps)
		})
	}
}

func TestList(t *testing.T) {
	c := qt.New(t)
	dir := t.TempDir()
	list, err := history.List(filepath.Join(dir, "none"))
	c.Assert(err, qt.IsNil)
	c.Check(list, qt.HasLen, 0)

	first := history.Start("a.gdx", "ann", "box", nil).Finish(nil)
	time.Sleep(10 * time.Millisecond)
	second := history.Start("b.gdx", "ann", "box", nil).Finish(nil)
	for _, rec := range []history.Record{second, first} {
		_, err := history.Write(dir, rec)
		c.Assert(err, qt.IsNil)
	}
	c.Assert(os.WriteFile(filepath.Join(dir, "other.json"), []byte(`{"name": "x"}`), 0o600), qt.IsNil)
	c.Assert(os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o600), qt.IsNil)
	list, err = history.List(dir)
	c.Assert(err, qt.IsNil)
	c.Assert(list, qt.HasLen, 2)
	c.Check(list[0].Scenario, qt.Equals, "a.gdx")
	c.Check(list[1].Scenario, qt.Equals, "b.gdx")
}
