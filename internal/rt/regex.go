package rt

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-extras/godexer/diag"
)

// maxPattern is the length that portability.md, section 14.3, guarantees.
const maxPattern = 1000

// Pattern is a compiled regular expression of GDX.
type Pattern struct {
	re *regexp.Regexp
}

// CompilePattern checks a pattern against the subset of portability.md,
// section 14.1, and translates it to the syntax of the regexp package.
func CompilePattern(pattern string) (*Pattern, error) {
	if len([]rune(pattern)) > maxPattern {
		return nil, fault(diag.LimitExceeded, "the pattern is longer than 1000 characters")
	}
	c := &patternReader{text: []rune(pattern)}
	out, err := c.pattern()
	if err != nil {
		return nil, fault(diag.InvalidComputedPattern, fmt.Sprintf("invalid pattern at character %d: %v", c.pos+1, err))
	}
	re, err := regexp.Compile(out)
	if err != nil { // too many repetitions
		return nil, fault(diag.LimitExceeded, "the pattern is too large")
	}
	return &Pattern{re}, nil
}

// patternReader translates a pattern. Each method returns the translated
// text, and whether it can match the empty text.
type patternReader struct {
	text       []rune
	pos        int
	depth      int
	ignoreCase bool
}

func (r *patternReader) peek() rune {
	if r.pos < len(r.text) {
		return r.text[r.pos]
	}
	return -1
}

func (r *patternReader) accept(s string) bool {
	if strings.HasPrefix(string(r.text[min(r.pos, len(r.text)):]), s) {
		r.pos += len(s) // ASCII only
		return true
	}
	return false
}

func (r *patternReader) pattern() (string, error) {
	var flags strings.Builder
	if r.pos+2 < len(r.text) && r.text[0] == '(' && r.text[1] == '?' && r.text[2] != ':' {
		r.pos = 2
		for strings.ContainsRune("ims", r.peek()) {
			if r.peek() == 'i' {
				r.ignoreCase = true
			} else {
				flags.WriteRune(r.peek())
			}
			r.pos++
		}
		if r.pos == 2 || !r.accept(")") {
			return "", fmt.Errorf("expected the flags i, m or s")
		}
	}
	out, _, err := r.alternation()
	if err == nil && r.pos < len(r.text) {
		err = fmt.Errorf("unexpected %q", r.peek())
	}
	if flags.Len() > 0 {
		out = "(?" + flags.String() + ")" + out
	}
	return out, err
}

func (r *patternReader) alternation() (out string, empty bool, err error) {
	if r.depth++; r.depth > 100 {
		return "", false, fmt.Errorf("too many nested groups")
	}
	defer func() { r.depth-- }()
	for {
		part, canBeEmpty, err := r.sequence()
		if err != nil {
			return "", false, err
		}
		out += part
		empty = empty || canBeEmpty
		if !r.accept("|") {
			return out, empty, nil
		}
		out += "|"
	}
}

func (r *patternReader) sequence() (out string, empty bool, err error) {
	empty = true
	for r.pos < len(r.text) && r.peek() != '|' && r.peek() != ')' {
		start := r.pos
		atom, canBeEmpty, err := r.atom()
		if err != nil {
			return "", false, err
		}
		assertion := strings.ContainsRune("^$", r.text[start]) || atom == `\b` || atom == `\B`
		quantifier, optional, err := r.quantifier()
		switch {
		case err != nil:
			return "", false, err
		case quantifier != "" && assertion:
			return "", false, fmt.Errorf("a position cannot be repeated")
		case quantifier != "" && quantifier[0] != '?' && canBeEmpty:
			return "", false, fmt.Errorf("something that can be empty cannot be repeated")
		}
		out += atom + quantifier
		empty = empty && (canBeEmpty || optional)
	}
	return out, empty, nil
}

// quantifier returns the quantifier at the current position, and whether it
// allows zero repetitions.
func (r *patternReader) quantifier() (out string, optional bool, err error) {
	switch c := r.peek(); c {
	case '*', '+', '?':
		r.pos++
		out, optional = string(c), c != '+'
	case '{':
		r.pos++
		low, ok := r.count()
		out = "{" + strconv.Itoa(low)
		if r.accept(",") {
			out += ","
			if r.peek() != '}' {
				high, okHigh := r.count()
				ok = ok && okHigh && high >= low
				out += strconv.Itoa(high)
			}
		}
		out += "}"
		if !ok || !r.accept("}") {
			return "", false, fmt.Errorf("invalid number of repetitions")
		}
		optional = low == 0
	default:
		return "", false, nil
	}
	if r.accept("?") {
		out += "?"
	}
	if strings.ContainsRune("*+?{", r.peek()) {
		return "", false, fmt.Errorf("a quantifier cannot follow a quantifier")
	}
	return out, optional, nil
}

func (r *patternReader) count() (int, bool) {
	start := r.pos
	for r.peek() >= '0' && r.peek() <= '9' {
		r.pos++
	}
	n, err := strconv.Atoi(string(r.text[start:r.pos]))
	return n, err == nil && n <= 1000
}

func (r *patternReader) atom() (out string, empty bool, err error) {
	c := r.peek()
	switch c {
	case '(':
		r.pos++
		open := "("
		if r.accept("?:") {
			open = "(?:"
		} else if r.peek() == '?' {
			return "", false, fmt.Errorf("only (?: ) and flags at the start can follow (?")
		}
		out, empty, err = r.alternation()
		if err == nil && !r.accept(")") {
			err = fmt.Errorf("expected )")
		}
		return open + out + ")", empty, err
	case '[':
		out, err = r.class()
		return out, false, err
	case '^', '$':
		r.pos++
		return string(c), true, nil
	case '.':
		r.pos++
		return ".", false, nil
	case '\\':
		if r.accept(`\b`) {
			return `\b`, true, nil
		}
		if r.accept(`\B`) {
			return `\B`, true, nil
		}
		if set := r.set(); set != "" {
			return "[" + set + "]", false, nil
		}
		c, err = r.escape()
		return r.char(c), false, err
	}
	if strings.ContainsRune("*+?{}]", c) {
		return "", false, fmt.Errorf("unexpected %q", c)
	}
	r.pos++
	return r.char(c), false, nil
}

// set reads \d, \D, \w, \W, \s or \S and returns members of a class.
func (r *patternReader) set() string {
	for _, s := range [][2]string{
		{`\d`, `0-9`}, {`\D`, `\x00-/:-\x{10FFFF}`},
		{`\w`, `0-9A-Za-z_`}, {`\W`, "\\x00-/:-@\\[-\\^`{-\\x{10FFFF}"},
		{`\s`, `\t\n\f\r `}, {`\S`, `\x00-\x08\x0B\x0E-\x1F!-\x{10FFFF}`},
	} {
		if r.accept(s[0]) {
			return s[1]
		}
	}
	return ""
}

// escape reads an escape for one character.
func (r *patternReader) escape() (rune, error) {
	r.pos++
	c := r.peek()
	if i := strings.IndexRune("nrtfv", c); i >= 0 {
		r.pos++
		return rune("\n\r\t\f\v"[i]), nil
	}
	if c == 'x' {
		r.pos++
		return r.hex()
	}
	if c > ' ' && c < 0x7F && !strings.ContainsRune("0123456789", c) && (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') {
		r.pos++
		return c, nil
	}
	return 0, fmt.Errorf("unknown escape")
}

func (r *patternReader) hex() (rune, error) {
	digits := ""
	if r.accept("{") {
		for r.pos < len(r.text) && r.peek() != '}' && len(digits) <= 6 {
			digits += string(r.peek())
			r.pos++
		}
		if !r.accept("}") {
			return 0, fmt.Errorf("expected }")
		}
	} else if r.pos+2 <= len(r.text) {
		digits = string(r.text[r.pos : r.pos+2])
		r.pos += 2
	}
	n, err := strconv.ParseUint(digits, 16, 32)
	if err != nil || len(digits) > 6 || n > 0x10FFFF || n >= 0xD800 && n < 0xE000 {
		return 0, fmt.Errorf("invalid code point")
	}
	return rune(n), nil
}

// char returns a character as a class or as a literal.
func (r *patternReader) char(c rune) string {
	if r.ignoreCase && swapCase(c) != c {
		return "[" + string(c) + string(swapCase(c)) + "]"
	}
	return regexp.QuoteMeta(string(c))
}

func swapCase(c rune) rune {
	switch {
	case c >= 'a' && c <= 'z':
		return c - 'a' + 'A'
	case c >= 'A' && c <= 'Z':
		return c - 'A' + 'a'
	}
	return c
}

func (r *patternReader) class() (string, error) {
	var out strings.Builder
	out.WriteByte('[')
	r.pos++
	if r.accept("^") {
		out.WriteByte('^')
	}
	for first := true; first || !r.accept("]"); first = false {
		members, err := r.member(first)
		if err != nil {
			return "", err
		}
		out.WriteString(members)
	}
	out.WriteByte(']')
	return out.String(), nil
}

// isRange reports whether a "-" at the current position joins two members.
func (r *patternReader) isRange() bool {
	return r.peek() == '-' && r.pos+1 < len(r.text) && r.text[r.pos+1] != ']'
}

func (r *patternReader) member(first bool) (string, error) {
	if set := r.set(); set != "" {
		if r.isRange() {
			return "", fmt.Errorf(`"-" must be escaped here`)
		}
		return set, nil
	}
	low, err := r.single(first)
	if err != nil {
		return "", err
	}
	high := low
	if r.isRange() {
		r.pos++
		if high, err = r.single(false); err != nil {
			return "", err
		}
	}
	if high < low {
		return "", fmt.Errorf("the ends of the range are not in order")
	}
	out := span(low, high)
	if r.ignoreCase {
		out += overlap(low, high, 'a', 'z') + overlap(low, high, 'A', 'Z')
	}
	return out, nil
}

// single reads one character of a class. "-" is a character only at the
// start or at the end.
func (r *patternReader) single(first bool) (rune, error) {
	c := r.peek()
	last := r.pos+1 < len(r.text) && r.text[r.pos+1] == ']'
	switch {
	case c == '\\':
		return r.escape()
	case c == -1:
		return 0, fmt.Errorf("expected ]")
	case c == '[', c == '^', c == ']', c == '-' && !first && !last:
		return 0, fmt.Errorf("%q must be escaped here", c)
	}
	r.pos++
	return c, nil
}

func span(low, high rune) string {
	return fmt.Sprintf(`\x{%X}-\x{%X}`, low, high)
}

// overlap returns the letters of the other case for the part of a range that
// lies between from and to.
func overlap(low, high, from, to rune) string {
	low, high = max(low, from), min(high, to)
	if low > high {
		return ""
	}
	return span(swapCase(low), swapCase(high))
}

// matches returns the positions of all matches and of their groups.
func (p *Pattern) matches(text string) [][]int {
	return p.re.FindAllStringSubmatchIndex(text, -1)
}

// groups returns the text of a match and of its groups.
func groups(text string, m []int) []any {
	out := make([]any, len(m)/2)
	for i := range out {
		out[i] = group(text, m, i)
	}
	return out
}

func group(text string, m []int, i int) string {
	if m[2*i] < 0 {
		return ""
	}
	return text[m[2*i]:m[2*i+1]]
}

func (p *Pattern) replace(text, replacement string) (string, error) {
	parts, err := p.expansion(replacement)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	end := 0
	for _, m := range p.matches(text) {
		b.WriteString(text[end:m[0]])
		for _, part := range parts {
			if part.group < 0 {
				b.WriteString(part.text)
			} else {
				b.WriteString(group(text, m, part.group))
			}
		}
		end = m[1]
	}
	b.WriteString(text[end:])
	return b.String(), nil
}

type expansion struct {
	text  string
	group int // -1 for text
}

var reference = regexp.MustCompile(`^\$(?:([0-9])|\{([0-9]+)\}|(\$))`)

func (p *Pattern) expansion(s string) ([]expansion, error) {
	var out []expansion
	for s != "" {
		text, rest, found := strings.Cut(s, "$")
		out = append(out, expansion{text, -1})
		if !found {
			break
		}
		m := reference.FindStringSubmatch("$" + rest)
		if m == nil {
			return nil, fault(diag.InvalidArgument, `"$" in the replacement must be followed by a number, {number} or $`)
		}
		s = rest[len(m[0])-1:]
		if m[3] != "" {
			out = append(out, expansion{"$", -1})
			continue
		}
		n, err := strconv.Atoi(m[1] + m[2])
		if err != nil || n > p.re.NumSubexp() {
			return nil, fault(diag.InvalidArgument, "the pattern has no group "+m[1]+m[2])
		}
		out = append(out, expansion{"", n})
	}
	return out, nil
}

func (p *Pattern) split(text string) []any {
	out := make([]any, 0)
	end := 0
	for _, m := range p.matches(text) {
		if m[0] < m[1] {
			out = append(out, text[end:m[0]])
			end = m[1]
		}
	}
	return append(out, text[end:])
}

func escapePattern(s string) string {
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune(`\.+*?()[]{}|^$`, c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
