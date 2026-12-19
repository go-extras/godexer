package syntax

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
)

const (
	indentWidth = 4
	maxDepth    = 200 // nesting of expressions and blocks
)

type lexer struct {
	file  string
	src   string
	end   int // scanning stops here
	cur   diag.Pos
	toks  []*token
	diags diag.List
	depth int // nested interpolations
}

func newLexer(file, src string, base diag.Pos) *lexer {
	if !base.IsValid() {
		base = diag.Pos{Line: 1, Col: 1}
	}
	base.Offset = 0
	return &lexer{file: file, src: src, end: len(src), cur: base}
}

func (lx *lexer) errorf(code string, start, end diag.Pos, format string, args ...any) {
	lx.diags = append(lx.diags, diag.Diagnostic{
		Span:    diag.Span{File: lx.file, Start: start, End: end},
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

// checkText rejects what is not plain UTF-8 text.
func (lx *lexer) checkText() bool {
	start := lx.cur
	defer func() { lx.cur = start }()
	for !lx.atEnd() {
		r, size := utf8.DecodeRuneInString(lx.rest())
		at := lx.cur
		lx.advance(size)
		switch {
		case r == utf8.RuneError && size == 1:
			lx.errorf(diag.InvalidText, at, lx.cur, "the file is not valid UTF-8 text")
		case r == 0:
			lx.errorf(diag.InvalidText, at, lx.cur, "the file contains a NUL character")
		case r == '\r' && lx.peek(0) != '\n':
			lx.errorf(diag.InvalidText, at, lx.cur, "a carriage return must be followed by a line feed")
		default:
			continue
		}
		return false
	}
	return true
}

func (lx *lexer) rest() string { return lx.src[lx.cur.Offset:lx.end] }

func (lx *lexer) peek(n int) byte {
	if i := lx.cur.Offset + n; i < lx.end {
		return lx.src[i]
	}
	return 0
}

// advance moves over n bytes.
func (lx *lexer) advance(n int) {
	stop := min(lx.cur.Offset+n, lx.end)
	for lx.cur.Offset < stop {
		_, size := utf8.DecodeRuneInString(lx.src[lx.cur.Offset:lx.end])
		if lx.src[lx.cur.Offset] == '\n' {
			lx.cur.Line++
			lx.cur.Col = 1
		} else {
			lx.cur.Col++
		}
		lx.cur.Offset += size
	}
}

// eol returns the length of the line break at the current position, or 0.
func (lx *lexer) eol() int {
	if lx.peek(0) == '\n' {
		return 1
	}
	if lx.peek(0) == '\r' && lx.peek(1) == '\n' {
		return 2
	}
	return 0
}

func (lx *lexer) atEnd() bool { return lx.cur.Offset >= lx.end }

func (lx *lexer) skipSpace() {
	for lx.peek(0) == ' ' || lx.peek(0) == '\t' {
		lx.advance(1)
	}
}

func (lx *lexer) emit(k kind, start diag.Pos) *token {
	t := &token{kind: k, text: lx.src[start.Offset:lx.cur.Offset], pos: start, end: lx.cur}
	lx.toks = append(lx.toks, t)
	return t
}

// layout turns indentation into tIndent and tDedent tokens.
type layout struct {
	levels   []int // columns, 0-based
	comments []*token
	blank    bool
}

func (l *layout) top() int { return l.levels[len(l.levels)-1] }

// scanFile scans a whole source file.
func (lx *lexer) scanFile() []*token {
	l := &layout{levels: []int{0}}
	for !lx.atEnd() {
		lx.logicalLine(l)
	}
	lx.settle(l, 0)
	lx.emit(tEOF, lx.cur).blank = l.blank
	return lx.toks
}

func (lx *lexer) logicalLine(l *layout) {
	start := lx.cur
	for lx.peek(0) == ' ' {
		lx.advance(1)
	}
	if lx.peek(0) == '\t' {
		tab := lx.cur
		lx.skipSpace()
		if lx.eol() == 0 && !lx.atEnd() {
			lx.errorf(diag.InvalidIndentation, tab, lx.cur, "a tab cannot be used for indentation; use spaces")
		}
	}
	if n := lx.eol(); n > 0 || lx.atEnd() {
		l.blank = l.blank || n > 0
		lx.advance(n)
		return
	}
	if lx.peek(0) == '#' {
		c := lx.comment()
		c.blank, l.blank = l.blank, false
		l.comments = append(l.comments, c)
		lx.advance(lx.eol())
		return
	}

	if strings.HasPrefix(lx.rest(), "|>") {
		lx.errorf(diag.InvalidIndentation, lx.cur, lx.cur, "a pipeline stage must be indented more than the line that it continues")
	}

	doc := docComment(l, lx.cur.Line)
	blank := l.blank
	l.blank = false
	lx.settle(l, lx.cur.Offset-start.Offset)
	lineStart := len(lx.toks)

	key := lx.cur.Offset - start.Offset
	if lx.atDash() {
		key = lx.dash(l, start.Offset)
	}
	l.blank = lx.line(key)
	lx.toks[lineStart].doc = doc
	lx.toks[lineStart].blank = blank
}

// docComment joins the "##" lines that stand directly above a line.
func docComment(l *layout, line int) string {
	var out []string
	for _, c := range slices.Backward(l.comments) {
		if !strings.HasPrefix(c.text, "##") || c.pos.Line != line-1 {
			break
		}
		out = append([]string{strings.TrimPrefix(strings.TrimPrefix(c.text, "##"), " ")}, out...)
		line--
	}
	return strings.Join(out, "\n")
}

// settle emits the indentation change to the column of the next line and the
// comments before it. A comment stays in the innermost block that it is
// indented for.
func (lx *lexer) settle(l *layout, col int) {
	if col > l.top() {
		l.levels = append(l.levels, col)
		lx.emit(tIndent, lx.cur)
	}
	pop := func(col int) {
		for l.top() > col {
			l.levels = l.levels[:len(l.levels)-1]
			lx.emit(tDedent, lx.cur)
		}
	}
	for _, c := range l.comments {
		pop(max(c.pos.Col-1, col))
		lx.toks = append(lx.toks, c)
	}
	l.comments = nil
	pop(col)
	if l.top() != col {
		lx.errorf(diag.InvalidIndentation, lx.cur, lx.cur, "the indentation does not match any enclosing block")
	}
}

func (lx *lexer) comment() *token {
	start := lx.cur
	for !lx.atEnd() && lx.eol() == 0 {
		lx.advance(1)
	}
	return &token{kind: tComment, text: strings.TrimRight(lx.src[start.Offset:lx.cur.Offset], " \t"), pos: start, end: lx.cur}
}

func (lx *lexer) atDash() bool {
	if lx.peek(0) != '-' {
		return false
	}
	c := lx.peek(1)
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '#' || lx.cur.Offset+1 >= lx.end
}

// dash scans the marker of a list element. "- key: value" opens a nested
// mapping at the column of the key. It returns the column of the key, or
// of the marker if no key follows.
func (lx *lexer) dash(l *layout, lineStart int) int {
	start := lx.cur
	lx.advance(1)
	lx.emit(tDash, start)
	lx.skipSpace()
	col := lx.cur.Offset - lineStart
	if lx.atDash() {
		lx.errorf(diag.UnexpectedToken, lx.cur, lx.cur, `write a nested list on its own lines below the "-"`)
	}
	if !lx.atKey() {
		return start.Offset - lineStart
	}
	lx.emit(tNewline, lx.cur).virtual = true
	lx.emit(tIndent, lx.cur).virtual = true
	l.levels = append(l.levels, col)
	return col
}

// atKey reports whether "key:" starts here.
func (lx *lexer) atKey() bool {
	s := lx.rest()
	i := 0
	switch {
	case s == "":
		return false
	case isLetter(s[0]):
		for i < len(s) && (isLetter(s[i]) || isDigit(s[i])) {
			i++
		}
	case s[0] == '"' || s[0] == '\'':
		for i = 1; i < len(s) && s[i] != s[0] && s[i] != '\n'; i++ {
			if s[0] == '"' && s[i] == '\\' {
				i++
			}
		}
		i++
	default:
		return false
	}
	for i < len(s) && s[i] == ' ' {
		i++
	}
	return i < len(s) && s[i] == ':'
}

// line scans the tokens of a logical line. key is the column of its first
// token. It reports whether empty lines at the end of a block literal
// belong to the layout of the file.
func (lx *lexer) line(key int) (blank bool) {
	var open []*token
	stage := 0 // the start of the next pipeline stage; the gap before it is scanned once
	for {
		lx.skipSpace()
		if n := lx.eol(); n > 0 || lx.atEnd() {
			if len(open) == 0 && lx.cur.Offset >= stage {
				stage = lx.stage(key)
			}
			if len(open) == 0 && lx.cur.Offset < stage {
				lx.advance(n)
				continue
			}
			if len(open) == 0 || lx.atEnd() {
				if len(open) > 0 {
					t := open[len(open)-1]
					lx.errorf(diag.UnbalancedBracket, t.pos, t.end, "%q is never closed", t.text)
				}
				lx.emit(tNewline, lx.cur)
				lx.advance(n)
				return false
			}
			lx.advance(n)
			continue
		}
		if lx.peek(0) == '#' {
			lx.toks = append(lx.toks, lx.comment())
			continue
		}
		if len(open) == 0 {
			if marker := lx.blockMarker(); marker != "" {
				return lx.block(marker, key)
			}
		}
		t := lx.token()
		switch {
		case t.kind != tOp:
		case t.text == "(" || t.text == "[":
			open = append(open, t)
		case t.text == ")" || t.text == "]":
			if len(open) == 0 || (open[len(open)-1].text == "(") != (t.text == ")") {
				lx.errorf(diag.UnbalancedBracket, t.pos, t.end, "%q has no matching opening bracket", t.text)
				t.kind = tIllegal
				continue
			}
			open = open[:len(open)-1]
		}
	}
}

// stage returns the offset of the next line with content if it is a pipeline
// stage that belongs to this line: it starts with "|>" to the right of column
// key. Otherwise it returns 0.
func (lx *lexer) stage(key int) int {
	rest := lx.rest()
	for {
		i := strings.IndexByte(rest, '\n')
		if i < 0 {
			return 0
		}
		rest = rest[i+1:]
		text := strings.TrimLeft(rest, " ")
		if text != "" && !strings.ContainsRune("#\r\n", rune(text[0])) {
			if strings.HasPrefix(text, "|>") && len(rest)-len(text) > key {
				return lx.end - len(text)
			}
			return 0
		}
	}
}

func isLetter(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

var operators = []string{
	"==", "!=", "<=", ">=", "??", "|>",
	"=", "<", ">", "+", "-", "*", "/", "%", "(", ")", "[", "]", ".", ",", ":", "?",
}

// token scans one token of an expression or a declaration.
func (lx *lexer) token() *token {
	start := lx.cur
	c := lx.peek(0)
	switch {
	case isLetter(c):
		for isLetter(lx.peek(0)) || isDigit(lx.peek(0)) {
			lx.advance(1)
		}
		return lx.emit(tWord, start)
	case isDigit(c):
		return lx.number(start)
	case c == '"':
		return lx.quoted(start)
	case c == '\'':
		return lx.raw(start)
	}
	for _, op := range operators {
		if strings.HasPrefix(lx.rest(), op) {
			lx.advance(len(op))
			return lx.emit(tOp, start)
		}
	}
	r, size := utf8.DecodeRuneInString(lx.rest())
	lx.advance(size)
	hint := ""
	switch c {
	case '&':
		hint = `; write "and"`
	case '|':
		hint = `; write "or" or "|>", or put a block marker at the end of the line`
	case '!':
		hint = `; write "not"`
	case '{', '}':
		hint = "; blocks use indentation"
	case ';':
		hint = "; a statement ends at the end of the line"
	}
	lx.errorf(diag.InvalidCharacter, start, lx.cur, "unexpected character %q%s", r, hint)
	return lx.emit(tIllegal, start)
}

var durationUnits = map[string]bool{"ns": true, "us": true, "ms": true, "s": true, "m": true, "h": true}

func (lx *lexer) digits() {
	for isDigit(lx.peek(0)) {
		lx.advance(1)
	}
}

func (lx *lexer) number(start diag.Pos) *token {
	fail := func(format string, args ...any) *token {
		for isLetter(lx.peek(0)) || isDigit(lx.peek(0)) {
			lx.advance(1)
		}
		lx.errorf(diag.InvalidNumber, start, lx.cur, format, args...)
		return lx.emit(tIllegal, start)
	}
	if lx.peek(0) == '0' && lx.peek(1) == 'o' {
		lx.advance(2)
		n := lx.cur.Offset
		for lx.peek(0) >= '0' && lx.peek(0) <= '7' {
			lx.advance(1)
		}
		if lx.cur.Offset == n || isLetter(lx.peek(0)) || isDigit(lx.peek(0)) {
			return fail("an octal number has the digits 0 to 7 after 0o")
		}
		return lx.emit(tInt, start)
	}

	k := tInt
	for {
		lx.digits()
		if lx.peek(0) == '.' && isDigit(lx.peek(1)) {
			lx.advance(1)
			lx.digits()
			if k == tInt {
				k = tFloat
			}
		}
		if !isLetter(lx.peek(0)) {
			break
		}
		unit := lx.cur.Offset
		for isLetter(lx.peek(0)) {
			lx.advance(1)
		}
		if u := lx.src[unit:lx.cur.Offset]; !durationUnits[u] {
			return fail("%q is not a duration unit (ns, us, ms, s, m, h)", u)
		}
		k = tDuration
		if !isDigit(lx.peek(0)) {
			return lx.emit(k, start)
		}
	}
	text := lx.src[start.Offset:lx.cur.Offset]
	if k == tDuration {
		return fail("the last number of the duration %s has no unit", text)
	}
	if len(text) > 1 && text[0] == '0' && isDigit(text[1]) {
		return fail("a number cannot start with 0; write 0o%s for an octal number", strings.TrimLeft(text, "0"))
	}
	return lx.emit(k, start)
}

func (lx *lexer) raw(start diag.Pos) *token {
	lx.advance(1)
	var b text
	for {
		if lx.atEnd() || lx.eol() > 0 {
			lx.errorf(diag.InvalidString, start, lx.cur, "the string is not closed on this line; use a block literal for several lines")
			return lx.emit(tIllegal, start)
		}
		if lx.peek(0) == '\'' {
			if lx.peek(1) != '\'' {
				break
			}
			b.fixed(lx.cur, "'")
			lx.advance(2)
			continue
		}
		lx.plain(&b)
	}
	lx.advance(1)
	t := lx.emit(tRaw, start)
	t.parts = b.part(start, lx.cur)
	return t
}

// text collects the text of a string literal, and where it comes from.
type text struct {
	strings.Builder
	origins []Origin
}

// plain adds a character that is the same as in the source at the position
// at.
func (t *text) plain(s string, at diag.Pos) {
	if n := len(t.origins); n == 0 || t.origins[n-1].Fixed {
		t.origins = append(t.origins, Origin{At: t.Len(), Pos: at})
	}
	t.WriteString(s)
}

// fixed adds text that an escape at the position at gives.
func (t *text) fixed(at diag.Pos, s string) {
	t.origins = append(t.origins, Origin{At: t.Len(), Pos: at, Fixed: true})
	t.WriteString(s)
}

// part returns the text as a part, if there is any, and empties it.
func (t *text) part(start, end diag.Pos) []part {
	defer func() { t.Reset(); t.origins = nil }()
	if t.Len() == 0 {
		return nil
	}
	return []part{{text: t.String(), pos: start, end: end, origins: t.origins}}
}

// plain moves over one character of the source and adds it to the text.
func (lx *lexer) plain(b *text) {
	at := lx.cur
	lx.advance(1)
	b.plain(lx.src[at.Offset:lx.cur.Offset], at)
}

func (lx *lexer) quoted(start diag.Pos) *token {
	lx.advance(1)
	var parts []part
	var b text
	from := lx.cur
	flush := func() { parts = append(parts, b.part(from, lx.cur)...) }
	for lx.peek(0) != '"' {
		if lx.atEnd() || lx.eol() > 0 {
			lx.errorf(diag.InvalidString, start, lx.cur, "the string is not closed on this line; use a block literal for several lines")
			return lx.emit(tIllegal, start)
		}
		switch lx.peek(0) {
		case '\\':
			at := lx.cur
			var e strings.Builder
			lx.escape(&e)
			b.fixed(at, e.String())
		case '$':
			if lx.peek(1) == '$' {
				b.fixed(lx.cur, "$")
				lx.advance(2)
				continue
			}
			flush()
			if p, ok := lx.interpolation(); ok {
				if p.fragment {
					lx.errorf(diag.InvalidInsertion, p.pos, p.end, "$[...] is for block literals; use $(join(...)) here")
				}
				parts = append(parts, p)
			}
			from = lx.cur
		default:
			lx.plain(&b)
		}
	}
	flush()
	lx.advance(1)
	t := lx.emit(tString, start)
	t.parts = parts
	return t
}

func (lx *lexer) escape(b *strings.Builder) {
	start := lx.cur
	simple := map[byte]byte{'\\': '\\', '"': '"', 'n': '\n', 'r': '\r', 't': '\t'}
	c := lx.peek(1)
	if v, ok := simple[c]; ok {
		lx.advance(2)
		b.WriteByte(v)
		return
	}
	if c != 'u' {
		lx.advance(1)
		hint := ""
		if c == '$' {
			hint = "; write $$ for a dollar sign"
		}
		lx.errorf(diag.InvalidString, start, lx.cur, `unknown escape (valid: \\ \" \n \r \t \uXXXX)%s`, hint)
		return
	}
	r, ok := lx.hex4(2)
	if !ok {
		lx.advance(2)
		lx.errorf(diag.InvalidString, start, lx.cur, `\u needs four hexadecimal digits`)
		return
	}
	lx.advance(6)
	if utf16.IsSurrogate(r) {
		var low rune
		if lx.peek(0) == '\\' && lx.peek(1) == 'u' {
			low, _ = lx.hex4(2)
		}
		if r = utf16.DecodeRune(r, low); r == utf8.RuneError {
			lx.errorf(diag.InvalidString, start, lx.cur, "the Unicode escape is half of a surrogate pair")
			return
		}
		lx.advance(6)
	}
	b.WriteRune(r)
}

func (lx *lexer) hex4(off int) (rune, bool) {
	from := lx.cur.Offset + off
	if from+4 > lx.end {
		return 0, false
	}
	n, err := strconv.ParseUint(lx.src[from:from+4], 16, 16)
	return rune(n), err == nil
}

// interpolation scans $name, $(expression) or $[fragments].
func (lx *lexer) interpolation() (part, bool) {
	start := lx.cur
	lx.advance(1)
	outer := lx.toks
	lx.toks = nil
	defer func() { lx.toks = outer }()

	closer := map[byte]string{'(': ")", '[': "]"}[lx.peek(0)]
	switch {
	case isLetter(lx.peek(0)):
		lx.token()
		lx.emit(tEOF, lx.cur)
		return part{toks: lx.toks, pos: start, end: lx.cur}, true
	case closer == "":
		lx.errorf(diag.InvalidInsertion, start, lx.cur, "write $$ for a dollar sign, $name or $(expression) for a value")
		return part{}, false
	}

	lx.depth++
	defer func() { lx.depth-- }()
	if lx.depth > maxDepth {
		lx.errorf(diag.TooDeep, start, lx.cur, "the interpolation is nested too deeply")
		lx.advance(lx.end)
		return part{}, false
	}
	lx.advance(1)
	for depth := 1; ; {
		lx.skipSpace()
		if lx.atEnd() || lx.eol() > 0 {
			lx.errorf(diag.InvalidInsertion, start, lx.cur, "the interpolation is not closed on this line")
			return part{}, false
		}
		t := lx.token()
		if t.isOp("(") || t.isOp("[") {
			depth++
		}
		if t.isOp(")") || t.isOp("]") {
			depth--
		}
		if depth > 0 {
			continue
		}
		if t.text != closer {
			lx.errorf(diag.InvalidInsertion, start, lx.cur, "expected %q at the end of the interpolation, found %q", closer, t.text)
			return part{}, false
		}
		t.kind = tEOF
		return part{toks: lx.toks, pos: start, end: lx.cur, fragment: closer == "]"}, true
	}
}

// blockMarker returns the marker of a block literal, if one ends this line
// after ":", "=" or "-".
func (lx *lexer) blockMarker() string {
	if len(lx.toks) == 0 {
		return ""
	}
	if prev := lx.toks[len(lx.toks)-1]; !prev.isOp(":") && !prev.isOp("=") && prev.kind != tDash {
		return ""
	}
	s := lx.rest()
	i := 0
	if strings.HasPrefix(s, "f") {
		i++
	}
	if i >= len(s) || s[i] != '|' && s[i] != '>' {
		return ""
	}
	i++
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	after := strings.TrimLeft(s[i:], " \t")
	if after == "" || after[0] == '\n' || after[0] == '#' || strings.HasPrefix(after, "\r\n") {
		return s[:i]
	}
	return ""
}

// block scans a block literal. The text is indented by four columns more
// than the key that introduces it.
func (lx *lexer) block(marker string, key int) (blank bool) {
	start := lx.cur
	lx.advance(len(marker))
	end := lx.cur
	b := &block{}
	lx.skipSpace()
	if lx.peek(0) == '#' {
		b.comment = lx.comment().text
	}
	lx.advance(lx.eol())

	interpolate := marker[0] == 'f'
	margin := key + indentWidth
	var lines [][]part
	var pending []string
	for !lx.atEnd() {
		rest := lx.rest()
		size := len(rest)
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			size = i + 1
		}
		text := strings.TrimSuffix(strings.TrimSuffix(rest[:size], "\n"), "\r")
		spaces := len(text) - len(strings.TrimLeft(text, " "))
		if strings.TrimLeft(text, " \t") == "" {
			content := ""
			if spaces >= margin {
				content = text[margin:]
			}
			if content == "" {
				pending = append(pending, "")
				lx.advance(size)
				continue
			}
		} else if spaces < margin {
			if len(b.lines) == 0 && spaces > key {
				at := lx.cur
				lx.errorf(diag.InvalidBlockLiteral, at, at, "the text of a block must be indented by %d spaces, found %d", margin, spaces)
				lx.advance(size)
				continue
			}
			break
		}
		for range pending {
			b.lines = append(b.lines, "")
			lines = append(lines, nil)
		}
		pending = nil
		next := lx.cur
		next.Offset += size
		next.Line++
		next.Col = 1
		lx.advance(margin)
		b.lines = append(b.lines, text[margin:])
		lines = append(lines, lx.blockLine(len(text)-margin, interpolate))
		lx.cur = next
		if next.Offset >= lx.end && !strings.HasSuffix(rest[:size], "\n") {
			lx.cur = diag.Pos{Offset: lx.end, Line: next.Line - 1, Col: 1 + utf8.RuneCountInString(text)}
		}
	}
	b.empty = len(pending)
	if b.empty > 0 && lx.atEnd() && !strings.HasSuffix(lx.src[:lx.end], "\n") {
		b.empty-- // spaces without a line break are not a line
	}

	t := &token{kind: tBlock, text: marker, pos: start, end: end, block: b, parts: joinLines(b, lines, marker)}
	lx.toks = append(lx.toks, t)
	lx.emit(tNewline, lx.cur)
	return b.empty > 0 && !strings.HasSuffix(marker, "+")
}

// blockLine scans n bytes of text.
func (lx *lexer) blockLine(n int, interpolate bool) []part {
	outer := lx.end
	lx.end = lx.cur.Offset + n
	defer func() { lx.end = outer }()

	line := lx.rest()
	if !interpolate {
		if line == "" {
			return nil
		}
		return []part{{text: line, pos: lx.cur, end: lx.cur, origins: []Origin{{Pos: lx.cur}}}}
	}
	if body := strings.TrimLeft(line, " "); strings.HasPrefix(body, "$[") {
		indent := line[:len(line)-len(body)]
		lx.advance(len(indent))
		p, ok := lx.interpolation()
		if !ok {
			return nil
		}
		p.indent = indent
		if lx.skipSpace(); !lx.atEnd() {
			lx.errorf(diag.InvalidInsertion, lx.cur, lx.cur, "$[...] must be alone on its line; use $(join(...)) inside a line")
		}
		return []part{p}
	}

	var parts []part
	var b text
	from := lx.cur
	flush := func() { parts = append(parts, b.part(from, lx.cur)...) }
	for !lx.atEnd() {
		if lx.peek(0) != '$' {
			lx.plain(&b)
			continue
		}
		if lx.peek(1) == '$' {
			b.fixed(lx.cur, "$")
			lx.advance(2)
			continue
		}
		flush()
		p, ok := lx.interpolation()
		if !ok {
			return parts
		}
		if p.fragment {
			lx.errorf(diag.InvalidInsertion, p.pos, p.end, "$[...] must be alone on its line; use $(join(...)) inside a line")
		}
		parts = append(parts, p)
		from = lx.cur
	}
	flush()
	return parts
}

// joinLines applies folding and the treatment of the final line breaks.
func joinLines(b *block, lines [][]part, marker string) []part {
	var out []part
	add := func(s string, origins []Origin) {
		if s == "" {
			return
		}
		if origins == nil { // text that the source does not have
			origins = []Origin{{Fixed: true}}
		}
		if n := len(out); n > 0 && out[n-1].toks == nil {
			last := &out[n-1]
			for _, o := range origins {
				o.At += len(last.text)
				last.origins = append(last.origins, o)
			}
			last.text += s
			return
		}
		out = append(out, part{text: s, origins: slices.Clone(origins)})
	}
	text := func(s string) { add(s, nil) }
	fold := strings.Contains(marker, ">")
	// ordinary lines can be joined with their neighbors.
	ordinary := func(i int) bool {
		s := b.lines[i]
		return s != "" && s[0] != ' ' && s[0] != '\t' && (len(lines[i]) == 0 || !lines[i][0].fragment)
	}
	prev := -1 // the last line that is not empty
	for i, parts := range lines {
		if b.lines[i] == "" {
			continue
		}
		breaks := i - prev
		if prev < 0 {
			breaks = i
		}
		switch {
		case fold && prev >= 0 && ordinary(prev) && ordinary(i) && breaks == 1:
			text(" ")
		case fold && prev >= 0 && ordinary(prev) && ordinary(i):
			text(strings.Repeat("\n", breaks-1))
		default:
			text(strings.Repeat("\n", breaks))
		}
		for _, p := range parts {
			if p.toks == nil {
				add(p.text, p.origins)
				continue
			}
			out = append(out, p)
		}
		prev = i
	}
	switch {
	case strings.HasSuffix(marker, "-"):
	case strings.HasSuffix(marker, "+"):
		if len(b.lines) > 0 {
			text("\n")
		}
		text(strings.Repeat("\n", b.empty))
	case len(b.lines) > 0:
		text("\n")
	}
	return out
}
