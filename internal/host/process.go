package host

import (
	"cmp"
	"context"
	"io"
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
	cmd := &exec.Cmd{Path: program, Args: p.Args, Env: env, Dir: p.Dir}
	var input io.Reader = strings.NewReader(p.Stdin)
	switch {
	case p.InputFile != "":
		f, err := openLocal(p.InputFile)
		if err != nil {
			return Exit{}, err
		}
		defer f.Close()
		input = f // the process reads it itself
	case p.Input != nil:
		input = p.Input
	}
	s, err := start(cmd, input, p.Output)
	if err != nil {
		return Exit{}, &Error{Code: diag.StartFailed, Msg: err.Error()}
	}
	ended, canceled := s.wait(ctx)

	out := Exit{Started: true, Stdout: s.stdout.text(), Stderr: s.stderr.text()}
	if ended && cmd.ProcessState.Exited() {
		out.Code = new(cmd.ProcessState.ExitCode())
	}
	switch {
	case canceled:
		return out, context.Cause(ctx)
	case s.input != nil && s.input.failure() != nil:
		return out, s.input.failure()
	case cmp.Or(s.lost[0], s.lost[1]) != nil:
		return out, &Error{
			Code: diag.OperationFailed, Msg: "the output cannot be read: " + cmp.Or(s.lost[0], s.lost[1]).Error(),
		}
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
		if !filepath.IsAbs(path) && p.Dir != "" {
			path = within(p.Dir, path)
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
		found, err := exec.LookPath(within(dir, name))
		if err != nil {
			continue
		}
		if info, err := os.Stat(found); err == nil && info.Mode().IsRegular() {
			return found, true
		}
	}
	return "", false
}

// within joins paths like the system does. filepath.Join would remove a ".."
// that can follow a symbolic link.
func within(dir, path string) string { return dir + string(filepath.Separator) + path }

// process is a program that runs.
type process struct {
	cmd            *exec.Cmd
	stdout, stderr buffer
	lost           [2]error // why the rest of the output could not be read
	pipes          []io.Closer
	done           chan struct{} // closed when it ended and its output was read
	// input is the input that the engine passes on, or nil if the process
	// reads a file itself.
	input *watched
}

// start starts a program. input is its standard input; a file is given to
// the program itself. output gets the standard output if it is not nil.
func start(cmd *exec.Cmd, input io.Reader, output io.Writer) (*process, error) {
	p := &process{cmd: cmd, done: make(chan struct{})}
	var in io.WriteCloser
	var errIn error
	if f, ok := input.(*os.File); ok {
		cmd.Stdin = f
	} else {
		in, errIn = cmd.StdinPipe()
	}
	stdout, errOut := cmd.StdoutPipe()
	stderr, errErr := cmd.StderrPipe()
	if err := cmp.Or(errIn, errOut, errErr); err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p.pipes = []io.Closer{stdout, stderr}
	if in != nil {
		p.pipes = append(p.pipes, in)
		p.input = &watched{r: input}
		go func() {
			_, _ = io.Copy(in, p.input) // the program can end without reading it
			_ = in.Close()
			if p.input.failure() != nil { // a process that got a part of its input is ended
				_ = cmd.Process.Kill()
			}
		}()
	}
	var out io.Writer = &p.stdout
	if output != nil {
		out = output
	}
	var reading sync.WaitGroup
	reading.Go(func() { _, p.lost[0] = io.Copy(out, stdout) })
	reading.Go(func() { _, p.lost[1] = io.Copy(&p.stderr, stderr) })
	go func() {
		defer close(p.done)
		reading.Wait()
		_ = cmd.Wait() // ProcessState says how the process ended
	}()
	return p, nil
}

// wait waits until the process has ended and its output was read. If ctx is
// done before that, the operation is canceled: wait asks the process to end,
// and then kills it. ended is false if its output is still open after that;
// wait then closes it.
func (p *process) wait(ctx context.Context) (ended, canceled bool) {
	select {
	case <-p.done:
		return true, ctx.Err() != nil
	case <-ctx.Done():
	}
	for _, stop := range []func(*os.Process) error{interrupt, (*os.Process).Kill} {
		_ = stop(p.cmd.Process)
		select {
		case <-p.done:
			return true, true
		case <-time.After(stopGrace):
		}
	}
	for _, pipe := range p.pipes {
		_ = pipe.Close()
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

func (b *buffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

// Decode returns the text of the output of a process. It replaces what is not valid UTF-8 like the decoder of the WHATWG
// Encoding Standard (portability.md, section 2.6): the longest start of a
// character counts as one error, and any other byte too.
func Decode(s string) string {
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
