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
	return f, all, p.result(lx.diags)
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
	name  string
	toks  []*token // without comments
	pos   int
	tok   *token
	depth int // open tIndent
	nest  int // recursion
	diags diag.List
}

func newParser(name string, all []*token) *parser {
	p := &parser{name: name}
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

func (p *parser) reportf(r Range, format string, args ...any) {
	p.diags = append(p.diags, diag.Diagnostic{
		Span:    diag.Span{File: p.name, Start: r.Start, End: r.End},
		Code:    "syntax",
		Message: fmt.Sprintf(format, args...),
	})
}

func (p *parser) failf(format string, args ...any) {
	if p.tok.kind != tIllegal { // the lexer reported it
		p.reportf(Range{p.tok.pos, p.tok.end}, format, args...)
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
		p.failf("the nesting is too deep")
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
		p.failf("this line is indented, but the line above does not open a block")
	}
}

// ident parses a name that is declared or referenced as a value.
func (p *parser) ident(what string) *Ident {
	if p.tok.kind != tWord {
		p.unexpected(what)
	}
	if reserved[p.tok.text] {
		p.failf("expected %s, found the reserved word %q", what, p.tok.text)
	}
	t := p.next()
	return &Ident{Range{t.pos, t.end}, t.text}
}

// label parses a name after "." or before ":". Reserved words are allowed.
func (p *parser) label(what string) *Ident {
	if p.tok.kind != tWord {
		p.unexpected(what)
	}
	t := p.next()
	return &Ident{Range{t.pos, t.end}, t.text}
}

func (p *parser) qname(what string) *QName {
	start := p.tok
	q := &QName{Parts: []string{p.ident(what).Name}}
	for p.tok.isOp(".") {
		p.next()
		q.Parts = append(q.Parts, p.label("a name").Name)
	}
	q.Range = p.since(start)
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
		p.reportf(s.Range, "%s must be a plain string without interpolation", what)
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
		p.failf("expected an indented block with %s", what)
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
		p.reportf(Range{t.pos, t.end}, "%q is given twice", key)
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
	"import": true, "param": true, "params": true, "secret": true, "session": true,
	"type": true, "values": true, "resources": true, "sessions": true,
	"defaults": true, "handler": true, "trait": true, "template": true, "test": true,
	"group": true, "include": true, "embed": true, "slot": true,
	"output": true, "outputs": true,
}

func (p *parser) file() *File {
	f := &File{Name: p.name}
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
		p.failf("this line is indented, but no block is open")
	}
	start := Range{p.tok.pos, p.tok.end}
	text := p.tok.text
	intro := p.introducer()
	if f.Output != nil {
		p.reportf(start, "the output of a scenario must be its last declaration")
	}
	switch intro {
	case "import":
		if len(f.Decls)+len(f.Steps) > 0 {
			p.reportf(start, "imports must come before declarations and steps")
		}
		f.Imports = append(f.Imports, p.importLine())
	case "output", "outputs":
		f.Output = p.output()
	case "", "group", "include", "embed", "slot":
		f.Steps = append(f.Steps, p.step())
	default:
		if len(f.Steps) > 0 {
			p.reportf(start, "%q must come before the first step", text)
		}
		f.Decls = append(f.Decls, p.decl(intro))
	}
}

// introducer returns the structural word at the start of a line, or "" for
// a command. "session.open" is a command.
func (p *parser) introducer() string {
	if p.tok.kind == tWord && introducers[p.tok.text] && !p.peek(1).isOp(".") {
		return p.tok.text
	}
	return ""
}

func (p *parser) importLine() *Import {
	start := p.word("import")
	d := &Import{Path: p.staticPath("a module path")}
	p.word("as")
	d.Name = p.ident("a module name")
	d.Range = p.since(start)
	p.newline()
	return d
}

func (p *parser) decl(intro string) Decl {
	switch intro {
	case "param":
		return p.param()
	case "params":
		return p.params()
	case "secret", "session":
		start := p.next()
		d := &Need{Doc: start.doc, Session: intro == "session", Name: p.ident("a name")}
		p.op(":")
		d.Type = p.typ()
		d.Range = p.since(start)
		p.newline()
		return d
	case "type":
		return p.typeDecl()
	case "values":
		return p.values()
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
	d := &Param{Doc: start.doc, Name: p.ident("a parameter name")}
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

func (p *parser) params() *Params {
	start := p.word("params")
	d := &Params{}
	p.openBlock("parameters", func() {
		if p.tok.isWord("embed") && !p.peek(1).isOp(":") {
			d.Entries = append(d.Entries, p.embedLine())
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
	d := &TypeDecl{Doc: start.doc, Name: p.ident("a type name")}
	if p.tok.isOp("[") {
		p.next().tight = true
		p.list("]", func() { d.Formals = append(d.Formals, p.ident("a type parameter")) })
		if len(d.Formals) == 0 {
			p.failf("expected a type parameter between the brackets")
		}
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
			p.reportf(m.Range, "the field %q is optional and has a default; use one of the two", m.Name.Name)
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
	t := &Type{Name: p.qname("a type")}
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
	p.list("]", func() { out = append(out, p.typ()) })
	if len(out) == 0 {
		p.failf("expected a type between the brackets")
	}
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
		a := &Asset{Name: p.ident("a resource name")}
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
		s := &Session{Name: p.ident("a session name")}
		p.op(":")
		s.Type = p.qname("a session type")
		s.Fields = p.fieldLines("the settings of the session")
		s.Range = p.since(first)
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
	d := &Handler{Doc: start.doc, Name: p.ident("a handler name")}
	p.op(":")
	d.Steps = p.steps()
	d.Range = p.since(start)
	return d
}

func (p *parser) trait() *Trait {
	start := p.word("trait")
	d := &Trait{Doc: start.doc, Name: p.ident("a trait name")}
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
		case p.tok.isWord("use"):
			d.Uses = append(d.Uses, p.use())
		case p.tok.isWord("defaults"):
			d.Defaults = append(d.Defaults, p.defaults())
		default:
			d.Fields = append(d.Fields, p.field())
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
	d := &Template{Doc: start.doc, Name: p.ident("a template name")}
	if p.tok.isWord("returns") {
		p.next()
		d.Returns = p.typ()
	}
	bodies := 0
	p.openBlock("the template", func() {
		switch first := p.tok; {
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
		p.reportf(d.Name.Range, `the template %q must have exactly one of "text", "data" and "source"`, d.Name.Name)
	}
	return d
}

func (p *parser) section() *Section {
	start := p.word("section")
	d := &Section{Name: p.ident("a section name")}
	seen := make(map[string]bool)
	p.openBlock("the section", func() {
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
		p.reportf(d.Name.Range, `the section %q has no "text"`, d.Name.Name)
	}
	return d
}

func (p *parser) test() *Test {
	start := p.word("test")
	d := &Test{Name: p.staticPath("a test name")}
	seen := make(map[string]bool)
	p.openBlock("the test", func() {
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
			p.reportf(d.Name.Range, "the test has no %q", key)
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
	case "group":
		return p.group()
	case "include", "embed":
		start := p.next()
		return p.include(start, intro == "embed")
	case "slot":
		return p.slot()
	case "":
		return p.command()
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
	return p.ident("a name after \"as\"")
}

func (p *parser) command() *Command {
	start := p.tok
	if start.kind == tWord && p.peek(1).isOp("=") {
		p.failf("there is no assignment; name a result with \"command as %s\" or declare a value under \"values:\"", start.text)
	}
	s := &Command{Name: p.qname("a step")}
	if p.tok.kind != tNewline && !p.tok.isOp(":") && !p.tok.isWord("as") {
		s.Primary = p.expr()
	}
	s.As = p.alias()
	if p.tok.isOp(":") {
		seen := make(map[string]bool)
		p.openBlock("the properties of the command", func() {
			if !p.common(&s.Common, seen, "when", "use", "policy", "notify", "on", "always", "args", "output") {
				s.Fields = append(s.Fields, p.field())
			}
		})
		s.Range = p.since(start)
		return s
	}
	s.Range = p.since(start)
	p.newline()
	return s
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
	if key != "use" {
		p.once(seen, key, p.tok)
	}
	switch key {
	case "when":
		c.When = p.exprProperty("when")
	case "use":
		if p.peek(1).isOp(":") {
			p.failf(`write "use name" to apply a trait; an argument named "use" belongs in "args"`)
		}
		c.Uses = append(c.Uses, p.use())
	case "policy":
		p.next()
		c.Policy = p.fields("policies")
	case "notify":
		c.Notify = p.notify()
	case "on":
		p.next()
		p.word("failure")
		p.op(":")
		c.OnFailure = p.steps()
	case "always":
		p.property("always")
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
		out = append(out, p.ident("a handler name"))
	}
	p.newline()
	return out
}

func (p *parser) names(closer, what string) []*Ident {
	var out []*Ident
	p.list(closer, func() { out = append(out, p.ident(what)) })
	if len(out) == 0 {
		p.failf("expected %s between the brackets", what)
	}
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
	e := &Each{Value: p.ident("a name for the element")}
	if p.accept(",") {
		e.Key, e.Value = e.Value, p.ident("a name for the element")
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
		if p.common(&s.Common, seen, "when", "use", "on", "always", "output") {
			return
		}
		first := p.tok
		switch {
		case first.isWord("each"):
			p.once(seen, "each", first)
			s.Each = p.each()
		case first.isWord("steps"):
			p.once(seen, "steps", first)
			p.property("steps")
			s.Steps = p.steps()
		case first.isWord("concurrency"):
			p.once(seen, "concurrency", first)
			s.Concurrency = p.exprProperty("concurrency")
		case first.isWord("maxFailures"):
			p.once(seen, "maxFailures", first)
			s.MaxFailures = p.exprProperty("maxFailures")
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
		p.reportf(s.Name.Range, `the group has no "steps"`)
	}
	return s
}

func (p *parser) ref() *Ref {
	start := p.tok
	r := &Ref{}
	if p.tok.kind == tWord {
		r.Name = p.qname("a scenario")
	} else {
		r.Path = p.staticPath("a scenario path")
	}
	r.Range = p.since(start)
	return r
}

// include parses an invocation after its first word.
func (p *parser) include(start *token, embed bool) *Include {
	s := &Include{Embed: embed, Target: p.ref()}
	s.As = p.alias()
	p.binding(s, start)
	if embed && len(s.Fills) == 0 {
		p.reportf(s.Target.Range, `"embed" needs at least one "fill"; use "include" to run a scenario as it is`)
	}
	return s
}

func (p *parser) binding(s *Include, start *token) {
	if !p.tok.isOp(":") {
		s.Range = p.since(start)
		p.newline()
		return
	}
	seen := make(map[string]bool)
	p.openBlock("arguments", func() {
		first := p.tok
		colon := p.peek(1).isOp(":")
		switch {
		case p.common(&s.Common, seen, "when", "policy", "notify", "on", "always", "args"):
		case first.isWord("forward") && !colon:
			p.once(seen, "forward", first)
			s.Forward = p.forward()
		case first.isWord("using"):
			p.once(seen, "using", first)
			p.next()
			s.Using = p.fields("secrets and sessions")
		case first.isWord("fill") && !colon:
			if !s.Embed {
				p.reportf(Range{first.pos, first.end}, `only "embed" can fill slots`)
			}
			s.Fills = append(s.Fills, p.fill())
		default:
			s.Fields = append(s.Fields, p.field())
		}
	})
	s.Range = p.since(start)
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
	f := &Fill{Slot: p.ident("a slot name")}
	if p.tok.isWord("with") {
		first := p.next()
		f.With = &Include{Target: p.ref()}
		p.binding(f.With, first)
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

func (p *parser) slot() *Slot {
	start := p.word("slot")
	s := &Slot{Name: p.ident("a slot name")}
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
		case p.common(&s.Common, seen, "when", "args"):
		case first.isWord("using"):
			p.once(seen, "using", first)
			p.next()
			s.Using = p.fields("secrets and sessions")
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
			s.Fields = append(s.Fields, p.field())
		}
	})
	s.Range = p.since(start)
	if s.Optional && s.HasDefault {
		p.reportf(s.Name.Range, "the slot %q is optional and has a default; use one of the two", s.Name.Name)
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

func (p *parser) field() *Field {
	start := p.tok
	f := &Field{}
	switch start.kind {
	case tWord:
		f.Key = p.next().text
	case tString, tRaw:
		key, ok := p.str().Plain()
		if !ok {
			p.reportf(Range{start.pos, start.end}, "a key cannot contain an interpolation")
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
	case p.tok.isWord("collect") && p.peek(1).kind == tNewline && p.peek(2).kind == tIndent:
		return p.collect()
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
		p.failf("expected a value")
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
				p.failf(`"forward" is given twice`)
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
			p.reportf(Range{start.pos, start.end}, `"collect" has no %q`, key)
		}
	}
	return c
}

// ---------------------------------------------------------------------------
// Expressions

func (p *parser) expr() Expr {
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
	c.Else = p.expr()
	c.Range = p.since(start)
	return c
}

func (p *parser) coalesce() Expr {
	p.enter()
	defer p.leave()
	start := p.tok
	x := p.logical("or", func() Expr { return p.logical("and", p.not) })
	if !p.accept("??") {
		return x
	}
	b := &Binary{Op: "??", X: x, Y: p.coalesce()}
	b.Range = p.since(start)
	return b
}

func (p *parser) logical(op string, operand func() Expr) Expr {
	start := p.tok
	x := operand()
	for p.tok.isWord(op) {
		p.next()
		b := &Binary{Op: op, X: x, Y: operand()}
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
	if p.tok.isWord("not") && p.peek(1).isWord("in") {
		return "not in"
	}
	return ""
}

func (p *parser) comparison() Expr {
	start := p.tok
	x := p.sum()
	var out Expr
	switch op := p.compareOp(); {
	case op != "":
		p.next()
		if op == "not in" {
			p.next()
		}
		b := &Binary{Op: op, X: x, Y: p.sum()}
		b.Range = p.since(start)
		out = b
	case p.tok.isWord("is"):
		p.next()
		out = p.is(start, x)
	case p.tok.isWord("has"):
		p.next()
		p.word("value")
		out = &Is{Range: p.since(start), X: x, Test: "value"}
	default:
		return x
	}
	if p.compareOp() != "" || p.tok.isWord("is") || p.tok.isWord("has") {
		p.failf(`comparisons cannot be chained; join them with "and"`)
	}
	return out
}

func (p *parser) is(start *token, x Expr) Expr {
	e := &Is{X: x}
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
		b := &Binary{Op: p.next().text, X: x, Y: operand()}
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
			p.next()
			x = &Select{X: x, Name: p.label("a field name")}
			x.(*Select).Range = p.since(start)
		case p.tok.isOp("["):
			p.next().tight = true
			i := &Index{X: x, I: p.expr()}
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
	case tString, tRaw, tBlock:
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
		return p.ident("a value")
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
		c.Func = p.qname("a function")
		if p.tok.isOp("[") {
			c.Types = p.typeArgs()
		}
		p.op("(").tight = true
	})
	if !ok {
		return nil
	}
	named := false
	p.list(")", func() {
		first := p.tok
		a := &Arg{}
		if p.tok.kind == tWord && p.peek(1).isOp(":") {
			a.Name = p.label("an argument name")
			p.next()
			named = true
		} else if named {
			p.failf("a positional argument cannot follow a named argument")
		}
		a.Value = p.expr()
		a.Range = p.since(first)
		c.Args = append(c.Args, a)
	})
	c.Range = p.since(start)
	return c
}

// str converts a string token. The expressions inside were scanned by the
// lexer; a nested parser reads them.
func (p *parser) str() *String {
	t := p.next()
	s := &String{Range: Range{t.pos, t.end}}
	for _, part := range t.parts {
		if part.toks == nil {
			s.Parts = append(s.Parts, StringPart{Text: part.text})
			continue
		}
		p.enter()
		sub := newParser(p.name, part.toks)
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
		s.Parts = append(s.Parts, StringPart{X: x, Fragment: part.fragment, Indent: part.indent})
	}
	return s
}

// String returns the name with dots.
func (q *QName) String() string { return strings.Join(q.Parts, ".") }
