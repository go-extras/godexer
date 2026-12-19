package contract

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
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
	// Reconciles says that the operation can be performed again after an
	// unknown outcome.
	Reconciles bool
}

// CommandArg is an argument of an operation.
type CommandArg struct {
	Name     string
	Type     types.Type
	Required bool
	Default  *types.Constant // nil if there is none
	Sink     string          // accept, expose, or "" for a public sink
	limits
}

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
		if err := n.Content[i+1].Decode(&e.value); err != nil {
			return err
		}
		*o = append(*o, e)
	}
	return nil
}

type (
	fieldText struct {
		limits    `yaml:",inline"`
		Type      string `yaml:"type"`
		Optional  bool   `yaml:"optional"`
		Required  bool   `yaml:"required"`
		Default   any    `yaml:"default"`
		Minimum   any    `yaml:"minimum"`
		Maximum   any    `yaml:"maximum"`
		Sensitive any    `yaml:"sensitive"` // a sink class, or true for a result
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
		Sessions   map[string]any           `yaml:"sessions"`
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
}

var core = sync.OnceValue(func() *Library {
	text, err := spec.Contracts.ReadFile("contracts/core.yaml")
	if err != nil {
		panic(err)
	}
	var doc libraryText
	if err := yaml.Unmarshal(text, &doc); err != nil {
		panic(err)
	}
	out, err := doc.library(nil)
	if err != nil {
		panic(fmt.Sprintf("contracts/core.yaml: %v", err)) // part of the program
	}
	return out
})

// Commands returns the contracts of the core operations by name.
func Commands() map[string]*Command { return core().Commands }

// ErrorType is the type of the field "error" of a result.
func ErrorType() types.Type { return core().Types["Error"] }

// Parse reads the contracts of an extension (gdx.md, section 30). They can
// use the types of the core contracts.
func Parse(text []byte) (*Library, error) {
	dec := yaml.NewDecoder(bytes.NewReader(text))
	dec.KnownFields(true)
	var doc libraryText
	if err := dec.Decode(&doc); err != nil {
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
	return doc.library(core().Types)
}

// library resolves the types in the contracts. known has types that they can
// use in addition to their own.
func (doc *libraryText) library(known map[string]types.Type) (*Library, error) {
	named, err := resolveTypes(doc.Types, known)
	if err != nil {
		return nil, err
	}
	out := &Library{
		Name: doc.Name, Version: doc.Version,
		Commands: make(map[string]*Command), Functions: doc.Functions, Types: make(map[string]types.Type),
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
	return out, resolveFunctions(doc.Functions, named)
}

// resolveTypes returns the declared types together with the known ones. A
// type can use those that stand before it.
func resolveTypes(list ordered[typeText], known map[string]types.Type) (map[string]types.Type, error) {
	named := maps.Clone(known)
	if named == nil {
		named = make(map[string]types.Type)
	}
	for _, t := range list {
		typ := types.Type{Kind: types.Record, Name: t.key}
		for _, f := range t.value.Fields {
			field, err := f.value.field(f.key, named)
			if err != nil {
				return nil, fmt.Errorf("the type %s: %s: %w", t.key, f.key, err)
			}
			typ.Fields = append(typ.Fields, field)
		}
		named[t.key] = typ
	}
	return named, nil
}

// constant reads a value in the notation of portability.md, section 16.
func constant(v any, t types.Type) (any, error) {
	v, err := rt.FromNotation(v)
	if err != nil || v == nil {
		return nil, err
	}
	return rt.Bind(v, t, "")
}

func (f fieldText) argument(name string, t types.Type) (*CommandArg, error) {
	out := &CommandArg{Name: name, Type: t, Required: f.Required, limits: f.limits}
	out.Sink, _ = f.Sensitive.(string)
	v, err := constant(f.Default, t)
	if err != nil {
		return nil, err
	}
	if f.Default != nil {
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
	if f.Default != nil {
		v, err := constant(f.Default, t)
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
	for _, a := range c.Arguments {
		f, err := a.value.field(a.key, named)
		if err != nil {
			return nil, err
		}
		arg, err := a.value.argument(a.key, f.Type)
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
		if r.key == "output" {
			out.Output = &f.Type
			continue
		}
		out.Result = append(out.Result, f)
	}
	return out, nil
}
