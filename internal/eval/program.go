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
	env := NewEnv(nil)
	given, _ := supplied.(map[string]any)
	env.Set(p.Args, given)
	params := make(map[string]any, len(p.Inputs))
	for _, in := range p.Inputs {
		v, ok := given[in.Var.Name]
		if !ok {
			if v, err = Eval(in.Default, env); err != nil {
				return nil, err
			}
		}
		env.Set(in.Var, v)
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
