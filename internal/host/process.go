package host

import (
	"cmp"
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
)

// stopGrace is how long a canceled process has to end. After that it is
// killed, and its children have the same time to close its output.
const stopGrace = 2 * time.Second

// Exec implements Host.
func (Local) Exec(ctx context.Context, p Process) (Exit, error) {
	env := os.Environ()
	for _, name := range slices.Sorted(maps.Keys(p.Env)) {
		env = append(env, name+"="+p.Env[name])
	}
	if info, err := os.Stat(cmp.Or(p.Dir, ".")); err != nil {
		return Exit{}, &Error{Code: diag.StartFailed, Msg: "the working directory cannot be used: " + err.Error()}
	} else if !info.IsDir() {
		return Exit{}, &Error{Code: diag.StartFailed, Msg: "the working directory " + p.Dir + " is not a directory"}
	}
	program, ok := findProgram(p, env)
	if !ok {
		return Exit{}, &Error{Code: diag.ProgramNotFound, Msg: "no program " + p.Args[0]}
	}
	var stdout, stderr buffer
	cmd := &exec.Cmd{
		Path: program, Args: p.Args, Env: env, Dir: p.Dir,
		Stdin: strings.NewReader(p.Stdin), Stdout: &stdout, Stderr: &stderr,
	}
	if err := cmd.Start(); err != nil {
		return Exit{}, &Error{Code: diag.StartFailed, Msg: err.Error()}
	}
	ended, canceled := wait(ctx, cmd)

	out := Exit{Started: true, Stdout: stdout.text(), Stderr: stderr.text()}
	if ended && cmd.ProcessState.Exited() {
		out.Code = new(cmd.ProcessState.ExitCode())
	}
	switch {
	case canceled:
		return out, context.Cause(ctx)
	case out.Code != nil:
		return out, nil
	}
	return out, &Error{Code: diag.EndedBySignal, Msg: p.Args[0] + " was ended: " + cmd.ProcessState.String()}
}

// findProgram searches the directories of PATH in the environment of the
// new process.
func findProgram(p Process, env []string) (string, bool) {
	name := p.Args[0]
	if filepath.Base(name) != name {
		path := name
		if !filepath.IsAbs(path) {
			path = filepath.Join(p.Dir, path)
		}
		_, err := os.Stat(path)
		return name, err == nil
	}
	path := ""
	for _, v := range env {
		if key, value, _ := strings.Cut(v, "="); key == "PATH" {
			path = value
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if !filepath.IsAbs(dir) {
			continue
		}
		if found, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return found, true
		}
	}
	return "", false
}

// wait waits until the process has ended and its output was read. If ctx is
// done before that, the operation is canceled: wait asks the process to end,
// and then kills it. ended is false if its output is still open after that.
func wait(ctx context.Context, cmd *exec.Cmd) (ended, canceled bool) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cmd.Wait() // ProcessState says how the process ended
	}()
	select {
	case <-done:
		return true, false
	case <-ctx.Done():
	}
	for _, stop := range []func(*os.Process) error{interrupt, (*os.Process).Kill} {
		_ = stop(cmd.Process)
		select {
		case <-done:
			return true, true
		case <-time.After(stopGrace):
		}
	}
	return false, true
}

// buffer collects output. It can be read while a process that does not end
// still writes to it.
type buffer struct {
	mu   sync.Mutex
	data strings.Builder
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(p)
}

// text decodes the output.
func (b *buffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return decode(b.data.String())
}

// decode replaces what is not valid UTF-8 like the decoder of the WHATWG
// Encoding Standard (portability.md, section 2.6): the longest start of a
// character counts as one error, and any other byte too.
func decode(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			n = broken(s)
		}
		b.WriteRune(r)
		s = s[n:]
	}
	return b.String()
}

// broken returns the length of the start of a character that s begins with.
// s does not begin with a complete character.
func broken(s string) int {
	low, high := byte(0x80), byte(0xBF)
	switch s[0] {
	case 0xE0:
		low = 0xA0
	case 0xED:
		high = 0x9F
	case 0xF0:
		low = 0x90
	case 0xF4:
		high = 0x8F
	}
	if s[0] < 0xE0 || s[0] > 0xF4 || len(s) < 2 || s[1] < low || s[1] > high {
		return 1
	}
	if s[0] < 0xF0 || len(s) < 3 || s[2] < 0x80 || s[2] > 0xBF {
		return 2
	}
	return 3
}
