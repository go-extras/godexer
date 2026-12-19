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
	params := make(map[string]any, len(p.Inputs))
	for _, in := range p.Inputs {
		v, ok := given[in.Var.Name]
		if !ok {
			var err error
			if v, err = Eval(in.Default, env); NotKept(err) {
				v, err = rt.NotKept, nil // resume.md, section 7.2
			}
			if err != nil {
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
