// Package host defines a machine that runs processes and holds files, which
// is the session interface "host" of the specification (gdx.md, section
// 25.8), and implements it for the machine that runs the program.
// spec/operations.md says what the operations do.
package host

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"syscall"
	"time"

	"github.com/go-extras/godexer/diag"
)

// Host is a machine. If an operation fails, the error is an *Error or the
// cause of the cancellation of ctx.
type Host interface {
	// Exec runs a process to its end. Exit is also valid with an error.
	Exec(ctx context.Context, p Process) (Exit, error)
	ReadFile(ctx context.Context, path string) (string, error)
	// WriteFile reports whether it changed the file.
	WriteFile(ctx context.Context, f File) (bool, error)
	// Stat reports false if nothing has this path.
	Stat(ctx context.Context, path string) (Info, bool, error)
	// List returns the entries of a directory in the order of their names.
	List(ctx context.Context, path string) ([]Info, error)
	// OpenFile opens a file for reading, as the source of a stream
	// (network.md, section 11). An error can come from OpenFile or from a
	// Read. The reader ends its work when ctx ends or when it is closed,
	// and the caller always closes it.
	OpenFile(ctx context.Context, path string) (io.ReadCloser, error)
}

// Machine is a Host with a connection. The connection to the machine that
// runs the program always exists.
type Machine interface {
	Host
	// Name names the machine for a person.
	Name() string
	// Alive reports false after the connection was lost.
	Alive() bool
	Close() error
}

// Process is a program to run.
type Process struct {
	Args  []string
	Env   map[string]string // in addition to the environment of the host
	Stdin string
	// Input replaces Stdin if it is not nil. The process reads it until its
	// end, or until the process ends. If a Read fails, the process is ended
	// and Exec returns the error of the Read.
	Input io.Reader
	// InputFile replaces Stdin if it is not "": the path of a file of the
	// machine. Its bytes do not leave the machine.
	InputFile string
	// Output gets the standard output if it is not nil. Exit.Stdout is
	// then empty.
	Output io.Writer
	Dir    string // "" for the working directory of the host
	// Private says that a value of Env is sensitive. It must not be visible
	// to other users of a machine.
	Private bool
}

// Exit is what is known about a process that was started.
type Exit struct {
	Started bool
	// Stdout and Stderr have the bytes that the process wrote.
	Stdout string
	Stderr string
	Code   *int // nil if the process did not end with a code
}

// File is the wanted content of a file.
type File struct {
	Path    string
	Content string
	// Source replaces Content if it is not nil. WriteFile reads it once,
	// to its end. If a Read fails, WriteFile returns the error of the Read
	// and the file stays as it was.
	Source io.Reader
	// SourceFile replaces Content if it is not "": the path of a file of the
	// machine. Its bytes do not leave the machine.
	SourceFile  string
	Permissions *int // nil for those of the existing file
	// Private says that the content is sensitive. A new file is then for
	// its owner only, unless Permissions says something else.
	Private bool
}

// newMode returns the permissions of a file that does not exist yet.
func (f *File) newMode() int {
	switch {
	case f.Permissions != nil:
		return *f.Permissions
	case f.Private:
		return 0o600
	}
	return 0o644
}

// Info describes an entry of the file system.
type Info struct {
	Name        string
	Path        string
	Kind        string // file, directory, link or other
	Size        int64
	Modified    time.Time
	Permissions int
}

// Error is the failure of an operation.
type Error struct {
	Code string // of spec/diagnostics.yaml
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// fileError describes an error of the file system.
func fileError(err error) error {
	code := diag.FileError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		code = diag.FileNotFound
	case errors.Is(err, fs.ErrPermission):
		code = diag.PermissionDenied
	case errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.EISDIR):
		code = diag.WrongFileKind
	}
	return &Error{Code: code, Msg: err.Error()}
}
