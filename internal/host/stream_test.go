//go:build unix

package host_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

// failing gives some bytes and then fails, as a source can during a read.
type failing struct {
	text string
	err  error
}

func (f *failing) Read(p []byte) (int, error) {
	if f.text == "" {
		return 0, f.err
	}
	n := copy(p, f.text)
	f.text = f.text[n:]
	return n, nil
}

var errSource = &host.Error{Code: diag.ConnectionLost, Msg: "the source went away"}

func TestOpenFile(t *testing.T) { onEach(t, testOpenFile) }

func testOpenFile(t *testing.T, m host.Machine) {
	dir := t.TempDir()
	binary := "\x00\xff\x7fELF\n\r\n" + strings.Repeat("x", 100_000)
	write(t, dir+"/binary", binary, 0o644)
	write(t, dir+"/secret", "x", 0)
	if err := syscall.Mkfifo(dir+"/pipe", 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		path string
		want string
		code string
		root bool // the test needs a user who is not root
	}{
		{name: "bytes", path: "binary", want: binary},
		{name: "nothing", path: "nope", code: diag.FileNotFound},
		{name: "a directory", path: "", code: diag.WrongFileKind},
		{name: "a pipe", path: "pipe", code: diag.WrongFileKind},
		{name: "without permission", path: "secret", code: diag.PermissionDenied, root: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.root && os.Getuid() == 0 {
				t.Skip("root may do everything")
			}
			c := qt.New(t)
			r, err := m.OpenFile(t.Context(), dir+"/"+tt.path)
			var data []byte
			if err == nil {
				data, err = io.ReadAll(r)
				c.Assert(r.Close(), qt.IsNil)
			}
			c.Assert(code(err), qt.Equals, tt.code)
			if tt.code == "" {
				c.Assert(string(data), qt.Equals, tt.want)
			}
		})
	}
}

func TestWriteStream(t *testing.T) { onEach(t, testWriteStream) }

func testWriteStream(t *testing.T, m host.Machine) {
	mode := func(m int) *int { return &m }
	tests := []struct {
		name    string
		file    host.File // the paths are relative to the directory of the test
		changed bool
		want    string // the content of "old" afterwards
		mode    os.FileMode
		code    string
	}{
		{name: "new content", file: host.File{Path: "old", Source: strings.NewReader("\x00new")}, changed: true, want: "\x00new", mode: 0o640},
		{name: "the same content", file: host.File{Path: "old", Source: strings.NewReader("old")}, want: "old", mode: 0o640},
		{name: "the same content with other permissions", file: host.File{Path: "old", Source: strings.NewReader("old"), Permissions: mode(0o600)}, changed: true, want: "old", mode: 0o600},
		{name: "a longer content", file: host.File{Path: "old", Source: strings.NewReader("old and more")}, changed: true, want: "old and more", mode: 0o640},
		{name: "a file of the machine", file: host.File{Path: "old", SourceFile: "source"}, changed: true, want: "from the machine", mode: 0o640},
		{name: "the same file of the machine", file: host.File{Path: "old", SourceFile: "same"}, want: "old", mode: 0o640},
		{name: "a new file", file: host.File{Path: "new", Source: strings.NewReader("a"), Permissions: mode(0o755)}, changed: true, want: "old", mode: 0o640},
		{name: "a source that fails", file: host.File{Path: "old", Source: &failing{text: "part", err: errSource}}, want: "old", mode: 0o640, code: diag.ConnectionLost},
		{name: "a file of the machine that does not exist", file: host.File{Path: "old", SourceFile: "nope"}, want: "old", mode: 0o640, code: diag.FileNotFound},
		{name: "a directory of the machine", file: host.File{Path: "old", SourceFile: "."}, want: "old", mode: 0o640, code: diag.WrongFileKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			write(t, dir+"/old", "old", 0o640)
			write(t, dir+"/same", "old", 0o600)
			write(t, dir+"/source", "from the machine", 0o600)
			f := tt.file
			f.Path = filepath.Join(dir, f.Path)
			if f.SourceFile != "" {
				f.SourceFile = filepath.Join(dir, f.SourceFile)
			}
			changed, err := m.WriteFile(t.Context(), f)
			c.Assert(code(err), qt.Equals, tt.code)
			c.Assert(changed, qt.Equals, tt.changed)
			data, err := os.ReadFile(dir + "/old")
			c.Assert(err, qt.IsNil)
			c.Assert(string(data), qt.Equals, tt.want)
			info, err := os.Stat(dir + "/old")
			c.Assert(err, qt.IsNil)
			c.Assert(info.Mode(), qt.Equals, tt.mode)
			if tt.name == "a new file" {
				info, err := os.Stat(dir + "/new")
				c.Assert(err, qt.IsNil)
				c.Assert(info.Mode(), qt.Equals, os.FileMode(0o755))
			}
			left, err := filepath.Glob(dir + "/.godexer*")
			c.Assert(err, qt.IsNil)
			c.Assert(left, qt.HasLen, 0)
		})
	}
}

func TestExecStream(t *testing.T) { onEach(t, testExecStream) }

func testExecStream(t *testing.T, m host.Machine) {
	dir := t.TempDir()
	write(t, dir+"/data", "from the machine\x00", 0o644)
	tests := []struct {
		name   string
		p      host.Process
		stdout string
		code   string
	}{
		{name: "input from a reader", p: host.Process{Args: []string{"cat"}, Input: strings.NewReader("a\x00b")}, stdout: "a\x00b"},
		{name: "input from a file of the machine", p: host.Process{Args: []string{"cat"}, InputFile: dir + "/data"}, stdout: "from the machine\x00"},
		{name: "input from a file that does not exist", p: host.Process{Args: []string{"cat"}, InputFile: dir + "/nope"}, code: diag.FileNotFound},
		{name: "input that fails", p: host.Process{Args: []string{"cat"}, Input: &failing{text: "part", err: errSource}}, code: diag.ConnectionLost},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			exit, err := m.Exec(t.Context(), tt.p)
			c.Assert(code(err), qt.Equals, tt.code)
			if tt.code == "" {
				c.Assert(exit.Stdout, qt.Equals, tt.stdout)
			}
		})
	}
	t.Run("output to a writer", func(t *testing.T) {
		c := qt.New(t)
		var out bytes.Buffer
		exit, err := m.Exec(t.Context(), host.Process{Args: []string{"printf", "a\\000b"}, Output: &out})
		c.Assert(err, qt.IsNil)
		c.Assert(exit.Stdout, qt.Equals, "")
		c.Assert(out.String(), qt.Equals, "a\x00b")
	})
}

// endless gives zeros until it is closed, and counts them.
type endless struct {
	n      atomic.Int64
	limit  int64
	closed atomic.Bool
}

func (e *endless) Read(p []byte) (int, error) {
	if e.closed.Load() {
		return 0, errors.New("closed")
	}
	left := e.limit - e.n.Load()
	if left <= 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), left))
	clear(p[:n])
	e.n.Add(int64(n))
	return n, nil
}

// peak samples the heap while fn runs and returns its largest growth.
func peak(t *testing.T, fn func()) uint64 {
	t.Helper()
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var mu sync.Mutex
	var top uint64
	done := make(chan struct{})
	var sampling sync.WaitGroup
	sampling.Go(func() {
		for {
			var s runtime.MemStats
			runtime.ReadMemStats(&s)
			mu.Lock()
			top = max(top, s.HeapInuse)
			mu.Unlock()
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	})
	fn()
	close(done)
	sampling.Wait()
	if top < base.HeapInuse {
		return 0
	}
	return top - base.HeapInuse
}

// TestStreamMemory copies more bytes than the test lets the heap grow, from
// the machine of the engine to a machine over SSH and back.
func TestStreamMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("it moves 256 MiB")
	}
	const size = 256 << 20
	const bound = 32 << 20
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	remote := open(t, host.Settings{Type: "ssh", Values: login(server)})
	dir := t.TempDir()

	src := &endless{limit: size}
	var changed bool
	var err error
	grew := peak(t, func() {
		changed, err = remote.WriteFile(t.Context(), host.File{Path: dir + "/big", Source: src})
	})
	c := qt.New(t)
	c.Assert(err, qt.IsNil)
	c.Assert(changed, qt.IsTrue)
	info, err := os.Stat(dir + "/big")
	c.Assert(err, qt.IsNil)
	c.Assert(info.Size(), qt.Equals, int64(size))
	t.Logf("the heap grew by %d KiB", grew>>10)
	c.Assert(grew < bound, qt.IsTrue, qt.Commentf("the heap grew by %d MiB", grew>>20))

	var got int64
	grew = peak(t, func() {
		r, openErr := remote.OpenFile(t.Context(), dir+"/big")
		c.Assert(openErr, qt.IsNil)
		got, err = io.Copy(io.Discard, r)
		c.Assert(r.Close(), qt.IsNil)
	})
	c.Assert(err, qt.IsNil)
	c.Assert(got, qt.Equals, int64(size))
	t.Logf("the heap grew by %d KiB", grew>>10)
	c.Assert(grew < bound, qt.IsTrue, qt.Commentf("the heap grew by %d MiB", grew>>20))
}

// TestStreamCancel ends a copy that does not end by itself.
func TestStreamCancel(t *testing.T) {
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	remote := open(t, host.Settings{Type: "ssh", Values: login(server)})
	for _, m := range []host.Machine{host.Local{}, remote} {
		t.Run(m.Name(), func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
			defer cancel()
			src := &endless{limit: 1 << 62}
			_, err := m.WriteFile(ctx, host.File{Path: dir + "/big", Source: src})
			c.Assert(err, qt.IsNotNil)
			c.Assert(ctx.Err(), qt.IsNotNil)
			_, statErr := os.Stat(dir + "/big")
			c.Assert(errors.Is(statErr, os.ErrNotExist), qt.IsTrue)
			// The new file goes away, also if the machine removes it a
			// little later.
			for range 50 {
				if left, _ := filepath.Glob(dir + "/.godexer*"); len(left) == 0 {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
			t.Error("a new file was left")
		})
	}
}
