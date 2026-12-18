package ssh_test

import (
	"bytes"
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"
	"golang.org/x/crypto/ssh"

	"github.com/go-extras/godexer"
	"github.com/go-extras/godexer/internal/logger"
	"github.com/go-extras/godexer/internal/testutils"
	sshexec "github.com/go-extras/godexer/ssh"
)

func newSSHExecutor(c *qt.C, scenario string, handler testutils.HandlerFunc, chHandler testutils.HandlerChFunc) *godexer.Executor {
	signer, err := testutils.MakeSigner(key)
	c.Assert(err, qt.IsNil)
	server := testutils.NewServer(signer, handler, chHandler)
	go server.Start()
	c.Cleanup(func() { server.Stop() })

	config, err := testutils.GetClientConfig("testuser", key)
	c.Assert(err, qt.IsNil)
	client, err := testutils.CreateConn("127.0.0.1", fmt.Sprintf("%d", server.Addr().Port), config)
	c.Assert(err, qt.IsNil)
	c.Cleanup(func() { client.Close() })

	cmds := godexer.GetRegisteredCommands()
	cmds["ssh_exec"] = sshexec.NewSSHExecCommand(client, &bytes.Buffer{}, &bytes.Buffer{})
	ex, err := godexer.NewWithScenario(scenario,
		godexer.WithCommandTypes(cmds),
		godexer.WithStdout(&bytes.Buffer{}),
		godexer.WithStderr(&bytes.Buffer{}),
		godexer.WithLogger(&logger.Logger{}),
	)
	c.Assert(err, qt.IsNil)
	return ex
}

func TestSSHExec_AllowFailDoesNotHideLostSession(t *testing.T) {
	c := qt.New(t)
	ex := newSSHExecutor(c, `commands: [{type: ssh_exec, stepName: s, cmd: [x], allowFail: true}]`, nil,
		func(_ string, ch ssh.Channel) error { return ch.Close() })

	vars := make(map[string]any)
	err := ex.Execute(vars)

	var missing *ssh.ExitMissingError
	c.Assert(err, qt.ErrorAs, &missing)
	_, ok := vars["s_exit_status"]
	c.Assert(ok, qt.IsFalse)
}

func TestSSHExec_RetriesAreRepeatable(t *testing.T) {
	c := qt.New(t)
	var calls atomic.Int32
	ex := newSSHExecutor(c, `commands: [{type: ssh_exec, cmd: [x], attempts: 3}]`,
		func(string) ([]byte, uint32, bool) { calls.Add(1); return nil, 1, true }, nil)

	for range 2 {
		calls.Store(0)
		c.Assert(ex.Execute(make(map[string]any)), qt.IsNotNil)
		c.Assert(calls.Load(), qt.Equals, int32(3))
	}
}

func TestSSHExec_StopsWhenContextIsDone(t *testing.T) {
	c := qt.New(t)
	ex := newSSHExecutor(c, `
commands:
  - type: ssh_exec
    cmd: [x]
    attempts: 3
    onEachFailure: [{type: variable, variable: handled, value: true}]
`, nil, func(string, ssh.Channel) error { return nil }) // never exits

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	vars := make(map[string]any)
	start := time.Now()

	c.Assert(ex.ExecuteContext(ctx, vars), qt.ErrorIs, context.DeadlineExceeded)
	c.Assert(time.Since(start) < 5*time.Second, qt.IsTrue)
	_, handled := vars["handled"]
	c.Assert(handled, qt.IsFalse)
}
