package engine

import (
	"context"
	"errors"
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// The states of a step in a dry run that was not performed in full
// (dry-run.md, section 4).
const (
	statePlanned = "planned"
	stateUnknown = "unknown"
)

type leftOutKey struct{}

// afterLeftOut marks the steps that follow a step in the state planned or
// unknown (dry-run.md, section 6).
func afterLeftOut(ctx context.Context) context.Context {
	if followsLeftOut(ctx) {
		return ctx
	}
	return context.WithValue(ctx, leftOutKey{}, true)
}

func followsLeftOut(ctx context.Context) bool {
	v, _ := ctx.Value(leftOutKey{}).(bool)
	return v
}

// unknownStep makes res the result of a step in the state unknown and
// reports it with one event (dry-run.md, sections 4 and 9.1).
func (r *run) unknownStep(ev *Event, res *result) {
	*res = result{status: success, outcome: completed, state: stateUnknown, changedUnknown: true, output: rt.Unknown}
	ev.Kind, ev.State, ev.Description, ev.Args = Finished, stateUnknown, "", nil
	ev.Result = nil
	r.report(ev)
}

// The ways in which a dry run treats an operation (dry-run.md, section 2).
const (
	performed = iota // as in a run
	compared         // in its form for a dry run
	leftOut          // not at all
)

// dryMode tells how a dry run treats an operation with these arguments.
func dryMode(cmd *contract.Command, args map[string]any) int {
	readOnly, _ := args["readOnly"].(bool)
	switch {
	case cmd.Planning == "true" && cmd.Applies:
		return compared
	case cmd.Planning == "true", cmd.Planning == "conditional" && readOnly:
		return performed
	}
	return leftOut
}

// leaveOut makes res the result of an operation that a dry run left out
// (dry-run.md, section 5.1). changedWhen and output are evaluated later.
func leaveOut(cmd *contract.Command, args map[string]any, res *result) {
	*res = result{status: success, outcome: completed, attempts: 1, state: statePlanned, output: rt.Missing}
	res.fields = make(map[string]any)
	for _, f := range cmd.Result {
		res.unknownFields = append(res.unknownFields, f.Name)
	}
	if cmd.Output != nil {
		res.output = rt.Unknown
	}
	switch mode := dryMode(cmd, args); {
	case mode == performed:
		res.changed = new(false)
	case slices.Contains(changedNull, cmd.Name):
	default:
		res.changedUnknown = true
	}
}

// changedNull has the operations whose changed is null after every success
// that the author does not judge (dry-run.md, section 5.1).
var changedNull = []string{"exec", "http.post", "http.put", "http.patch", "http.delete", "http.upload"}

// passes tells whether a dry run goes on after the failure of an operation
// (dry-run.md, section 6). An operation works on a machine if it has a
// receiver or reads a stream.
func passes(ctx context.Context, cmd *contract.Command, err error) bool {
	if !followsLeftOut(ctx) || cmd == nil {
		return false
	}
	if cmd.Interface == "" && !slices.ContainsFunc(cmd.Args, func(a *contract.CommandArg) bool { return a.Type.Has(types.Stream) }) {
		return false
	}
	failure, ok := errors.AsType[*eval.Error](err)
	return ok && failure.Code != diag.Canceled
}
