package eval

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// Bind checks the arguments of a scenario and computes the defaults of its
// parameters.
func Bind(p *ir.Program, args map[string]any) (*Env, error) {
	supplied, err := rt.Bind(args, p.Args.Type, "")
	if err != nil {
		return nil, err
	}
	given, _ := supplied.(map[string]any)
	return Params(p, given)
}

// Secrets gives the secrets of a scenario their values. The values have the
// types of the secrets: a string or bytes.
func Secrets(p *ir.Program, env *Env, values map[string]any) error {
	var missing []string
	for _, n := range p.Needs {
		if n.Session != "" {
			continue
		}
		v, ok := values[n.Var.Name]
		if !ok || !rt.Is(v, n.Var.Type) {
			missing = append(missing, n.Var.Name)
			continue
		}
		env.Set(n.Var, v)
	}
	if missing != nil {
		return fmt.Errorf("no value for the secrets %s", strings.Join(missing, ", "))
	}
	return nil
}

// Params computes the defaults of the parameters that are not given. The
// given arguments have the types of the parameters.
func Params(p *ir.Program, given map[string]any) (*Env, error) {
	env := Resources(p)
	if rt.HasNotKept(given) {
		env.AllowNotKept()
	}
	env.Set(p.Args, given)
	for _, v := range p.AlsoArgs {
		part := make(map[string]any)
		for _, f := range v.Type.Fields {
			if x, ok := given[f.Name]; ok {
				part[f.Name] = x
			}
		}
		env.Set(v, part)
	}
	ps := &params{env: env, given: given, values: make(map[string]any, len(p.Inputs)), of: make(map[*ir.Var]*ir.Param)}
	for _, in := range p.Inputs {
		ps.of[in.Var] = in
		for _, also := range in.Also {
			ps.of[also] = in
		}
	}
	for _, in := range p.Inputs {
		if err := ps.set(in); err != nil {
			return nil, err
		}
	}
	env.Set(p.Params, ps.values)
	return env, nil
}

// params computes the defaults of parameters in the order of their
// declaration, each after the parameters that it reads (gdx.md, section
// 13.14). The check rejects defaults that read each other in a cycle.
type params struct {
	env    *Env
	given  map[string]any
	values map[string]any
	of     map[*ir.Var]*ir.Param // the parameter of a variable
}

func (ps *params) set(in *ir.Param) error {
	if _, done := ps.values[in.Var.Name]; done {
		return nil
	}
	v, ok := ps.given[in.Var.Name]
	if !ok {
		for _, r := range in.Reads {
			if dep := ps.of[r]; dep != nil && dep != in {
				if err := ps.set(dep); err != nil {
					return err
				}
			}
		}
		var err error
		if v, err = Eval(in.Default, ps.env); NotKept(err) {
			v, err = rt.NotKept, nil // resume.md, section 7.2
		}
		if err != nil {
			return err
		}
	}
	ps.env.Set(in.Var, v)
	for _, also := range in.Also {
		ps.env.Set(also, v)
	}
	ps.values[in.Var.Name] = v
	return nil
}

// Let computes the values of a block. They become visible together.
func Let(l *ir.Let, env *Env) error {
	for i, v := range l.Vars {
		value, err := Eval(l.Values[i], env)
		switch {
		case errors.Is(err, ErrUnknown):
			value, err = rt.Unknown, nil // dry-run.md, section 3.2
		case NotKept(err):
			value, err = rt.NotKept, nil // resume.md, section 7.2
		}
		if err != nil {
			return err
		}
		env.Set(v, value)
	}
	return nil
}

// Resources returns an Env with the static files of a program only.
func Resources(p *ir.Program) *Env {
	env := NewEnv(nil)
	for _, r := range p.Resources {
		env.Set(r.Var, r.Values)
	}
	return env
}
