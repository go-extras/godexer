// Package debugger is a debug adapter for GDX scenarios (gdx.md, section
// 28.7). It speaks the Debug Adapter Protocol with an editor and runs the
// scenario with the engine, which calls the adapter before every step.
//
// All steps share one thread of the protocol. Steps that run at the same
// time pause one after the other: while one is paused, the others go on
// until they reach their next step.
package debugger

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"sync"

	"github.com/google/go-dap"

	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// Target is a scenario that is ready to run.
type Target struct {
	Program *ir.Program
	Env     *eval.Env
	// Engine runs the scenario. The adapter sets its field Debug.
	Engine *engine.Engine
	// Path returns the path of a file of the scenario on the machine.
	Path func(name string) string
	// Explain adds the source lines to an error of the run. It can be nil.
	Explain func(error) error
}

// Launch prepares a scenario from the arguments of a launch request. output
// gets the progress of the run. The preparation stops at the end of ctx,
// when the editor ends the session.
type Launch func(ctx context.Context, args json.RawMessage, output io.Writer) (*Target, error)

// threadID is the only thread of the protocol.
const threadID = 1

// Serve speaks the protocol on in and out until the editor disconnects or
// in ends. It returns after the end of the run.
func Serve(ctx context.Context, in io.Reader, out io.Writer, launch Launch) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	a := &adapter{
		ctx: ctx, cancel: cancel, launch: launch, out: out, ending: make(chan struct{}),
		breakpoints: make(map[string][]breakpoint), paths: make(map[string]string),
	}
	defer func() { a.end(); a.wait() }()
	r := bufio.NewReader(in)
	for {
		msg, err := dap.ReadProtocolMessage(r)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if field, ok := errors.AsType[*dap.DecodeProtocolMessageFieldError](err); ok {
			a.unsupported(field)
			continue
		}
		if err != nil {
			return err
		}
		req, ok := msg.(dap.RequestMessage)
		if !ok {
			continue
		}
		if a.handle(req) {
			return nil
		}
	}
}

type adapter struct {
	// ctx is the context of the session: the launch and the run start
	// later than Serve. cancel ends it.
	ctx    context.Context //nolint:containedctx // see above
	cancel context.CancelFunc
	launch Launch
	// preparing has the preparation of the launch, which does not block
	// the requests that end the session.
	preparing sync.WaitGroup
	out       io.Writer
	writes    sync.Mutex
	seq       int

	// mu guards the fields below.
	mu          sync.Mutex
	target      *Target
	lines       map[string]map[int]bool // by the path of a file
	paths       map[string]string       // the canonical paths of files of the scenario
	breakpoints map[string][]breakpoint // by the canonical path of a file
	nextID      int
	launched    bool
	configured  bool
	stopOnEntry bool
	runDone     chan struct{} // closed at the end of the run; nil before it
	// ending is closed when the editor ends the session.
	ending     chan struct{}
	endingOnce sync.Once
	// The state of the stepping: what the next stop is, and the depth of
	// the frame where it was asked for.
	mode      mode
	depth     int
	pauseNext bool
	paused    *paused // nil while the run goes on
	refs      []ref   // the variable references of the stop

	// gate lets one step at a time decide to pause.
	gate sync.Mutex
}

type breakpoint struct {
	id        int
	line      int
	condition string
}

func (a *adapter) handle(req dap.RequestMessage) (done bool) {
	switch r := req.(type) {
	case *dap.InitializeRequest:
		a.initialize(r)
	case *dap.LaunchRequest:
		a.launchRun(r)
	case *dap.SetBreakpointsRequest:
		a.setBreakpoints(r)
	case *dap.SetExceptionBreakpointsRequest:
		a.send(&dap.SetExceptionBreakpointsResponse{Response: response(&r.Request)})
	case *dap.ConfigurationDoneRequest:
		a.send(&dap.ConfigurationDoneResponse{Response: response(&r.Request)})
		a.mu.Lock()
		a.configured = true
		a.mu.Unlock()
		a.start()
	case *dap.ThreadsRequest:
		a.send(&dap.ThreadsResponse{Response: response(&r.Request), Body: dap.ThreadsResponseBody{
			Threads: []dap.Thread{{Id: threadID, Name: "scenario"}},
		}})
	case *dap.StackTraceRequest:
		a.stackTrace(r)
	case *dap.ScopesRequest:
		a.scopes(r)
	case *dap.VariablesRequest:
		a.variables(r)
	case *dap.EvaluateRequest:
		a.evaluate(r)
	case *dap.ContinueRequest:
		a.send(&dap.ContinueResponse{Response: response(&r.Request), Body: dap.ContinueResponseBody{AllThreadsContinued: true}})
		a.resume(run)
	case *dap.NextRequest:
		a.send(&dap.NextResponse{Response: response(&r.Request)})
		a.resume(over)
	case *dap.StepInRequest:
		a.send(&dap.StepInResponse{Response: response(&r.Request)})
		a.resume(into)
	case *dap.StepOutRequest:
		a.send(&dap.StepOutResponse{Response: response(&r.Request)})
		a.resume(out)
	case *dap.PauseRequest:
		a.mu.Lock()
		a.pauseNext = true
		a.mu.Unlock()
		a.send(&dap.PauseResponse{Response: response(&r.Request)})
	case *dap.TerminateRequest:
		a.end()
		a.send(&dap.TerminateResponse{Response: response(&r.Request)})
		a.mu.Lock()
		started := a.runDone != nil
		a.mu.Unlock()
		if !started { // the run would have sent it
			a.send(&dap.TerminatedEvent{Event: event("terminated")})
		}
	case *dap.DisconnectRequest:
		a.end()
		a.wait()
		a.send(&dap.DisconnectResponse{Response: response(&r.Request)})
		return true
	default:
		a.fail(req.GetRequest(), "the request "+req.GetRequest().Command+" is not supported")
	}
	return false
}

func (a *adapter) initialize(r *dap.InitializeRequest) {
	a.send(&dap.InitializeResponse{Response: response(&r.Request), Body: dap.Capabilities{
		SupportsConfigurationDoneRequest: true,
		SupportsConditionalBreakpoints:   true,
		SupportsEvaluateForHovers:        true,
		SupportsTerminateRequest:         true,
	}})
}

// launchRun prepares the scenario while the adapter reads the next
// requests, so that the editor can end the session during a long
// preparation. The run starts after the configuration.
func (a *adapter) launchRun(r *dap.LaunchRequest) {
	var opts struct {
		StopOnEntry bool `json:"stopOnEntry"`
	}
	if err := json.Unmarshal(r.Arguments, &opts); err != nil {
		a.fail(&r.Request, "the arguments of the launch request are not valid: "+err.Error())
		return
	}
	a.mu.Lock()
	again := a.launched
	a.launched = true
	a.mu.Unlock()
	if again {
		a.fail(&r.Request, "the scenario is already launched")
		return
	}
	a.preparing.Go(func() { a.prepare(r, opts.StopOnEntry) })
}

func (a *adapter) prepare(r *dap.LaunchRequest, stopOnEntry bool) {
	t, err := a.launch(a.ctx, r.Arguments, &output{a: a, category: "console"})
	if err != nil {
		a.fail(&r.Request, err.Error())
		return
	}
	lines := make(map[string]map[int]bool)
	for name, set := range stepLines(t.Program) {
		lines[canonical(t.Path(name))] = set
	}
	a.mu.Lock()
	a.target, a.lines, a.stopOnEntry = t, lines, stopOnEntry
	a.mu.Unlock()
	a.send(&dap.LaunchResponse{Response: response(&r.Request)})
	a.send(&dap.InitializedEvent{Event: event("initialized")})
	a.start()
}

// start starts the run when the scenario is launched and the editor has
// sent its configuration, unless the editor has ended the session.
func (a *adapter) start() {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.target
	if t == nil || !a.configured || a.runDone != nil || a.ended() {
		return
	}
	done := make(chan struct{})
	a.runDone = done
	t.Engine.Debug = a.hook
	go func() {
		defer close(done)
		out, err := t.Engine.Run(a.ctx, t.Program, t.Env)
		code := 0
		switch {
		case err != nil:
			if t.Explain != nil {
				err = t.Explain(err)
			}
			a.console("stderr", err.Error()+"\n")
			code = 1
		case out != rt.Missing:
			a.console("stdout", rt.JSON(out, t.Program.Output.Base().Type)+"\n")
		}
		a.send(&dap.ExitedEvent{Event: event("exited"), Body: dap.ExitedEventBody{ExitCode: code}})
		a.send(&dap.TerminatedEvent{Event: event("terminated")})
	}()
}

// ended reports whether the editor has ended the session.
func (a *adapter) ended() bool {
	select {
	case <-a.ending:
		return true
	default:
		return false
	}
}

// end stops the preparation and the run, and lets a paused step go on.
func (a *adapter) end() {
	a.endingOnce.Do(func() { close(a.ending) })
	if a.cancel != nil {
		a.cancel()
	}
}

// wait waits for the end of the preparation and of the run, if they
// started.
func (a *adapter) wait() {
	a.preparing.Wait()
	a.mu.Lock()
	done := a.runDone
	a.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (a *adapter) setBreakpoints(r *dap.SetBreakpointsRequest) {
	path := canonical(r.Arguments.Source.Path)
	a.mu.Lock()
	var list []breakpoint
	out := make([]dap.Breakpoint, 0, len(r.Arguments.Breakpoints))
	for _, sb := range r.Arguments.Breakpoints {
		a.nextID++
		b := dap.Breakpoint{Id: a.nextID, Verified: true, Line: sb.Line, Source: &r.Arguments.Source}
		if a.lines != nil && !a.lines[path][sb.Line] {
			b.Verified, b.Message = false, "no step starts on this line"
		}
		list = append(list, breakpoint{id: a.nextID, line: sb.Line, condition: sb.Condition})
		out = append(out, b)
	}
	a.breakpoints[path] = list
	a.mu.Unlock()
	a.send(&dap.SetBreakpointsResponse{Response: response(&r.Request), Body: dap.SetBreakpointsResponseBody{Breakpoints: out}})
}

// canonical returns a path in a form that does not depend on links, so that
// the paths of the editor and of the scenario compare.
func canonical(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// ---------------------------------------------------------------------------
// Messages

func response(r *dap.Request) dap.Response {
	return dap.Response{
		ProtocolMessage: dap.ProtocolMessage{Type: "response"}, Command: r.Command, RequestSeq: r.Seq, Success: true,
	}
}

func event(name string) dap.Event {
	return dap.Event{ProtocolMessage: dap.ProtocolMessage{Type: "event"}, Event: name}
}

// send writes a message with the next sequence number.
func (a *adapter) send(m dap.Message) {
	a.writes.Lock()
	defer a.writes.Unlock()
	a.seq++
	switch m := m.(type) {
	case dap.ResponseMessage:
		m.GetResponse().Seq = a.seq
	case dap.EventMessage:
		m.GetEvent().Seq = a.seq
	}
	_ = dap.WriteProtocolMessage(a.out, m) // the editor is gone; the run ends when in ends
}

func (a *adapter) fail(r *dap.Request, msg string) {
	res := response(r)
	res.Success, res.Message = false, msg
	a.send(&dap.ErrorResponse{Response: res, Body: dap.ErrorResponseBody{Error: &dap.ErrorMessage{Id: 1, Format: msg, ShowUser: true}}})
}

// unsupported answers a request that the protocol library does not know.
func (a *adapter) unsupported(e *dap.DecodeProtocolMessageFieldError) {
	if e.SubType != "Request" {
		return
	}
	a.fail(&dap.Request{ProtocolMessage: dap.ProtocolMessage{Seq: e.Seq}, Command: e.FieldValue},
		"the request "+e.FieldValue+" is not supported")
}

// console sends text to the debug console.
func (a *adapter) console(category, text string) {
	a.send(&dap.OutputEvent{Event: event("output"), Body: dap.OutputEventBody{Category: category, Output: text}})
}

// output is a writer that sends what it gets to the debug console.
type output struct {
	a        *adapter
	category string
}

func (o *output) Write(p []byte) (int, error) {
	o.a.console(o.category, string(p))
	return len(p), nil
}
