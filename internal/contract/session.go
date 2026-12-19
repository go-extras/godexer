package contract

import (
	"fmt"
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// Session is the contract of a session type or of an interface (gdx.md,
// sections 25.8 and 30.7).
type Session struct {
	Name string
	// Interface says that other session types implement this one.
	Interface  bool
	Implements []string // the names of interfaces
	Settings   []*CommandArg
	// LogIn has the names of settings of which at least one must be given.
	LogIn []string
}

// Accepts reports whether a session of the type other can be used where s is
// required.
func (s *Session) Accepts(other *Session) bool {
	return s.Name == other.Name || slices.Contains(other.Implements, s.Name)
}

// Has reports whether an operation can be performed with a session of this
// type.
func (s *Session) Has(cmd *Command) bool {
	return cmd.Interface != "" && (s.Name == cmd.Interface || slices.Contains(s.Implements, cmd.Interface))
}

// Setting returns a setting by its name, or nil.
func (s *Session) Setting(name string) *CommandArg {
	for _, a := range s.Settings {
		if a.Name == name {
			return a
		}
	}
	return nil
}

type sessionText struct {
	Implements   []string           `yaml:"implements"`
	Arguments    ordered[fieldText] `yaml:"arguments"`
	Capabilities map[string]any     `yaml:"capabilities"`
}

func (s sessionText) session(name string, named map[string]types.Type, declared ordered[typeText]) (*Session, error) {
	out := &Session{Name: name, Implements: s.Implements}
	if name == "ssh" { // sessions.md, section 4.2; a contract cannot state it
		out.LogIn = []string{"identity", "agent", "password"}
	}
	for _, a := range s.Arguments {
		arg, err := a.value.setting(a.key, named)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", a.key, err)
		}
		if arg.Fields, err = limitsOf(arg.Type, named, declared); err != nil {
			return nil, fmt.Errorf("%s: %w", a.key, err)
		}
		out.Settings = append(out.Settings, arg)
	}
	return out, nil
}

// setting reads a setting. Unlike an argument it can be a secret or a
// session.
func (f fieldText) setting(name string, named map[string]types.Type) (*CommandArg, error) {
	t, diags := syntax.ParseType("contract", f.Type, diag.Pos{})
	if len(diags) > 0 {
		return nil, diags
	}
	switch t.Name.String() {
	case "session":
		return &CommandArg{Name: name, Required: f.Required, Session: t.Args[0].Name.String()}, nil
	case "secret":
		typ, err := resolveType(t.Args[0], named)
		return &CommandArg{Name: name, Type: typ, Required: f.Required, Sink: Accept}, err
	}
	typ, err := resolveType(t, named)
	if err != nil {
		return nil, err
	}
	return f.argument(name, typ)
}

// limitsOf returns the limits of the fields of a record type that the
// extension declares, or nil.
func limitsOf(t types.Type, named map[string]types.Type, declared ordered[typeText]) ([]*CommandArg, error) {
	var out []*CommandArg
	for _, d := range declared {
		if t.Kind != types.Record || named[d.key].Name != t.Name {
			continue
		}
		for _, f := range d.value.Fields {
			field, _ := t.Field(f.key)
			arg, err := f.value.argument(f.key, field.Type)
			if err != nil {
				return nil, err
			}
			out = append(out, arg)
		}
	}
	return out, nil
}
