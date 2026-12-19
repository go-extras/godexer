package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/spec"
)

// Command is the contract of an operation (gdx.md, section 30.4).
type Command struct {
	Name string
	// Interface is the session interface that the operation belongs to, or
	// "" if it needs no machine.
	Interface string
	Primary   string // the name of the primary argument, or ""
	Args      []*CommandArg
	// Result has the fields of the result apart from the common ones.
	Result []types.Field
	// Output is the type of the published output, or nil.
	Output *types.Type
	// Sensitive has the names of the result fields that are always sensitive.
	Sensitive []string
	// SensitiveIf maps a result field to the argument whose level it has:
	// the field is sensitive if the value of the argument is not public.
	SensitiveIf map[string]string
	// Reconciles says that the operation can be performed again after an
	// unknown outcome.
	Reconciles bool
	// Planning is the capability "planning": "true", "conditional" or "".
	// Applies is the capability "application". Together they say what a dry
	// run does with the operation (dry-run.md, section 2).
	Planning string
	Applies  bool
}

// CommandArg is an argument of an operation, or a setting of a session.
type CommandArg struct {
	Name     string
	Type     types.Type
	Required bool
	Default  *types.Constant // nil if there is none
	Sink     string          // Accept, Expose, or "" for a public sink
	// Literal says how a string literal in the place of the argument is
	// read: LiteralCommand, LiteralScript, or "" as a string.
	Literal string
	// Session is the session type of a setting that is a session, or "".
	Session string
	// Fields has the limits of the fields if the argument is a record.
	Fields []*CommandArg
	limits
	rule func(v any) error
}

// The classes of sinks that take sensitive values (gdx.md, section 30.12).
const (
	Accept = "accept"
	Expose = "expose"
)

// The ways in which a string literal can be read (gdx.md, section 30.4).
const (
	LiteralCommand = "command"
	LiteralScript  = "script"
)

// limits are what a contract says about the value of an argument.
type limits struct {
	Enum     []string `yaml:"enum"`
	MinItems int      `yaml:"minItems"`
	min, max any
}

// Arg returns an argument by its name, or nil.
func (c *Command) Arg(name string) *CommandArg {
	for _, a := range c.Args {
		if a.Name == name {
			return a
		}
	}
	return nil
}

// ordered is a mapping that keeps the order of its keys.
type ordered[T any] []entry[T]

type entry[T any] struct {
	key   string
	value T
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (o *ordered[T]) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: expected a mapping", n.Line)
	}
	for i := 0; i < len(n.Content); i += 2 {
		e := entry[T]{key: n.Content[i].Value}
		if err := strict(n.Content[i+1], &e.value); err != nil {
			return fmt.Errorf("line %d: %s: %w", n.Content[i].Line, e.key, err)
		}
		*o = append(*o, e)
	}
	return nil
}

// strict decodes a node and rejects unknown keys, which Node.Decode ignores.
func strict(n *yaml.Node, out any) error {
	text, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	if err := dec.Decode(out); !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

type (
	fieldText struct {
		limits    `yaml:",inline"`
		Type      string    `yaml:"type"`
		Optional  bool      `yaml:"optional"`
		Required  bool      `yaml:"required"`
		Default   yaml.Node `yaml:"default"` // its kind is 0 if there is none
		Minimum   any       `yaml:"minimum"`
		Maximum   any       `yaml:"maximum"`
		Sensitive any       `yaml:"sensitive"` // a sink class; for a result true, or the name of an argument
		Literal   string    `yaml:"literal"`
	}

	commandText struct {
		Receiver     string             `yaml:"receiver"`
		Primary      string             `yaml:"primary"`
		Arguments    ordered[fieldText] `yaml:"arguments"`
		Result       ordered[fieldText] `yaml:"result"`
		Capabilities map[string]any     `yaml:"capabilities"`
	}

	typeText struct {
		Fields ordered[fieldText] `yaml:"fields"`
		Scalar string             `yaml:"scalar"`
	}

	interfaceText struct {
		Default  string                 `yaml:"default"`
		Commands map[string]commandText `yaml:"commands"`
	}

	libraryText struct {
		Name       string                   `yaml:"name"`
		Version    string                   `yaml:"version"`
		Language   int                      `yaml:"language"`
		Types      ordered[typeText]        `yaml:"types"`
		Interfaces map[string]interfaceText `yaml:"interfaces"`
		Sessions   map[string]sessionText   `yaml:"sessions"`
		Commands   map[string]commandText   `yaml:"commands"`
		Functions  map[string]*Function     `yaml:"functions"`
	}
)

// Library holds the contracts of the standard library or of an extension.
type Library struct {
	Name, Version string
	Commands      map[string]*Command
	Functions     map[string]*Function
	Types         map[string]types.Type
	// Sessions has the session types and the interfaces.
	Sessions map[string]*Session
}

// builtin has the contracts that every profile of this engine contains: the
// core operations and the extensions godexer/ssh and godexer/http. The
// operations of an extension have its name before their own, as http.get.
var builtin = sync.OnceValue(func() *Library {
	out := &Library{
		Commands: make(map[string]*Command), Types: make(map[string]types.Type), Sessions: make(map[string]*Session),
	}
	for _, name := range []string{"core", "ssh", "http"} {
		text, err := spec.Contracts.ReadFile("contracts/" + name + ".yaml")
		if err != nil {
			panic(err)
		}
		doc, err := decode(text)
		if err != nil {
			panic(fmt.Sprintf("%s: %v", name, err)) // part of the program
		}
		lib, err := doc.library(out.Types)
		if err != nil {
			panic(fmt.Sprintf("%s: %v", name, err))
		}
		for key, cmd := range lib.Commands {
			if name != "core" {
				cmd.Name = name + "." + key
			}
			out.Commands[cmd.Name] = cmd
		}
		maps.Copy(out.Sessions, lib.Sessions)
		for key, t := range lib.Types {
			if name != "core" {
				key = name + "." + key
			}
			out.Types[key] = t
		}
	}
	all := networkRules()
	maps.Copy(all, rules)
	for name, rule := range all {
		command, arg, _ := strings.Cut(name, " ")
		out.Commands[command].Arg(arg).rule = rule
	}
	for _, cmd := range out.Commands {
		if a := cmd.Arg("path"); a != nil && cmd.Interface == "host" {
			a.rule = checkPath
		}
	}
	return out
})

// Commands returns the contracts of the core operations by name.
func Commands() map[string]*Command { return builtin().Commands }

// Sessions returns the session types and the interfaces by name.
func Sessions() map[string]*Session { return builtin().Sessions }

// ScalarTypes returns the scalar types of the standard extensions by name.
func ScalarTypes() map[string]types.Type {
	out := maps.Clone(builtin().Types)
	maps.DeleteFunc(out, func(_ string, t types.Type) bool { return t.Kind != types.Scalar })
	return out
}

// ErrorType is the type of the field "error" of a result.
func ErrorType() types.Type { return builtin().Types["Error"] }

func decode(text []byte) (*libraryText, error) {
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	doc := new(libraryText)
	return doc, dec.Decode(doc)
}

// Parse reads the contracts of an extension (gdx.md, section 30). They can
// use the types of the core contracts.
func Parse(text []byte) (*Library, error) {
	doc, err := decode(text)
	if err != nil {
		return nil, err
	}
	switch {
	case doc.Name == "":
		return nil, errors.New("the contract has no name")
	case doc.Language != 2:
		return nil, fmt.Errorf("the contract is for version %d of the language, not 2", doc.Language)
	case doc.Interfaces != nil, doc.Sessions != nil:
		return nil, errors.New("sessions and interfaces of extensions are not supported yet")
	}
	return doc.library(builtin().Types)
}

// library resolves the types in the contracts. known has types that they can
// use in addition to their own.
func (doc *libraryText) library(known map[string]types.Type) (*Library, error) {
	named, err := doc.resolveTypes(known)
	if err != nil {
		return nil, err
	}
	out := &Library{
		Name: doc.Name, Version: doc.Version,
		Commands: make(map[string]*Command), Functions: doc.Functions, Types: make(map[string]types.Type),
		Sessions: make(map[string]*Session),
	}
	for _, t := range doc.Types {
		out.Types[t.key] = named[t.key]
	}
	add := func(name, owner string, c commandText) error {
		cmd, err := c.command(name, named)
		if err != nil {
			return fmt.Errorf("the operation %s: %w", name, err)
		}
		cmd.Interface = owner
		out.Commands[name] = cmd
		return nil
	}
	for owner, i := range doc.Interfaces {
		out.Sessions[owner] = &Session{Name: owner, Interface: true}
		for name, c := range i.Commands {
			if err := add(name, owner, c); err != nil {
				return nil, err
			}
		}
	}
	for name, c := range doc.Commands {
		if err := add(name, c.Receiver, c); err != nil {
			return nil, err
		}
	}
	for name, s := range doc.Sessions {
		if out.Sessions[name], err = s.session(name, named, doc.Types); err != nil {
			return nil, fmt.Errorf("the session type %s: %w", name, err)
		}
	}
	return out, resolveFunctions(doc.Functions, named)
}

// resolveTypes returns the declared types together with the known ones. A
// type can use those that stand before it. The types of an extension can
// also be named with its name.
func (doc *libraryText) resolveTypes(known map[string]types.Type) (map[string]types.Type, error) {
	named := maps.Clone(known)
	if named == nil {
		named = make(map[string]types.Type)
	}
	for _, t := range doc.Types {
		typ := types.Type{Kind: types.Record, Name: t.key}
		if doc.Name != "core" {
			typ.Name = doc.Name + "." + t.key
		}
		if t.value.Scalar != "" {
			if typ.Kind = types.Scalar; t.value.Scalar != "string" || t.value.Fields != nil {
				return nil, fmt.Errorf("the type %s: a scalar type has the key scalar with the value string, and no fields", t.key)
			}
		}
		for _, f := range t.value.Fields {
			field, err := f.value.field(f.key, named)
			if err != nil {
				return nil, fmt.Errorf("the type %s: %s: %w", t.key, f.key, err)
			}
			typ.Fields = append(typ.Fields, field)
		}
		named[t.key], named[typ.Name] = typ, typ
	}
	return named, nil
}

// constant reads a value in the notation of portability.md, section 16.
func constant(v any, t types.Type) (any, error) {
	if n, ok := v.(*yaml.Node); ok {
		v = nil
		if err := n.Decode(&v); err != nil {
			return nil, err
		}
	}
	v, err := rt.FromNotation(v)
	if err != nil || v == nil {
		return nil, err
	}
	return rt.Bind(v, t, "")
}

func (f fieldText) argument(name string, t types.Type) (*CommandArg, error) {
	out := &CommandArg{Name: name, Type: t, Required: f.Required, limits: f.limits, Literal: f.Literal}
	switch {
	case f.Literal == LiteralCommand && t.String() != "list[string]",
		f.Literal == LiteralScript && t.String() != "string":
		return nil, fmt.Errorf("literal: %s does not fit the type %s", f.Literal, t)
	case f.Literal != "" && f.Literal != LiteralCommand && f.Literal != LiteralScript:
		return nil, fmt.Errorf("literal: unknown value %q", f.Literal)
	}
	out.Sink, _ = f.Sensitive.(string)
	var err error
	if f.Default.Kind != 0 {
		v, err := constant(&f.Default, t)
		if err != nil {
			return nil, err
		}
		out.Default = &types.Constant{Value: v}
	}
	if out.min, err = constant(f.Minimum, t); err != nil {
		return nil, err
	}
	out.max, err = constant(f.Maximum, t)
	return out, err
}

func (f fieldText) field(name string, named map[string]types.Type) (types.Field, error) {
	t, err := contractType(f.Type, named)
	if err != nil {
		return types.Field{}, err
	}
	out := types.Field{Name: name, Type: t, Optional: f.Optional}
	if f.Default.Kind != 0 {
		v, err := constant(&f.Default, t)
		if err != nil {
			return types.Field{}, err
		}
		out.Default = &types.Constant{Value: v}
	}
	return out, nil
}

func (c commandText) command(name string, named map[string]types.Type) (*Command, error) {
	out := &Command{Name: name, Primary: c.Primary}
	out.Reconciles, _ = c.Capabilities["reconciliation"].(bool)
	out.Applies, _ = c.Capabilities["application"].(bool)
	switch v := c.Capabilities["planning"]; v {
	case true:
		out.Planning = "true"
	case "conditional":
		out.Planning = "conditional"
	}
	for _, a := range c.Arguments {
		arg, err := a.value.setting(a.key, named) // an argument can be a secret, as a setting can
		if err != nil {
			return nil, err
		}
		out.Args = append(out.Args, arg)
	}
	for _, r := range c.Result {
		f, err := r.value.field(r.key, named)
		if err != nil {
			return nil, err
		}
		switch v := r.value.Sensitive.(type) {
		case bool:
			if v {
				out.Sensitive = append(out.Sensitive, r.key)
			}
		case string:
			if out.Arg(v) == nil {
				return nil, fmt.Errorf("%s: the result field %s has the level of an argument %s that does not exist", name, r.key, v)
			}
			if out.SensitiveIf == nil {
				out.SensitiveIf = make(map[string]string)
			}
			out.SensitiveIf[r.key] = v
		}
		if r.key == "output" {
			out.Output = &f.Type
			continue
		}
		out.Result = append(out.Result, f)
	}
	return out, nil
}
