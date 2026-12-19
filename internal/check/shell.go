package check

import (
	"fmt"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/contract"
	"github.com/go-extras/godexer/internal/ir"
	"github.com/go-extras/godexer/internal/types"
	"github.com/go-extras/godexer/syntax"
)

// This file reads command lines and scripts (gdx.md, sections 12.10 and
// 12.11). Both are string literals whose text the checker reads. No shell is
// involved in the check.

// script is what the checker makes of the script of sh.
type script struct {
	vars []*ir.Field // gdx_1, gdx_2, ...: the text of the inserted values
}

// literalArg checks the value of an argument with the contract key
// "literal". It reports whether the sinks of the inserted values were
// checked already.
func (c *checker) literalArg(v syntax.Value, a *contract.CommandArg, sh *script) (ir.Expr, bool) {
	s, isLiteral := v.(*syntax.String)
	switch {
	case a.Literal == contract.LiteralCommand && isLiteral:
		return c.commandLine(s), true
	case a.Literal == contract.LiteralScript && isLiteral:
		return c.scriptText(s, sh), true
	case a.Literal == contract.LiteralScript:
		x := c.value(v, &a.Type)
		if first := firstVariable(x); first != nil {
			c.reportAtf(diag.NotConstant, first.Base().Span,
				"a script is a string literal or a constant; write exec [\"sh\", \"-c\", text] for a computed one")
			return c.invalid(v), true
		}
		return x, false
	}
	return c.value(v, &a.Type), false
}

// isBlank tells white space (portability.md, section 2.3).
func isBlank(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
}

// wordList collects the words of a command line.
type wordList struct {
	c       *checker
	lit     *syntax.String
	words   []ir.Expr // a word, or a list that stands for its elements
	spread  []bool
	pieces  []ir.Expr // of the current word
	text    strings.Builder
	started bool // the current word has begun
	failed  bool
}

func (w *wordList) addText(s string) {
	w.text.WriteString(s)
	w.started = true
}

func (w *wordList) flushText() {
	if w.text.Len() > 0 {
		w.pieces = append(w.pieces, w.c.literal(w.lit.Range, w.text.String(), stringType))
		w.text.Reset()
	}
}

func (w *wordList) end() {
	if !w.started {
		return
	}
	w.flushText()
	var word ir.Expr
	switch {
	case len(w.pieces) == 0:
		word = w.c.literal(w.lit.Range, "", stringType)
	case len(w.pieces) == 1 && isLit(w.pieces[0]):
		word = w.pieces[0]
	default:
		word = &ir.Interp{Node: w.c.node(w.lit, stringType), Parts: w.pieces}
	}
	w.words, w.spread = append(w.words, word), append(w.spread, false)
	w.pieces, w.started = nil, false
}

func isLit(x ir.Expr) bool {
	_, ok := x.(*ir.Lit)
	return ok
}

// fail reports an error at a position inside the literal. Only the first
// error of a literal is reported.
func (w *wordList) failf(code string, at diag.Pos, format string, args ...any) {
	if w.failed {
		return
	}
	if !at.IsValid() {
		at = w.lit.Start
	}
	w.failed = true
	w.c.reportf(code, syntax.Range{Start: at, End: at}, format, args...)
}

// shellCharacters are the characters that a shell acts on outside quotes.
const shellCharacters = "|&;<>()$`\\"

// commandLine splits a command line into words (gdx.md, section 12.10).
func (c *checker) commandLine(s *syntax.String) ir.Expr {
	w := &wordList{c: c, lit: s}
	var quote byte // the open quote, or 0
	var quoteAt diag.Pos
	for i := range s.Parts {
		p := &s.Parts[i]
		if p.X != nil {
			w.insert(s, i, quote)
			continue
		}
		for k := 0; k < len(p.Text) && !w.failed; k++ {
			b := p.Text[k]
			switch {
			case quote == '\'' && b != '\'', quote == '"' && b != '"' && !strings.ContainsRune("$`\\", rune(b)):
				w.addText(p.Text[k : k+1])
			case quote != 0 && b == quote:
				quote = 0
			case quote == '"':
				w.failf(diag.ShellCharacter, p.PosOf(k), "%q needs a shell; write it between single quotes to pass it on", b)
			case isBlank(b):
				w.end()
			case b == '\'' || b == '"':
				quote, quoteAt, w.started = b, p.PosOf(k), true
			case strings.IndexByte(shellCharacters, b) >= 0:
				w.failf(diag.ShellCharacter, p.PosOf(k),
					"%q needs a shell; use sh for a pipeline, a redirection or a variable, or write it between single quotes", b)
			default:
				w.addText(p.Text[k : k+1])
			}
		}
	}
	if quote != 0 {
		w.failf(diag.UnclosedQuote, quoteAt, "the quote %q is not closed", quote)
	}
	w.end()
	if w.failed {
		return c.invalid(s)
	}
	return w.list()
}

// insert adds the insertion that is the part i of the literal.
func (w *wordList) insert(s *syntax.String, i int, quote byte) {
	c, p := w.c, &s.Parts[i]
	if p.Fragment {
		c.expr(p.X)
		w.failf(diag.MisplacedInsertion, p.At, "$[...] has no meaning in a command line; insert a list with $name")
		return
	}
	v := c.expr(p.X)
	if !c.known(v) {
		w.failed = true
		return
	}
	if v.Base().Type.Kind != types.List {
		if !c.scalar(v) || !c.sink(v, contract.Expose) {
			w.failed = true
			return
		}
		w.flushText()
		w.pieces, w.started = append(w.pieces, v), true
		return
	}
	alone := quote == 0 && !w.started &&
		(i+1 == len(s.Parts) || s.Parts[i+1].X == nil && isBlank(s.Parts[i+1].Text[0]))
	if !alone {
		w.failf(diag.MisplacedInsertion, p.At, "a list gives several words, so it must be a word by itself")
		return
	}
	if !c.fit(v, types.ListOf(stringType)) || !c.sink(v, contract.Expose) {
		w.failed = true
		return
	}
	w.words, w.spread = append(w.words, v), append(w.spread, true)
}

// list returns the words as a list of strings. A list that is inserted
// stands for its elements.
func (w *wordList) list() ir.Expr {
	c, t := w.c, types.ListOf(stringType)
	plain := &ir.List{Node: c.node(w.lit, t)}
	var groups []ir.Expr
	for i, word := range w.words {
		if !w.spread[i] {
			plain.Elems = append(plain.Elems, word)
			continue
		}
		if len(plain.Elems) > 0 {
			groups = append(groups, plain)
		}
		groups = append(groups, word)
		plain = &ir.List{Node: c.node(w.lit, t)}
	}
	if groups == nil {
		return plain
	}
	if len(plain.Elems) > 0 {
		groups = append(groups, plain)
	}
	all := &ir.List{Node: c.node(w.lit, types.ListOf(t)), Elems: groups}
	return &ir.Call{Node: c.node(w.lit, t), Func: "flatten", Types: []types.Type{stringType}, Args: []ir.Expr{all}}
}

// The contexts of the quotes of a shell (gdx.md, section 12.11).
const (
	plainContext byte = iota
	singleContext
	doubleContext
	commentContext
)

// shellText follows the quotes of a shell in the text of a script.
type shellText struct {
	contexts []byte
	prev     byte // the character before, or 0 at the start
	escaped  bool // the next character is passed over
	heredoc  bool // a here-document operator was seen
}

func (t *shellText) top() byte { return t.contexts[len(t.contexts)-1] }

func (t *shellText) push(ctx byte) { t.contexts = append(t.contexts, ctx) }

func (t *shellText) pop() {
	if len(t.contexts) > 1 {
		t.contexts = t.contexts[:len(t.contexts)-1]
	}
}

// wordStart tells whether a "#" after the character prev starts a comment.
func wordStart(prev byte) bool {
	return prev == 0 || isBlank(prev) || strings.IndexByte(";&|()<>", prev) >= 0
}

// read follows one character of the text.
func (t *shellText) read(b byte) {
	if t.escaped {
		t.escaped, t.prev = false, 'a' // passed over: no effect on the next one
		return
	}
	switch t.top() {
	case plainContext:
		t.plain(b)
	case singleContext:
		if b == '\'' {
			t.pop()
		}
	case doubleContext:
		switch {
		case b == '\\':
			t.escaped = true
		case b == '"':
			t.pop()
		case b == '(' && t.prev == '$':
			t.push(plainContext)
		}
	case commentContext:
		if b == '\n' {
			t.pop()
		}
	}
	if !t.escaped {
		t.prev = b
	}
}

func (t *shellText) plain(b byte) {
	switch {
	case b == '\\':
		t.escaped = true
	case b == '\'':
		t.push(singleContext)
	case b == '"':
		t.push(doubleContext)
	case b == '#' && wordStart(t.prev):
		t.push(commentContext)
	case b == '(':
		t.push(plainContext)
	case b == ')':
		t.pop()
	case b == '<' && t.prev == '<':
		t.heredoc = true
	}
}

// reference returns how the script refers to the variable of an insertion
// in the current context.
func (t *shellText) reference(name string) string {
	switch t.top() {
	case plainContext:
		return `"${` + name + `}"`
	case singleContext:
		return `'"${` + name + `}"'`
	}
	return "${" + name + "}"
}

// scriptText makes the text of a script and its variables (gdx.md, section
// 12.11).
func (c *checker) scriptText(s *syntax.String, sh *script) ir.Expr {
	t := &shellText{contexts: []byte{plainContext}}
	var b strings.Builder
	failed := false
	fail := func(at diag.Pos, message string) {
		if !failed {
			c.reportf(diag.MisplacedInsertion, syntax.Range{Start: at, End: at}, "%s", message)
		}
		failed = true
	}
	n := 0
	for i := range s.Parts {
		p := &s.Parts[i]
		if p.X == nil {
			for k := range len(p.Text) {
				t.read(p.Text[k])
			}
			b.WriteString(p.Text)
			continue
		}
		n++
		v := c.expr(p.X)
		switch {
		case p.Fragment:
			fail(p.At, "$[...] has no meaning in a script; insert a value with $name")
		case t.escaped: // only in the contexts plain and double
			fail(p.At, "an insertion directly after a backslash would lose the first character of its reference")
		case t.heredoc:
			fail(p.At, "an insertion after a here-document operator cannot be followed; pass the value in env")
		case !c.scalar(v) || !c.sink(v, contract.Expose):
			failed = true
		}
		if failed {
			continue
		}
		name := fmt.Sprintf("gdx_%d", n)
		b.WriteString(t.reference(name))
		t.prev = 'a' // the reference ends with a quote or a brace
		text := &ir.Interp{Node: *v.Base(), Parts: []ir.Expr{v}}
		text.Type = stringType
		sh.vars = append(sh.vars, &ir.Field{Name: name, Value: text})
	}
	if failed {
		return c.invalid(s)
	}
	return c.literal(s.Range, b.String(), stringType)
}

// asExec turns an invocation of sh into the exec of its shell
// (operations.md, section 3.7). The plan holds the exec only.
func (c *checker) asExec(op *ir.Op, sh *script) {
	exec := contract.Commands()["exec"]
	given := make(map[string]ir.Expr)
	for _, f := range op.Args.Fields {
		given[f.Name] = f.Value
	}
	text, shell := given["script"], given["shell"]
	if text == nil || shell == nil { // reported
		return
	}
	cmd := &ir.List{Node: *text.Base(), Elems: []ir.Expr{
		shell, c.literal(syntax.Range{}, "-e", stringType), c.literal(syntax.Range{}, "-c", stringType), text,
	}}
	cmd.Type = types.ListOf(stringType)
	cmd.Span, cmd.At = op.Span, op.Span.Start
	given["cmd"] = cmd
	given["env"] = withVars(given["env"], sh.vars)
	args := &ir.Record{Node: op.Args.Node}
	args.Type = types.Type{Kind: types.Record, Name: exec.Name}
	for _, a := range exec.Args {
		args.Type.Fields = append(args.Type.Fields, types.Field{
			Name: a.Name, Type: a.Type, Default: a.Default, Optional: !a.Required && a.Default == nil,
		})
		if v := given[a.Name]; v != nil {
			args.Fields = append(args.Fields, &ir.Field{Name: a.Name, Value: v})
		}
	}
	op.Name, op.Args = exec.Name, args
}

// withVars adds the variables of a script to the env of the invocation. A
// variable replaces an entry with the same name.
func withVars(env ir.Expr, vars []*ir.Field) ir.Expr {
	if len(vars) == 0 {
		return env
	}
	mapType := types.MapOf(stringType)
	block := &ir.Record{Node: *vars[0].Value.Base(), Fields: vars}
	block.Type, block.Maybe = mapType, false
	switch env := env.(type) {
	case nil:
		return block
	case *ir.Record:
		out := &ir.Record{Node: env.Node}
		for _, f := range env.Fields {
			if !hasField(vars, f.Name) {
				out.Fields = append(out.Fields, f)
			}
		}
		out.Fields = append(out.Fields, vars...)
		return out
	}
	n := *env.Base()
	n.Type = mapType
	return &ir.Call{Node: n, Func: "merge", Types: []types.Type{stringType}, Args: []ir.Expr{env, block}}
}

func hasField(fields []*ir.Field, name string) bool {
	for _, f := range fields {
		if f.Name == name {
			return true
		}
	}
	return false
}
