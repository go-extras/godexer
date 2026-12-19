package debugger

import (
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/ir"
)

// stepLines returns the lines where steps start, by the name of the file,
// for the scenario and the modules that it runs. A breakpoint on another
// line is never hit.
func stepLines(p *ir.Program) map[string]map[int]bool {
	w := &walker{lines: make(map[string]map[int]bool), seen: make(map[*ir.Program]bool)}
	w.program(p)
	return w.lines
}

type walker struct {
	lines map[string]map[int]bool
	seen  map[*ir.Program]bool
}

func (w *walker) add(at diag.Span) {
	if w.lines[at.File] == nil {
		w.lines[at.File] = make(map[int]bool)
	}
	w.lines[at.File][at.Start.Line] = true
}

func (w *walker) program(p *ir.Program) {
	if w.seen[p] {
		return
	}
	w.seen[p] = true
	w.steps(p.Steps)
	w.handlers(p.Handlers)
}

func (w *walker) handlers(hs *ir.Handlers) {
	if hs == nil {
		return
	}
	for _, h := range hs.List {
		w.steps(h.Steps)
	}
}

func (w *walker) steps(steps []ir.Step) {
	for _, s := range steps {
		w.step(s)
	}
}

func (w *walker) step(s ir.Step) {
	switch s := s.(type) {
	case *ir.Let:
		if len(s.Vars) > 0 {
			w.add(s.Vars[0].Span)
		}
	case *ir.Op:
		w.add(s.Span)
		w.hooks(&s.Execution)
		if s.Module != nil {
			w.program(s.Module)
		}
	case *ir.Group:
		w.add(s.Span)
		w.hooks(&s.Execution)
		w.steps(s.Steps)
		w.handlers(s.Handlers)
	case *ir.Choice:
		w.add(s.Span)
		for _, b := range s.Cases {
			w.steps(b.Steps)
		}
	}
}

func (w *walker) hooks(x *ir.Execution) {
	w.steps(x.OnFailure)
	w.steps(x.Always)
}
