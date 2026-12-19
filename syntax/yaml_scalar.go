package syntax

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// span is the value of a scalar with the position in the YAML file of every
// byte (yaml.md, section 9.2).
type span struct {
	value string
	at    []diag.Pos
	node  diag.Pos
	last  diag.Pos // the last character of the scalar in the file
}

// pos returns the position of an offset in the value. The offset at the end
// is the position after the last character that is not white space.
func (s span) pos(off int) diag.Pos {
	if off >= 0 && off < len(s.at) {
		return s.at[off]
	}
	last := len(strings.TrimRight(s.value, " \t\n")) - 1
	if last < 0 {
		return s.node
	}
	p := s.at[last]
	if p == s.node && last > 0 {
		return p // the characters do not map to the file one to one
	}
	_, size := utf8.DecodeRuneInString(s.value[last:])
	return diag.Pos{Offset: p.Offset + size, Line: p.Line, Col: p.Col + 1}
}

const quoted = yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle

func (y *yreader) span(n *yaml.Node) span {
	s := span{value: n.Value, node: y.pos(n), at: make([]diag.Pos, len(n.Value))}
	s.last = s.node
	for i := range s.at {
		s.at[i] = s.node
	}
	rest := y.src[min(s.node.Offset, len(y.src)):]
	inner := diag.Pos{Offset: s.node.Offset + 1, Line: s.node.Line, Col: s.node.Col + 1}
	switch {
	case n.Style&yaml.TaggedStyle != 0:
	case n.Style == 0 && !strings.Contains(n.Value, "\n") && strings.HasPrefix(rest, n.Value):
		s.exact(s.node, 0, len(n.Value))
	case n.Style&yaml.SingleQuotedStyle != 0 && strings.HasPrefix(rest, "'"+n.Value+"'") && !strings.ContainsAny(n.Value, "'\n"):
		s.exact(inner, 0, len(n.Value))
		s.last = s.closing(inner)
	case n.Style&yaml.DoubleQuotedStyle != 0 && strings.HasPrefix(rest, `"`+n.Value+`"`) && !strings.ContainsAny(n.Value, "\\\n"):
		s.exact(inner, 0, len(n.Value))
		s.last = s.closing(inner)
	case n.Style&yaml.LiteralStyle != 0:
		y.literal(&s, n)
	}
	if n.Style&quoted == 0 && len(s.at) > 0 {
		s.last = s.at[len(s.at)-1]
	}
	return s
}

// closing returns the position of the closing quote of a quoted scalar
// whose value starts at inner and stands in the file as it is.
func (s span) closing(inner diag.Pos) diag.Pos {
	return diag.Pos{Offset: inner.Offset + len(s.value), Line: inner.Line, Col: inner.Col + utf8.RuneCountInString(s.value)}
}

// exact maps the bytes from..to of the value to the file from the position
// at on.
func (s *span) exact(at diag.Pos, from, to int) {
	col := at.Col
	for i := from; i < to; {
		_, size := utf8.DecodeRuneInString(s.value[i:to])
		for j := range size {
			s.at[i+j] = diag.Pos{Offset: at.Offset + i - from, Line: at.Line, Col: col}
		}
		i += size
		col++
	}
}

// literal maps the lines of a literal block without an indentation
// indicator to the lines of the file.
func (y *yreader) literal(s *span, n *yaml.Node) {
	header := y.src[s.node.Offset:]
	if end := strings.IndexByte(header, '\n'); end >= 0 {
		header = header[:end]
	}
	if strings.ContainsAny(strings.Fields(header + " ")[0], "123456789") {
		return
	}
	first := n.Line + 1
	indent := -1
	for l := first; l <= len(y.lines) && indent < 0; l++ {
		text := y.fileLine(l)
		if strings.TrimSpace(text) != "" {
			indent = len(text) - len(strings.TrimLeft(text, " "))
		}
	}
	if indent < 0 {
		return
	}
	lines := strings.Split(s.value, "\n")
	check := make([]diag.Pos, len(s.at))
	copy(check, s.at)
	off := 0
	for i, text := range lines {
		l := first + i
		if text != "" {
			file := y.fileLine(l)
			if len(file) < indent || file[indent:] != text {
				copy(s.at, check) // the value does not stand in the file as it is
				return
			}
			s.exact(diag.Pos{Offset: y.lines[l-1] + indent, Line: l, Col: indent + 1}, off, off+len(text))
		}
		off += len(text)
		if off < len(s.value) { // the line feed
			s.at[off] = y.at(l, utf8.RuneCountInString(y.fileLine(l))+1)
			off++
		}
	}
}

func (y *yreader) fileLine(l int) string {
	if l < 1 || l > len(y.lines) {
		return ""
	}
	text := y.src[y.lines[l-1]:]
	if end := strings.IndexByte(text, '\n'); end >= 0 {
		text = text[:end]
	}
	return strings.TrimSuffix(text, "\r")
}

// putSpan writes the bytes from..to of a value. A line break becomes a
// space: GDX source in a scalar is written on one line.
func (y *yreader) putSpan(s span, from, to int) {
	for i := from; i < to; i++ {
		c := s.value[i]
		if c == '\n' {
			c = ' '
		}
		y.out = append(y.out, c)
		y.origin = append(y.origin, s.at[i])
	}
	if to > from {
		y.last = s.pos(to)
	}
}

// ---------------------------------------------------------------------------
// Source (yaml.md, section 4.2)

// grammarRule is a rule of the grammar that a source scalar must match.
type grammarRule func(p *parser)

var (
	ruleExpr  grammarRule = func(p *parser) { p.expr() }
	ruleType  grammarRule = func(p *parser) { p.typ() }
	ruleID    grammarRule = func(p *parser) { p.name("a name") }
	ruleQName grammarRule = func(p *parser) { p.qname("a name") }
	ruleHead  grammarRule = func(p *parser) { p.qualify(p.root("a step")) }
	ruleTrue  grammarRule = func(p *parser) { p.word("true") }
	ruleEach  grammarRule = func(p *parser) {
		p.name("a name for the element")
		if p.accept(",") {
			p.name("a name for the element")
		}
		p.word("in")
		p.expr()
	}
	ruleForward grammarRule = func(p *parser) {
		p.qname("a record")
		if p.tok.isWord("only") || p.tok.isWord("except") {
			p.next()
			p.op("[")
			p.names("]", "a parameter name")
		}
	}
	ruleTypeName grammarRule = func(p *parser) {
		p.name("a type name")
		if p.accept("[") {
			p.names("]", "a type parameter")
		}
	}
)

// fragment checks that src is one instance of a rule. The positions of the
// diagnostics are offsets in src.
func fragment(src string, fn grammarRule) diag.List {
	lx := newLexer("", src, diag.Pos{})
	for {
		for lx.skipSpace(); lx.eol() > 0; lx.skipSpace() {
			lx.advance(lx.eol())
		}
		if lx.atEnd() {
			break
		}
		if lx.peek(0) == '#' {
			start := lx.cur
			lx.advance(1)
			lx.errorf(diag.InvalidCharacter, start, lx.cur, "a comment cannot stand in a value")
			continue
		}
		lx.token()
	}
	lx.emit(tEOF, lx.cur)
	if len(lx.diags) > 0 {
		return lx.diags
	}
	p := newParser("", lx.toks)
	p.guard(func() {
		fn(p)
		if p.tok.kind != tEOF {
			p.unexpected("the end of the value")
		}
	})
	return p.result(nil)
}

// check checks the bytes from..to of a value with a rule. end is the
// position of the end of the source.
func (y *yreader) check(s span, from, to int, fn grammarRule, end diag.Pos) bool {
	diags := fragment(s.value[from:to], fn)
	for _, d := range diags {
		at := s.pos(from + d.Span.Start.Offset)
		if from+d.Span.Start.Offset >= to {
			at = end
		}
		y.errorf(d.Code, at, "%s", d.Message)
	}
	return len(diags) == 0
}

// source writes a source scalar that matches a rule.
func (y *yreader) source(n *yaml.Node, fn grammarRule, what string) bool {
	if !y.scalar(n, what) {
		return false
	}
	if n.Style&yaml.TaggedStyle != 0 {
		y.errorf(diag.UnexpectedNode, y.pos(n), "%s is GDX source and has no tag", what)
		return false
	}
	s := y.span(n)
	if !y.check(s, 0, len(s.value), fn, s.pos(len(s.value))) {
		return false
	}
	from, to := trim(s.value, 0, len(s.value))
	y.putSpan(s, from, to)
	return true
}

// trim returns the bytes from..to of v without white space around them.
func trim(v string, from, to int) (start, end int) {
	for from < to && strings.IndexByte(" \t\n", v[from]) >= 0 {
		from++
	}
	for to > from && strings.IndexByte(" \t\n", v[to-1]) >= 0 {
		to--
	}
	return from, to
}

// scalar reports a node that is not a scalar.
func (y *yreader) scalar(n *yaml.Node, what string) bool {
	if y.empty(n) {
		return false
	}
	if n.Kind != yaml.ScalarNode {
		y.errorf(diag.UnexpectedNode, y.pos(n), "expected %s", what)
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Text (yaml.md, section 4.3)

// text returns the value of a static text, or reports an expression in it.
func (y *yreader) text(n *yaml.Node, what string) (string, bool) {
	if !y.scalar(n, what) {
		return "", false
	}
	switch {
	case n.Style&yaml.TaggedStyle != 0 && n.Tag != "!literal":
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is not accepted on %s", n.Tag, what)
		return "", false
	case n.Tag != "!literal" && strings.Contains(n.Value, "${{"):
		y.errorf(diag.NotStatic, y.pos(n), "%s is known before the run and cannot hold an expression", what)
		return "", false
	}
	return n.Value, true
}

// staticText writes a static text as a GDX string.
func (y *yreader) staticText(n *yaml.Node, what string) bool {
	v, ok := y.text(n, what)
	if ok {
		y.quoted(y.span(n), []piece{{from: 0, to: len(v)}})
	}
	return ok
}

// quoted writes text and expressions as a GDX string.
func (y *yreader) quoted(s span, pieces []piece) {
	y.put(`"`, s.node)
	for _, p := range pieces {
		y.piece(s, p)
	}
	y.put(`"`, s.last)
}

// quote returns a string in double quotes (yaml.md, section 4.8).
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		b.WriteString(escapeRune(r))
	}
	b.WriteByte('"')
	return b.String()
}

func escapeRune(r rune) string {
	switch r {
	case '\\':
		return `\\`
	case '"':
		return `\"`
	case '$':
		return "$$"
	case '\n':
		return `\n`
	case '\r':
		return `\r`
	case '\t':
		return `\t`
	}
	if r < 0x20 {
		return fmt.Sprintf(`\u%04x`, r)
	}
	return string(r)
}

// isID reports whether a key can be written without quotes.
func isID(s string) bool {
	if s == "" || !isLetter(s[0]) {
		return false
	}
	for i := range len(s) {
		if !isLetter(s[i]) && !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// dataKey writes a key of data (yaml.md, section 4.8).
func (y *yreader) dataKey(k *yaml.Node) {
	if isID(k.Value) {
		y.putSpan(y.span(k), 0, len(k.Value))
		return
	}
	y.put(quote(k.Value), y.pos(k))
}

// doc writes a documentation comment (yaml.md, section 6.1).
func (y *yreader) doc(n *yaml.Node, indent int) {
	if n == nil {
		return
	}
	text, ok := y.text(n, "a description")
	if !ok {
		return
	}
	if strings.ContainsAny(text, "\r\x00") {
		y.errorf(diag.InvalidText, y.pos(n), "a description cannot hold a carriage return or U+0000")
		return
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if strings.TrimSpace(strings.Join(lines, "")) == "" {
		return
	}
	for _, l := range lines {
		y.line(indent)
		if l = strings.TrimRight(l, " \t"); l == "" {
			y.put("##", y.pos(n))
		} else {
			y.put("## "+l, y.pos(n))
		}
	}
}
