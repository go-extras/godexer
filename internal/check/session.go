package check

import (
	"cmp"
	"maps"
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// declareNeeds declares the secrets and the sessions that the caller
// provides. They become visible when the parameters are known.
func (c *checker) declareNeeds(f *syntax.File) []*binding {
	var out []*binding
	for _, d := range f.Decls {
		d, ok := d.(*syntax.Need)
		if !ok {
			continue
		}
		need := &ir.Need{Var: &ir.Var{Name: d.Name.Name, Span: c.span(d.Name.Range)}, Doc: d.Doc}
		b := &binding{name: d.Name, v: need.Var, later: true}
		if d.Session {
			if b.session = c.sessionType(d.Type.Name); b.session == nil {
				c.foreign[d.Name.Name] = true
				continue
			}
			need.Session = b.session.Name
		} else {
			need.Var.Type, need.Var.Level = c.secretType(d.Type), ir.Sensitive
		}
		if c.declare(b) {
			c.program.Needs = append(c.program.Needs, need)
			out = append(out, b)
		}
	}
	return out
}

// secretType checks the type of a secret (secrets.md, section 1).
func (c *checker) secretType(t *syntax.Type) types.Type {
	typ := c.typeOf(t)
	if typ.Kind != types.Invalid && !typ.Is(types.String, types.Bytes, types.Scalar) {
		c.reportf(diag.TypeMismatch, t.Range, "a secret has the type string, bytes or a scalar type of an extension, not %s", typ)
		return types.Type{}
	}
	return typ
}

// sessionType finds a session type or an interface.
func (c *checker) sessionType(name *syntax.QName) *contract.Session {
	s := contract.Sessions()[name.String()]
	if s == nil {
		known := slices.Sorted(maps.Keys(contract.Sessions()))
		c.reportf(diag.UnknownType, name.Range, "unknown session type %q%s", name, suggest(name.String(), known))
	}
	return s
}

// sessions is a block of managed sessions whose names are declared.
type sessions struct {
	items []*managed
}

type managed struct {
	node *syntax.Session
	*binding
}

// declareSessions declares the managed sessions of a scenario.
func (c *checker) declareSessions(f *syntax.File) []step {
	var out []step
	for _, d := range f.Decls {
		if d, ok := d.(*syntax.Sessions); ok {
			out = append(out, c.declareSessionBlock(d))
		}
	}
	return out
}

// declareHead declares the values and the sessions of a group, in the order
// of the source.
func (c *checker) declareHead(x *syntax.Group) []step {
	nodes := make([]syntax.Node, 0, len(x.Values)+len(x.Sessions))
	for _, v := range x.Values {
		nodes = append(nodes, v)
	}
	for _, s := range x.Sessions {
		nodes = append(nodes, s)
	}
	slices.SortFunc(nodes, func(a, b syntax.Node) int {
		return cmp.Compare(a.Position().Start.Offset, b.Position().Start.Offset)
	})
	out := make([]step, 0, len(nodes))
	for _, n := range nodes {
		switch n := n.(type) {
		case *syntax.Values:
			out = append(out, c.declareBlock(n.Fields))
		case *syntax.Sessions:
			out = append(out, c.declareSessionBlock(n))
		}
	}
	return out
}

func (c *checker) declareSessionBlock(d *syntax.Sessions) *sessions {
	out := &sessions{}
	for _, item := range d.Items {
		m := &managed{node: item, binding: &binding{
			name: item.Name, v: &ir.Var{Name: item.Name.Name, Span: c.span(item.Name.Range)}, later: true,
		}}
		m.session = c.sessionType(item.Type)
		if m.session != nil && m.session.Interface {
			c.reportf(diag.UnknownType, item.Type.Range, "%q is an interface; a session has one of the types that implement it", item.Type)
			m.session = nil
		}
		if m.session == nil {
			c.foreign[item.Name.Name] = true
			continue
		}
		if c.declare(m.binding) {
			out.items = append(out.items, m)
		}
	}
	return out
}

func (*sessions) publish(*checker) {}

func (s *sessions) check(c *checker) ir.Step {
	out := &ir.Sessions{}
	for _, m := range s.items {
		out.Items = append(out.Items, c.managed(m))
		m.later = false
	}
	return out
}

// managed checks the settings of a session.
func (c *checker) managed(m *managed) *ir.Session {
	x := m.node
	out := &ir.Session{Var: m.v, Type: m.session.Name}
	t := types.Type{Kind: types.Record, Name: m.session.Name}
	for _, a := range m.session.Settings {
		if a.Session == "" {
			t.Fields = append(t.Fields, types.Field{
				Name: a.Name, Type: a.Type, Default: a.Default, Optional: !a.Required && a.Default == nil,
			})
		}
	}
	c.duplicates(x.Fields)
	given := make(map[string]bool)
	var fields []*syntax.Field
	for _, f := range x.Fields {
		given[f.Key] = true
		if a := m.session.Setting(f.Key); a != nil && a.Session != "" {
			out.Via = c.sessionValue(f.Value, contract.Sessions()[a.Session])
			continue
		}
		fields = append(fields, f)
	}
	for _, a := range m.session.Settings {
		if a.Session != "" && a.Required && !given[a.Name] {
			c.reportf(diag.MissingArgument, x.Name.Range, "the setting %q is required", a.Name)
		}
	}
	if ways := m.session.LogIn; ways != nil && !slices.ContainsFunc(ways, func(name string) bool { return given[name] }) {
		c.reportf(diag.MissingArgument, x.Name.Range, "a session of the type %s needs one of %v to log in", m.session.Name, ways)
	}
	out.Settings = c.build(&construction{
		Node: x, typ: t, fields: fields, at: x.Name.Range, unknown: diag.UnknownArgument,
	})
	c.finish(out.Settings)
	for _, f := range out.Settings.Fields {
		c.argument(f, m.session.Setting(f.Name))
	}
	return out
}

// sessionValue checks a place that takes a session of a type, and returns
// the session, or nil after an error.
func (c *checker) sessionValue(x syntax.Value, want *contract.Session) *ir.Var {
	expr, isExpr := x.(syntax.Expr)
	if !isExpr {
		c.reportf(diag.TypeMismatch, x.Position(), "expected the name of a session")
		return nil
	}
	id, ok := unparen(expr).(*syntax.Ident)
	if !ok {
		c.reportf(diag.TypeMismatch, x.Position(), "expected the name of a session")
		return nil
	}
	if c.foreign[id.Name] {
		return nil
	}
	b := c.scope.find(id.Name)
	switch {
	case b == nil || b.later:
		c.ident(id) // reports it
		return nil
	case b.session == nil:
		c.reportf(diag.TypeMismatch, id.Range, "expected a session of the type %s; %q is none", want.Name, id.Name)
		return nil
	case !want.Accepts(b.session):
		c.reportf(diag.TypeMismatch, id.Range, "expected a session of the type %s, got one of the type %s", want.Name, b.session.Name)
		return nil
	}
	return b.v
}

// operationOf finds an operation that a session performs.
func (c *checker) operationOf(b *binding, name *syntax.QName, op *ir.Op) *contract.Command {
	if b.later {
		c.reportf(diag.NotVisible, name.Range, "%q is declared later", b.v.Name)
		return nil
	}
	commands := maps.Clone(contract.Commands())
	maps.DeleteFunc(commands, func(_ string, cmd *contract.Command) bool { return !b.session.Has(cmd) })
	if len(name.Parts) == 1 {
		c.reportf(diag.UnknownCommand, name.Range, "%q is a session; name one of its operations, for example %s.exec", name, name)
		return nil
	}
	cmd := c.registered(name, 1, commands)
	if cmd != nil {
		op.Session, op.Name = b.v, cmd.Name
	}
	return cmd
}

// using checks the secrets and the sessions that an invocation passes to a
// module (secrets.md, section 6, and sessions.md, section 3).
func (c *checker) using(x *syntax.Invoke, op *ir.Op) {
	c.duplicates(x.Using)
	var needs []*ir.Need
	if op.Module != nil {
		needs = op.Module.Needs
	}
	given := make(map[string]bool)
	for _, f := range x.Using {
		given[f.Key] = true
		i := slices.IndexFunc(needs, func(n *ir.Need) bool { return n.Var.Name == f.Key })
		if i < 0 {
			names := make([]string, len(needs))
			for i, n := range needs {
				names[i] = n.Var.Name
			}
			c.reportf(diag.UnknownArgument, keyRange(f), "%s needs no secret and no session %q%s", op.Name, f.Key, suggest(f.Key, names))
			continue
		}
		need := needs[i]
		out := &ir.Binding{Need: need.Var}
		if need.Session != "" {
			out.Session = c.sessionValue(f.Value, contract.Sessions()[need.Session])
		} else {
			out.Value = c.value(f.Value, &need.Var.Type)
			c.assign(out.Value, need.Var.Type)
		}
		op.Using = append(op.Using, out)
	}
	for _, n := range needs {
		if !given[n.Var.Name] {
			c.reportf(diag.MissingResource, headOf(x), "%s needs %q; give it with using", op.Name, n.Var.Name)
		}
	}
}
