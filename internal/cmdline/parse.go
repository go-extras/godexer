// Package cmdline derives the command line of a scenario from the
// declarations of its parameters (spec/command-line.md).
package cmdline

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
)

// ErrHelp says that the command line asks for help.
var ErrHelp = errors.New("help requested")

const (
	argsFile   = "args-file"
	help       = "help"
	secretEnv  = "secret-env"
	secretFile = "secret-file"
)

// Line is what the command line gives a scenario.
type Line struct {
	// Args has the values of the parameters. Defaults are not applied.
	Args map[string]any
	// Secrets has the sources that options name, by the name of the secret.
	Secrets map[string]Source
}

// parser collects the arguments of a scenario.
type parser struct {
	inputs  map[string]*ir.Param
	names   []string
	primary *ir.Param
	read    func(path string) ([]byte, error)

	secrets map[string]bool // the names of the secrets

	args    map[string]any
	sources map[string]Source
	// from has the way in which a parameter was given: "option" or
	// "positional".
	from map[string]string
	file *string // the argument file
	errs []error
}

// Parse reads the arguments that follow the path of a scenario. The values
// have the types of the parameters. It reports all errors together, and the
// line has what could be read. read reads the argument file.
func Parse(p *ir.Program, argv []string, read func(path string) ([]byte, error)) (*Line, error) {
	r := &parser{
		inputs: make(map[string]*ir.Param), read: read, secrets: make(map[string]bool),
		args: make(map[string]any), sources: make(map[string]Source), from: make(map[string]string),
	}
	for _, n := range p.Needs {
		if n.Session == "" {
			r.secrets[n.Var.Name] = true
		}
	}
	for _, in := range p.Inputs {
		r.inputs[in.Var.Name] = in
		r.names = append(r.names, in.Var.Name)
		if in.Primary {
			r.primary = in
		}
	}
	line := &Line{Args: r.args, Secrets: r.sources}
	if err := r.parse(argv); err != nil {
		return line, err
	}
	if r.file != nil {
		r.readFile(*r.file)
	}
	for _, in := range p.Inputs {
		if _, ok := r.args[in.Var.Name]; !ok && in.Default == nil && r.from[in.Var.Name] == "" {
			r.failf("%s is required", r.display(in))
		}
	}
	return line, errors.Join(r.errs...)
}

func (r *parser) failf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

// display names a parameter in a message.
func (*parser) display(in *ir.Param) string {
	if in.Primary {
		return fmt.Sprintf("the argument %q", in.Var.Name)
	}
	return "the option --" + in.Var.Name
}

func (r *parser) parse(argv []string) error {
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		switch {
		case arg == "--":
			for _, v := range argv[i+1:] {
				r.positional(v)
			}
			return nil
		case arg == "-h", arg == "--"+help:
			return ErrHelp
		case !strings.HasPrefix(arg, "-"), arg == "-":
			r.positional(arg)
			continue
		case !strings.HasPrefix(arg, "--"):
			r.failf("unknown option %s; put -- before a value that starts with a hyphen", arg)
			continue
		}
		name, value, given := strings.Cut(arg[2:], "=")
		in := r.inputs[name]
		switch {
		case name == argsFile, name == secretEnv, name == secretFile, in != nil && in.Var.Type.Kind != types.Bool:
			if !given {
				if i++; i == len(argv) {
					r.failf("the option --%s needs a value", name)
					return nil
				}
				value = argv[i]
			}
		case in == nil:
			r.unknown(name)
			if !given && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
				i++ // probably its value
			}
			continue
		case !given:
			value = "true"
		}
		if name == secretEnv || name == secretFile {
			r.secret(name, value)
			continue
		}
		if name == argsFile {
			if r.file != nil {
				r.failf("the option --%s is given twice", name)
			}
			r.file = &value
			continue
		}
		r.option(in, value)
	}
	return nil
}

func (r *parser) unknown(name string) {
	hint := ""
	known := slices.Concat(r.names, []string{argsFile, help})
	if len(r.secrets) > 0 {
		known = append(known, secretEnv, secretFile)
	}
	if s := diag.Suggest(name, known); s != "" {
		hint = "; did you mean --" + s + "?"
	}
	r.failf("unknown option --%s%s", name, hint)
}

// secret reads --secret-env name=VARIABLE or --secret-file name=path.
func (r *parser) secret(option, text string) {
	name, value, ok := strings.Cut(text, "=")
	_, twice := r.sources[name]
	switch {
	case !ok || name == "" || value == "":
		r.failf("the option --%s needs the form name=%s", option, map[string]string{secretEnv: "VARIABLE", secretFile: "path"}[option])
	case !r.secrets[name]:
		hint := ""
		if s := diag.Suggest(name, slices.Sorted(maps.Keys(r.secrets))); s != "" {
			hint = "; did you mean " + s + "?"
		}
		r.failf("the scenario has no secret %q%s", name, hint)
	case twice:
		r.failf("the secret %s has two sources on the command line", name)
	case option == secretEnv:
		r.sources[name] = Source{Env: value}
	default:
		r.sources[name] = Source{File: value}
	}
}

func (r *parser) option(in *ir.Param, text string) {
	name := in.Var.Name
	t := in.Var.Type
	if t.Kind == types.Bool && text != "true" && text != "false" {
		r.from[name] = "option"
		r.failf("--%s: expected true or false, found %q", name, text)
		return
	}
	if r.from[name] == "option" && t.Kind != types.List && t.Kind != types.Map {
		r.failf("the option --%s is given twice", name)
		return
	}
	if r.from[name] == "positional" {
		r.failf("%q is given as an argument and as the option --%s", name, name)
		return
	}
	r.from[name] = "option"
	if err := r.add(in, text); err != nil {
		r.failf("--%s: %w", name, err)
	}
}

func (r *parser) positional(text string) {
	if r.primary == nil {
		r.failf("unexpected argument %q; this scenario takes only options", text)
		return
	}
	name := r.primary.Var.Name
	switch r.from[name] {
	case "option":
		r.failf("%q is given as an argument and as the option --%s", name, name)
		return
	case "positional":
		if r.primary.Var.Type.Kind != types.List {
			r.failf("unexpected argument %q after the value of %q", text, name)
			return
		}
	}
	r.from[name] = "positional"
	if r.primary.Var.Type.Kind == types.Map {
		r.failf("%q is a map; give its entries with --%s key=value", name, name)
		return
	}
	if err := r.add(r.primary, text); err != nil {
		r.failf("the argument %q: %w", name, err)
	}
}

// add reads the text of a value, an element or an entry.
func (r *parser) add(in *ir.Param, text string) error {
	name, t := in.Var.Name, in.Var.Type
	if name == help {
		return fmt.Errorf("this parameter can only be given with --%s", argsFile)
	}
	if fileOnly(in) {
		return fmt.Errorf("a value of the type %s can only be given with --%s", t, argsFile)
	}
	switch t.Kind {
	case types.List:
		v, err := scalar(text, *t.Elem)
		if err != nil {
			return err
		}
		list, _ := r.args[name].([]any)
		r.args[name] = append(list, v)
	case types.Map:
		key, rest, ok := strings.Cut(text, "=")
		if !ok {
			return fmt.Errorf("expected key=value, found %q", text)
		}
		v, err := scalar(rest, *t.Elem)
		if err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		m, _ := r.args[name].(map[string]any)
		if m == nil {
			m = make(map[string]any)
			r.args[name] = m
		}
		if _, ok := m[key]; ok {
			return fmt.Errorf("the key %q is given twice", key)
		}
		m[key] = v
	default:
		v, err := scalar(text, t)
		if err != nil {
			return err
		}
		r.args[name] = v
	}
	return nil
}

func scalar(text string, t types.Type) (any, error) {
	if t.Kind == types.String {
		return text, nil
	}
	v, err := rt.Parse(text, t.Kind)
	if err != nil {
		return nil, fmt.Errorf("expected %s, found %q", t.NotNull(), text)
	}
	return v, nil
}

// fileOnly reports whether only the argument file can give a parameter: the
// text of an option cannot have its type, or its option is --help.
func fileOnly(in *ir.Param) bool {
	t := in.Var.Type
	if in.Var.Name == help {
		return true
	}
	if t.Kind == types.List || t.Kind == types.Map {
		return t.Elem == nil || !isScalar(*t.Elem)
	}
	return !isScalar(t)
}

func isScalar(t types.Type) bool {
	switch t.Kind {
	case types.String, types.Int, types.Float, types.Bool, types.Duration, types.Datetime:
		return true
	}
	return false
}

// readFile takes the values of the argument file for the parameters that the
// command line does not give.
func (r *parser) readFile(path string) {
	data, err := r.read(path)
	if err != nil {
		r.failf("--%s: %w", argsFile, err)
		return
	}
	format := "yaml"
	if filepath.Ext(path) == ".json" {
		format = "json"
	}
	doc, err := rt.Document(string(data), format)
	if err != nil {
		r.failf("%s: %w", path, err)
		return
	}
	for _, name := range rt.SortedKeys(doc) {
		in := r.inputs[name]
		if in == nil {
			hint := ""
			if s := diag.Suggest(name, r.names); s != "" {
				hint = fmt.Sprintf("; did you mean %q?", s)
			}
			r.failf("%s: /%s: the scenario has no such parameter%s", path, name, hint)
			continue
		}
		v, err := rt.Bind(doc[name], in.Var.Type, "/"+name)
		if err != nil {
			r.failf("%s: %w", path, err)
			continue
		}
		if r.from[name] == "" {
			r.args[name] = v
		}
	}
}
