package syntax

import (
	"strings"

	"github.com/go-extras/godexer/diag"
)

// Format returns the canonical form of a .gdx file: four spaces per level,
// one space around operators, at most one empty line in a row. Line breaks
// inside brackets, comments and the content of strings do not change.
func Format(name, src string) (string, diag.List) {
	_, toks, diags := parse(name, src)
	if diags.HasErrors() {
		return "", diags
	}
	f := &formatter{levels: []int{0}}
	for _, t := range toks {
		f.token(t)
	}
	return f.b.String(), diags
}

type formatter struct {
	b      strings.Builder
	levels []int // columns of the open blocks
	open   []int // columns of the lines that opened a bracket
	prev   *token
	line   int // column of the current physical line
	key    int // column of the key of the current logical line
	inside bool
	keep   bool // the last block ended with lines that belong to its text
}

func (f *formatter) top() int { return f.levels[len(f.levels)-1] }

func (f *formatter) token(t *token) {
	switch t.kind {
	case tEOF:
		return
	case tIndent:
		if t.virtual {
			f.levels = append(f.levels, f.line+2)
			f.key = f.line + 2
			return
		}
		f.levels = append(f.levels, f.top()+indentWidth)
		return
	case tDedent:
		f.levels = f.levels[:len(f.levels)-1]
		return
	case tNewline:
		if t.virtual {
			return
		}
		if f.inside {
			f.b.WriteByte('\n')
		}
		f.inside = false
		f.prev = nil
		return
	}

	switch {
	case !f.inside:
		if t.blank && f.b.Len() > 0 && !f.keep {
			f.b.WriteByte('\n')
		}
		f.keep = false
		f.start(f.top())
		f.key = f.top()
	case f.prev.kind == tComment || t.pos.Line > f.prev.end.Line:
		// A line break inside brackets or before a pipeline stage.
		f.b.WriteByte('\n')
		if t.pos.Line > f.prev.end.Line+1 {
			f.b.WriteByte('\n')
		}
		col := f.key + indentWidth
		if n := len(f.open); n > 0 {
			col = f.open[n-1]
			if !t.isOp(")") && !t.isOp("]") {
				col += indentWidth
			}
		}
		f.start(col)
	default:
		f.b.WriteString(f.space(t))
	}
	f.write(t)
	if t.kind == tComment && f.prev == nil {
		// A comment on its own line. No line break token follows it.
		f.b.WriteByte('\n')
		f.inside = false
		f.prev = nil
		return
	}
	f.prev = t
}

func (f *formatter) start(col int) {
	f.b.WriteString(strings.Repeat(" ", col))
	f.line = col
	f.inside = true
}

func (f *formatter) write(t *token) {
	f.b.WriteString(t.text)
	switch {
	case t.isOp("("), t.isOp("["):
		f.open = append(f.open, f.line)
	case t.isOp(")"), t.isOp("]"):
		f.open = f.open[:len(f.open)-1]
	case t.kind == tBlock:
		f.block(t)
	}
}

func (f *formatter) block(t *token) {
	if t.block.comment != "" {
		f.b.WriteString("    " + t.block.comment)
	}
	f.b.WriteByte('\n')
	margin := strings.Repeat(" ", f.key+indentWidth)
	for _, l := range t.block.lines {
		if l != "" {
			f.b.WriteString(margin + l)
		}
		f.b.WriteByte('\n')
	}
	if strings.HasSuffix(t.text, "+") {
		f.b.WriteString(strings.Repeat("\n", t.block.empty))
		f.keep = true
	}
	f.inside = false
}

// space returns what separates t from the token before it.
func (f *formatter) space(t *token) string {
	prev := f.prev
	switch {
	case t.kind == tComment:
		return "    "
	case t.tight, prev.unary, prev.isOp("("), prev.isOp("["), prev.isOp("."):
		return ""
	case t.kind == tOp:
		switch t.text {
		case ",", ".", ")", "]", ":":
			return ""
		}
	}
	return " "
}
