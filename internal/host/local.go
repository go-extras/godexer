package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
)

// Local is the machine that runs the program.
type Local struct{}

// Name implements Machine.
func (Local) Name() string { return "local" }

// Alive implements Machine.
func (Local) Alive() bool { return true }

// Close implements Machine.
func (Local) Close() error { return nil }

// ReadFile implements Host.
func (Local) ReadFile(ctx context.Context, path string) (string, error) {
	// A named pipe or a device can block a read for any time.
	if info, err := os.Stat(path); err == nil && !info.Mode().IsRegular() && !info.IsDir() {
		return "", &Error{Code: diag.WrongFileKind, Msg: path + " is not a regular file"}
	}
	var data []byte
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		data, err = os.ReadFile(path)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		// A slow file system can block the system call for any time.
		// Nothing can end it, so it is left behind.
		return "", context.Cause(ctx)
	}
	if err != nil {
		return "", fileError(err)
	}
	if !utf8.Valid(data) {
		return "", &Error{Code: diag.NotText, Msg: "the content of " + path + " is not valid UTF-8"}
	}
	return string(data), nil
}

// WriteFile implements Host.
func (Local) WriteFile(ctx context.Context, f File) (bool, error) {
	path, err := followLinks(f.Path)
	if err != nil {
		return false, fileError(err)
	}
	mode := fileMode(f.newMode())
	old, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		old = nil
	case err != nil:
		return false, fileError(err)
	case !old.Mode().IsRegular():
		return false, &Error{Code: diag.WrongFileKind, Msg: path + " is not a regular file"}
	case f.Permissions == nil:
		mode = old.Mode() & permissionBits
	}
	if f.Source != nil || f.SourceFile != "" {
		return writeStream(ctx, path, f, mode, old)
	}
	same := false
	if old != nil {
		if same, err = sameContent(path, f.Content); err != nil {
			return false, fileError(err)
		}
	}
	if same {
		if old.Mode()&permissionBits == mode {
			return false, nil
		}
		if err := os.Chmod(path, mode); err != nil {
			return false, fileError(err)
		}
		return true, nil
	}
	tmp, err := writeTemp(path, strings.NewReader(f.Content), mode, old)
	if err != nil {
		return false, fileError(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, fileError(err)
	}
	return true, nil
}

// writeStream writes a file from a stream. The new file is written first and
// then compared with the old one, so the content is never held in memory
// (network.md, section 10.4).
func writeStream(ctx context.Context, path string, f File, mode os.FileMode, old fs.FileInfo) (bool, error) {
	src := f.Source
	if f.SourceFile != "" {
		file, err := openLocal(f.SourceFile)
		if err != nil {
			return false, err
		}
		defer file.Close()
		src = file
	}
	in := &watched{r: bounded{ctx: ctx, r: src}}
	tmp, err := writeTemp(path, in, mode, old)
	switch {
	case in.failure() != nil && f.SourceFile != "" && ctx.Err() == nil:
		return false, fileError(in.failure())
	case in.failure() != nil:
		return false, in.failure()
	case err != nil:
		return false, fileError(err)
	}
	if old != nil {
		same, err := sameFiles(ctx, tmp, path)
		if err != nil || same {
			_ = os.Remove(tmp)
		}
		switch {
		case err != nil && ctx.Err() != nil:
			return false, context.Cause(ctx)
		case err != nil:
			return false, fileError(err)
		case same && old.Mode()&permissionBits == mode:
			return false, nil
		case same:
			if err := os.Chmod(path, mode); err != nil {
				return false, fileError(err)
			}
			return true, nil
		}
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return false, fileError(err)
	}
	return true, nil
}

// sameContent opens the file also if its size differs: whether the operation
// can look at the file must not depend on the content.
func sameContent(path, content string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() != int64(len(content)) {
		return false, err
	}
	data, err := io.ReadAll(f)
	return string(data) == content, err
}

// maxLinks is the number of symbolic links that a path can have at its end.
const maxLinks = 40

// followLinks returns the path that a symbolic link points to, also if
// nothing is there. The directories in the path are left to the system.
func followLinks(path string) (string, error) {
	for links := 0; ; links++ {
		target, err := os.Readlink(path)
		if err != nil { // not a link, or nothing
			return path, nil //nolint:nilerr // the caller looks at the path
		}
		if links == maxLinks {
			return "", &fs.PathError{Op: "open", Path: path, Err: syscall.ELOOP}
		}
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(path)
			target = dir + target // not cleaned: ".." can follow a link
		}
		path = target
	}
}

// writeTemp writes a file next to the target, which then can take its place
// in one step, so that nobody sees a part of the content. old is nil if
// there is no target yet. It returns the name of the new file. After an
// error no new file is left.
func writeTemp(path string, content io.Reader, mode os.FileMode, old fs.FileInfo) (name string, err error) {
	dir, _ := filepath.Split(path)
	dir += "." // not cleaned: ".." can follow a link
	if _, err := os.Stat(dir); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".godexer-*")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if old != nil {
		if err := keepOwner(tmp, old); err != nil {
			return "", err
		}
	}
	if err := tmp.Chmod(mode); err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, content); err != nil {
		return "", err
	}
	// Some systems clear the bits 0o6000 when a file is written.
	if mode&(os.ModeSetuid|os.ModeSetgid) != 0 {
		if err := tmp.Chmod(mode); err != nil {
			return "", err
		}
	}
	if err := tmp.Sync(); err != nil {
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return tmp.Name(), nil
}

// Stat implements Host.
func (Local) Stat(_ context.Context, path string) (Info, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return Info{}, false, nil
	}
	if err != nil {
		return Info{}, false, fileError(err)
	}
	return describe(path, filepath.Base(path), info), true, nil
}

// List implements Host.
func (Local) List(_ context.Context, path string) ([]Info, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, fileError(err)
	}
	prefix := path
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		if !utf8.ValidString(e.Name()) {
			return nil, &Error{Code: diag.NotText, Msg: fmt.Sprintf("the name %q in %s is not valid UTF-8", e.Name(), path)}
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) { // removed in the meantime
			continue
		}
		if err != nil {
			return nil, fileError(err)
		}
		out = append(out, describe(prefix+e.Name(), e.Name(), info))
	}
	slices.SortFunc(out, func(a, b Info) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func describe(path, name string, info fs.FileInfo) Info {
	out := Info{
		Name: name, Path: path, Kind: "other",
		Modified: info.ModTime().UTC(), Permissions: permissions(info.Mode()),
	}
	switch mode := info.Mode(); {
	case mode.IsRegular():
		out.Kind, out.Size = "file", info.Size()
	case mode.IsDir():
		out.Kind = "directory"
	case mode&fs.ModeSymlink != 0:
		out.Kind = "link"
	}
	return out
}

// permissionBits are the bits that the language calls permissions.
const permissionBits = os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky

// special pairs the POSIX bits above 0o777 with those of the os package.
var special = []struct {
	posix int
	mode  os.FileMode
}{
	{0o4000, os.ModeSetuid},
	{0o2000, os.ModeSetgid},
	{0o1000, os.ModeSticky},
}

func fileMode(permissions int) os.FileMode {
	out := os.FileMode(permissions) & os.ModePerm //nolint:gosec // the contract limits the number
	for _, s := range special {
		if permissions&s.posix != 0 {
			out |= s.mode
		}
	}
	return out
}

func permissions(mode os.FileMode) int {
	out := int(mode.Perm())
	for _, s := range special {
		if mode&s.mode != 0 {
			out |= s.posix
		}
	}
	return out
}
