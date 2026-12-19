package progress_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	internallogger "github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/progress"
	"github.com/go-extras/godexer/internal/rt"
)

func at(line int) diag.Span {
	return diag.Span{File: "main.gdx", Start: diag.Pos{Line: line, Col: 1}}
}

func ok(changed any) map[string]any {
	return map[string]any{"status": "success", "changed": changed, "duration": time.Duration(0)}
}

var (
	group     = engine.Event{Kind: engine.Started, Operation: "group", Group: true, Span: at(1), Index: -1, Description: "Prepare", Attempt: 1}
	groupEnd  = engine.Event{Kind: engine.Finished, Operation: "group", Group: true, Span: at(1), Index: -1, Description: "Prepare", Result: ok(true)}
	install   = engine.Event{Kind: engine.Started, Operation: "exec", Span: at(2), Index: -1, Depth: 1, Description: "Installing", Attempt: 1}
	installed = engine.Event{Kind: engine.Finished, Operation: "exec", Span: at(2), Index: -1, Depth: 1, Description: "Installing", Attempt: 1, Result: ok(true)}
	message   = engine.Event{Kind: engine.Started, Operation: "message", Span: at(3), Index: -1, Depth: 1, Attempt: 1, Args: map[string]any{"text": "ready"}}
	messaged  = engine.Event{Kind: engine.Finished, Operation: "message", Span: at(3), Index: -1, Depth: 1, Attempt: 1, Result: ok(false)}
	bare      = engine.Event{Kind: engine.Started, Operation: "exec", Span: at(4), Index: -1, Attempt: 1}
	bareEnd   = engine.Event{
		Kind: engine.Finished, Operation: "exec", Span: at(4), Index: -1, Attempt: 1,
		Result: map[string]any{"status": "success", "changed": nil, "stdout": "a\nb\n"},
	}
	broken = engine.Event{
		Kind: engine.Finished, Operation: "exec", Span: at(5), Index: -1, Attempt: 2, Description: "Checking",
		Result: map[string]any{"status": "failed", "error": map[string]any{"code": "GDX5101"}, "stderr": "boom\n"},
	}
	skipped = engine.Event{Kind: engine.Finished, Operation: "exec", Span: at(6), Index: -1, Result: map[string]any{"status": "skipped", "changed": false}}
)

func TestProgress(t *testing.T) {
	retry := install
	retry.Attempt = 2
	waiting := engine.Event{Kind: engine.Waiting, Operation: "exec", Span: at(2), Index: -1, Depth: 1, Attempt: 1, Wait: time.Second}
	slow := installed
	slow.Attempt, slow.Result = 2, map[string]any{"status": "success", "changed": false, "duration": 1500 * time.Millisecond}
	planned := installed
	planned.State = "planned"
	tests := []struct {
		name   string
		level  internallogger.Level
		events []engine.Event
		want   string // a pattern
	}{{
		name: "group, step and message", level: internallogger.InfoLevel,
		events: []engine.Event{group, install, installed, message, messaged, groupEnd},
		want:   "Prepare\n  - Installing ... changed\n  > ready\n1 operation, 1 changed in .*\n",
	}, {
		name: "a line between the start and the end of a step", level: internallogger.InfoLevel,
		events: []engine.Event{install, message, installed},
		want:   "  - Installing ...\n  > ready\n  - Installing ... changed\n1 operation, 1 changed in .*\n",
	}, {
		name: "retry", level: internallogger.InfoLevel,
		events: []engine.Event{install, waiting, retry, slow},
		want:   "  - Installing ...\n    exec failed, trying again in 1s\n  - Installing ... ok, try 2, 1.5s\n1 operation, 1 ok in .*\n",
	}, {
		name: "steps without a description are hidden", level: internallogger.InfoLevel,
		events: []engine.Event{bare, bareEnd, skipped},
		want:   "2 operations, 1 done, 1 skipped in .*\n",
	}, {
		name: "verbose shows every step and the output", level: internallogger.DebugLevel,
		events: []engine.Event{bare, bareEnd, skipped},
		want:   `- exec \(main.gdx:4:1\) \.\.\. done\n  stdout of exec:\n  \| a\n  \| b\n- exec \(main.gdx:6:1\) \.\.\. skipped\n2 operations.*\n`,
	}, {
		name: "quiet shows only a failure", level: internallogger.ErrorLevel,
		events: []engine.Event{group, install, installed, message, broken, groupEnd},
		want:   `- Checking \.\.\. failed \(GDX5101\), try 2\n  stderr of exec:\n  \| boom\n`,
	}, {
		name: "dry run", level: internallogger.InfoLevel,
		events: []engine.Event{install, planned},
		want:   "  - Installing ... planned\n1 operation, 1 planned in .*\n",
	}}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			var out bytes.Buffer
			p := progress.New(&out, tt.level, nil)
			for _, ev := range tt.events {
				p.Report(ev)
			}
			p.Finish(nil)
			c.Check(out.String(), qt.Matches, tt.want)
		})
	}
}

func TestProgress_Sessions(t *testing.T) {
	c := qt.New(t)
	var out bytes.Buffer
	p := progress.New(&out, internallogger.DebugLevel, nil)
	p.Report(engine.Event{Kind: engine.Opening, Session: "web", Span: at(2)})
	p.Report(engine.Event{Kind: engine.Waiting, Session: "web", Span: at(2), Wait: time.Second})
	p.Report(engine.Event{Kind: engine.Closed, Session: "web", Machine: "ssh://web"})
	p.Report(engine.Event{Kind: engine.Closed, Session: "db", Machine: "ssh://db", Err: errors.New("lost")})
	c.Check(out.String(), qt.Equals, "opening the session web (main.gdx:2:1)\n"+
		"  the session web cannot be opened, trying again in 1s\n"+
		"closed the session web (ssh://web)\n"+
		"the session db (ssh://db) could not be closed: lost\n")
}

func TestStream(t *testing.T) {
	c := qt.New(t)
	var out bytes.Buffer
	s := progress.NewStream(&out, nil)
	started := install
	started.Args = map[string]any{"cmd": []any{"tool", rt.Redacted}}
	planned := installed
	planned.State, planned.Diff = "planned", &engine.Diff{After: "new"}
	planned.Failure = &eval.Error{Diagnostic: diag.Diagnostic{Code: "GDX5101", Message: "failed", Span: at(2)}}
	for _, ev := range []engine.Event{
		group, started, planned,
		{Kind: engine.Waiting, Operation: "exec", Span: at(2), Index: 0, Key: "a", Attempt: 1, Wait: time.Second},
		{Kind: engine.Opening, Session: "web", Span: at(2)},
		{Kind: engine.Closed, Session: "web", Machine: "ssh://web", Err: errors.New("lost")},
	} {
		s.Report(ev)
	}
	s.Finish(&eval.Error{Diagnostic: diag.Diagnostic{Code: "GDX5001", Message: "asked to fail", Span: at(7)}})
	var got []map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(out.String()), "\n") {
		var ev map[string]any
		c.Assert(json.Unmarshal([]byte(line), &ev), qt.IsNil)
		c.Check(ev["version"], qt.Equals, float64(1))
		c.Check(ev["time"], qt.Not(qt.Equals), "")
		delete(ev, "version")
		delete(ev, "time")
		delete(ev, "duration")
		got = append(got, ev)
	}
	c.Check(got, qt.DeepEquals, []map[string]any{{
		"event": "started", "at": "main.gdx:1:1", "depth": float64(0), "operation": "group", "group": true,
		"description": "Prepare", "attempt": float64(1),
	}, {
		"event": "started", "at": "main.gdx:2:1", "depth": float64(1), "operation": "exec", "description": "Installing",
		"attempt": float64(1), "args": map[string]any{"cmd": []any{"tool", map[string]any{"$redacted": true}}},
	}, {
		"event": "finished", "at": "main.gdx:2:1", "depth": float64(1), "operation": "exec", "description": "Installing",
		"attempt": float64(1), "state": "planned",
		"result":  map[string]any{"status": "success", "changed": true, "duration": map[string]any{"$duration": "0s"}},
		"diff":    map[string]any{"before": nil, "after": "new"},
		"failure": map[string]any{"code": "GDX5101", "message": "failed", "at": "main.gdx:2:1"},
	}, {
		"event": "waiting", "at": "main.gdx:2:1", "depth": float64(0), "operation": "exec", "index": float64(0), "key": "a",
		"attempt": float64(1), "wait": "1s",
	}, {
		"event": "opening", "at": "main.gdx:2:1", "session": "web",
	}, {
		"event": "closed", "session": "web", "machine": "ssh://web", "error": map[string]any{"message": "lost"},
	}, {
		"event": "end", "status": "failed", "error": map[string]any{"code": "GDX5001", "message": "asked to fail", "at": "main.gdx:7:1"},
	}})
}
