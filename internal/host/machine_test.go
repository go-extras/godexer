//go:build unix

package host_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

func code(err error) string {
	if e, ok := errors.AsType[*host.Error](err); ok {
		return e.Code
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

// onEach runs a test on every kind of machine. They give the same results.
func onEach(t *testing.T, test func(t *testing.T, m host.Machine)) {
	t.Helper()
	sshtest.Sudo(t, "swordfish")
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	remote := open(t, host.Settings{Type: "ssh", Values: login(server)})
	root := map[string]any{"user": "root", "password": "swordfish"}
	for _, kind := range []struct {
		name string
		m    host.Machine
	}{
		{"local", host.Local{}},
		{"ssh", remote},
		{"sudo", open(t, host.Settings{Type: "sudo", Values: root, Via: host.Local{}})},
		{"sudo over ssh", open(t, host.Settings{Type: "sudo", Values: root, Via: remote})},
	} {
		t.Run(kind.name, func(t *testing.T) { test(t, kind.m) })
	}
}

// login returns the settings for a server that accepts the password "open".
func login(s *sshtest.Server) map[string]any {
	return map[string]any{
		"host": s.Host, "port": s.Port, "user": "me", "password": "open", "hostKey": s.Key,
		"connectTimeout": 5 * time.Second, "keepAlive": time.Duration(0),
	}
}

func open(t *testing.T, s host.Settings) host.Machine {
	t.Helper()
	m, err := host.Open(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestExec(t *testing.T) { onEach(t, testExec) }

func testExec(t *testing.T, m host.Machine) {
	dir := t.TempDir()
	write(t, dir+"/tool", "#!/bin/sh\necho \"tool $*\"\n", 0o755)
	write(t, dir+"/data", "text", 0o644)
	write(t, dir+"/broken", "#!/no/such/interpreter\n", 0o755)
	for _, err := range []error{
		os.MkdirAll(dir+"/pipes", 0o755), syscall.Mkfifo(dir+"/pipes/tool", 0o755), os.Chmod(dir+"/pipes/tool", 0o755),
		os.MkdirAll(dir+"/a/b", 0o755), os.MkdirAll(dir+"/links", 0o755), os.Symlink(dir+"/a/b", dir+"/links/b"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	write(t, dir+"/a/linked", "#!/bin/sh\necho linked\n", 0o755)

	tests := []struct {
		name   string
		p      host.Process
		stdout string
		stderr string
		exit   int    // -1 if there is no code
		code   string // of the failure
	}{
		{name: "arguments are not split", p: host.Process{Args: []string{"printf", "%s|", "a b", "$HOME", "*"}}, stdout: "a b|$HOME|*|"},
		{name: "exit code", p: host.Process{Args: []string{"sh", "-c", "echo out; echo err >&2; exit 3"}}, stdout: "out\n", stderr: "err\n", exit: 3},
		{name: "no input", p: host.Process{Args: []string{"cat"}}},
		{name: "input", p: host.Process{Args: []string{"cat"}, Stdin: "é\n"}, stdout: "é\n"},
		{name: "input that is not read", p: host.Process{Args: []string{"true"}, Stdin: string(make([]byte, 1<<20))}},
		{name: "directory", p: host.Process{Args: []string{"cat", "data"}, Dir: dir}, stdout: "text"},
		{name: "environment", p: host.Process{Args: []string{"sh", "-c", `echo "$A"`}, Env: map[string]string{"A": "1 2"}}, stdout: "1 2\n"},
		{name: "path of the new environment", p: host.Process{
			Args: []string{"tool", "x"}, Env: map[string]string{"PATH": "relative:" + dir + ":/bin"},
		}, stdout: "tool x\n"},
		{name: "a pipe is no program", p: host.Process{
			Args: []string{"tool"}, Env: map[string]string{"PATH": dir + "/pipes:" + dir},
		}, stdout: "tool \n"},
		{name: "two dots after a link in the path", p: host.Process{
			Args: []string{"linked"}, Env: map[string]string{"PATH": dir + "/links/b/.."},
		}, stdout: "linked\n"},
		{name: "two dots after a link in the directory", p: host.Process{
			Args: []string{"../linked"}, Dir: dir + "/links/b",
		}, stdout: "linked\n"},
		{name: "path relative to the directory", p: host.Process{Args: []string{"./tool"}, Dir: dir}, stdout: "tool \n"},
		{name: "output that is not text", p: host.Process{Args: []string{"printf", `a\377\376b\342\202c`}}, stdout: "a\xff\xfeb\xe2\x82c"},
		{name: "signal", p: host.Process{Args: []string{"sh", "-c", "echo a; kill -9 $$"}}, stdout: "a\n", exit: -1, code: diag.EndedBySignal},
		{name: "no program", p: host.Process{Args: []string{"no-such-program"}}, exit: -1, code: diag.ProgramNotFound},
		{name: "no program at a path", p: host.Process{Args: []string{dir + "/nope"}}, exit: -1, code: diag.ProgramNotFound},
		{name: "empty path", p: host.Process{Args: []string{"sh"}, Env: map[string]string{"PATH": ""}}, exit: -1, code: diag.ProgramNotFound},
		{name: "not a program", p: host.Process{Args: []string{dir + "/data"}}, exit: -1, code: diag.StartFailed},
		{name: "no interpreter", p: host.Process{Args: []string{dir + "/broken"}}, exit: -1, code: diag.StartFailed},
		{name: "no directory", p: host.Process{Args: []string{"true"}, Dir: dir + "/nope"}, exit: -1, code: diag.StartFailed},
		{name: "a file as the directory", p: host.Process{Args: []string{"true"}, Dir: dir + "/data"}, exit: -1, code: diag.StartFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := m.Exec(t.Context(), tt.p)
			c.Assert(code(err), qt.Equals, tt.code)
			c.Assert(got.Stdout, qt.Equals, tt.stdout)
			c.Assert(got.Stderr, qt.Equals, tt.stderr)
			exit := -1
			if got.Code != nil {
				exit = *got.Code
			}
			c.Assert(exit, qt.Equals, tt.exit)
		})
	}
}

func TestLocal_Exec_Canceled(t *testing.T) {
	tests := []struct {
		name   string
		script string
	}{
		{"ends when asked", "echo a; sleep 30"},
		{"ends well", "trap 'exit 0' TERM; echo a; while :; do sleep 1; done"},
		{"must be killed", "trap '' TERM; echo a; while :; do sleep 1; done"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			ctx, cancel := context.WithTimeoutCause(t.Context(), 300*time.Millisecond, errors.New("enough"))
			defer cancel()
			start := time.Now()
			got, err := host.Local{}.Exec(ctx, host.Process{Args: []string{"sh", "-c", tt.script}})
			c.Assert(err, qt.ErrorMatches, "enough")
			c.Assert(got.Stdout, qt.Equals, "a\n")
			c.Assert(time.Since(start) < 10*time.Second, qt.IsTrue)
		})
	}
}

// A child that keeps the output open does not keep the program busy after the
// operation was canceled.
func TestLocal_Exec_OutputStaysOpen(t *testing.T) {
	c := qt.New(t)
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	script := "trap '' TERM; echo a; (sleep 30; sleep 1) & sleep 30"
	got, err := host.Local{}.Exec(ctx, host.Process{Args: []string{"sh", "-c", script}})
	c.Assert(err, qt.ErrorIs, context.DeadlineExceeded)
	c.Assert(got.Stdout, qt.Equals, "a\n")
	c.Assert(got.Code, qt.IsNil)
	for end := time.Now().Add(5 * time.Second); runtime.NumGoroutine() > before && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	c.Assert(runtime.NumGoroutine() <= before, qt.IsTrue)
}

func TestLocal_ReadFile_Canceled(t *testing.T) {
	c := qt.New(t)
	path := t.TempDir() + "/pipe"
	c.Assert(syscall.Mkfifo(path, 0o600), qt.IsNil)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	_, err := host.Local{}.ReadFile(ctx, path)
	c.Assert(err, qt.ErrorIs, context.DeadlineExceeded)
	// Let the read end.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	c.Assert(err, qt.IsNil)
	c.Assert(f.Close(), qt.IsNil)
}

func TestWriteFile_Links(t *testing.T) { onEach(t, testLinks) }

func testLinks(t *testing.T, m host.Machine) {
	for links, want := range map[int]string{40: "", 41: diag.FileError} {
		dir := t.TempDir()
		last := "file"
		for i := range links {
			next := fmt.Sprintf("link%d", i)
			if err := os.Symlink(last, filepath.Join(dir, next)); err != nil {
				t.Fatal(err)
			}
			last = next
		}
		_, err := m.WriteFile(t.Context(), host.File{Path: filepath.Join(dir, last), Content: "a"})
		if got := code(err); got != want {
			t.Errorf("%d links: got %q, want %q", links, got, want)
		}
	}
}

func write(t *testing.T, path, text string, mode os.FileMode) {
	t.Helper()
	if err := errors.Join(os.WriteFile(path, []byte(text), 0o600), os.Chmod(path, mode)); err != nil {
		t.Fatal(err)
	}
}

func TestWriteFile(t *testing.T) { onEach(t, testWriteFile) }

func testWriteFile(t *testing.T, m host.Machine) {
	mode := func(m int) *int { return &m }
	tests := []struct {
		name    string
		file    host.File // the path is relative to the directory of the test
		changed bool
		target  string // if it is not the path
		mode    os.FileMode
	}{
		{name: "new", file: host.File{Path: "new", Content: "a"}, changed: true, mode: 0o644},
		{name: "new with permissions", file: host.File{Path: "new", Content: "a", Permissions: mode(0o4755)}, changed: true, mode: 0o755 | os.ModeSetuid},
		{name: "the same", file: host.File{Path: "old", Content: "old"}, mode: 0o640},
		{name: "the same with permissions", file: host.File{Path: "old", Content: "old", Permissions: mode(0o640)}, mode: 0o640},
		{name: "other content", file: host.File{Path: "old", Content: "new"}, changed: true, mode: 0o640},
		{name: "other content of the same length", file: host.File{Path: "old", Content: "olD"}, changed: true, mode: 0o640},
		{name: "other permissions", file: host.File{Path: "old", Content: "old", Permissions: mode(0o600)}, changed: true, mode: 0o600},
		{name: "link", file: host.File{Path: "link", Content: "new"}, changed: true, target: "old", mode: 0o640},
		{name: "link to nothing", file: host.File{Path: "dangling", Content: "new"}, changed: true, target: "sub/made", mode: 0o644},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			write(t, dir+"/old", "old", 0o640)
			c.Assert(os.Mkdir(dir+"/sub", 0o755), qt.IsNil)
			c.Assert(os.Symlink("old", dir+"/link"), qt.IsNil)
			c.Assert(os.Symlink("sub/../sub/made", dir+"/dangling"), qt.IsNil)

			f := tt.file
			f.Path = filepath.Join(dir, f.Path)
			changed, err := m.WriteFile(t.Context(), f)
			c.Assert(err, qt.IsNil)
			c.Assert(changed, qt.Equals, tt.changed)

			target := f.Path
			if tt.target != "" {
				target = filepath.Join(dir, tt.target)
				link, err := os.Lstat(f.Path)
				c.Assert(err, qt.IsNil)
				c.Assert(link.Mode()&os.ModeSymlink != 0, qt.IsTrue)
			}
			data, err := os.ReadFile(target)
			c.Assert(err, qt.IsNil)
			c.Assert(string(data), qt.Equals, tt.file.Content)
			info, err := os.Lstat(target)
			c.Assert(err, qt.IsNil)
			c.Assert(info.Mode(), qt.Equals, tt.mode)
			left, err := filepath.Glob(dir + "/.godexer*")
			c.Assert(err, qt.IsNil)
			c.Assert(left, qt.HasLen, 0)
		})
	}
}

func TestFileFailures(t *testing.T) { onEach(t, testFileFailures) }

func testFileFailures(t *testing.T, m host.Machine) {
	dir := t.TempDir()
	write(t, dir+"/binary", "\xff", 0o644)
	write(t, dir+"/secret", "x", 0)
	for _, err := range []error{
		os.Symlink("loop", dir+"/loop"), syscall.Mkfifo(dir+"/pipe", 0o600),
		os.Mkdir(dir+"/locked", 0o500),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) error {
		_, err := m.ReadFile(t.Context(), path)
		return err
	}
	save := func(path string) error {
		_, err := m.WriteFile(t.Context(), host.File{Path: path})
		return err
	}
	list := func(path string) error {
		_, err := m.List(t.Context(), path)
		return err
	}
	tests := []struct {
		name string
		do   func(path string) error
		path string
		code string
		root bool // the test needs a user who is not root
	}{
		{"read nothing", read, "nope", diag.FileNotFound, false},
		{"read a directory", read, "", diag.WrongFileKind, false},
		{"read through a file", read, "binary/x", diag.WrongFileKind, false},
		{"read bytes", read, "binary", diag.NotText, false},
		{"read without permission", read, "secret", diag.PermissionDenied, true},
		{"write without a directory", save, "nope/x", diag.FileNotFound, false},
		{"write a directory", save, "", diag.WrongFileKind, false},
		{"write a pipe", save, "pipe", diag.WrongFileKind, false},
		{"write a loop of links", save, "loop", diag.FileError, false},
		{"write without permission", save, "locked/x", diag.PermissionDenied, true},
		{"write what cannot be compared", save, "secret", diag.PermissionDenied, true},
		{"list nothing", list, "nope", diag.FileNotFound, false},
		{"list a file", list, "binary", diag.WrongFileKind, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.root && os.Getuid() == 0 {
				t.Skip("root may do everything")
			}
			if got := code(tt.do(dir + "/" + tt.path)); got != tt.code {
				t.Errorf("got %q, want %s", got, tt.code)
			}
		})
	}
}

func TestStatAndList(t *testing.T) { onEach(t, testStatAndList) }

func testStatAndList(t *testing.T, m host.Machine) {
	c := qt.New(t)
	dir := t.TempDir()
	write(t, dir+"/b", "text", 0o640)
	write(t, dir+"/.a", "", 0o644)
	c.Assert(os.Mkdir(dir+"/c", 0o755), qt.IsNil)
	c.Assert(os.Chmod(dir+"/c", 0o755|os.ModeSticky), qt.IsNil)
	c.Assert(os.Symlink("nowhere", dir+"/d"), qt.IsNil)

	got, err := m.List(t.Context(), dir+"/")
	c.Assert(err, qt.IsNil)
	type entry struct {
		Name, Path, Kind string
		Size             int64
	}
	var entries []entry
	for _, e := range got {
		entries = append(entries, entry{e.Name, e.Path, e.Kind, e.Size})
	}
	c.Assert(entries, qt.DeepEquals, []entry{
		{".a", dir + "/.a", "file", 0}, {"b", dir + "/b", "file", 4},
		{"c", dir + "/c", "directory", 0}, {"d", dir + "/d", "link", 0},
	})
	c.Assert(got[1].Permissions, qt.Equals, 0o640)
	c.Assert(got[2].Permissions, qt.Equals, 0o1755)

	info, found, err := m.Stat(t.Context(), dir+"/b")
	c.Assert(err, qt.IsNil)
	c.Assert(found, qt.IsTrue)
	c.Assert(info, qt.DeepEquals, got[1])
	for _, path := range []string{dir + "/nope", dir + "/b/x"} {
		_, found, err = m.Stat(t.Context(), path)
		c.Assert(err, qt.IsNil)
		c.Assert(found, qt.IsFalse)
	}
}
