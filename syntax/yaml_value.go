package syntax

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// place is the kind of place that holds data (yaml.md, section 5.1).
type place uint8

const (
	valuePlace place = iota // any value
	exprPlace               // an expression on one line
)

// datum is a scalar of data (yaml.md, sections 4.4 to 4.7).
type datum struct {
	s      span
	lit    kind // tInt, tFloat, tDuration, or tWord for null, true and false; 0 for a string
	pieces []piece
}

// piece is text or an expression of a string.
type piece struct {
	from, to int // the bytes of the text or of the expression in the value
	expr     bool
	insert   bool     // a line insertion $[[ ... ]]
	indent   string   // of a line insertion
	dollar   diag.Pos // the "$" of the expression
	end      diag.Pos // the closing marker
}

// whole reports whether the datum is one expression and nothing else.
func (d datum) whole() bool {
	return len(d.pieces) == 1 && d.pieces[0].expr && !d.pieces[0].insert
}

func (d datum) inserts() bool { return d.firstInsert().IsValid() }

// firstInsert returns the position of the first line insertion.
func (d datum) firstInsert() diag.Pos {
	for _, p := range d.pieces {
		if p.insert {
			return p.dollar
		}
	}
	return diag.Pos{}
}

// ambiguous are words that a YAML schema reads as a truth value, null or a
// special number (yaml.md, section 4.4).
var ambiguous = map[string]bool{
	"null": true, "true": true, "false": true, "~": true, "yes": true, "no": true, "on": true, "off": true,
	"y": true, "n": true, ".inf": true, "-.inf": true, "+.inf": true, ".nan": true,
}

// datum reads a scalar of data.
func (y *yreader) datum(n *yaml.Node) (datum, bool) {
	d := datum{s: y.span(n)}
	v := n.Value
	switch {
	case n.Tag == "!literal" && n.Style&yaml.TaggedStyle != 0:
		if v != "" {
			d.pieces = []piece{{from: 0, to: len(v)}}
		}
		return d, true
	case n.Style&yaml.TaggedStyle != 0:
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is for a mapping", n.Tag)
		return d, false
	case n.Style != 0:
		return y.pieces(d, n.Style&yaml.LiteralStyle != 0)
	case v == "null" || v == "true" || v == "false":
		d.lit = tWord
		return d, true
	case ambiguous[strings.ToLower(v)]:
		y.errorf(diag.AmbiguousScalar, d.s.node, "%s is not a value of the YAML form; write null, true or false, or put a string in quotes", v)
		return d, false
	case numeric(v):
		return y.number(d)
	}
	return y.pieces(d, false)
}

// numeric reports whether a plain scalar starts like a number.
func numeric(v string) bool {
	if v != "" && (v[0] == '+' || v[0] == '-') {
		v = v[1:]
	}
	if v != "" && v[0] == '.' {
		v = v[1:]
	}
	return v != "" && isDigit(v[0])
}

// number checks a plain scalar that starts like a number.
func (y *yreader) number(d datum) (datum, bool) {
	lx := newLexer("", strings.TrimPrefix(d.s.value, "-"), diag.Pos{})
	var t *token
	if isDigit(lx.peek(0)) {
		t = lx.number(lx.cur)
	}
	if t == nil || t.kind == tIllegal || !lx.atEnd() || len(lx.diags) > 0 {
		y.errorf(diag.InvalidNumber, d.s.node, "%s is not a number or a duration of GDX; put a string in quotes", d.s.value)
		return d, false
	}
	d.lit = t.kind
	return d, true
}

// pieces splits a string into text and expressions.
func (y *yreader) pieces(d datum, literal bool) (datum, bool) {
	v := d.s.value
	text := 0
	add := func(from, to int) {
		if to > from {
			d.pieces = append(d.pieces, piece{from: from, to: to})
		}
	}
	for i := 0; i < len(v); {
		j := strings.IndexByte(v[i:], '$')
		if j < 0 {
			break
		}
		j += i
		switch {
		case strings.HasPrefix(v[j:], "${{"):
			end := closing(v, j+3)
			if end < 0 {
				y.errorf(diag.InvalidInsertion, d.s.pos(j), `"${{" is not closed with "}}"`)
				return d, false
			}
			add(text, j)
			d.pieces = append(d.pieces, piece{from: j + 3, to: end, expr: true, dollar: d.s.pos(j), end: d.s.pos(end)})
			i, text = end+2, end+2
		case strings.HasPrefix(v[j:], "$[["):
			p, ok := insertion(v, j)
			if !ok || !literal {
				y.errorf(diag.InvalidInsertion, d.s.pos(j), `"$[[" stands alone on a line of a literal block`)
				return d, false
			}
			add(text, j-len(p.indent))
			p.dollar, p.end = d.s.pos(j), d.s.pos(p.to)
			d.pieces = append(d.pieces, p)
			i = strings.IndexByte(v[j:]+"\n", '\n') + j
			text = i
		default:
			i = j + 1
		}
	}
	add(text, len(v))
	for i, p := range d.pieces {
		if !p.expr {
			continue
		}
		if !y.check(d.s, p.from, p.to, ruleExpr, p.end) {
			return d, false
		}
		d.pieces[i].from, d.pieces[i].to = trim(v, p.from, p.to)
	}
	return d, true
}

// closing returns the offset of the first "}}" after from that is not in a
// string literal, or -1.
func closing(v string, from int) int {
	for i := from; i < len(v); i++ {
		switch c := v[i]; {
		case c == '"' || c == '\'':
			for i++; i < len(v) && v[i] != c && v[i] != '\n'; i++ {
				if c == '"' && v[i] == '\\' {
					i++
				}
			}
			if i >= len(v) {
				return -1
			}
		case strings.HasPrefix(v[i:], "}}"):
			return i
		}
	}
	return -1
}

// insertion reads a line insertion at the "$" at j.
func insertion(v string, j int) (piece, bool) {
	start := strings.LastIndexByte(v[:j], '\n') + 1
	end := strings.IndexByte(v[j:]+"\n", '\n') + j
	indent := v[start:j]
	line := strings.TrimRight(v[j:end], " \t")
	if strings.Trim(indent, " ") != "" || len(line) < 5 || !strings.HasSuffix(line, "]]") {
		return piece{}, false
	}
	return piece{from: j + 3, to: j + len(line) - 2, expr: true, insert: true, indent: indent}, true
}

// ---------------------------------------------------------------------------
// Writing data

// value writes the value of a key after its ":", with a space before a
// value on the same line.
func (y *yreader) value(n *yaml.Node, pl place) {
	base := y.key + indentWidth
	switch {
	case y.empty(n):
	case n.Kind == yaml.ScalarNode:
		d, ok := y.datum(n)
		switch {
		case !ok:
		case d.inserts() && pl == exprPlace:
			y.errorf(diag.InvalidInsertion, d.firstInsert(), "a line insertion is not accepted here; the place takes an expression")
		case d.inserts():
			y.block(d, base)
		default:
			y.put(" ", d.s.node)
			y.inlineDatum(d)
		}
	case n.Kind == yaml.SequenceNode:
		y.sequence(n, pl, base)
	case pl == exprPlace:
		y.errorf(diag.UnexpectedNode, y.pos(n), "a mapping is not accepted here; the place takes an expression")
	default:
		y.mapping(n, base)
	}
}

func (y *yreader) sequence(n *yaml.Node, pl place, base int) {
	if n.Style&yaml.TaggedStyle != 0 {
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is not accepted on a sequence", n.Tag)
		return
	}
	if bad := notInline(n); bad == nil {
		y.put(" ", y.pos(n))
		y.inline(n)
		return
	} else if pl == exprPlace {
		y.errorf(diag.UnexpectedNode, y.pos(bad), "a mapping is not accepted here; the place takes an expression")
		return
	}
	for _, e := range n.Content {
		y.line(base)
		y.put("-", y.pos(e))
		y.key = base
		y.value(e, valuePlace)
	}
}

// notInline returns the first node of a sequence that cannot be written
// in brackets, or nil.
func notInline(n *yaml.Node) *yaml.Node {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Style&yaml.LiteralStyle != 0 && strings.Contains(n.Value, "$[[") {
			return n
		}
		return nil
	case yaml.SequenceNode:
		for _, e := range n.Content {
			if bad := notInline(e); bad != nil {
				return bad
			}
		}
		return nil
	}
	return n
}

// inline writes a scalar or a sequence of scalars on the current line.
func (y *yreader) inline(n *yaml.Node) {
	if n.Kind == yaml.ScalarNode {
		if y.empty(n) {
			return
		}
		if d, ok := y.datum(n); ok {
			y.inlineDatum(d)
		}
		return
	}
	if n.Style&yaml.TaggedStyle != 0 {
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is not accepted on a sequence", n.Tag)
		return
	}
	y.put("[", y.pos(n))
	for i, e := range n.Content {
		if i > 0 {
			y.put(", ", y.last)
		}
		y.inline(e)
	}
	y.put("]", y.last)
}

func (y *yreader) inlineDatum(d datum) {
	switch {
	case d.lit != 0:
		y.putSpan(d.s, 0, len(d.s.value))
	case d.whole():
		y.putSpan(d.s, d.pieces[0].from, d.pieces[0].to)
	default:
		y.quoted(d.s, d.pieces)
	}
}

// piece writes text or an expression inside a GDX string.
func (y *yreader) piece(s span, p piece) {
	switch {
	case p.insert:
		y.put(p.indent+"$[", p.dollar)
		y.putSpan(s, p.from, p.to)
		y.put("]", p.end)
	case p.expr:
		y.put("$(", p.dollar)
		y.putSpan(s, p.from, p.to)
		y.put(")", p.end)
	default:
		for i, r := range s.value[p.from:p.to] {
			y.put(escapeRune(r), s.at[p.from+i])
		}
	}
}

// block writes a string with line insertions as a block literal.
func (y *yreader) block(d datum, base int) {
	v := d.s.value
	body := strings.TrimRight(v, "\n")
	breaks := len(v) - len(body)
	marker := map[int]string{0: " f|-", 1: " f|"}[min(breaks, 2)]
	if breaks > 1 {
		marker = " f|+"
	}
	y.put(marker, d.s.node)
	y.line(base)
	for _, p := range d.pieces {
		if p.expr {
			y.piece(d.s, p)
			continue
		}
		for i := p.from; i < min(p.to, len(body)); {
			nl := strings.IndexByte(body[i:min(p.to, len(body))], '\n')
			if nl < 0 {
				y.blockText(d.s, i, min(p.to, len(body)))
				break
			}
			y.blockText(d.s, i, i+nl)
			y.line(base)
			i += nl + 1
		}
	}
	for range breaks - 1 {
		y.put("\n", y.last)
	}
}

// blockText writes text of a block literal.
func (y *yreader) blockText(s span, from, to int) {
	for i, r := range s.value[from:to] {
		t := string(r)
		if r == '$' {
			t = "$$"
		}
		y.put(t, s.at[from+i])
	}
}

// mapping writes a mapping of data: a record, or a value with a tag.
func (y *yreader) mapping(n *yaml.Node, base int) {
	if n.Style&yaml.TaggedStyle == 0 {
		y.record(n, base)
		return
	}
	switch n.Tag {
	case "!collect":
		y.collect(n, base)
	case "!match":
		y.matchValue(n, base)
	case "!construct":
		y.construct(n, base)
	default:
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is for a scalar", n.Tag)
	}
}

// record writes the entries of a mapping of data, one per line.
func (y *yreader) record(n *yaml.Node, indent int) {
	for _, e := range y.entries(n, "a mapping") {
		y.line(indent)
		y.dataKey(e.key)
		y.put(":", y.pos(e.key))
		y.value(e.val, valuePlace)
	}
}

func (y *yreader) collect(n *yaml.Node, base int) {
	k := y.fixed(n, `"!collect"`, "each", "when", "key", "item")
	if !y.require(k, y.pos(n), `"!collect"`, "each", "item") {
		return
	}
	y.put(" collect", y.pos(n))
	for _, e := range k.list {
		y.line(base)
		y.put(e.key.Value+":", y.pos(e.key))
		switch e.key.Value {
		case "each":
			y.put(" ", y.last)
			y.source(e.val, ruleEach, `"each"`)
		case "when":
			y.put(" ", y.last)
			y.source(e.val, ruleExpr, `"when"`)
		case "key":
			y.value(e.val, exprPlace)
		default:
			y.value(e.val, valuePlace)
		}
	}
}

func (y *yreader) matchValue(n *yaml.Node, base int) {
	k := y.fixed(n, `"!match"`, "match", "cases", "else")
	if !y.require(k, y.pos(n), `"!match"`, "match", "cases") {
		return
	}
	y.put(" match ", y.pos(n))
	y.source(k.get("match"), ruleExpr, "the subject of a match")
	cases := k.get("cases")
	if !y.kind(cases, yaml.SequenceNode, "a sequence of cases") {
		return
	}
	for _, c := range cases.Content {
		ck := y.fixed(c, "a case", "case", "value")
		if !y.require(ck, y.introducer(c, nil), "the case", "case", "value") {
			continue
		}
		y.line(base)
		y.patterns(ck.get("case"))
		y.put(":", y.last)
		y.value(ck.get("value"), valuePlace)
	}
	if e := k.byID["else"]; e != nil {
		y.line(base)
		y.put("else:", y.pos(e.key))
		y.value(e.val, valuePlace)
	}
}

// patterns writes the patterns of a case (yaml.md, section 5.5).
func (y *yreader) patterns(n *yaml.Node) {
	if !y.kind(n, yaml.SequenceNode, "a sequence of patterns") {
		return
	}
	for i, p := range n.Content {
		if i > 0 {
			y.put(", ", y.last)
		}
		if !y.scalar(p, "a pattern") {
			continue
		}
		d, ok := y.datum(p)
		switch {
		case !ok:
		case d.lit == tDuration || d.lit == tWord && p.Value == "null":
			y.errorf(diag.UnexpectedToken, d.s.node, "a pattern is a string, a number, true or false")
		case d.lit != 0:
			y.putSpan(d.s, 0, len(p.Value))
		case len(d.pieces) > 0 && d.pieces[0].expr || len(d.pieces) > 1:
			y.errorf(diag.NotStatic, d.s.node, "a pattern cannot hold an expression")
		default:
			y.quoted(d.s, d.pieces)
		}
	}
}

func (y *yreader) construct(n *yaml.Node, base int) {
	k := y.fixed(n, `"!construct"`, "type", "forward", "fields")
	if !y.require(k, y.pos(n), `"!construct"`, "type") {
		return
	}
	if !k.has("forward") && !k.has("fields") {
		y.errorf(diag.MissingPart, y.pos(n), `"!construct" has "forward", "fields" or both`)
		return
	}
	y.put(" ", y.pos(n))
	y.source(k.get("type"), ruleType, "a type")
	if f := k.get("forward"); f != nil {
		y.line(base)
		y.put("forward ", y.pos(k.byID["forward"].key))
		y.source(f, ruleForward, `"forward"`)
	}
	if f := k.get("fields"); f != nil {
		y.record(f, base)
	}
}
