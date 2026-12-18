package shared

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-extras/godexer"
)

// ReadScenario reads a scenario from a file path or stdin ("-").
// It returns the file contents and the absolute base directory for includes.
func ReadScenario(path string) (content []byte, baseDir string, err error) {
	if path == "-" {
		content, err = io.ReadAll(os.Stdin)
		if err != nil {
			return nil, "", err
		}
		baseDir, err = filepath.Abs(".")
		return content, baseDir, err
	}

	content, err = os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	baseDir, err = filepath.Abs(filepath.Dir(path))
	return content, baseDir, err
}

// CommandTypes returns all built-in commands plus include.
// Included files are resolved against includeBasePath, or baseDir if it is empty.
func CommandTypes(baseDir, includeBasePath string) (map[string]func(ectx *godexer.ExecutorContext) godexer.Command, error) {
	if includeBasePath != "" {
		absPath, err := filepath.Abs(includeBasePath)
		if err != nil {
			return nil, fmt.Errorf("invalid --include-base-path: %w", err)
		}
		baseDir = absPath
	}

	cmds := godexer.GetRegisteredCommands()
	cmds["include"] = godexer.NewIncludeCommandWithBasePath(newRootFS(), baseDir)
	return cmds, nil
}

// rootFS is a minimal fs.ReadFileFS rooted at the filesystem root ("/").
// It is used to satisfy godexer.NewIncludeCommandWithBasePath, which receives
// absolute paths via the basepath argument.
type rootFS struct{}

func newRootFS() fs.ReadFileFS { return &rootFS{} }

func (*rootFS) Open(name string) (fs.File, error) {
	return os.Open(string(os.PathSeparator) + name)
}

func (*rootFS) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(string(os.PathSeparator) + name)
}
