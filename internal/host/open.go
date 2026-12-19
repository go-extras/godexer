package host

import (
	"context"

	"github.com/go-extras/godexer/diag"
)

// Settings says how to open a session (spec/sessions.md, section 4).
type Settings struct {
	Type   string // of the session: ssh or sudo
	Values map[string]any
	Via    Machine // the machine to work through, or nil
}

// setting returns the value of a setting, or the zero value.
func setting[T any](s Settings, name string) T {
	v, _ := s.Values[name].(T)
	return v
}

// Open opens a session. If it cannot, the error is an *Error or the cause of
// the cancellation of ctx.
func Open(ctx context.Context, s Settings) (Machine, error) {
	switch s.Type {
	case "ssh":
		return openSSH(ctx, s)
	case "sudo":
		return openSudo(ctx, s)
	}
	return nil, &Error{Code: diag.OperationFailed, Msg: "no session type " + s.Type}
}
