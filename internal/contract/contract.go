// Package contract reads the contracts of the standard library, which are
// data files of the specification (gdx.md, section 30.6).
package contract

import (
	"fmt"
	"maps"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/rt"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/spec"
	"github.com/go-extras/godexer/syntax"
)

// Function is the contract of a standard function (gdx.md, section 30.6).
type Function struct {
	Signature `yaml:",inline"`
	Rule      string       `yaml:"rule"`
	Overloads []*Signature `yaml:"overloads"`

	// Pure and Deterministic are true if they are nil.
	Pure          *bool `yaml:"pure"`
	Deterministic *bool `yaml:"deterministic"`

	// Impl calls a function of an extension. It is nil for a standard
	// function.
	Impl func(args []any) (any, error) `yaml:"-"`
}

// Signature is one way to call a function.
type Signature struct {
	Params         []*TypeParam `yaml:"typeParameters"`
	Args           []*Argument  `yaml:"arguments"`
	Returns        string       `yaml:"returns"`
	ReturnsMissing bool         `yaml:"returnsMissing"`
	Errors         []struct {
		Code string `yaml:"code"`
		When string `yaml:"when"`
	} `yaml:"errors"`

	// Result is the type of the result; it can contain type parameters.
	Result types.Type `yaml:"-"`
}

// TypeParam is a type parameter of a function.
type TypeParam struct {
	Name       string `yaml:"name"`
	Constraint string `yaml:"constraint"`
	Explicit   bool   `yaml:"explicit"`
}

// Argument is an argument of a function.
type Argument struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type"`
	Default  *any   `yaml:"default"`
	Named    bool   `yaml:"named"`
	Variadic bool   `yaml:"variadic"`
	Lazy     bool   `yaml:"lazy"`
	Missing  bool   `yaml:"missing"`
	Minimum  *int64 `yaml:"minimum"`
	Maximum  *int64 `yaml:"maximum"`
	Format   string `yaml:"format"`

	// Resolved is the type; it can contain type parameters.
	Resolved types.Type `yaml:"-"`
}

// Signatures returns all ways to call the function.
func (f *Function) Signatures() []*Signature {
	if f.Overloads != nil {
		return f.Overloads
	}
	return []*Signature{&f.Signature}
}

// Functions returns the contracts of the standard functions. They are part
// of the program, so an error in them is a bug.
var Functions = sync.OnceValue(func() map[string]*Function {
	text, err := spec.Contracts.ReadFile("contracts/functions.yaml")
	if err != nil {
		panic(err)
	}
	var doc struct {
		Functions map[string]*Function `yaml:"functions"`
	}
	if err := yaml.Unmarshal(text, &doc); err != nil {
		panic(err)
	}
	if err := resolveFunctions(doc.Functions, nil); err != nil {
		panic(err)
	}
	return doc.Functions
})

func resolveFunctions(functions map[string]*Function, named map[string]types.Type) error {
	for name, f := range functions {
		for _, s := range f.Signatures() {
			if err := s.resolve(named); err != nil {
				return fmt.Errorf("the function %s: %w", name, err)
			}
		}
	}
	return nil
}

func (s *Signature) resolve(named map[string]types.Type) error {
	params := maps.Clone(named)
	if params == nil {
		params = make(map[string]types.Type)
	}
	for _, p := range s.Params {
		params[p.Name] = types.Type{Kind: types.Var, Name: p.Name}
	}
	var err error
	for _, a := range s.Args {
		if a.Resolved, err = contractType(a.Type, params); err != nil {
			return err
		}
		if a.Default != nil {
			if *a.Default, err = rt.FromNotation(*a.Default); err != nil {
				return err
			}
		}
	}
	if s.Returns != "" {
		s.Result, err = contractType(s.Returns, params)
	}
	return err
}

func contractType(text string, params map[string]types.Type) (types.Type, error) {
	t, diags := syntax.ParseType("contract", text, diag.Pos{})
	if len(diags) > 0 {
		return types.Type{}, diags
	}
	return resolveType(t, params)
}

func resolveType(t *syntax.Type, params map[string]types.Type) (types.Type, error) {
	name := t.Name.String()
	out, ok := params[name]
	if k, builtin := types.Builtin[name]; builtin {
		out, ok = types.Of(k), true
	}
	if name == "stream" { // a resource type that only a contract can name
		out, ok = types.Of(types.Stream), true
	}
	if k := map[string]types.Kind{"list": types.List, "map": types.Map}[name]; k != 0 && len(t.Args) == 1 {
		elem, err := resolveType(t.Args[0], params)
		if err != nil {
			return out, err
		}
		out, ok = types.Type{Kind: k, Elem: &elem}, true
	}
	if !ok {
		return out, fmt.Errorf("unknown type %s", name)
	}
	if t.Nullable {
		out = out.OrNull()
	}
	return out, nil
}
