// Package ssh provides godexer commands that run programs and write files on
// a remote host over SSH.
package ssh

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"strings"
	"time"

	"al.essio.dev/pkg/shellescape"
	"github.com/go-extras/errors"
	"golang.org/x/crypto/ssh"

	"github.com/go-extras/godexer"
)

var TimeSleep = time.Sleep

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
	godexer.BaseCommand
	sshClient      *ssh.Client
	stdout         io.Writer
	stderr         io.Writer
	Cmd            []string
	CmdRedact      string
	Variable       string
	AllowFail      bool
	OnEachFailure  []json.RawMessage
	OnFinalFailure []json.RawMessage
	Env            map[string]string

	// the following parameters will allow retrying the command
	Attempts int // if 0 or 1, no retry
	Delay    int // seconds
}

func NewSSHExecCommand(sshClient *ssh.Client, stdout, stderr io.Writer) func(ectx *godexer.ExecutorContext) godexer.Command {
	return func(ectx *godexer.ExecutorContext) godexer.Command {
		return &ExecCommand{
			sshClient: sshClient,
			stdout:    stdout,
			stderr:    stderr,
			BaseCommand: godexer.BaseCommand{
				Ectx: ectx,
			},
		}
	}
}

func (r *ExecCommand) Execute(variables map[string]any) error {
	if r.Ectx.Executor == nil {
		return errors.Errorf("this command must be run from the executor")
	}

	for attempts := r.Attempts; ; attempts-- {
		started, err := r.executeOnce(variables)
		if err == nil || !started {
			return err
		}

		r.Ectx.Logger.Infof("Got an error and attempts = %d", attempts)

		// The connection or the process is gone on purpose, failure handlers must not run.
		if ctxErr := context.Cause(r.Ectx.Context()); ctxErr != nil {
			return ctxErr
		}

		r.onFailure("OnEachFailure", r.OnEachFailure, variables)

		if attempts <= 1 {
			r.onFailure("OnFinalFailure", r.OnFinalFailure, variables)
			return err
		}

		if _, ok := err.(*ssh.ExitError); !ok {
			return err
		}

		r.Ectx.Logger.Infof("Got execution failure, will retry (attempts left %d)", attempts-1)
		if err := godexer.SleepContext(r.Ectx.Context(), time.Duration(r.Delay)*time.Second, TimeSleep); err != nil {
			return err
		}
	}
}

// executeOnce runs the command once. The started result tells whether
// the remote side was asked to run it, that is, whether err comes from the command.
func (r *ExecCommand) executeOnce(variables map[string]any) (started bool, err error) {
	cmd, err := r.prepareCommand(variables)
	if err != nil {
		return false, err
	}

	r.printCommand(cmd, variables)

	session, err := r.createSession()
	if err != nil {
		return false, err
	}
	defer session.Close()

	var buf godexer.Buffer
	r.setupSessionIO(session, &buf)

	if err := r.setEnvironment(session, variables); err != nil {
		return false, err
	}

	return true, r.runCommand(session, cmd, &buf, variables)
}

// Validate checks the failure handler commands.
func (r *ExecCommand) Validate() error {
	return stderrors.Join(
		r.Ectx.Executor.ValidateCommands(r.OnEachFailure),
		r.Ectx.Executor.ValidateCommands(r.OnFinalFailure),
	)
}

func (r *ExecCommand) prepareCommand(variables map[string]any) (string, error) {
	var cmds []string
	for _, v := range r.Cmd {
		cmds = append(cmds, godexer.MaybeEvalValue(v, variables).(string))
	}

	cmd := escapeArgs(cmds)
	if len(cmd) == 0 {
		return "", errors.Errorf("command %q is empty", r.StepName)
	}

	return cmd, nil
}

func (r *ExecCommand) printCommand(cmd string, variables map[string]any) {
	addr := r.sshClient.RemoteAddr().String()
	switch r.CmdRedact {
	case "":
		fmt.Fprintf(r.stdout, "%s$ %s\n", addr, cmd)
	case "-":
		fmt.Fprintf(r.stdout, "%s$ %s\n", addr, "[command redacted]")
	default:
		cmdRedact, ok := godexer.MaybeEvalValue(r.CmdRedact, variables).(string)
		if !ok {
			cmdRedact = "[invalid redact value]"
		}
		fmt.Fprintf(r.stdout, "%s$ %s\n", addr, cmdRedact)
	}
}

func (r *ExecCommand) createSession() (*ssh.Session, error) {
	session, err := r.sshClient.NewSession()
	if err != nil {
		return nil, errors.Wrap(err, "unable to get ssh session")
	}

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,     // disable echoing
		ssh.TTY_OP_ISPEED: 14400, // input speed = 14.4kbaud
		ssh.TTY_OP_OSPEED: 14400, // output speed = 14.4kbaud
	}

	if err := session.RequestPty("xterm", 80, 40, modes); err != nil {
		return nil, errors.Wrap(err, "failed to request pty")
	}

	return session, nil
}

func (r *ExecCommand) setupSessionIO(session *ssh.Session, buf *godexer.Buffer) {
	if r.Variable == "" {
		session.Stdout = r.Ectx.Stdout
		session.Stderr = r.Ectx.Stderr
	} else {
		session.Stdout = godexer.NewCombinedWriter([]io.Writer{r.Ectx.Stdout, buf})
		session.Stderr = godexer.NewCombinedWriter([]io.Writer{r.Ectx.Stderr, buf})
	}
}

func (r *ExecCommand) setEnvironment(session *ssh.Session, variables map[string]any) error {
	if r.Env == nil {
		return nil
	}

	for k, v := range r.Env {
		if err := session.Setenv(k, godexer.MaybeEvalValue(v, variables).(string)); err != nil {
			return errors.Wrap(err, "failed to set ssh environment variable")
		}
	}
	return nil
}

func (r *ExecCommand) runCommand(session *ssh.Session, cmd string, buf *godexer.Buffer, variables map[string]any) error {
	if err := session.Start(cmd); err != nil {
		return err
	}

	// Closing the session unblocks Wait. Not every server supports signals.
	stop := context.AfterFunc(r.Ectx.Context(), func() {
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
	})
	err := session.Wait()
	stop()

	if r.Variable != "" {
		variables[r.Variable] = buf.String()
	}

	if !r.AllowFail {
		return err
	}

	if err == nil {
		variables[r.StepName+"_exit_status"] = 0
		return nil
	}

	// AllowFail covers the exit status of the command, not a lost connection.
	exitError, ok := err.(*ssh.ExitError)
	if !ok {
		return err
	}
	variables[r.StepName+"_exit_status"] = exitError.ExitStatus()
	return nil
}

// onFailure runs failure handler commands. Their own errors are only logged.
func (r *ExecCommand) onFailure(name string, commands []json.RawMessage, variables map[string]any) {
	if commands == nil {
		return
	}
	if err := r.runCommands(commands, variables); err != nil {
		r.Ectx.Logger.Errorf("Got an error when running %s: %+v", name, err)
	}
}

func (r *ExecCommand) runCommands(commands []json.RawMessage, variables map[string]any) error {
	cmdScriptObj := struct {
		Commands any `json:"commands"`
	}{}
	cmdScriptObj.Commands = commands
	script, err := json.Marshal(cmdScriptObj)
	if err != nil {
		return errors.Wrap(err, "cannot marshal commands script")
	}

	e, err := r.Ectx.Executor.WithScenario(string(script))
	if err != nil {
		return errors.Wrap(err, "cannot load child executor")
	}

	return e.Execute(variables)
}
