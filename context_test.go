package godexer_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer"
	"github.com/go-extras/godexer/internal/logger"
)

func newContextTestExecutor(c *qt.C, scenario string, stdout *bytes.Buffer) *godexer.Executor {
	ex, err := godexer.NewWithScenario(scenario,
		godexer.WithDefaultEvaluatorFunctions(),
		godexer.WithLogger(&logger.Logger{}),
		godexer.WithStdout(stdout),
		godexer.WithStderr(&bytes.Buffer{}),
	)
	c.Assert(err, qt.IsNil)
	return ex
}

func TestExecuteContext_StopsRunningCommand(t *testing.T) {
	tests := []struct {
		name     string
		scenario string
	}{
		{name: "exec", scenario: `commands: [{type: exec, cmd: [sleep, "30"]}]`},
		{name: "exec with surviving child", scenario: `commands: [{type: exec, variable: out, cmd: [sh, -c, "sleep 8; true"]}]`},
		{name: "sleep", scenario: `commands: [{type: sleep, seconds: 30}]`},
		{name: "retry delay", scenario: `commands: [{type: exec, cmd: ["false"], attempts: 2, delay: 30}]`},
		{name: "nested", scenario: `commands: [{type: foreach, iterable: [1], commands: [{type: commands, commands: [{type: sleep, seconds: 30}]}]}]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			ex := newContextTestExecutor(c, tt.scenario, &bytes.Buffer{})

			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			start := time.Now()
			err := ex.ExecuteContext(ctx, make(map[string]any))

			c.Assert(err, qt.ErrorIs, context.DeadlineExceeded)
			c.Assert(time.Since(start) < 5*time.Second, qt.IsTrue)
		})
	}
}

func TestExecuteContext_DoesNotStartCommandsWhenDone(t *testing.T) {
	c := qt.New(t)
	ex := newContextTestExecutor(c, `commands: [{type: variable, variable: ran, value: true}]`, &bytes.Buffer{})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	vars := make(map[string]any)

	c.Assert(ex.ExecuteContext(ctx, vars), qt.ErrorIs, context.Canceled)
	_, ran := vars["ran"]
	c.Assert(ran, qt.IsFalse)

	// The canceled context must not stick to the executor.
	c.Assert(ex.Execute(vars), qt.IsNil)
	c.Assert(vars["ran"], qt.Equals, true)
}

func TestExecute_IsRepeatable(t *testing.T) {
	t.Run("retries are not used up by the first run", func(t *testing.T) {
		c := qt.New(t)
		var stdout bytes.Buffer
		ex := newContextTestExecutor(c, `commands: [{type: exec, cmd: [sh, -c, "printf x; exit 1"], attempts: 2}]`, &stdout)

		for range 2 {
			stdout.Reset()
			c.Assert(ex.Execute(make(map[string]any)), qt.ErrorMatches, ".*exit status 1")
			c.Assert(stdout.String(), qt.Equals, "xx")
		}
	})

	t.Run("nested foreach runs its commands once per item", func(t *testing.T) {
		c := qt.New(t)
		var stdout bytes.Buffer
		ex := newContextTestExecutor(c, `
commands:
  - type: foreach
    iterable: [a, b, c]
    commands:
      - type: foreach
        iterable: [1]
        commands: [{type: exec, cmd: [printf, x]}]
`, &stdout)

		c.Assert(ex.Execute(make(map[string]any)), qt.IsNil)
		c.Assert(stdout.String(), qt.Equals, "xxx")
	})
}

func TestDefaultEvaluatorFunctions_RejectWrongTypes(t *testing.T) {
	for _, requires := range []string{`strlen(n) > 0`, `shell_escape(n) == ''`} {
		t.Run(requires, func(t *testing.T) {
			c := qt.New(t)
			ex := newContextTestExecutor(c, `commands: [{type: message, requires: "`+requires+`"}]`, &bytes.Buffer{})

			err := ex.Execute(map[string]any{"n": 3})
			c.Assert(err, qt.ErrorMatches, ".*argument must be a string, got .*")
		})
	}
}
