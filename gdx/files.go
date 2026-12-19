package gdx

import (
	"io/fs"
	"path"
	"strings"
	"time"
)

// Files is a file system in memory: the text of each file by its
// slash-separated name. It has no directories. Generated code keeps the
// files of a scenario in it.
type Files map[string]string

// Open opens a file.
func (f Files) Open(name string) (fs.File, error) {
	text, err := f.text("open", name)
	if err != nil {
		return nil, err
	}
	return &file{Reader: strings.NewReader(text), info: info{name: path.Base(name), size: int64(len(text))}}, nil
}

// ReadFile returns the contents of a file.
func (f Files) ReadFile(name string) ([]byte, error) {
	text, err := f.text("read", name)
	return []byte(text), err
}

func (f Files) text(op, name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	text, ok := f[name]
	if !ok {
		return "", &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
	}
	return text, nil
}

type file struct {
	*strings.Reader
	info info
}

func (f *file) Stat() (fs.FileInfo, error) { return f.info, nil }
func (*file) Close() error                 { return nil }

type info struct {
	name string
	size int64
}

func (i info) Name() string     { return i.name }
func (i info) Size() int64      { return i.size }
func (info) Mode() fs.FileMode  { return 0o444 }
func (info) ModTime() time.Time { return time.Time{} }
func (info) IsDir() bool        { return false }
func (info) Sys() any           { return nil }
