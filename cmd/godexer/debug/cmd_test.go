package debugcmd_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"
	"github.com/google/go-dap"

	debugcmd "github.com/go-extras/godexer/cmd/godexer/debug"
)

const mainScenario = `import "./lib.gdx" as lib

param name: string = "world"
secret token: string

values:
    auth: "Bearer $token"

message "hello $name" as hello

group "Both":
    steps:
        message "inside 1"
        message "inside 2"

lib name

message "done $n":
    each: n in [1, 2]

output: "bye $name"
`

const libScenario = `primary param who: string

message "lib $who"
`

// stop is a pause of the run that a request leads to.
type stop struct {
	// resume is the request: configurationDone, continue, next, stepIn,
	// stepOut, pause (then continue) or terminate.
	resume string
	// reason is that of the stopped event, or "" if the run ends; exit is
	// then its exit code.
	reason string
	exit   int
	// stack has the frames as "name file:line", the innermost first.
	stack []string
	// vars has patterns of values of the innermost frame by their names.
	vars map[string]string
	// eval has the results of expressions, or "error: " and a pattern.
	eval map[string]string
	// expand has the elements of the results of expressions, as
	// "name=value" with ", " between them.
	expand map[string]string
}

type bp struct {
	file, condition string
	line            int
	verified        bool
}

const eachScenario = `param hosts: list[string] = ["a", "b"]

group "Each host":
    each: h in hosts

    steps:
        message "on $h"

message "after":
    always:
        message "cleanup"
`

const repeatScenario = `message "before"

message "n $n":
    each: n in [1, 2, 3]

message "after"
`

const handlerScenario = `param family: string = "debian"

handler reload:
    message "reload"

match family:
    "debian":
        message "on debian":
            notify: reload
            policy:
                changedWhen: true

group "Both":
    concurrency: 2

    steps:
        message "left"
        message "right"
`

func TestDebug(t *testing.T) {
	scenario := map[string]string{"main.gdx": mainScenario, "lib.gdx": libScenario}
	tests := []struct {
		name        string
		files       map[string]string
		args        []string
		noSecret    bool
		stopOnEntry bool
		breakpoints []bp
		stops       []stop
		output      string // a pattern of the output of the run
		launchError string // a pattern
	}{
		{
			name: "breakpoint, stepping and the end", files: scenario, args: []string{"--name", "Ann"},
			breakpoints: []bp{
				{file: "main.gdx", line: 9, verified: true},
				{file: "main.gdx", line: 5},
				{file: "main.gdx", line: 18, condition: `name == "Bob"`, verified: true},
			},
			stops: []stop{
				{
					resume: "configurationDone", reason: "breakpoint",
					stack: []string{"scenario main.gdx main.gdx:9"},
					vars:  map[string]string{"name": `"Ann"`, "token": `\[redacted\]`, "auth": `\[redacted\]`},
					eval: map[string]string{
						`name + "!"`: `"Ann!"`, "token": "[redacted]", "len(name)": "3",
						"nope": `error: (?s).*unknown name "nope".*`, "1 +": "error: .+",
						"params.name": `"Ann"`, `params.name + "?"`: `"Ann?"`, "params.nope": "error: .+",
					},
				},
				{resume: "next", reason: "step", stack: []string{"scenario main.gdx main.gdx:11"}, vars: map[string]string{"hello": "{.*"}},
				{resume: "stepIn", reason: "step", stack: []string{`group "Both" main.gdx:13`, "scenario main.gdx main.gdx:11"}},
				{resume: "next", reason: "step", stack: []string{`group "Both" main.gdx:14`, "scenario main.gdx main.gdx:11"}},
				{resume: "stepOut", reason: "step", stack: []string{"scenario main.gdx main.gdx:16"}},
				{
					resume: "stepIn", reason: "step", stack: []string{"lib lib.gdx:3", "scenario main.gdx main.gdx:16"},
					vars: map[string]string{"who": `"Ann"`}, eval: map[string]string{"name": `error: (?s).*unknown name "name".*`, "params.who": `"Ann"`},
				},
				{
					resume: "stepOut", reason: "step", stack: []string{"iteration [0] main.gdx:18", "scenario main.gdx main.gdx:18"},
					vars: map[string]string{"n": "1"},
				},
				{resume: "next", reason: "step", stack: []string{"iteration [1] main.gdx:18", "scenario main.gdx main.gdx:18"}, vars: map[string]string{"n": "2"}},
				{resume: "continue"},
			},
			output: `(?s)> hello Ann.*inside 2.*lib Ann.*done 2.*"bye Ann"\n`,
		},
		{
			name: "conditional breakpoint in a module", files: scenario,
			breakpoints: []bp{{file: "lib.gdx", line: 3, condition: `who == "world"`, verified: true}},
			stops: []stop{
				{resume: "configurationDone", reason: "breakpoint", stack: []string{"lib lib.gdx:3", "scenario main.gdx main.gdx:16"}},
				{resume: "continue"},
			},
		},
		{
			name: "condition that cannot be evaluated", files: scenario,
			breakpoints: []bp{{file: "main.gdx", line: 9, condition: `name + 1`, verified: true}},
			stops: []stop{
				{resume: "configurationDone", reason: "breakpoint"},
				{resume: "continue"},
			},
			output: `(?s)the condition of the breakpoint at main.gdx:9:1: .*`,
		},
		{
			name: "iterations and hooks", files: map[string]string{"main.gdx": eachScenario},
			breakpoints: []bp{
				{file: "main.gdx", line: 7, condition: `h == "b"`, verified: true},
				{file: "main.gdx", line: 11, verified: true},
			},
			stops: []stop{
				{
					resume: "configurationDone", reason: "breakpoint",
					stack: []string{`group "Each host" main.gdx:7`, "iteration [1] main.gdx:3", "scenario main.gdx main.gdx:3"},
					vars:  map[string]string{"h": `"b"`, "hosts": `\["a", "b"\]`},
					expand: map[string]string{
						"hosts": `[0]="a", [1]="b"`, "[[1, 2], [3]]": "[0]=[1, 2], [1]=[3]",
					},
				},
				{
					resume: "continue", reason: "breakpoint", stack: []string{"always main.gdx:11", "scenario main.gdx main.gdx:9"},
					eval: map[string]string{"result.status": `"success"`},
				},
				{resume: "continue"},
			},
			output: `(?s).*on a.*on b.*after.*cleanup.*`,
		},
		{
			name: "a case, steps at the same time and a handler", files: map[string]string{"main.gdx": handlerScenario},
			breakpoints: []bp{
				{file: "main.gdx", line: 4, verified: true},
				{file: "main.gdx", line: 8, verified: true},
				{file: "main.gdx", line: 17, verified: true},
				{file: "main.gdx", line: 18, verified: true},
			},
			stops: []stop{
				{resume: "configurationDone", reason: "breakpoint", stack: []string{"match main.gdx:8", "scenario main.gdx main.gdx:6"}},
				{resume: "continue", reason: "breakpoint", stack: []string{`group "Both" main.gdx:17`, "scenario main.gdx main.gdx:13"}},
				{resume: "continue", reason: "breakpoint", stack: []string{`group "Both" main.gdx:18`, "scenario main.gdx main.gdx:13"}},
				{resume: "continue", reason: "breakpoint", stack: []string{"handler reload main.gdx:4", "scenario main.gdx main.gdx:3"}},
				{resume: "continue"},
			},
		},
		{
			name: "condition on an iteration variable", files: map[string]string{"main.gdx": repeatScenario},
			breakpoints: []bp{{file: "main.gdx", line: 3, condition: "n == 2", verified: true}},
			stops: []stop{
				{
					resume: "configurationDone", reason: "breakpoint",
					stack: []string{"iteration [1] main.gdx:3", "scenario main.gdx main.gdx:3"}, vars: map[string]string{"n": "2"},
				},
				{resume: "continue"},
			},
			output: `(?s)> before.*n 1.*n 2.*n 3.*after.*`,
		},
		{
			name: "breakpoint in every iteration", files: map[string]string{"main.gdx": repeatScenario},
			breakpoints: []bp{{file: "main.gdx", line: 3, verified: true}},
			stops: []stop{
				{resume: "configurationDone", reason: "breakpoint", vars: map[string]string{"n": "1"}},
				{resume: "continue", reason: "breakpoint", vars: map[string]string{"n": "2"}},
				{resume: "continue", reason: "breakpoint", vars: map[string]string{"n": "3"}},
				{resume: "continue"},
			},
		},
		{
			name: "step over the iterations", files: map[string]string{"main.gdx": repeatScenario},
			breakpoints: []bp{{file: "main.gdx", line: 1, verified: true}},
			stops: []stop{
				{resume: "configurationDone", reason: "breakpoint", stack: []string{"scenario main.gdx main.gdx:1"}},
				{resume: "next", reason: "step", stack: []string{"iteration [0] main.gdx:3", "scenario main.gdx main.gdx:3"}},
				{resume: "next", reason: "step", stack: []string{"iteration [1] main.gdx:3", "scenario main.gdx main.gdx:3"}},
				{resume: "next", reason: "step", stack: []string{"iteration [2] main.gdx:3", "scenario main.gdx main.gdx:3"}},
				{resume: "next", reason: "step", stack: []string{"scenario main.gdx main.gdx:6"}},
				{resume: "continue"},
			},
		},
		{
			name: "step result with a sensitive field",
			files: map[string]string{
				"main.gdx": "param path: string\n\nreadfile path as data:\n    sensitive: [\"output\"]\n\nmessage \"read\"\n",
				"data.txt": "secret text",
			},
			args:        []string{"--path", "$DIR/data.txt"},
			breakpoints: []bp{{file: "main.gdx", line: 6, verified: true}},
			stops: []stop{
				{
					resume: "configurationDone", reason: "breakpoint",
					vars: map[string]string{"data": `\{.*output: \[redacted\].*status: "success".*\}`},
					eval: map[string]string{"data.output": "[redacted]", "data.status": `"success"`},
				},
				{resume: "continue"},
			},
		},
		{
			name: "stop on entry, pause and terminate", files: scenario, stopOnEntry: true,
			stops: []stop{
				{resume: "configurationDone", reason: "entry", stack: []string{"scenario main.gdx main.gdx:7"}},
				{resume: "pause", reason: "pause", stack: []string{"scenario main.gdx main.gdx:9"}},
				{resume: "terminate", exit: 1},
			},
			output: `(?s).*GDX5004.*`,
		},
		{
			name: "missing secret", files: scenario, noSecret: true,
			launchError: `(?s).*token.*`,
		},
		{
			name: "errors in the scenario", files: map[string]string{"main.gdx": "mesage \"a\"\n"},
			launchError: `(?s).*GDX2004.*`,
		},
		{
			name: "invalid arguments", files: scenario, args: []string{"--nme", "x"},
			launchError: `(?s).*unknown option --nme.*`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			for name, text := range tt.files {
				c.Assert(os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600), qt.IsNil)
			}
			env := map[string]string{"GDX_SECRET_token": "s3cr3t"}
			if tt.noSecret {
				env = make(map[string]string)
				c.Setenv("GDX_SECRET_token", "")
				os.Unsetenv("GDX_SECRET_token")
			}
			args := make([]string, len(tt.args))
			for i, a := range tt.args {
				args[i] = strings.ReplaceAll(a, "$DIR", dir)
			}
			cl := start(c)
			cl.call("initialize", map[string]any{"adapterID": "godexer"})
			r := cl.response(cl.send("launch", map[string]any{
				"program": filepath.Join(dir, "main.gdx"), "args": args, "env": env, "stopOnEntry": tt.stopOnEntry,
			}))
			if tt.launchError != "" {
				c.Assert(r.GetResponse().Success, qt.IsFalse)
				c.Assert(r.GetResponse().Message, qt.Matches, tt.launchError)
				cl.call("disconnect", nil)
				return
			}
			c.Assert(r.GetResponse().Success, qt.IsTrue, qt.Commentf("%s", r.GetResponse().Message))
			cl.event("initialized")
			cl.setBreakpoints(dir, tt.breakpoints)
			for _, s := range tt.stops {
				cl.pause(&s)
			}
			cl.call("disconnect", nil)
			if tt.output != "" {
				c.Check(cl.output.String(), qt.Matches, tt.output)
			}
		})
	}
}

// setBreakpoints sets the breakpoints of each file and checks which ones
// are verified.
func (cl *client) setBreakpoints(dir string, list []bp) {
	byFile := make(map[string][]bp)
	for _, b := range list {
		byFile[b.file] = append(byFile[b.file], b)
	}
	for file, bps := range byFile {
		var args []map[string]any
		for _, b := range bps {
			args = append(args, map[string]any{"line": b.line, "condition": b.condition})
		}
		r := cl.call("setBreakpoints", map[string]any{
			"source": map[string]any{"path": filepath.Join(dir, file)}, "breakpoints": args,
		}).(*dap.SetBreakpointsResponse)
		cl.c.Assert(r.Body.Breakpoints, qt.HasLen, len(bps))
		for i, b := range bps {
			cl.c.Check(r.Body.Breakpoints[i].Verified, qt.Equals, b.verified, qt.Commentf("%s:%d", file, b.line))
		}
	}
}

// pause resumes the run and checks where it stops.
func (cl *client) pause(s *stop) {
	thread := map[string]any{"threadId": 1}
	switch s.resume {
	case "pause":
		cl.call("pause", thread)
		cl.call("continue", thread)
	case "configurationDone", "terminate":
		cl.call(s.resume, nil)
	default:
		cl.call(s.resume, thread)
	}
	if s.reason == "" {
		e := cl.event("exited").(*dap.ExitedEvent)
		cl.c.Check(e.Body.ExitCode, qt.Equals, s.exit)
		cl.event("terminated")
		return
	}
	e := cl.event("stopped").(*dap.StoppedEvent)
	cl.c.Assert(e.Body.Reason, qt.Equals, s.reason)
	if s.stack != nil {
		cl.c.Check(cl.stack(), qt.DeepEquals, s.stack)
	}
	if s.vars != nil {
		got := cl.variables()
		for name, want := range s.vars {
			cl.c.Check(got[name], qt.Matches, want, qt.Commentf("%s", name))
		}
	}
	for expr, want := range s.eval {
		r := cl.response(cl.send("evaluate", map[string]any{"expression": expr, "frameId": 1, "context": "repl"}))
		if pattern, ok := strings.CutPrefix(want, "error: "); ok {
			cl.c.Check(r.GetResponse().Success, qt.IsFalse, qt.Commentf("%s", expr))
			cl.c.Check(r.GetResponse().Message, qt.Matches, pattern, qt.Commentf("%s", expr))
			continue
		}
		cl.c.Assert(r.GetResponse().Success, qt.IsTrue, qt.Commentf("%s: %s", expr, r.GetResponse().Message))
		cl.c.Check(r.(*dap.EvaluateResponse).Body.Result, qt.Equals, want, qt.Commentf("%s", expr))
	}
	for expr, want := range s.expand {
		r := cl.call("evaluate", map[string]any{"expression": expr, "frameId": 1}).(*dap.EvaluateResponse)
		cl.c.Assert(r.Body.VariablesReference, qt.Not(qt.Equals), 0, qt.Commentf("%s", expr))
		vs := cl.call("variables", map[string]any{"variablesReference": r.Body.VariablesReference}).(*dap.VariablesResponse)
		var got []string
		for _, v := range vs.Body.Variables {
			got = append(got, v.Name+"="+v.Value)
		}
		cl.c.Check(strings.Join(got, ", "), qt.Equals, want, qt.Commentf("%s", expr))
	}
}

func (cl *client) stack() []string {
	r := cl.call("stackTrace", map[string]any{"threadId": 1}).(*dap.StackTraceResponse)
	var out []string
	for _, f := range r.Body.StackFrames {
		out = append(out, fmt.Sprintf("%s %s:%d", f.Name, f.Source.Name, f.Line))
	}
	return out
}

// variables returns the values of the innermost frame by their names.
func (cl *client) variables() map[string]string {
	scopes := cl.call("scopes", map[string]any{"frameId": 1}).(*dap.ScopesResponse)
	cl.c.Assert(scopes.Body.Scopes, qt.HasLen, 1)
	r := cl.call("variables", map[string]any{"variablesReference": scopes.Body.Scopes[0].VariablesReference}).(*dap.VariablesResponse)
	out := make(map[string]string)
	for _, v := range r.Body.Variables {
		out[v.Name] = v.Value
	}
	return out
}

// client speaks the protocol with the command.
type client struct {
	c        *qt.C
	w        io.Writer
	seq      int
	messages chan dap.Message
	output   strings.Builder
}

func start(c *qt.C) *client {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	cmd := debugcmd.New(nil).Cmd()
	cmd.SetIn(inR)
	cmd.SetOut(outW)
	cmd.SetArgs(nil)
	done := make(chan error, 1)
	go func() {
		done <- cmd.ExecuteContext(c.Context())
		outW.Close()
	}()
	cl := &client{c: c, w: inW, messages: make(chan dap.Message, 100)}
	go func() {
		r := bufio.NewReader(outR)
		for {
			m, err := dap.ReadProtocolMessage(r)
			if err != nil {
				close(cl.messages)
				return
			}
			cl.messages <- m
		}
	}()
	c.Cleanup(func() {
		inW.Close()
		select {
		case err := <-done:
			c.Check(err, qt.IsNil)
		case <-time.After(10 * time.Second):
			c.Error("the adapter did not end")
		}
	})
	return cl
}

// send sends a request and returns its sequence number.
func (cl *client) send(command string, args any) int {
	cl.seq++
	data, err := json.Marshal(map[string]any{"seq": cl.seq, "type": "request", "command": command, "arguments": args})
	cl.c.Assert(err, qt.IsNil)
	cl.c.Assert(dap.WriteBaseMessage(cl.w, data), qt.IsNil)
	return cl.seq
}

// next returns the next message that is not an output event.
func (cl *client) next() dap.Message {
	for {
		select {
		case m, ok := <-cl.messages:
			if !ok {
				cl.c.Fatal("the adapter closed its output")
			}
			if o, isOutput := m.(*dap.OutputEvent); isOutput {
				cl.output.WriteString(o.Body.Output)
				continue
			}
			return m
		case <-time.After(10 * time.Second):
			cl.c.Fatal("no message from the adapter")
		}
	}
}

// response waits for the response to a request. Events before it must be
// in the list of allowed ones.
func (cl *client) response(seq int) dap.ResponseMessage {
	for {
		m := cl.next()
		if r, ok := m.(dap.ResponseMessage); ok {
			cl.c.Assert(r.GetResponse().RequestSeq, qt.Equals, seq, qt.Commentf("%#v", m))
			return r
		}
		cl.c.Fatalf("got %#v before the response", m)
	}
}

// call sends a request and returns the successful response.
func (cl *client) call(command string, args any) dap.ResponseMessage {
	r := cl.response(cl.send(command, args))
	cl.c.Assert(r.GetResponse().Success, qt.IsTrue, qt.Commentf("%s: %s", command, r.GetResponse().Message))
	return r
}

// event waits for an event.
func (cl *client) event(name string) dap.EventMessage {
	m := cl.next()
	e, ok := m.(dap.EventMessage)
	cl.c.Assert(ok, qt.IsTrue, qt.Commentf("%#v", m))
	cl.c.Assert(e.GetEvent().Event, qt.Equals, name, qt.Commentf("%#v", m))
	return e
}

func TestDebug_Requests(t *testing.T) {
	tests := []struct {
		name    string
		command string
		args    any
		message string // a pattern, or "" for a success
	}{
		{name: "threads", command: "threads"},
		{name: "exception breakpoints", command: "setExceptionBreakpoints", args: map[string]any{"filters": make([]string, 0)}},
		{name: "stack while running", command: "stackTrace", args: map[string]any{"threadId": 1}, message: "the scenario is running"},
		{name: "scopes while running", command: "scopes", args: map[string]any{"frameId": 1}, message: "the scenario is running"},
		{name: "variables while running", command: "variables", args: map[string]any{"variablesReference": 1}, message: "the scenario is running"},
		{name: "evaluate while running", command: "evaluate", args: map[string]any{"expression": "1"}, message: "the scenario is running"},
		{name: "unknown request", command: "frobnicate", message: "the request frobnicate is not supported"},
		{name: "request without support", command: "restart", message: "the request restart is not supported"},
		{name: "steps while running", command: "next", args: map[string]any{"threadId": 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			cl := start(c)
			r := cl.response(cl.send(tt.command, tt.args))
			if tt.message == "" {
				c.Assert(r.GetResponse().Success, qt.IsTrue, qt.Commentf("%s", r.GetResponse().Message))
			} else {
				c.Assert(r.GetResponse().Success, qt.IsFalse)
				c.Assert(r.GetResponse().Message, qt.Matches, tt.message)
			}
			cl.call("disconnect", nil)
		})
	}
}

func TestDebug_LaunchArguments(t *testing.T) {
	tests := []struct {
		name    string
		args    map[string]any
		message string // a pattern
	}{
		{name: "not a GDX scenario", args: map[string]any{"program": "deploy.yaml"}, message: `the program "deploy.yaml" is not a .gdx scenario`},
		{name: "arguments of a wrong type", args: map[string]any{"program": 1}, message: "the arguments of the launch request are not valid: .*"},
		{name: "stopOnEntry of a wrong type", args: map[string]any{"stopOnEntry": "yes"}, message: "the arguments of the launch request are not valid: .*"},
		{name: "missing file", args: map[string]any{"program": "missing/none.gdx"}, message: "(?s).*no such file.*"},
		{name: "help", args: map[string]any{"args": []string{"--help"}}, message: "--help is not an argument of a debugged scenario"},
		{name: "file over the limit", args: map[string]any{"maxFileSize": "10B"}, message: `failed to read scenario: the file is too large: .*`},
		{name: "bad limit", args: map[string]any{"maxProjectSize": "1MB"}, message: `--max-project-size: "1MB" is not a size.*`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			if _, ok := tt.args["program"]; !ok {
				dir := t.TempDir()
				c.Assert(os.WriteFile(filepath.Join(dir, "main.gdx"), []byte("message \"a\"\n"), 0o600), qt.IsNil)
				tt.args["program"] = filepath.Join(dir, "main.gdx")
			}
			cl := start(c)
			r := cl.response(cl.send("launch", tt.args))
			c.Assert(r.GetResponse().Success, qt.IsFalse)
			c.Assert(r.GetResponse().Message, qt.Matches, tt.message)
			cl.call("disconnect", nil)
		})
	}
}

func TestDebug_EndBeforeTheRun(t *testing.T) {
	tests := []struct {
		name     string
		requests []string // after the launch; "terminated" waits for the event
	}{
		{name: "terminate before the configuration", requests: []string{"terminate", "terminated", "configurationDone"}},
		{name: "terminate without a configuration", requests: []string{"terminate", "terminated"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			marker := filepath.Join(dir, "ran.txt")
			scenario := fmt.Sprintf("writefile %q:\n    content: \"x\"\n", marker)
			c.Assert(os.WriteFile(filepath.Join(dir, "main.gdx"), []byte(scenario), 0o600), qt.IsNil)
			cl := start(c)
			cl.call("initialize", map[string]any{"adapterID": "godexer"})
			cl.call("launch", map[string]any{"program": filepath.Join(dir, "main.gdx")})
			cl.event("initialized")
			for _, r := range tt.requests {
				if r == "terminated" {
					cl.event("terminated")
					continue
				}
				cl.call(r, nil)
			}
			cl.call("disconnect", nil)
			_, err := os.Stat(marker)
			c.Assert(os.IsNotExist(err), qt.IsTrue, qt.Commentf("the scenario ran: %v", err))
		})
	}
}

func TestDebug_EndDuringTheLaunch(t *testing.T) {
	tests := []struct {
		name string
		end  string
	}{
		{name: "terminate", end: "terminate"},
		{name: "disconnect", end: "disconnect"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			files := map[string]string{
				"main.gdx":     "secret token: string\n\nmessage \"a\"\n",
				"godexer.yaml": "secrets:\n  token:\n    command: [\"sleep\", \"60\"]\n",
			}
			for name, text := range files {
				c.Assert(os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600), qt.IsNil)
			}
			c.Setenv("GDX_SECRET_token", "")
			os.Unsetenv("GDX_SECRET_token")
			cl := start(c)
			cl.call("initialize", map[string]any{"adapterID": "godexer"})
			launch := cl.send("launch", map[string]any{"program": filepath.Join(dir, "main.gdx")})
			started := time.Now()
			end := cl.send(tt.end, nil)
			// The answers come in any order; the launch fails because its
			// secret command was killed.
			for got := make(map[int]bool); !got[launch] || !got[end]; {
				r, ok := cl.next().(dap.ResponseMessage)
				if !ok {
					continue
				}
				seq := r.GetResponse().RequestSeq
				got[seq] = true
				c.Check(r.GetResponse().Success, qt.Equals, seq == end, qt.Commentf("%#v", r))
				if seq == launch {
					c.Check(r.GetResponse().Message, qt.Matches, `the secret token: sleep failed: .*`)
				}
			}
			c.Assert(time.Since(started) < 5*time.Second, qt.IsTrue, qt.Commentf("%v", time.Since(started)))
			if tt.end != "disconnect" {
				cl.call("disconnect", nil)
			}
		})
	}
}
