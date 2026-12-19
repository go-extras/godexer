package cmdline

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
)

// Source says where the value of a secret comes from (secrets.md, section
// 8). One field is set.
type Source struct {
	Env     string   // an environment variable
	File    string   // a file
	Command []string // a program whose output is the value
}

// Secrets finds the values of the secrets of a scenario.
type Secrets struct {
	Options  map[string]Source // of the command line
	Manifest map[string]Source // of godexer.yaml
	// Root is the directory that the paths of the manifest are relative to.
	// The paths of options are relative to the working directory.
	Root string
	// Prompt asks a person for a value without showing it. It is nil if
	// nobody can be asked.
	Prompt   func(n *ir.Need) (string, error)
	Getenv   func(name string) (string, bool)
	ReadFile func(path string) ([]byte, error)
	// Run runs a program with an empty input and returns its output.
	Run func(args []string) ([]byte, error)
}

// Values returns the values of all secrets of a scenario, in the order of
// their declarations. It reports all secrets that it cannot get together.
func (s *Secrets) Values(p *ir.Program) (map[string]any, error) {
	out := make(map[string]any)
	var errs []error
	for _, n := range p.Needs {
		if n.Session != "" {
			continue
		}
		v, err := s.value(n)
		if err != nil {
			errs = append(errs, fmt.Errorf("the secret %s: %w", n.Var.Name, err))
			continue
		}
		out[n.Var.Name] = v
	}
	return out, errors.Join(errs...)
}

func (s *Secrets) value(n *ir.Need) (any, error) {
	name := n.Var.Name
	src, ok := s.Options[name]
	base := ""
	if !ok {
		src, ok = s.Manifest[name]
		base = s.Root
	}
	if ok {
		data, err := s.fetch(src, base)
		if err != nil {
			return nil, err
		}
		if src.Env == "" && n.Var.Type.Kind != types.Bytes {
			data = withoutLineEnd(data)
		}
		return convert(data, n.Var.Type)
	}
	if v, set := s.Getenv("GDX_SECRET_" + name); set {
		return convert([]byte(v), n.Var.Type)
	}
	if s.Prompt != nil {
		v, err := s.Prompt(n)
		if err != nil {
			return nil, err
		}
		return convert([]byte(v), n.Var.Type)
	}
	return nil, fmt.Errorf("no value; give it with --%s or --%s, in godexer.yaml, or in GDX_SECRET_%s",
		secretEnv, secretFile, name)
}

// fetch reads a source.
func (s *Secrets) fetch(src Source, base string) ([]byte, error) {
	switch {
	case src.Env != "":
		v, set := s.Getenv(src.Env)
		if !set {
			return nil, fmt.Errorf("the environment variable %s is not set", src.Env)
		}
		return []byte(v), nil
	case src.File != "":
		path := src.File
		if base != "" && !filepath.IsAbs(path) {
			path = filepath.Join(base, path)
		}
		return s.ReadFile(path)
	}
	data, err := s.Run(src.Command)
	if err != nil {
		return nil, fmt.Errorf("%s failed: %w", src.Command[0], err)
	}
	return data, nil
}

// withoutLineEnd removes the end of the last line of a file or of the
// output of a program: "\n" or "\r\n".
func withoutLineEnd(data []byte) []byte {
	if cut, ok := bytes.CutSuffix(data, []byte("\n")); ok {
		return bytes.TrimSuffix(cut, []byte("\r"))
	}
	return data
}

// convert gives a value the type of the secret.
func convert(data []byte, t types.Type) (any, error) {
	if t.Kind == types.Bytes {
		return data, nil
	}
	if !utf8.Valid(data) {
		return nil, errors.New("the value is not valid UTF-8")
	}
	return string(data), nil
}

// ReadManifest reads the sources of secrets in godexer.yaml. Other keys of
// the manifest are not its concern.
func ReadManifest(data []byte) (map[string]Source, error) {
	var doc struct {
		Secrets map[string]map[string]any `yaml:"secrets"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	out := make(map[string]Source, len(doc.Secrets))
	var errs []error
	for name, entry := range doc.Secrets {
		src, err := source(entry)
		if err != nil {
			errs = append(errs, fmt.Errorf("secrets.%s: %w", name, err))
			continue
		}
		out[name] = src
	}
	return out, errors.Join(errs...)
}

func source(entry map[string]any) (Source, error) {
	if len(entry) != 1 {
		return Source{}, errors.New("an entry has exactly one of env, file and command")
	}
	for key, v := range entry {
		text, isText := v.(string)
		switch {
		case key == "env" && isText && text != "":
			return Source{Env: text}, nil
		case key == "file" && isText && text != "":
			return Source{File: text}, nil
		case key == "command":
			list, _ := v.([]any)
			args := make([]string, 0, len(list))
			for _, el := range list {
				if s, ok := el.(string); ok {
					args = append(args, s)
				}
			}
			if len(args) == 0 || len(args) != len(list) || args[0] == "" {
				return Source{}, errors.New("command is a list of strings, the program first")
			}
			return Source{Command: args}, nil
		case key == "env", key == "file":
			return Source{}, fmt.Errorf("%s is a string that is not empty", key)
		}
		return Source{}, fmt.Errorf("unknown source %q; use env, file or command", key)
	}
	return Source{}, nil
}
