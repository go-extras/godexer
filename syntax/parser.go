package syntax

import (
	"fmt"
	"slices"
	"strings"

	"github.com/go-extras/godexer/diag"
)

// Parse parses a .gdx file. It always returns a tree, which is incomplete if
// there are errors.
func Parse(name, src string) (*File, diag.List) {
	f, _, diags := parse(name, src)
	return f, diags
}

func parse(name, src string) (*File, []*token, diag.List) {
	lx := newLexer(name, src, diag.Pos{})
	if !lx.checkText() {
		return &File{Name: name}, nil, lx.diags
	}
	all := lx.scanFile()
	p := newParser(name, all)
	f := p.file()
	f.Doc = moduleDoc(all)
	return f, all, p.result(lx.diags)
}

// moduleDoc returns the first documentation comment, if an empty line
// follows it (gdx.md, section 3.4).
func moduleDoc(toks []*token) string {
	i, line := 0, 0 // the line where the token before i ends
	for ; i < len(toks); i++ {
		t := toks[i]
		if t.kind == tComment && strings.HasPrefix(t.text, "##") && t.pos.Line != line {
			break // it does not stand after code
		}
		switch t.kind {
		case tNewline, tIndent, tDedent: // they can have the position of what follows
		case tBlock: // it starts with the marker and ends below
			line = t.pos.Line
		default:
			line = t.end.Line
		}
	}
	if i == len(toks) {
		return ""
	}
	var lines []string
	next := toks[i].pos.Line
	for _, t := range toks[i:] {
		if t.kind == tIndent || t.kind == tDedent {
			continue
		}
		text, isDoc := strings.CutPrefix(t.text, "##")
		if t.pos.Line != next || t.kind != tComment || !isDoc {
			if t.pos.Line == next && t.kind != tEOF {
				return "" // it belongs to the declaration below it
			}
			break
		}
		lines = append(lines, strings.TrimPrefix(text, " "))
		next++
	}
	return strings.Join(lines, "\n")
}

// ParseExpr parses one expression. base is the position of src in the file
// that contains it; the offsets of the result are relative to src.
func ParseExpr(name, src string, base diag.Pos) (Expr, diag.List) {
	return parseFragment(name, src, base, (*parser).expr)
}

// ParseType parses one type, for example "list[string]?".
func ParseType(name, src string, base diag.Pos) (*Type, diag.List) {
	return parseFragment(name, src, base, (*parser).typ)
}

// byteOrderMark is not allowed at the start of a file of a template, as in a
// scenario, where the lexer finds it as an unexpected character.
const byteOrderMark = "\ufeff"

// ParseText parses the file of an external template: a text with
// interpolations. name is used in the diagnostics.
func ParseText(name, src string) (*String, diag.List) {
	lx := newLexer(name, src, diag.Pos{})
	if !lx.checkText() {
		return nil, lx.diags
	}
	start := lx.cur
	if strings.HasPrefix(src, byteOrderMark) {
		lx.advance(len(byteOrderMark))
		lx.errorf(diag.InvalidCharacter, start, lx.cur, "the file starts with a byte order mark; save it without one")
		return nil, lx.diags
	}
	var parts []part
	for !lx.atEnd() {
		rest := lx.rest()
		line, _, found := strings.Cut(rest, "\n")
		line = strings.TrimSuffix(line, "\r")
		at := lx.cur
		parts = append(parts, lx.blockLine(len(line), true)...)
		lx.cur = at
		lx.advance(len(line))
		if found {
			lx.advance(lx.eol())
			parts = append(parts, part{text: "\n"})
		}
	}
	t := &token{kind: tString, pos: start, end: lx.cur, parts: parts}
	p := newParser(name, []*token{t, {kind: tEOF, pos: lx.cur, end: lx.cur}})
	var out *String
	p.guard(func() { out = p.str() })
	return out, p.result(lx.diags)
}

func parseFragment[T any](name, src string, base diag.Pos, fn func(*parser) T) (out T, diags diag.List) {
	lx := newLexer(name, src, base)
	for {
		for lx.skipSpace(); lx.eol() > 0; lx.skipSpace() {
			lx.advance(lx.eol())
		}
		if lx.atEnd() {
			break
		}
		if lx.peek(0) == '#' {
			lx.comment()
			continue
		}
		lx.token()
	}
	lx.emit(tEOF, lx.cur)
	p := newParser(name, lx.toks)
	p.guard(func() {
		out = fn(p)
		if p.tok.kind != tEOF {
			p.unexpected("the end")
		}
	})
	return out, p.result(lx.diags)
}

type parser struct {
	source string   // name of the file
	toks   []*token // without comments
	pos    int
	tok    *token
	depth  int // open tIndent
	nest   int // recursion
	diags  diag.List

	hasPrimary bool
}

func newParser(source string, all []*token) *parser {
	p := &parser{source: source}
	for _, t := range all {
		if t.kind != tComment {
			p.toks = append(p.toks, t)
		}
	}
	p.tok = p.toks[0]
	return p
}

// result merges the diagnostics and keeps the first one per position.
func (p *parser) result(lexical diag.List) diag.List {
	all := append(slices.Clone(lexical), p.diags...)
	all.Sort()
	return slices.CompactFunc(all, func(a, b diag.Diagnostic) bool { return a.Span.Start == b.Span.Start })
}

// ---------------------------------------------------------------------------
// Tokens and errors

// bailout ends the current statement after an error.
type bailout struct{}

func (p *parser) reportf(code string, r Range, format string, args ...any) {
	p.diags = append(p.diags, diag.Diagnostic{
		Span:    diag.Span{File: p.source, Start: r.Start, End: r.End},
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

// failf reports that the current token does not fit the grammar.
func (p *parser) failf(format string, args ...any) { p.failAsf(diag.UnexpectedToken, format, args...) }

func (p *parser) failAsf(code, format string, args ...any) {
	if p.tok.kind != tIllegal { // the lexer reported it
		p.reportf(code, Range{p.tok.pos, p.tok.end}, format, args...)
	}
	panic(bailout{})
}

func (p *parser) unexpected(want string) { p.failf("expected %s, found %s", want, p.tok.describe()) }

func (p *parser) next() *token {
	t := p.tok
	switch t.kind {
	case tIndent:
		p.depth++
	case tDedent:
		p.depth--
	}
	if p.pos+1 < len(p.toks) {
		p.pos++
		p.tok = p.toks[p.pos]
	}
	return t
}

func (p *parser) peek(n int) *token {
	return p.toks[min(p.pos+n, len(p.toks)-1)]
}

// since returns the range from a token to the last consumed token.
func (p *parser) since(start *token) Range {
	end := start.end
	for i := p.pos - 1; i >= 0 && p.toks[i].pos.Offset >= start.pos.Offset; i-- {
		if k := p.toks[i].kind; k != tNewline && k != tIndent && k != tDedent {
			end = p.toks[i].end
			break
		}
	}
	return Range{start.pos, end}
}

// guard runs fn. After an error it skips the rest of the statement and the
// block below it, so that one run reports the errors of all statements.
func (p *parser) guard(fn func()) (ok bool) {
	depth, nest := p.depth, p.nest
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(bailout); !is {
				panic(r)
			}
			p.nest = nest
			p.sync(depth)
		}
	}()
	fn()
	return true
}

func (p *parser) sync(depth int) {
	for p.tok.kind != tEOF {
		switch p.tok.kind {
		case tDedent:
			if p.depth <= depth {
				return
			}
			p.next()
			if p.depth == depth {
				return
			}
		case tNewline:
			p.next()
			if p.depth == depth && p.tok.kind != tIndent {
				return
			}
		default:
			p.next()
		}
	}
}

// try runs fn and goes back to the start if it fails.
func (p *parser) try(fn func()) (ok bool) {
	pos, tok, depth, nest, diags := p.pos, p.tok, p.depth, p.nest, len(p.diags)
	defer func() {
		if r := recover(); r != nil {
			if _, is := r.(bailout); !is {
				panic(r)
			}
			p.pos, p.tok, p.depth, p.nest, p.diags = pos, tok, depth, nest, p.diags[:diags]
			ok = false
		}
	}()
	fn()
	return true
}

func (p *parser) enter() {
	if p.nest++; p.nest > maxDepth {
		p.failAsf(diag.TooDeep, "the nesting is too deep")
	}
}

func (p *parser) leave() { p.nest-- }

func (p *parser) op(s string) *token {
	if !p.tok.isOp(s) {
		p.unexpected(fmt.Sprintf("%q", s))
	}
	return p.next()
}

func (p *parser) word(s string) *token {
	if !p.tok.isWord(s) {
		p.unexpected(fmt.Sprintf("%q", s))
	}
	return p.next()
}

func (p *parser) accept(op string) bool {
	if p.tok.isOp(op) {
		p.next()
		return true
	}
	return false
}

func (p *parser) newline() {
	if p.tok.kind != tNewline {
		p.unexpected("end of line")
	}
	p.next()
	if p.tok.kind == tIndent {
		p.failAsf(diag.InvalidIndentation, "this line is indented, but the line above does not open a block")
	}
}

// root parses the first word of an expression, a type or an invocation.
func (p *parser) root(what string) *Ident {
	if p.tok.kind == tWord && reserved[p.tok.text] {
		p.failf("expected %s, found the reserved word %q", what, p.tok.text)
	}
	return p.label(what)
}

// name parses a name that a declaration introduces, or a reference to it.
func (p *parser) name(what string) *Ident {
	id := p.label(what)
	if reserved[id.Name] {
		p.reportf(diag.ReservedName, id.Range, "%q is a reserved word and cannot be %s", id.Name, what)
	}
	return id
}

// label parses a name after "." or before ":". Reserved words are allowed.
func (p *parser) label(what string) *Ident {
	if p.tok.kind != tWord {
		p.unexpected(what)
	}
	t := p.next()
	return &Ident{Range{t.pos, t.end}, t.text}
}

func (p *parser) qname(what string) *QName { return p.qualify(p.name(what)) }

// qualify parses the rest of a name with a namespace.
func (p *parser) qualify(first *Ident) *QName {
	q := &QName{Parts: []string{first.Name}, Starts: []diag.Pos{first.Start}}
	for p.tok.isOp(".") {
		p.next()
		part := p.label("a name")
		q.Parts, q.Starts = append(q.Parts, part.Name), append(q.Starts, part.Start)
	}
	q.Range = Range{first.Start, p.toks[p.pos-1].end}
	return q
}

func (p *parser) path(what string) *String {
	if p.tok.kind != tString && p.tok.kind != tRaw {
		p.unexpected(what + " in quotes")
	}
	return p.str()
}

// staticPath parses a path that must be known before the program runs.
func (p *parser) staticPath(what string) *String {
	s := p.path(what)
	if _, ok := s.Plain(); !ok {
		p.reportf(diag.NotStatic, s.Range, "%s must be a plain string without interpolation", what)
	}
	return s
}

// list parses items separated by commas up to the closing bracket. Line
// breaks inside brackets are not tokens.
func (p *parser) list(closer string, item func()) {
	for !p.tok.isOp(closer) {
		item()
		if !p.accept(",") {
			break
		}
	}
	p.op(closer)
}

// block parses a line break and an indented list of lines.
func (p *parser) block(what string, line func()) {
	if p.tok.kind != tNewline {
		p.failf("expected %s on indented lines below, found %s", what, p.tok.describe())
	}
	if p.peek(1).kind != tIndent {
		p.failAsf(diag.InvalidIndentation, "expected an indented block with %s", what)
	}
	p.next()
	p.next()
	p.enter()
	for p.tok.kind != tDedent && p.tok.kind != tEOF {
		p.guard(line)
	}
	p.leave()
	if p.tok.kind == tDedent {
		p.next()
	}
}

func (p *parser) openBlock(what string, line func()) {
	p.op(":")
	p.block(what, line)
}

// property starts "name: ...".
func (p *parser) property(name string) *token {
	t := p.word(name)
	p.op(":")
	return t
}

// once reports a property that occurs twice.
func (p *parser) once(seen map[string]bool, key string, t *token) {
	if seen[key] {
		p.reportf(diag.Repeated, Range{t.pos, t.end}, "%q is given twice", key)
	}
	seen[key] = true
}

func (p *parser) unknown(what string, known ...string) {
	if p.tok.kind != tWord {
		p.unexpected("a property of " + what)
	}
	hint := ""
	if s := diag.Suggest(p.tok.text, known); s != "" {
		hint = fmt.Sprintf(", did you mean %q?", s)
	}
	p.failf("%q is not a property of %s%s", p.tok.text, what, hint)
}

// ---------------------------------------------------------------------------
// File and declarations

// introducers are the words that start a declaration or a structural step.
var introducers = map[string]bool{
	"import": true, "extension": true, "primary": true, "param": true, "params": true, "secret": true, "session": true,
	"type": true, "values": true, "resources": true, "sessions": true,
	"defaults": true, "handler": true, "trait": true, "template": true, "test": true,
	"group": true, "include": true, "embed": true, "slot": true, "match": true,
	"output": true, "outputs": true,
}

func (p *parser) file() *File {
	f := &File{Name: p.source}
	for p.tok.kind != tEOF {
		if p.tok.kind == tDedent { // only after an error
			p.next()
			continue
		}
		p.guard(func() { p.item(f) })
	}
	return f
}

func (p *parser) item(f *File) {
	if p.tok.kind == tIndent {
		p.failAsf(diag.InvalidIndentation, "this line is indented, but no block is open")
	}
	start := Range{p.tok.pos, p.tok.end}
	text := p.tok.text
	intro := p.introducer()
	if f.Output != nil {
		p.reportf(diag.UnexpectedToken, start, "the output of a scenario must be its last declaration")
	}
	switch intro {
	case "import", "extension":
		if len(f.Decls)+len(f.Steps) > 0 {
			p.reportf(diag.UnexpectedToken, start, "imports and extensions must come before declarations and steps")
		}
		path, name, r := p.link(intro)
		if intro == "import" {
			f.Imports = append(f.Imports, &Import{r, path, name})
		} else {
			f.Extensions = append(f.Extensions, &Extension{r, path, name})
		}
	case "output", "outputs":
		f.Output = p.output()
	case "", "values", "group", "include", "embed", "slot", "match":
		f.Steps = append(f.Steps, p.step())
	default:
		if len(f.Steps) > 0 {
			p.reportf(diag.UnexpectedToken, start, "%q must come before the first step or values block", text)
		}
		f.Decls = append(f.Decls, p.decl(intro))
	}
}

// introducer returns the structural word at the start of a statement, or ""
// for an invocation.
func (p *parser) introducer() string {
	if p.tok.kind == tWord && introducers[p.tok.text] {
		return p.tok.text
	}
	return ""
}

// link parses import "path" as name, or the same with extension.
func (p *parser) link(intro string) (path *String, name *Ident, r Range) {
	start := p.next()
	what := map[string]string{"import": "a module", "extension": "an extension"}[intro]
	path = p.staticPath("the name of " + what)
	p.word("as")
	name = p.name("a name for " + what)
	r = p.since(start)
	p.newline()
	return path, name, r
}

func (p *parser) decl(intro string) Decl {
	switch intro {
	case "primary":
		start := p.next()
		if p.tok.isWord("secret") || p.tok.isWord("session") {
			p.failf("only a parameter can be primary")
		}
		p.word("param")
		return p.primary(p.paramLine(start), start)
	case "param":
		return p.param()
	case "params":
		return p.params()
	case "secret", "session":
		start := p.next()
		d := &Need{Doc: start.doc, Session: intro == "session", Name: p.name("a name")}
		p.op(":")
		d.Type = p.typ()
		d.Range = p.since(start)
		p.newline()
		return d
	case "type":
		return p.typeDecl()
	case "resources":
		return p.resources()
	case "sessions":
		return p.sessions()
	case "defaults":
		return p.defaults()
	case "handler":
		return p.handler()
	case "trait":
		return p.trait()
	case "template":
		return p.template()
	}
	return p.test()
}

func (p *parser) param() *Param {
	start := p.word("param")
	return p.paramLine(start)
}

func (p *parser) paramLine(start *token) *Param {
	d := &Param{Doc: start.doc, Name: p.name("a parameter name")}
	if p.tok.isOp("?") {
		p.failf("a parameter cannot be optional; give it a default, for example %s: string? = null", d.Name.Name)
	}
	p.op(":")
	d.Type = p.typ()
	if p.accept("=") {
		d.Default = p.expr()
	}
	d.Range = p.since(start)
	p.newline()
	return d
}

// primary marks a parameter that the argument after the name of the scenario
// binds. A scenario has at most one.
func (p *parser) primary(d *Param, start *token) *Param {
	d.Primary = true
	if p.hasPrimary {
		p.reportf(diag.Repeated, Range{start.pos, start.end}, "a scenario has at most one primary parameter")
	}
	p.hasPrimary = true
	return d
}

func (p *parser) params() *Params {
	start := p.word("params")
	d := &Params{}
	p.openBlock("parameters", func() {
		if p.tok.isWord("embed") && !p.peek(1).isOp(":") {
			start := p.next()
			name := p.qname("a contract")
			d.Entries = append(d.Entries, &Embed{p.since(start), &Type{Range: name.Range, Name: name}})
			p.newline()
			return
		}
		if start := p.tok; start.isWord("primary") && !p.peek(1).isOp(":") {
			p.next()
			d.Entries = append(d.Entries, p.primary(p.paramLine(start), start))
			return
		}
		d.Entries = append(d.Entries, p.paramLine(p.tok))
	})
	d.Range = p.since(start)
	return d
}

func (p *parser) embedLine() *Embed {
	start := p.word("embed")
	e := &Embed{Type: p.typ()}
	e.Range = p.since(start)
	p.newline()
	return e
}

func (p *parser) typeDecl() *TypeDecl {
	start := p.word("type")
	d := &TypeDecl{Doc: start.doc, Name: p.name("a type name")}
	if p.tok.isOp("[") {
		p.next().tight = true
		d.Formals = p.names("]", "a type parameter")
	}
	p.op(":")
	d.Members = p.members()
	d.Range = p.since(start)
	return d
}

func (p *parser) members() []Node {
	var out []Node
	p.block("fields", func() {
		if p.tok.isWord("embed") && !p.peek(1).isOp(":") && !p.peek(1).isOp("?") {
			out = append(out, p.embedLine())
			return
		}
		start := p.tok
		m := &Member{Doc: start.doc, Name: p.label("a field name")}
		if p.tok.isOp("?") {
			p.next().tight = true
			m.Optional = true
		}
		p.op(":")
		m.Type = p.typ()
		if p.accept("=") {
			m.Default = p.expr()
		}
		m.Range = p.since(start)
		if m.Optional && m.Default != nil {
			p.reportf(diag.ConflictingParts, m.Range, "the field %q is optional and has a default; use one of the two", m.Name.Name)
		}
		p.newline()
		out = append(out, m)
	})
	return out
}

func (p *parser) typ() *Type {
	p.enter()
	defer p.leave()
	start := p.tok
	if p.tok.isWord("collect") {
		p.unexpected("a type")
	}
	t := &Type{Name: p.qualify(p.root("a type"))}
	if p.tok.isOp("[") {
		t.Args = p.typeArgs()
	}
	if p.tok.isOp("?") {
		p.next().tight = true
		t.Nullable = true
	}
	t.Range = p.since(start)
	return t
}

func (p *parser) typeArgs() []*Type {
	var out []*Type
	open := p.op("[")
	if p.tok.isOp("]") {
		p.unexpected("a type")
	}
	p.list("]", func() { out = append(out, p.typ()) })
	open.tight = true
	return out
}

func (p *parser) values() *Values {
	start := p.word("values")
	d := &Values{Fields: p.fields("values")}
	d.Range = p.since(start)
	return d
}

func (p *parser) resources() *Resources {
	start := p.word("resources")
	d := &Resources{}
	p.openBlock("resources", func() {
		first := p.tok
		a := &Asset{Name: p.name("a resource name")}
		p.op(":")
		switch {
		case p.tok.isWord("bytes"):
			a.Bytes = true
		case !p.tok.isWord("text"):
			p.unexpected(`"text" or "bytes"`)
		}
		p.next()
		a.Path = p.staticPath("a resource path")
		a.Range = p.since(first)
		p.newline()
		d.Assets = append(d.Assets, a)
	})
	d.Range = p.since(start)
	return d
}

func (p *parser) sessions() *Sessions {
	start := p.word("sessions")
	d := &Sessions{}
	p.openBlock("sessions", func() {
		first := p.tok
		s := &Session{Name: p.name("a session name")}
		p.op(":")
		s.Type = p.qname("a session type")
		if p.tok.kind == tNewline && p.peek(1).kind != tIndent {
			s.Range = p.since(first)
			p.newline() // a session without settings
		} else {
			s.Fields = p.fieldLines("the settings of the session")
			s.Range = p.since(first)
		}
		d.Items = append(d.Items, s)
	})
	d.Range = p.since(start)
	return d
}

func (p *parser) defaults() *Defaults {
	start := p.word("defaults")
	d := &Defaults{}
	if p.tok.isWord("for") {
		p.next()
		d.For = p.qname("a command name")
	}
	d.Fields = p.fields("settings")
	d.Range = p.since(start)
	return d
}

func (p *parser) handler() *Handler {
	start := p.word("handler")
	d := &Handler{Doc: start.doc, Name: p.name("a handler name")}
	p.op(":")
	d.Steps = p.steps()
	d.Range = p.since(start)
	return d
}

func (p *parser) trait() *Trait {
	start := p.word("trait")
	d := &Trait{Doc: start.doc, Name: p.name("a trait name")}
	if p.tok.isWord("for") {
		for more := true; more; more = p.accept(",") {
			if len(d.For) == 0 {
				p.next()
			}
			d.For = append(d.For, p.qname("a command name"))
		}
	}
	p.openBlock("configuration", func() {
		colon := p.peek(1).isOp(":")
		switch {
		case p.tok.isWord("param") && !colon:
			d.Params = append(d.Params, p.param())
		case p.tok.isWord("use") && !colon:
			d.Uses = append(d.Uses, p.use())
		case p.tok.isWord("defaults"):
			d.Defaults = append(d.Defaults, p.defaults())
		default:
			d.Fields = append(d.Fields, p.argument())
		}
	})
	d.Range = p.since(start)
	return d
}

func (p *parser) use() *Use {
	start := p.word("use")
	u := &Use{Name: p.qname("a trait name")}
	if p.tok.isOp(":") {
		u.Args = p.fields("the arguments of the trait")
		u.Range = p.since(start)
		return u
	}
	u.Range = p.since(start)
	p.newline()
	return u
}

func (p *parser) template() *Template {
	start := p.word("template")
	d := &Template{Doc: start.doc, Name: p.name("a template name")}
	if p.tok.isWord("returns") {
		p.next()
		d.Returns = p.typ()
	}
	bodies := 0
	p.openBlock("the template", func() {
		first := p.tok
		if bodies > 0 && (first.isWord("param") || first.isWord("values") || first.isWord("section")) {
			p.failf("%q must come before the body of the template", first.text)
		}
		switch {
		case first.isWord("param"):
			d.Params = append(d.Params, p.param())
		case first.isWord("values"):
			d.Values = append(d.Values, p.values())
		case first.isWord("section"):
			d.Sections = append(d.Sections, p.section())
		case first.isWord("text"):
			bodies++
			p.property("text")
			d.Text = p.value()
		case first.isWord("data"):
			bodies++
			p.property("data")
			d.Data = p.value()
		case first.isWord("source"):
			bodies++
			p.property("source")
			d.Source = p.staticPath("a template path")
			p.newline()
		default:
			p.unknown("a template", "param", "values", "section", "text", "data", "source")
		}
	})
	d.Range = p.since(start)
	if bodies != 1 {
		code := diag.MissingPart
		if bodies > 1 {
			code = diag.ConflictingParts
		}
		p.reportf(code, d.Name.Range, `the template %q must have exactly one of "text", "data" and "source"`, d.Name.Name)
	}
	return d
}

func (p *parser) section() *Section {
	start := p.word("section")
	d := &Section{Name: p.name("a section name")}
	seen := make(map[string]bool)
	p.openBlock("the section", func() {
		if seen["text"] {
			p.failf(`"text" must be the last property of a section`)
		}
		p.once(seen, p.tok.text, p.tok)
		switch {
		case p.tok.isWord("each"):
			d.Each = p.each()
		case p.tok.isWord("when"):
			d.When = p.exprProperty("when")
		case p.tok.isWord("separator"):
			d.Separator = p.exprProperty("separator")
		case p.tok.isWord("text"):
			p.property("text")
			d.Text = p.value()
		default:
			p.unknown("a section", "each", "when", "separator", "text")
		}
	})
	d.Range = p.since(start)
	if !seen["text"] {
		p.reportf(diag.MissingPart, d.Name.Range, `the section %q has no "text"`, d.Name.Name)
	}
	return d
}

func (p *parser) test() *Test {
	start := p.word("test")
	d := &Test{Name: p.staticPath("a test name")}
	seen := make(map[string]bool)
	p.openBlock("the test", func() {
		if seen["expect"] || seen["input"] && p.tok.isWord("template") {
			p.failf(`the order of the properties is "template", "input", "expect"`)
		}
		p.once(seen, p.tok.text, p.tok)
		switch {
		case p.tok.isWord("template"):
			p.property("template")
			d.Template = p.qname("a template name")
			p.newline()
		case p.tok.isWord("input"):
			p.property("input")
			d.Input = p.value()
		case p.tok.isWord("expect"):
			p.property("expect")
			d.Expect = p.value()
		default:
			p.unknown("a test", "template", "input", "expect")
		}
	})
	d.Range = p.since(start)
	for _, key := range []string{"template", "expect"} {
		if !seen[key] {
			p.reportf(diag.MissingPart, d.Name.Range, "the test has no %q", key)
		}
	}
	return d
}

func (p *parser) exprProperty(name string) Expr {
	p.property(name)
	x := p.expr()
	p.newline()
	return x
}

// ---------------------------------------------------------------------------
// Steps

func (p *parser) steps() []Step {
	var out []Step
	p.block("steps", func() { out = append(out, p.step()) })
	return out
}

func (p *parser) step() Step {
	switch intro := p.introducer(); intro {
	case "values":
		return p.values()
	case "group":
		return p.group()
	case "include", "embed":
		return p.include(intro == "embed")
	case "slot":
		return p.slot()
	case "match":
		return p.matchStep()
	case "":
		return p.direct()
	default:
		p.failf("%q is not allowed here; expected a step", intro)
		return nil
	}
}

func (p *parser) alias() *Ident {
	if !p.tok.isWord("as") {
		return nil
	}
	p.next()
	return p.name("a name after \"as\"")
}

// direct parses an invocation that starts with the name of its target.
func (p *parser) direct() *Invoke {
	start := p.tok
	if start.kind == tWord && p.peek(1).isOp("=") {
		p.next()
		p.failf("there is no assignment; name a result with \"command as %s\" or declare a value under \"values:\"", start.text)
	}
	if start.isWord("if") {
		p.failf(`there is no "if" statement; write "when: condition" in the block of a step or a group`)
	}
	s := &Invoke{Name: p.qualify(p.root("a step"))}
	if p.tok.kind != tNewline && !p.tok.isOp(":") && !p.tok.isWord("as") {
		if p.tok.pos == s.Name.End {
			p.failf("a space must separate %q from its argument", s.Name)
		}
		s.Primary = p.expr()
	}
	s.As = p.alias()
	p.tail(s, start)
	return s
}

// include parses include target or embed target.
func (p *parser) include(embed bool) *Invoke {
	start := p.next()
	s := &Invoke{Form: Include}
	if embed {
		s.Form = EmbedFill
	}
	target := p.tok
	p.target(s)
	s.As = p.alias()
	p.tail(s, start)
	if embed && len(s.Fills) == 0 {
		p.reportf(diag.MissingPart, Range{target.pos, target.end},
			`"embed" needs at least one "fill"; use "include" to run a scenario as it is`)
	}
	return s
}

// target parses the name or the path of a scenario.
func (p *parser) target(s *Invoke) {
	if p.tok.kind != tWord {
		s.Path = p.staticPath("a scenario path")
		return
	}
	name := p.name("a scenario")
	s.Name = &QName{name.Range, []string{name.Name}, []diag.Pos{name.Start}}
}

// tail parses the properties of an invocation.
func (p *parser) tail(s *Invoke, start *token) {
	if !p.tok.isOp(":") {
		s.Range = p.since(start)
		p.newline()
		return
	}
	seen := make(map[string]bool)
	p.openBlock("arguments or properties", func() {
		first := p.tok
		clause := !p.peek(1).isOp(":")
		switch {
		case p.common(&s.Common, seen, "each", "concurrency", "maxFailures", "when", "description", "sensitive", "use", "policy",
			"notify", "using", "on", "always", "args", "output"):
		case first.isWord("forward") && clause:
			p.once(seen, "forward", first)
			s.Forward = p.forward()
		case first.isWord("fill") && clause:
			if s.Form != EmbedFill {
				p.reportf(diag.ConflictingParts, Range{first.pos, first.end}, `only "embed" can fill slots`)
			}
			s.Fills = append(s.Fills, p.fill())
		default:
			s.Fields = append(s.Fields, p.argument())
		}
	})
	s.Range = p.since(start)
	if s.Each == nil {
		for _, x := range []Expr{s.Concurrency, s.MaxFailures} {
			if x != nil {
				r := x.Position()
				p.reportf(diag.MissingPart, r, `a limit on repetitions needs "each"`)
			}
		}
	}
}

// common parses a property that steps share, if the kind of step allows it.
func (p *parser) common(c *Common, seen map[string]bool, allowed ...string) bool {
	if p.tok.kind != tWord {
		return false
	}
	key := p.tok.text
	if key == "outputs" {
		key = "output"
	}
	if !slices.Contains(allowed, key) {
		return false
	}
	if key == "use" || key == "on" {
		if p.peek(1).isOp(":") { // an argument with the same name
			return false
		}
	}
	if key != "use" {
		p.once(seen, key, p.tok)
	}
	switch key {
	case "each":
		c.Each = p.each()
	case "concurrency":
		c.Concurrency = p.exprProperty(key)
	case "maxFailures":
		c.MaxFailures = p.exprProperty(key)
	case "when":
		c.When = p.exprProperty(key)
	case "description":
		c.Description = p.exprProperty(key)
	case "sensitive":
		c.Sensitive = p.exprProperty(key)
	case "use":
		c.Uses = append(c.Uses, p.use())
	case "policy":
		p.next()
		c.Policy = p.fields("policies")
	case "notify":
		c.Notify = p.notify()
	case "using":
		p.next()
		c.Using = p.fields("secrets and sessions")
	case "on":
		p.next()
		p.word("failure")
		p.op(":")
		c.OnFailure = p.steps()
	case "always":
		p.property(key)
		c.Always = p.steps()
	case "args":
		p.next()
		c.Args = p.fields("arguments")
	case "output":
		c.Output = p.output()
	}
	return true
}

func (p *parser) notify() []*Ident {
	p.property("notify")
	var out []*Ident
	if p.accept("[") {
		out = p.names("]", "a handler name")
	} else {
		out = append(out, p.name("a handler name"))
	}
	p.newline()
	return out
}

func (p *parser) names(closer, what string) []*Ident {
	var out []*Ident
	if p.tok.isOp(closer) {
		p.unexpected(what)
	}
	p.list(closer, func() { out = append(out, p.name(what)) })
	return out
}

func (p *parser) output() *Output {
	start := p.tok
	o := &Output{}
	if start.isWord("outputs") {
		p.next()
		o.Fields = p.fields("named outputs")
		o.Range = p.since(start)
		return o
	}
	p.property("output")
	if !p.try(func() { o.Type = p.typ(); p.op("=") }) {
		o.Type = nil
	}
	o.Value = p.value()
	o.Range = p.since(start)
	return o
}

func (p *parser) each() *Each {
	start := p.property("each")
	e := &Each{Value: p.name("a name for the element")}
	if p.accept(",") {
		e.Key, e.Value = e.Value, p.name("a name for the element")
	}
	p.word("in")
	e.In = p.expr()
	e.Range = p.since(start)
	p.newline()
	return e
}

func (p *parser) group() *Group {
	start := p.word("group")
	s := &Group{}
	s.Name = p.path("a group name")
	s.As = p.alias()
	seen := make(map[string]bool)
	p.openBlock("the group", func() {
		if p.common(&s.Common, seen, "each", "concurrency", "maxFailures", "when", "use", "on", "always", "output") {
			return
		}
		first := p.tok
		switch {
		case first.isWord("steps"):
			p.once(seen, "steps", first)
			p.property("steps")
			s.Steps = p.steps()
		case first.isWord("defaults"):
			s.Defaults = append(s.Defaults, p.defaults())
		case first.isWord("values"):
			s.Values = append(s.Values, p.values())
		case first.isWord("sessions"):
			s.Sessions = append(s.Sessions, p.sessions())
		case first.isWord("handler"):
			s.Handlers = append(s.Handlers, p.handler())
		default:
			p.unknown("a group", "each", "steps", "concurrency", "maxFailures", "defaults", "values",
				"sessions", "handler", "when", "use", "always", "output", "outputs")
		}
	})
	s.Range = p.since(start)
	if !seen["steps"] {
		p.reportf(diag.MissingPart, s.Name.Range, `the group has no "steps"`)
	}
	return s
}

func (p *parser) forward() *Forward {
	start := p.word("forward")
	f := &Forward{Source: p.qname("a record")}
	switch {
	case p.tok.isWord("only"):
		p.next()
		p.op("[")
		f.Only = p.names("]", "a parameter name")
	case p.tok.isWord("except"):
		p.next()
		p.op("[")
		f.Except = p.names("]", "a parameter name")
	}
	f.Range = p.since(start)
	p.newline()
	return f
}

func (p *parser) fill() *Fill {
	start := p.word("fill")
	f := &Fill{Slot: p.name("a slot name")}
	if p.tok.isWord("with") {
		first := p.next()
		f.With = &Invoke{Form: Include}
		p.target(f.With)
		p.tail(f.With, first)
	} else {
		f.As = p.alias()
		p.op(":")
		f.Steps, f.Output = p.implementation()
	}
	f.Range = p.since(start)
	return f
}

// implementation parses steps with an optional output at the end.
func (p *parser) implementation() (steps []Step, out *Output) {
	p.block("steps", func() {
		if out != nil {
			p.failf("the output must be the last item of the block")
		}
		if intro := p.introducer(); intro == "output" || intro == "outputs" {
			out = p.output()
			return
		}
		steps = append(steps, p.step())
	})
	return steps, out
}

// matchStep parses "match subject:" and its cases. A case holds steps.
func (p *parser) matchStep() *MatchStep {
	start := p.word("match")
	s := &MatchStep{X: p.expr()}
	s.As = p.alias()
	p.op(":")
	s.Cases = p.cases(func(c *Case) { c.Steps, c.Output = p.implementation() })
	s.Range = p.since(start)
	return s
}

// matchValue parses "match subject" in the place of a value. A case holds a
// value.
func (p *parser) matchValue() *Match {
	start := p.word("match")
	m := &Match{X: p.expr()}
	m.Cases = p.cases(func(c *Case) { c.Value = p.value() })
	m.Range = p.since(start)
	return m
}

// cases parses the block of a match: cases with patterns, then an optional
// "else".
func (p *parser) cases(body func(*Case)) []*Case {
	var out []*Case
	last := false
	p.block("cases", func() {
		first := p.tok
		c := &Case{}
		switch {
		case last:
			p.failf(`"else" must be the last case`)
		case !first.isWord("else"):
			c.Patterns = p.patterns()
		case len(out) == 0:
			p.failf(`a match needs a case before "else"`)
		default:
			p.next()
			c.Else, last = true, true
		}
		p.op(":")
		out = append(out, c)
		body(c)
		c.Range = p.since(first)
	})
	return out
}

// patterns parses the literals of a case: strings, numbers, true and false.
func (p *parser) patterns() []Expr {
	var out []Expr
	for more := true; more; more = p.accept(",") {
		t := p.tok
		switch {
		case t.kind == tString || t.kind == tRaw:
			s := p.str()
			if _, ok := s.Plain(); !ok {
				p.reportf(diag.NotStatic, s.Range, "a pattern cannot contain an interpolation")
			}
			out = append(out, s)
		case t.isOp("-"):
			p.next().unary = true
			if p.tok.kind != tInt && p.tok.kind != tFloat {
				p.unexpected("a number")
			}
			u := &Unary{Op: "-", X: p.atom()}
			u.Range = p.since(t)
			out = append(out, u)
		case t.kind == tInt, t.kind == tFloat, t.isWord("true"), t.isWord("false"):
			out = append(out, p.atom())
		default:
			p.unexpected("a string, a number, true or false")
		}
	}
	return out
}

func (p *parser) slot() *Slot {
	start := p.word("slot")
	s := &Slot{Name: p.name("a slot name")}
	s.As = p.alias()
	if !p.tok.isOp(":") {
		s.Range = p.since(start)
		p.newline()
		return s
	}
	seen := make(map[string]bool)
	p.openBlock("the slot", func() {
		first := p.tok
		switch {
		case p.common(&s.Common, seen, "when", "using", "args"):
		case first.isWord("returns"):
			p.once(seen, "returns", first)
			p.property("returns")
			s.Returns = p.members()
		case first.isWord("default"):
			p.once(seen, "default", first)
			p.property("default")
			s.HasDefault = true
			s.Default, s.DefaultOutput = p.implementation()
		case first.isWord("optional"):
			p.once(seen, "optional", first)
			p.property("optional")
			p.word("true")
			s.Optional = true
			p.newline()
		default:
			s.Fields = append(s.Fields, p.argument())
		}
	})
	s.Range = p.since(start)
	if s.Optional && s.HasDefault {
		p.reportf(diag.ConflictingParts, s.Name.Range, "the slot %q is optional and has a default; use one of the two", s.Name.Name)
	}
	return s
}

// ---------------------------------------------------------------------------
// Values

// fields parses ":" and an indented list of fields.
func (p *parser) fields(what string) []*Field {
	p.op(":")
	return p.fieldLines(what)
}

func (p *parser) fieldLines(what string) []*Field {
	var out []*Field
	p.block(what, func() { out = append(out, p.field()) })
	return out
}

// argument parses a property of a step or a trait. Its name is not quoted.
func (p *parser) argument() *Field {
	if p.tok.kind != tWord {
		p.unexpected("the name of a property")
	}
	return p.field()
}

func (p *parser) field() *Field {
	start := p.tok
	f := &Field{}
	switch start.kind {
	case tWord:
		f.Key = p.next().text
	case tString, tRaw:
		key, ok := p.str().Plain()
		if !ok {
			p.reportf(diag.NotStatic, Range{start.pos, start.end}, "a key cannot contain an interpolation")
		}
		f.Key = key
	default:
		p.unexpected(`"key: value"`)
	}
	if !p.tok.isOp(":") && start.kind == tWord {
		p.failf("expected \":\" after the property %q, found %s; steps belong in a \"steps\" block", f.Key, p.tok.describe())
	}
	p.op(":")
	f.Value = p.value()
	f.Range = p.since(start)
	return f
}

// value parses the right side of a field, including the end of the line.
func (p *parser) value() Value {
	p.enter()
	defer p.leave()
	switch {
	case p.tok.kind == tNewline:
		return p.nested()
	case p.tok.kind == tBlock:
		s := p.str()
		p.newline()
		return s
	case p.tok.isWord("collect") && p.peek(1).kind == tNewline && p.peek(2).kind == tIndent:
		return p.collect()
	case p.tok.isWord("match"):
		return p.matchValue()
	}
	if c := p.construct(); c != nil {
		return c
	}
	x := p.expr()
	p.newline()
	return x
}

func (p *parser) nested() Value {
	if p.peek(1).kind != tIndent {
		p.failAsf(diag.InvalidIndentation, "expected a value")
	}
	start := p.peek(2)
	if start.kind != tDash {
		r := &Record{Fields: p.fieldLines("fields")}
		r.Range = p.since(start)
		return r
	}
	l := &BlockList{}
	p.block("elements", func() {
		if p.tok.kind != tDash {
			p.unexpected(`"-" and an element`)
		}
		p.next()
		l.Elems = append(l.Elems, p.value())
	})
	l.Range = p.since(start)
	return l
}

// construct parses a type name that is followed by an indented block.
func (p *parser) construct() Value {
	start := p.tok
	if start.kind != tWord || reserved[start.text] {
		return nil
	}
	c := &Construct{}
	ok := p.try(func() {
		c.Type = p.typ()
		if p.tok.kind != tNewline || p.peek(1).kind != tIndent {
			p.unexpected("a block")
		}
	})
	if !ok {
		return nil
	}
	p.block("fields", func() {
		if p.tok.isWord("forward") && !p.peek(1).isOp(":") {
			if c.Forward != nil {
				p.failAsf(diag.Repeated, `"forward" is given twice`)
			}
			c.Forward = p.forward()
			return
		}
		c.Fields = append(c.Fields, p.field())
	})
	c.Range = p.since(start)
	return c
}

func (p *parser) collect() *Collect {
	start := p.word("collect")
	c := &Collect{}
	seen := make(map[string]bool)
	p.block(`"each" and "item"`, func() {
		p.once(seen, p.tok.text, p.tok)
		switch {
		case p.tok.isWord("each"):
			c.Each = p.each()
		case p.tok.isWord("when"):
			c.When = p.exprProperty("when")
		case p.tok.isWord("key"):
			c.Key = p.exprProperty("key")
		case p.tok.isWord("item"):
			p.property("item")
			c.Item = p.value()
		default:
			p.unknown(`"collect"`, "each", "when", "key", "item")
		}
	})
	c.Range = p.since(start)
	for _, key := range []string{"each", "item"} {
		if !seen[key] {
			p.reportf(diag.MissingPart, Range{start.pos, start.end}, `"collect" has no %q`, key)
		}
	}
	return c
}

// ---------------------------------------------------------------------------
// Expressions

// expr parses a whole expression: a conditional and the pipeline after it.
func (p *parser) expr() Expr {
	start := p.tok
	x := p.conditional()
	for p.accept("|>") {
		pipe := &Pipe{X: x, Call: p.stage()}
		pipe.Range = p.since(start)
		x = pipe
	}
	return x
}

// stage parses a function with optional arguments.
func (p *parser) stage() *Call {
	start := p.tok
	c := &Call{Func: p.qualify(p.root("a function"))}
	if p.tok.isOp("[") {
		c.Types = p.typeArgs()
	}
	if p.tok.isOp("(") {
		p.next().tight = true
		p.arguments(c)
	}
	c.Range = p.since(start)
	return c
}

func (p *parser) conditional() Expr {
	p.enter()
	defer p.leave()
	start := p.tok
	x := p.coalesce()
	if !p.tok.isWord("if") {
		return x
	}
	p.next()
	c := &Cond{Then: x, If: p.coalesce()}
	p.word("else")
	c.Else = p.conditional()
	c.Range = p.since(start)
	return c
}

func (p *parser) coalesce() Expr {
	p.enter()
	defer p.leave()
	start := p.tok
	x := p.logical("or", func() Expr { return p.logical("and", p.not) })
	at := p.tok.pos
	if !p.accept("??") {
		return x
	}
	b := &Binary{Op: "??", At: at, X: x, Y: p.coalesce()}
	b.Range = p.since(start)
	return b
}

func (p *parser) logical(op string, operand func() Expr) Expr {
	start := p.tok
	x := operand()
	for p.tok.isWord(op) {
		at := p.next().pos
		b := &Binary{Op: op, At: at, X: x, Y: operand()}
		b.Range = p.since(start)
		x = b
	}
	return x
}

func (p *parser) not() Expr {
	if !p.tok.isWord("not") {
		return p.comparison()
	}
	p.enter()
	defer p.leave()
	start := p.next()
	u := &Unary{Op: "not", X: p.not()}
	u.Range = p.since(start)
	return u
}

func (p *parser) compareOp() string {
	if p.tok.kind == tOp {
		switch p.tok.text {
		case "==", "!=", "<", "<=", ">", ">=":
			return p.tok.text
		}
	}
	if p.tok.isWord("in") {
		return "in"
	}
	if p.tok.isWord("not") {
		if p.peek(1).isWord("in") {
			return "not in"
		}
		p.next()
		p.unexpected(`"in" after "not"`)
	}
	return ""
}

func (p *parser) comparison() Expr {
	start := p.tok
	x := p.sum()
	var out Expr
	at := p.tok.pos
	switch op := p.compareOp(); {
	case op != "":
		p.next()
		if op == "not in" {
			p.next()
		}
		b := &Binary{Op: op, At: at, X: x, Y: p.sum()}
		b.Range = p.since(start)
		out = b
	case p.tok.isWord("is"):
		p.next()
		out = p.is(start, &Is{At: at, X: x})
	case p.tok.isWord("has"):
		p.next()
		p.word("value")
		out = &Is{Range: p.since(start), At: at, X: x, Test: "value"}
	default:
		return x
	}
	if p.compareOp() != "" || p.tok.isWord("is") || p.tok.isWord("has") {
		p.failf(`comparisons cannot be chained; join them with "and"`)
	}
	return out
}

// is completes a test after the word "is".
func (p *parser) is(start *token, e *Is) Expr {
	switch {
	case p.tok.isWord("missing"), p.tok.isWord("present"), p.tok.isWord("null"):
		e.Test = p.next().text
	case p.tok.isWord("not"):
		p.failf(`there is no "is not"; write "not" before the whole test`)
	default:
		e.Type = p.typ()
	}
	e.Range = p.since(start)
	return e
}

func (p *parser) arithmetic(ops []string, operand func() Expr) Expr {
	start := p.tok
	x := operand()
	for p.tok.kind == tOp && slices.Contains(ops, p.tok.text) {
		op := p.next()
		b := &Binary{Op: op.text, At: op.pos, X: x, Y: operand()}
		b.Range = p.since(start)
		x = b
	}
	return x
}

func (p *parser) sum() Expr {
	return p.arithmetic([]string{"+", "-"}, func() Expr {
		return p.arithmetic([]string{"*", "/", "%"}, p.negation)
	})
}

func (p *parser) negation() Expr {
	if !p.tok.isOp("-") {
		return p.postfix()
	}
	p.enter()
	defer p.leave()
	start := p.next()
	start.unary = true
	u := &Unary{Op: "-", X: p.negation()}
	u.Range = p.since(start)
	return u
}

func (p *parser) postfix() Expr {
	start := p.tok
	x := p.atom()
	for {
		switch {
		case p.tok.isOp("."):
			at := p.next().pos
			x = &Select{At: at, X: x, Name: p.label("a field name")}
			x.(*Select).Range = p.since(start)
		case p.tok.isOp("["):
			open := p.next()
			open.tight = true
			i := &Index{At: open.pos, X: x, I: p.expr()}
			p.op("]")
			i.Range = p.since(start)
			x = i
		case p.tok.isOp("("):
			p.failf("only a function can be called")
		default:
			return x
		}
	}
}

func (p *parser) atom() Expr {
	t := p.tok
	r := Range{t.pos, t.end}
	switch t.kind {
	case tInt:
		p.next()
		return &Lit{r, IntLit, t.text}
	case tFloat:
		p.next()
		return &Lit{r, FloatLit, t.text}
	case tDuration:
		p.next()
		return &Lit{r, DurationLit, t.text}
	case tString, tRaw:
		return p.str()
	case tWord:
		switch t.text {
		case "true", "false":
			p.next()
			return &Lit{r, BoolLit, t.text}
		case "null":
			p.next()
			return &Lit{r, NullLit, t.text}
		}
		if c := p.call(); c != nil {
			return c
		}
		return p.root("a value")
	}
	switch {
	case t.isOp("("):
		p.next()
		x := &Paren{X: p.expr()}
		p.op(")")
		x.Range = p.since(t)
		return x
	case t.isOp("["):
		p.next()
		l := &List{}
		p.list("]", func() { l.Elems = append(l.Elems, p.expr()) })
		l.Range = p.since(t)
		return l
	}
	p.unexpected("a value")
	return nil
}

// call parses name[T](args), or returns nil if no call starts here.
func (p *parser) call() Expr {
	if reserved[p.tok.text] {
		return nil
	}
	start := p.tok
	c := &Call{}
	ok := p.try(func() {
		c.Func = p.qualify(p.root("a function"))
		if p.tok.isOp("[") {
			c.Types = p.typeArgs()
		}
		p.op("(").tight = true
	})
	if !ok {
		return nil
	}
	p.arguments(c)
	c.Range = p.since(start)
	return c
}

// arguments parses the arguments of a call after the opening parenthesis.
func (p *parser) arguments(c *Call) {
	named := false
	p.list(")", func() {
		first := p.tok
		a := &Arg{}
		if p.tok.kind == tWord && p.peek(1).isOp(":") {
			a.Name = p.label("an argument name")
			p.next()
			named = true
		} else if named {
			p.reportf(diag.ConflictingParts, Range{first.pos, first.end}, "a positional argument cannot follow a named argument")
		}
		a.Value = p.expr()
		a.Range = p.since(first)
		c.Args = append(c.Args, a)
	})
}

// str converts a string token. The expressions inside were scanned by the
// lexer; a nested parser reads them.
func (p *parser) str() *String {
	t := p.next()
	s := &String{Range: Range{t.pos, t.end}}
	for _, part := range t.parts {
		if part.toks == nil {
			s.Parts = append(s.Parts, StringPart{Text: part.text, Origins: part.origins})
			continue
		}
		p.enter()
		sub := newParser(p.source, part.toks)
		sub.nest = p.nest
		var x Expr
		sub.guard(func() {
			x = sub.expr()
			if sub.tok.kind != tEOF {
				sub.unexpected("the end of the interpolation")
			}
		})
		p.leave()
		p.diags = append(p.diags, sub.diags...)
		if x == nil {
			x = &Lit{Range{part.pos, part.end}, NullLit, "null"}
		}
		s.Parts = append(s.Parts, StringPart{X: x, Fragment: part.fragment, Indent: part.indent, At: part.pos})
	}
	return s
}

// String returns the name with dots.
func (q *QName) String() string { return strings.Join(q.Parts, ".") }
