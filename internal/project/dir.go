package project

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-extras/godexer/internal/check"
)

// Dir returns the files of the directory root. Symbolic links are followed,
// but a file that then lies outside root is the error check.ErrOutside
// (spec/gdx.md, section 13.2). The links of root itself are followed first.
func Dir(root string) (fs.FS, error) {
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	return dir(resolved), nil
}

// dir is a directory whose path has no symbolic links.
type dir string

func (d dir) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	local, err := filepath.Localize(name) // a backslash is no separator on Windows either
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	file, err := filepath.EvalSymlinks(filepath.Join(string(d), local))
	if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(string(d), file); err != nil || !filepath.IsLocal(rel) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: check.ErrOutside}
	}
	return os.Open(file)
}
