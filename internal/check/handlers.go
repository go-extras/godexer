package check

import (
	"slices"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/syntax"
)

// handler is a declared handler (gdx.md, section 27).
type handler struct {
	node *syntax.Handler
	out  *ir.Handler
	// notifies has the handlers that the steps of this one notify.
	notifies []*handler
}

// declareHandlers declares the handlers of a scope in its name space. It
// returns nil if there are none.
func (c *checker) declareHandlers(nodes []*syntax.Handler) (*ir.Handlers, []*handler) {
	if len(nodes) == 0 {
		return nil, nil
	}
	out := &ir.Handlers{Pending: &ir.Var{Name: "handlers"}}
	var declared []*handler
	c.scope.handlers = make(map[string]*handler)
	for _, n := range nodes {
		name := n.Name.Name
		if c.scope.handlers[name] != nil {
			c.reportf(diag.DuplicateDeclaration, n.Name.Range, "the handler %q is declared twice", name)
			continue
		}
		h := &handler{node: n, out: &ir.Handler{Name: name, Span: c.span(n.Name.Range), Pending: out.Pending}}
		c.scope.handlers[name] = h
		out.List = append(out.List, h.out)
		declared = append(declared, h)
	}
	return out, declared
}

// fileHandlers returns the handlers that a file declares.
func fileHandlers(f *syntax.File) []*syntax.Handler {
	var out []*syntax.Handler
	for _, d := range f.Decls {
		if h, ok := d.(*syntax.Handler); ok {
			out = append(out, h)
		}
	}
	return out
}

// checkHandlers checks the steps of handlers. They run at the end of their
// scope, so they see what its last step sees.
func (c *checker) checkHandlers(hs []*handler) {
	outer := c.handler
	for _, h := range hs {
		c.handler = h
		c.within(nil, func() {
			h.out.Steps = c.checkSteps(c.declareSteps(h.node.Steps), sequential)
		})
	}
	c.handler = outer
	c.handlerCycles(hs)
}

// handlerCycles reports handlers that notify each other in a cycle, once
// for a cycle, at the first handler of the cycle in the source.
func (c *checker) handlerCycles(hs []*handler) {
	reported := make(map[*handler]bool)
	var path []*handler
	var visit func(h *handler)
	visit = func(h *handler) {
		if i := slices.Index(path, h); i >= 0 {
			cycle := path[i:]
			if slices.ContainsFunc(cycle, func(h *handler) bool { return reported[h] }) {
				return
			}
			first := cycle[0]
			for _, h := range cycle {
				reported[h] = true
				if h.node.Start.Offset < first.node.Start.Offset {
					first = h
				}
			}
			c.reportf(diag.DependencyCycle, first.node.Name.Range, "the handler %q notifies itself", first.node.Name.Name)
			return
		}
		path = append(path, h)
		for _, next := range h.notifies {
			visit(next)
		}
		path = path[:len(path)-1]
	}
	for _, h := range hs {
		visit(h)
	}
}

// notify resolves the handlers after "notify".
func (c *checker) notify(names []*syntax.Ident) []*ir.Handler {
	var out []*ir.Handler
	for _, id := range names {
		h := c.scope.findHandler(id.Name)
		if h == nil {
			c.reportf(diag.UnknownName, id.Range, "unknown handler %q", id.Name)
			continue
		}
		if c.handler != nil {
			c.handler.notifies = append(c.handler.notifies, h)
		}
		out = append(out, h.out)
	}
	return out
}

// findHandler returns a handler of the scope or of a scope around it.
func (s *scope) findHandler(name string) *handler {
	for ; s != nil; s = s.parent {
		if h := s.handlers[name]; h != nil {
			return h
		}
	}
	return nil
}
