package host

import (
	"cmp"
	"context"
	"io"
	"strings"

	"github.com/go-extras/godexer/diag"
)

// sudo is the machine of another session, as another user (sessions.md,
// section 4.3).
type sudo struct {
	posix
	via      Machine
	user     string
	password string // "" if sudo must not ask
}

func openSudo(ctx context.Context, s Settings) (Machine, error) {
	out := &sudo{via: s.Via, user: setting[string](s, "user"), password: setting[string](s, "password")}
	out.posix = posix{run: out.exec, refused: notElevated}
	if out.password == "" {
		return out, nil
	}
	// With a wrong password sudo asks again and reads the next lines as
	// further passwords. Here it finds the end of the input, so a wrong
	// password counts once.
	exit, err := out.via.Exec(ctx, Process{Args: out.command("true"), Stdin: out.password + "\n"})
	if err != nil {
		return nil, err
	}
	if *exit.Code != 0 {
		return nil, notElevated(exit)
	}
	return out, nil
}

// command returns the command line that runs a program as the other user.
func (m *sudo) command(args ...string) []string {
	out := []string{"sudo", "-n"}
	if m.password != "" {
		out = []string{"sudo", "-S", "-p", ""}
	}
	return append(append(out, "-u", m.user, "--"), args...)
}

func (m *sudo) exec(ctx context.Context, args []string, input io.Reader, output io.Writer) (Exit, error) {
	if m.password != "" {
		// If sudo does not ask, the script skips this line.
		input = io.MultiReader(strings.NewReader(m.password+"\n"), input)
	}
	return m.via.Exec(ctx, Process{Args: m.command(args...), Input: input, Output: output})
}

func notElevated(raw Exit) error {
	return &Error{Code: diag.ElevationFailed, Msg: cmp.Or(lastLine(Decode(raw.Stderr)), "sudo did not run the operation")}
}

// Name implements Machine.
func (m *sudo) Name() string {
	return strings.Join([]string{m.user, "on", m.via.Name()}, " ")
}

// Alive implements Machine.
func (m *sudo) Alive() bool { return m.via.Alive() }

// Close implements Machine. The session has no connection of its own.
func (*sudo) Close() error { return nil }
