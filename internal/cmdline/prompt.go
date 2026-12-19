package cmdline

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"golang.org/x/term"

	"github.com/go-extras/godexer/internal/ir"
)

// Terminal returns a function that asks a person for a secret on the
// terminal without showing what they type, or nil if the standard input is
// not a terminal. The question goes to w.
func Terminal(w io.Writer) func(n *ir.Need) (string, error) {
	stdin := int(os.Stdin.Fd())
	if !term.IsTerminal(stdin) {
		return nil
	}
	return func(n *ir.Need) (string, error) {
		fmt.Fprintf(w, "The secret %s (%s): ", n.Var.Name, n.Var.Type)
		value, err := term.ReadPassword(stdin)
		fmt.Fprintln(w)
		return string(value), err
	}
}

// RunProgram runs the program of a secret source with an empty input. What
// it writes to its standard error is not shown: it can contain the secret.
func RunProgram(args []string) ([]byte, error) {
	return RunProgramContext(context.Background())(args)
}

// RunProgramContext returns RunProgram that kills the program at the end of
// ctx.
func RunProgramContext(ctx context.Context) func(args []string) ([]byte, error) {
	return func(args []string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...) //nolint:gosec // the manifest or the option names the program
		cmd.WaitDelay = time.Second                           // a child of the program can keep the output open
		return cmd.Output()
	}
}
