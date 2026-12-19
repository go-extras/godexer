package history_test

import (
	"errors"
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
				Error: &history.Failure{Code: "GDX5101", Name: "UnacceptedExitCode", Message: "false ended with the exit code 1"},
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

func TestCheck(t *testing.T) {
	program := history.Digest("main.gdx", map[string]string{"main.gdx": "exec [\"a\"]\n"})
	valid := func() history.Record {
		return history.Record{
			Version: history.Version, ID: "r1", Status: history.Failed, Program: &program,
			Args: map[string]any{"n": 3.0, "d": map[string]any{"$duration": "1s"}}, Sessions: map[string]string{"s": "local"},
		}
	}
	args := map[string]any{"n": int64(3), "d": time.Second}
	tests := []struct {
		name   string
		change func(r *history.Record)
		err    string
	}{
		{name: "valid", change: func(*history.Record) {}},
		{name: "version 1", change: func(r *history.Record) { r.Version = 1 }, err: ".*version 1.*"},
		{name: "success", change: func(r *history.Record) { r.Status = history.Success }, err: `.*status "success".*`},
		{name: "running", change: func(r *history.Record) { r.Status = history.Running }, err: `.*status "running".*`},
		{name: "no program", change: func(r *history.Record) { r.Program = nil }, err: ".*another entry file.*"},
		{
			name: "other file", err: ".*the file main.gdx is not the one.*",
			change: func(r *history.Record) {
				r.Program = &history.Program{Entry: "main.gdx", Files: map[string]string{"main.gdx": "x"}}
			},
		},
		{
			name: "more files", err: ".*used the file lib.gdx.*",
			change: func(r *history.Record) {
				r.Program = &history.Program{Entry: "main.gdx", Files: map[string]string{"main.gdx": program.Files["main.gdx"], "lib.gdx": "x"}}
			},
		},
		{name: "other arguments", change: func(r *history.Record) { r.Args["n"] = 4.0 }, err: ".*arguments.*"},
		{name: "other machine", change: func(r *history.Record) { r.Sessions["s"] = "web" }, err: ".*session s.*"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			rec := valid()
			tt.change(&rec)
			err := history.Check(&rec, program, args, map[string]string{"s": "local"})
			if tt.err == "" {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
			c.Check(errors.Is(err, history.ErrRefused), qt.IsTrue)
		})
	}
}

func TestDecode(t *testing.T) {
	c := qt.New(t)
	decode := func(text string) error { return history.Decode([]byte(text), &history.Record{}) }
	c.Check(decode(`{"version": 1, "id": "a", "steps": []}`), qt.IsNil)
	c.Check(decode(`{"version": 3, "id": "a"}`), qt.Not(qt.IsNil))
	c.Check(decode(`{"version": 2}`), qt.Not(qt.IsNil))
	c.Check(decode(`[]`), qt.Not(qt.IsNil))
	c.Check(history.Continued([]history.Record{{ID: "b", Resumes: "a"}}, "a", ""), qt.Equals, "b")
	c.Check(history.Continued([]history.Record{{ID: "b", Resumes: "a"}}, "a", "b"), qt.Equals, "")
}

// A resumed run takes the entries of the earlier record, with values that
// the record does not hold, and keeps those that it did not come to.
func TestResumedRecord(t *testing.T) {
	c := qt.New(t)
	group := engine.Location{Span: at(1), Index: -1}
	earlier := history.Record{
		Version: history.Version, ID: "r1", Status: history.Failed,
		Steps: []history.Step{
			{
				Operation: "exec", At: "main.gdx:2:1", In: []history.Frame{{At: "main.gdx:1:1"}}, Status: "success",
				Outcome: "completed", Changed: new(true), Attempts: 1, Duration: "2s",
				Result: map[string]any{"exitCode": 0.0, "stdout": map[string]any{"$redacted": true}, "output": []any{1.0}},
			},
			{
				Operation: "exec", At: "main.gdx:3:1", In: []history.Frame{{At: "main.gdx:1:1"}}, Status: "failed",
				Outcome: "unknown", Attempts: 1, Duration: "1s", Error: &history.Failure{Code: "GDX5004", Message: "canceled"},
			},
			{Operation: "exec", At: "main.gdx:9:1", Status: "failed", Outcome: "completed", Attempts: 1, Duration: "1s"},
			{Operation: "group", Group: true, At: "main.gdx:1:1", Status: "failed", Outcome: "unknown", Attempts: 1, Duration: "3s"},
		},
	}
	found, err := history.Earlier(&earlier, nil)
	c.Assert(err, qt.IsNil)
	first := found.Find(engine.Place{In: []engine.Location{group}, Location: engine.Location{Span: at(2), Index: -1}})
	c.Assert(first, qt.Not(qt.IsNil))
	c.Check(first.Duration, qt.Equals, 2*time.Second)
	c.Check(first.Result, qt.DeepEquals, map[string]any{"exitCode": int64(0), "stdout": rt.NotKept, "output": []any{int64(1)}})
	c.Check(found.Find(engine.Place{Location: engine.Location{Span: at(2), Index: -1}}), qt.IsNil)
	c.Check(found.UnknownInside(engine.Place{Location: group}), qt.IsTrue)
	c.Check(found.UnknownInside(engine.Place{Location: engine.Location{Span: at(9), Index: -1}}), qt.IsFalse)

	// The group starts again and fails with GDX5401; nothing else is reached.
	r := history.Start("main.gdx", "ann", "box", nil)
	r.Continue(&earlier)
	c.Check(r.Snapshot().Status, qt.Equals, history.Running)
	c.Check(r.Snapshot().Resumes, qt.Equals, "r1")
	r.Report(engine.Event{
		Kind: engine.Finished, Operation: "group", Group: true, Span: at(1), Index: -1, Undecided: true,
		Result: map[string]any{"status": "failed"},
	})
	rec := r.Finish(&eval.Error{Diagnostic: diag.Diagnostic{Span: at(1), Code: "GDX5401", Message: "unknown"}})
	c.Check(r.Undecided(), qt.DeepEquals, []string{"main.gdx:1:1"})
	c.Assert(rec.Steps, qt.HasLen, 4)
	for _, s := range rec.Steps {
		c.Check(s.Taken, qt.IsTrue)
	}

	// A performed group: what was inside it is not copied, except an
	// operation with an unknown outcome.
	r = history.Start("main.gdx", "ann", "box", nil)
	r.Continue(&earlier)
	r.Report(engine.Event{Kind: engine.Finished, Operation: "message", Span: at(9), Index: -1, Taken: true})
	r.Report(engine.Event{
		Kind: engine.Finished, Operation: "group", Group: true, Span: at(1), Index: -1, Anew: true,
		Result: map[string]any{"status": "success", "changed": false},
	})
	rec = r.Finish(nil)
	c.Assert(rec.Steps, qt.HasLen, 3)
	c.Check(rec.Steps[0].At, qt.Equals, "main.gdx:9:1")
	c.Check(rec.Steps[0].Taken, qt.IsTrue)
	c.Check(rec.Steps[1].Group, qt.IsTrue)
	c.Check(rec.Steps[1].Taken, qt.IsFalse)
	c.Check(rec.Steps[2].At, qt.Equals, "main.gdx:3:1")
	c.Check(rec.Changes(), qt.Equals, 0)
}
