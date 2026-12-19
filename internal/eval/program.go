package eval

import (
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

// Params computes the defaults of the parameters that are not given. The
// given arguments have the types of the parameters.
func Params(p *ir.Program, given map[string]any) (*Env, error) {
	env := Resources(p)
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
	params := make(map[string]any, len(p.Inputs))
	for _, in := range p.Inputs {
		v, ok := given[in.Var.Name]
		if !ok {
			var err error
			if v, err = Eval(in.Default, env); err != nil {
				return nil, err
			}
		}
		env.Set(in.Var, v)
		for _, also := range in.Also {
			env.Set(also, v)
		}
		params[in.Var.Name] = v
	}
	env.Set(p.Params, params)
	return env, nil
}

// Let computes the values of a block. They become visible together.
func Let(l *ir.Let, env *Env) error {
	for i, v := range l.Vars {
		value, err := Eval(l.Values[i], env)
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
