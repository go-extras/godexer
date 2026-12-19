package engine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// The values of the fields "status" and "outcome" of a result.
const (
	success = "success"
	failed  = "failed"
	skipped = "skipped"

	notStarted = "notStarted"
	completed  = "completed"
	unknown    = "unknown"
)

// result is the result of an operation.
type result struct {
	status   string
	outcome  string
	changed  *bool // nil if unknown
	attempts int
	duration time.Duration
	err      *eval.Error    // nil if the operation did not fail
	fields   map[string]any // those of the contract
	output   any            // or rt.Missing
	// In a dry run: the state of the step, "" if it was performed; whether
	// changed is unknown, with changed nil; the fields of the result that are
	// unknown; the diff of writefile; and the failure that was let pass
	// (dry-run.md, sections 4 to 6).
	state          string
	changedUnknown bool
	unknownFields  []string
	diff           *Diff
	passed         error
}

// newResult returns the result of a step that did nothing.
func newResult() *result {
	return &result{status: skipped, outcome: notStarted, changed: new(false), output: rt.Missing}
}

// enter begins a try. The result is a success with an unknown effect until
// something else is known.
func (r *result) enter() {
	attempts := r.attempts + 1
	*r = result{status: success, outcome: completed, attempts: attempts, output: rt.Missing}
}

// setChanged sets changed to a value that can be unknown.
func (r *result) setChanged(v any) {
	r.changed, r.changedUnknown = nil, v == rt.Unknown
	if b, ok := v.(bool); ok {
		r.changed = &b
	}
}

// of completes the result of a step that consists of other steps (gdx.md,
// section 13.14). err is the failure that ended it, or nil.
func (r *result) of(sum effects, err error) {
	r.changed = sum.aggregate()
	r.changedUnknown = sum.maybe && !sum.changed
	if r.changedUnknown {
		r.changed = nil
	}
	if sum.left {
		r.state = statePlanned
	}
	switch {
	case err == nil:
	case sum.lost:
		r.outcome = unknown
	case !sum.began:
		r.outcome = notStarted
	}
}

// effects returns what the steps around the step have to know.
func (r *result) effects() effects {
	return effects{
		began: r.outcome != notStarted, lost: r.outcome == unknown,
		changed: r.changed != nil && *r.changed,
		unknown: r.changed == nil && !r.changedUnknown || r.outcome == unknown,
		left:    r.state != "", maybe: r.changedUnknown || r.state == stateUnknown,
	}
}

func (r *result) fail(err error) {
	r.status = failed
	r.err, _ = errors.AsType[*eval.Error](err)
}

// value returns the result as a record of the language.
func (r *result) value() map[string]any {
	out := map[string]any{
		"status": r.status, "outcome": r.outcome,
		"succeeded": r.status == success, "failed": r.status == failed, "skipped": r.status == skipped,
		"changed": nil, "attempts": int64(r.attempts), "duration": r.duration, "error": nil,
	}
	if r.changed != nil {
		out["changed"] = *r.changed
	}
	if r.changedUnknown {
		out["changed"] = rt.Unknown
	}
	if r.err != nil {
		out["error"] = map[string]any{
			"code": r.err.Code, "name": diag.Name(r.err.Code), "message": r.err.Message,
		}
	}
	maps.Copy(out, r.fields)
	if r.output != rt.Missing {
		out["output"] = r.output
	}
	for _, name := range r.unknownFields {
		out[name] = rt.Unknown
	}
	return out
}

// call is a running operation.
type call struct {
	*Engine
	*result
	dry  bool      // the form of a dry run
	host host.Host // the machine of an operation that needs one
	args map[string]any
	mask *ir.Mask // of the arguments
	// session is the session of the operation, nil for the machine of the
	// engine; event is its event, to report the opening of another session.
	session *session
	event   *Event
}

// operations holds the implementations of the contracts in
// contracts/core.yaml and contracts/http.yaml. Each completes a result that is a success with an
// unknown effect at first.
var operations = map[string]func(context.Context, *call) error{
	"message":   message,
	"sleep":     sleep,
	"fail":      fail,
	"exec":      execute,
	"readfile":  readFile,
	"writefile": writeFile,
	"fs.stat":   stat,
	"fs.list":   list,
	"fs.stream": fsStream,
	"read":      readStream,
	"facts":     facts,
	"directory": directory,
	"package":   packages,
	"service":   service,

	"http.get":      request("GET"),
	"http.post":     request("POST"),
	"http.put":      request("PUT"),
	"http.patch":    request("PATCH"),
	"http.delete":   request("DELETE"),
	"http.check":    checkService,
	"http.download": download,
	"http.upload":   upload,
}

// Supports reports whether the engine has an implementation of an operation.
// sh has none of its own: the plan holds it as an exec (operations.md,
// section 3.7).
func Supports(name string) bool { return operations[name] != nil || name == "sh" }

// arg returns the value of an argument, or the zero value if it is missing.
func arg[T any](c *call, name string) T {
	v, _ := c.args[name].(T)
	return v
}

func message(_ context.Context, c *call) error {
	c.changed = new(false) // the event has the text
	return nil
}

func sleep(ctx context.Context, c *call) error {
	c.changed = new(false)
	if c.dry { // a dry run does not wait
		return nil
	}
	return c.pause(ctx, arg[time.Duration](c, "duration"))
}

func fail(_ context.Context, c *call) error {
	c.changed = new(false)
	return &host.Error{Code: diag.ExplicitFailure, Msg: arg[string](c, "text")}
}

func execute(ctx context.Context, c *call) error {
	p := host.Process{
		Args: texts(arg[[]any](c, "cmd")), Env: make(map[string]string),
		Dir: arg[string](c, "workdir"), Private: c.mask.Field("env") != nil,
	}
	for name, v := range arg[map[string]any](c, "env") {
		p.Env[name], _ = v.(string)
	}
	if arg[bool](c, "readOnly") {
		c.changed = new(false)
	}
	c.fields = map[string]any{"exitCode": nil}
	in, err := c.stream(ctx, "stdin")
	if err != nil {
		c.outcome, c.changed = notStarted, new(false)
		return err
	}
	defer in.close()
	p.Stdin, p.InputFile = in.text, in.file
	if in.reader != nil {
		p.Input = in.reader
	}
	exit, err := c.host.Exec(ctx, p)
	if exit.Started {
		c.fields["stdout"], c.fields["stderr"] = host.Decode(exit.Stdout), host.Decode(exit.Stderr)
	} else {
		c.outcome, c.changed = notStarted, new(false)
	}
	if _, failed := errors.AsType[*sourceError](err); failed && exit.Started {
		// The process got a part of its input, and was ended
		// (network.md, section 10.4).
		c.outcome = unknown
		return err
	}
	if exit.Code != nil {
		c.fields["exitCode"] = int64(*exit.Code)
	}
	if err == nil && !slices.Contains(arg[[]any](c, "okCodes"), c.fields["exitCode"]) {
		err = &host.Error{
			Code: diag.UnacceptedExitCode, Msg: fmt.Sprintf("%s ended with the exit code %d", p.Args[0], *exit.Code),
		}
	}
	if known, ok := errors.AsType[*host.Error](err); ok && hidesProgram(c.mask.Field("cmd")) {
		return &host.Error{Code: known.Code, Msg: eval.Hidden(known.Code)} // the text can name the program
	}
	return err
}

// hidesProgram reports whether the name of a program is sensitive.
func hidesProgram(cmd *ir.Mask) bool {
	return cmd != nil && (len(cmd.Elems) == 0 || cmd.Elems[0] != nil)
}

func texts(list []any) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i], _ = v.(string)
	}
	return out
}

func readFile(ctx context.Context, c *call) error {
	c.changed = new(false)
	text, err := c.host.ReadFile(ctx, arg[string](c, "path"))
	c.output = text
	return err
}

func writeFile(ctx context.Context, c *call) error {
	f := host.File{Path: arg[string](c, "path"), Private: c.mask.Field("content") != nil}
	_, isStream := c.args["content"].(rt.Stream)
	if !isStream {
		in, _ := c.stream(ctx, "content") // a value never fails
		f.Content = in.text
	}
	if v, ok := c.args["permissions"].(int64); ok {
		f.Permissions = new(int(v))
	}
	if c.dry && isStream { // a dry run reads no stream
		c.setChanged(rt.Unknown)
		return nil
	}
	if c.dry { // a dry run writes neither the file nor its backup
		return compareFile(ctx, c, f)
	}
	if backup, ok := c.args["backup"].(string); ok {
		same := func(old string) bool { return !isStream && old == f.Content }
		if err := keepOld(ctx, c.host, f, backup, same); err != nil {
			c.changed = new(false) // the file was not written
			return err
		}
	}
	if isStream {
		in, err := c.stream(ctx, "content")
		if err != nil {
			c.changed = new(false)
			return err
		}
		defer in.close()
		f.SourceFile, f.Source = in.file, in.reader
	}
	changed, err := c.host.WriteFile(ctx, f)
	if _, failed := errors.AsType[*sourceError](err); failed {
		c.changed = new(false) // the target stays as it was
		return err
	}
	if known, ok := errors.AsType[*host.Error](err); err == nil || ok && known.Code != diag.ConnectionLost {
		c.changed = &changed
	}
	return err
}

// compareFile is writefile in a dry run (operations.md, section 4.5). It
// writes nothing.
func compareFile(ctx context.Context, c *call, f host.File) error {
	c.changed = new(true)
	var diff *Diff
	if !f.Private && utf8.ValidString(f.Content) { // bytes have no diff
		diff = &Diff{After: f.Content}
	}
	defer func() { c.diff = diff }()
	info, found, err := c.host.Stat(ctx, f.Path)
	switch {
	case err != nil:
		diff = nil
		return err
	case !found:
		return nil
	case info.Kind != "file" && info.Kind != "link":
		diff = nil
		return &host.Error{Code: diag.WrongFileKind, Msg: f.Path + " is not a file"}
	}
	old, err := c.host.ReadFile(ctx, f.Path)
	switch known, _ := errors.AsType[*host.Error](err); {
	case err == nil:
	case known != nil && known.Code == diag.FileNotFound: // a link to nothing
		return nil
	case known != nil && known.Code == diag.NotText:
		diff = nil
		return nil
	default:
		diff = nil
		return err
	}
	if old != f.Content {
		if diff != nil {
			diff.Before = &old
		}
		return nil
	}
	diff = nil
	switch {
	case f.Permissions == nil:
		c.changed = new(false)
	case info.Kind == "link":
		c.changed, c.changedUnknown = nil, true
	default:
		c.changed = new(int(info.Permissions)&0o7777 != *f.Permissions)
	}
	return nil
}

// keepOld copies the content of a file that writefile is about to replace
// to the path backup (operations.md, section 4.2). The copy is written like
// any file, so a reader never sees a part of it. same tells whether the old
// content is the new one. The content of a stream is never the same, because
// the stream is read only once (network.md, section 10.4).
func keepOld(ctx context.Context, h host.Host, f host.File, backup string, same func(old string) bool) error {
	if backup == f.Path {
		return &host.Error{Code: diag.InvalidArgument, Msg: "the backup has the path of the file"}
	}
	info, found, err := h.Stat(ctx, f.Path)
	if err != nil || !found || info.Kind != "file" && info.Kind != "link" {
		return err // writefile reports what is wrong with the path
	}
	old, err := h.ReadFile(ctx, f.Path)
	if known, ok := errors.AsType[*host.Error](err); ok && known.Code == diag.FileNotFound {
		return nil // a link to nothing
	}
	if err != nil || same(old) {
		return err
	}
	// A copy is never written through a link: the link could lead to the
	// file itself, and then no old copy would remain.
	switch there, found, err := h.Stat(ctx, backup); {
	case err != nil:
		return err
	case found && there.Kind != "file":
		return &host.Error{Code: diag.WrongFileKind, Msg: "the backup " + backup + " is not a regular file"}
	}
	mode := 0o600 // the permissions of the target of a link are not known
	if info.Kind == "file" {
		mode = info.Permissions
	}
	_, err = h.WriteFile(ctx, host.File{Path: backup, Content: old, Permissions: &mode, Private: f.Private})
	return err
}

func stat(ctx context.Context, c *call) error {
	c.changed = new(false)
	info, found, err := c.host.Stat(ctx, arg[string](c, "path"))
	c.output = nil
	if found {
		c.output = record(info)
	}
	return err
}

func list(ctx context.Context, c *call) error {
	c.changed = new(false)
	entries, err := c.host.List(ctx, arg[string](c, "path"))
	kind := arg[string](c, "kind")
	out := make([]any, 0, len(entries))
	for _, e := range entries {
		if kind == "" || e.Kind == kind {
			out = append(out, record(e))
		}
	}
	c.output = out
	return err
}

func record(i host.Info) map[string]any {
	return map[string]any{
		"name": i.Name, "path": i.Path, "kind": i.Kind, "size": i.Size,
		"modified": i.Modified, "permissions": int64(i.Permissions),
	}
}
