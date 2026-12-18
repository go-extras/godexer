package godexer

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"al.essio.dev/pkg/shellescape"
	"github.com/go-extras/errors"
)

var ExecCommandFn = exec.Command

//nolint:gochecknoinits // init is used for automatic command registration
func init() {
	RegisterCommand("", NewExecCommand) // default command
	RegisterCommand("exec", NewExecCommand)
}

func escapeArgs(args []string) (result string) {
	if len(args) == 0 {
		return result
	}

	var escaped []string
	for _, s := range args {
		escaped = append(escaped, shellescape.Quote(s))
	}
	return strings.Join(escaped, " ")
}

type ExecCommand struct {
	BaseCommand
	Cmd       []string
	Variable  string
	AllowFail bool
	Env       []string

	// the following parameters will allow retrying the command
	Attempts int // if 0 or 1, no retry
	Delay    int // seconds
}

func NewExecCommand(ectx *ExecutorContext) Command {
	return &ExecCommand{
		BaseCommand: BaseCommand{
			Ectx: ectx,
		},
	}
}

func (r *ExecCommand) Execute(variables map[string]any) error {
	if len(r.Cmd) == 0 {
		return errors.Errorf("command %q is empty", r.StepName)
	}

	for attempts := r.Attempts; ; attempts-- {
		err := r.executeOnce(variables)
		if err == nil {
			return nil
		}

		r.Ectx.Logger.Infof("Got an error and attempts = %d", attempts)

		var exitErr *exec.ExitError
		if attempts <= 1 || !errors.As(err, &exitErr) {
			return err
		}

		r.Ectx.Logger.Infof("Got execution failure, will retry (attempts left %d)", attempts-1)
		if err := SleepContext(r.Ectx.Context(), time.Duration(r.Delay)*time.Second, TimeSleep); err != nil {
			return err
		}
	}
}

func (r *ExecCommand) executeOnce(variables map[string]any) error {
	cmds := make([]string, 0, len(r.Cmd))
	for _, v := range r.Cmd {
		cmds = append(cmds, MaybeEvalValue(v, variables).(string))
	}

	r.Ectx.Logger.Info(strings.TrimSpace(fmt.Sprintf("Executing: %s %s", cmds[0], escapeArgs(cmds[1:]))))

	cmd := ExecCommandFn(cmds[0], cmds[1:]...)

	var buf Buffer
	if r.Variable == "" {
		cmd.Stdout = r.Ectx.Stdout
		cmd.Stderr = r.Ectx.Stderr
	} else {
		cmd.Stdout = NewCombinedWriter([]io.Writer{
			r.Ectx.Stdout,
			&buf,
		})
		cmd.Stderr = NewCombinedWriter([]io.Writer{
			r.Ectx.Stderr,
			&buf,
		})
	}

	cmd.Env = append(cmd.Env, r.Env...)

	err := runCmd(r.Ectx.Context(), cmd)

	if r.Variable != "" {
		variables[r.Variable] = buf.String()
	}

	if r.AllowFail {
		var exitError *exec.ExitError
		switch {
		case err == nil:
			variables[r.StepName+"_exit_status"] = 0
		case errors.As(err, &exitError):
			variables[r.StepName+"_exit_status"] = exitError.ExitCode()
			err = nil
		}
	}

	return err
}

// killGracePeriod limits how long runCmd waits for the output of a killed process.
// Its children may survive and keep the output open.
const killGracePeriod = 2 * time.Second

// runCmd runs cmd and kills it when ctx is done.
func runCmd(ctx context.Context, cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}

	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(killGracePeriod):
	}

	return context.Cause(ctx)
}
