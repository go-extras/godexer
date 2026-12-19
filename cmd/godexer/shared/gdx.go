package shared

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/pflag"

	"github.com/go-extras/godexer/internal/cmdline"
	"github.com/go-extras/godexer/internal/project"
	"github.com/go-extras/godexer/syntax"
)

// The exit status of commands for .gdx scenarios (spec/command-line.md).
const (
	ExitFailed    = 1 // the scenario ran and failed, or was canceled
	ExitArguments = 2 // the command line or the arguments are not valid
	ExitScenario  = 3 // the scenario has errors
	ExitWorkLeft  = 4 // a dry run with --exit-code found work for a run
)

// IsGDX reports whether a path names a scenario in the GDX language: a .gdx
// file, or a YAML or JSON file whose document has the key "version"
// (spec/yaml.md, section 2.2). Other YAML and JSON files are scenarios of
// version 1.
func IsGDX(path string) bool {
	if filepath.Ext(path) == ".gdx" {
		return true
	}
	if path == "-" || !syntax.IsYAMLName(filepath.ToSlash(path)) {
		return false
	}
	data, err := os.ReadFile(path)
	return err == nil && syntax.IsVersion2(data)
}

// projectFile marks the root of a project (spec/command-line.md).
const projectFile = "godexer.yaml"

// AddProjectRoot adds the flag that names the root of a project.
func AddProjectRoot(f *pflag.FlagSet, dir *string) {
	f.StringVar(dir, "project-root", "",
		"Directory that a .gdx scenario can import files from (default: the nearest directory above the scenario with a "+
			projectFile+", or else the directory of the scenario)")
}

// Scenario is a checked .gdx scenario with the files that it uses.
type Scenario struct {
	*project.Scenario
	root  string // the directory of the project
	dir   string // the directory of the entry file
	shown string // dir as the user wrote it
}

// LoadGDX reads and checks a .gdx scenario. root is the root of its project,
// or "" to find it.
func LoadGDX(path, root string) (*Scenario, error) {
	s := &Scenario{}
	entry, err := s.locate(path, root)
	if err != nil {
		return nil, NewExitError(ExitArguments, err)
	}
	files, err := project.Dir(s.root)
	if err != nil {
		return nil, NewExitError(ExitArguments, err)
	}
	s.Scenario, err = project.Load(files, entry, s.show)
	if errors.Is(err, project.ErrRead) {
		return nil, NewExitError(ExitArguments, err)
	}
	if err != nil {
		return nil, NewExitError(ExitScenario, err)
	}
	return s, nil
}

// locate finds the root of the project, and returns the name of the entry
// file.
func (s *Scenario) locate(path, root string) (string, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	s.dir, s.shown = filepath.Dir(file), filepath.Dir(path)
	if root == "" {
		s.root = findRoot(s.dir)
	} else if s.root, err = filepath.Abs(root); err != nil {
		return "", err
	}
	name, err := filepath.Rel(s.root, file)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(name) {
		return "", fmt.Errorf("the scenario %s is not in the project root %s", path, s.root)
	}
	return filepath.ToSlash(name), nil
}

func findRoot(dir string) string {
	for at := dir; ; at = filepath.Dir(at) {
		if info, err := os.Stat(filepath.Join(at, projectFile)); err == nil && !info.IsDir() {
			return at
		}
		if at == filepath.Dir(at) {
			return dir
		}
	}
}

// show gives a path that starts where the path of the scenario on the
// command line does.
func (s *Scenario) show(name string) string {
	if file, err := filepath.Rel(s.dir, filepath.Join(s.root, filepath.FromSlash(name))); err == nil {
		return filepath.Join(s.shown, file)
	}
	return name
}

// Root returns the directory of the project.
func (s *Scenario) Root() string { return s.root }

// Manifest returns the sources of secrets of godexer.yaml, if the project
// has one.
func (s *Scenario) Manifest() (map[string]cmdline.Source, error) {
	data, err := os.ReadFile(filepath.Join(s.root, projectFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := cmdline.ReadManifest(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(s.root, projectFile), err)
	}
	return out, nil
}

// SourceError prints diagnostics together with the lines that they are
// about.
type SourceError = project.SourceError
