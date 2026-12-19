package eval

import (
	"bytes"
	"errors"
	"strings"

	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/rt"
)

// render evaluates a template. Its program has parameters, values and an
// output (gdx.md, section 22).
func render(x *ir.Render, env *Env) (any, error) {
	v, err := Eval(x.Args, env)
	if err != nil {
		return nil, err
	}
	args, _ := v.(map[string]any)
	out, err := transform(x.Template, args)
	if e, ok := errors.AsType[*Error](err); ok {
		e.Frames = append(e.Frames, x.Frame)
	}
	return out, err
}

func transform(p *ir.Program, args map[string]any) (any, error) {
	env, err := Params(p, args)
	if err != nil {
		return nil, err
	}
	for _, s := range p.Steps {
		if let, ok := s.(*ir.Let); ok {
			if err := Let(let, env); err != nil {
				return nil, err
			}
		}
	}
	return Eval(p.Output, env)
}

// interpolate joins the parts of a text.
func interpolate(x *ir.Interp, env *Env) (any, error) {
	var out []byte
	removed := false // the last part was a fragment without texts
	for _, part := range x.Parts {
		var text string
		f, isFragment := part.(*ir.Fragment)
		if isFragment {
			lines, err := fragment(f, env)
			if err != nil {
				return nil, err
			}
			if removed = lines == nil; removed {
				continue
			}
			text = strings.Join(lines, "\n")
		} else {
			v, err := Eval(part, env)
			if err != nil {
				return nil, err
			}
			text = rt.Format(v)
		}
		if removed { // and the line feed after it
			text, removed = strings.TrimPrefix(text, "\n"), false
		}
		out = append(out, text...)
	}
	if removed { // it was the last line, which has no line feed
		out = bytes.TrimSuffix(out, []byte("\n"))
	}
	return string(out), nil
}

// fragment returns the lines of a fragment, or nil if it has no texts (gdx.md,
// section 22.2).
func fragment(x *ir.Fragment, env *Env) ([]string, error) {
	v, err := Eval(x.X, env)
	if err != nil {
		return nil, err
	}
	separator := "\n"
	if x.Separator != nil {
		s, err := Eval(x.Separator, env)
		if err != nil {
			return nil, err
		}
		separator, _ = s.(string)
	}
	list, _ := v.([]any)
	if len(list) == 0 {
		return nil, nil
	}
	texts := make([]string, len(list))
	for i, el := range list {
		s, _ := el.(string)
		texts[i] = strings.TrimSuffix(s, "\n")
	}
	lines := strings.Split(strings.Join(texts, separator), "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = x.Indent + line
		}
	}
	return lines, nil
}
