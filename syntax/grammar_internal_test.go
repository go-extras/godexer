package syntax

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/conformance"
)

// The grammar of the specification is written in EBNF. The tests in this file
// read it and use it as a second, independent parser: what the parser of this
// package accepts must have exactly one derivation in the grammar.

// rule is a node of the grammar.
type rule struct {
	op    byte // 'l' literal, 'n' name, 's' sequence, '|' choice, '?', '*', '+'
	text  string
	parts []*rule
}

// terminals are the token classes that the scanner produces. The grammar
// defines some of them by characters, the rest in prose.
var terminals = map[string]func(*token) bool{
	"ID":   func(t *token) bool { return t.kind == tWord },
	"NUM":  func(t *token) bool { return t.kind == tInt || t.kind == tFloat },
	"DUR":  func(t *token) bool { return t.kind == tDuration },
	"STR":  func(t *token) bool { return t.kind == tString },
	"RAW":  func(t *token) bool { return t.kind == tRaw },
	"NL":   func(t *token) bool { return t.kind == tNewline },
	"IN":   func(t *token) bool { return t.kind == tIndent },
	"OUT":  func(t *token) bool { return t.kind == tDedent },
	"DASH": func(t *token) bool { return t.kind == tDash },
	"EOF":  func(t *token) bool { return t.kind == tEOF },
	// The line break after a block literal is part of the literal.
	"BLOCK": func(t *token) bool { return t.kind == tBlock },
}

// section returns the part of the specification below a heading.
func section(t testing.TB, spec, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(spec, "\n"+heading+"\n")
	if !ok {
		t.Fatalf("the specification has no section %q", heading)
	}
	level, _, _ := strings.Cut(heading, " ")
	for n := len(level); n > 0; n-- {
		rest, _, _ = strings.Cut(rest, "\n"+strings.Repeat("#", n)+" ")
	}
	return rest
}

func fences(text, lang string) []string {
	var out []string
	for _, part := range strings.Split(text, "\n```"+lang+"\n")[1:] {
		body, _, _ := strings.Cut(part, "\n```")
		out = append(out, body)
	}
	return out
}

func loadGrammar(t testing.TB) map[string]*rule {
	t.Helper()
	text, err := os.ReadFile("../spec/gdx.md")
	if err != nil {
		t.Fatal(err)
	}
	spec := string(text)

	// Token classes that are subsets of ID, with the words they exclude.
	classes := section(t, spec, "## 33.12. Contextual token classes")
	variables := strings.Fields(fences(section(t, spec, "### `VAR`"), "text")[0])
	for _, class := range []string{"ROOT", "VAR", "TID", "ArgKey", "TraitKey", "SlotKey"} {
		if !strings.Contains(classes, "`"+class+"`") {
			t.Fatalf("no token class %s", class)
		}
		words := strings.Fields(fences(section(t, spec, "### `"+class+"`"), "text")[0])
		if class == "ROOT" || class == "TID" {
			words = append(words, variables...)
		}
		terminals[class] = func(t *token) bool { return t.kind == tWord && !slices.Contains(words, t.text) }
	}

	rules := make(map[string]*rule)
	for _, text := range fences(section(t, spec, "# 33. Complete native grammar"), "ebnf") {
		for def := range strings.SplitSeq(text, "\n\n") {
			name, body, ok := strings.Cut(def, "\n    = ")
			if !ok {
				t.Fatalf("not a rule: %q", def)
			}
			if terminals[name] != nil {
				continue // the scanner implements it
			}
			p := &ebnf{src: body}
			rules[name] = p.choice()
			if p.space(); p.pos < len(p.src) {
				t.Fatalf("%s: unexpected %q", name, p.src[p.pos:])
			}
		}
	}
	return rules
}

// ebnf parses the right side of a rule.
type ebnf struct {
	src string
	pos int
}

func (p *ebnf) space() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\n') {
		p.pos++
	}
}

func (p *ebnf) choice() *rule {
	r := &rule{op: '|', parts: []*rule{p.sequence()}}
	for p.space(); p.pos < len(p.src) && p.src[p.pos] == '|'; p.space() {
		p.pos++
		r.parts = append(r.parts, p.sequence())
	}
	return r
}

func (p *ebnf) sequence() *rule {
	r := &rule{op: 's'}
	for p.space(); p.pos < len(p.src) && p.src[p.pos] != '|' && p.src[p.pos] != ')'; p.space() {
		x := p.item()
		if p.pos < len(p.src) && strings.IndexByte("?*+", p.src[p.pos]) >= 0 {
			x = &rule{op: p.src[p.pos], parts: []*rule{x}}
			p.pos++
		}
		r.parts = append(r.parts, x)
	}
	return r
}

func (p *ebnf) item() *rule {
	start := p.pos
	switch c := p.src[p.pos]; {
	case c == '(':
		p.pos++
		r := p.choice()
		p.pos++
		return r
	case c == '"':
		n := strings.IndexByte(p.src[p.pos+1:], '"')
		p.pos += n + 2
		return &rule{op: 'l', text: p.src[start+1 : p.pos-1]}
	case isLetter(c):
		for p.pos < len(p.src) && isLetter(p.src[p.pos]) {
			p.pos++
		}
		return &rule{op: 'n', text: p.src[start:p.pos]}
	default: // a character class of the lexical grammar
		for p.pos < len(p.src) && p.src[p.pos] != ' ' && p.src[p.pos] != '\n' {
			p.pos++
		}
		return &rule{op: 'l', text: p.src[start:p.pos]}
	}
}

// derivations counts the ways in which a grammar derives tokens.
type derivations struct {
	rules map[string]*rule
	toks  []*token
	memo  map[memoKey]map[int]int
	far   int // the last token that was needed
}

type memoKey struct {
	r   *rule
	pos int
}

// match returns the positions where r can end, with the number of ways.
func (d *derivations) match(r *rule, pos int) map[int]int {
	key := memoKey{r, pos}
	if out, ok := d.memo[key]; ok {
		return out
	}
	out := make(map[int]int)
	switch r.op {
	case 'l', 'n':
		if is := terminals[r.text]; r.op == 'l' || is != nil {
			if pos < len(d.toks) {
				d.far = max(d.far, pos)
				t := d.toks[pos]
				if r.op == 'n' && is(t) || r.op == 'l' && (t.kind == tWord || t.kind == tOp) && t.text == r.text {
					out[pos+1] = 1
				}
			}
			break
		}
		out = d.match(d.rules[r.text], pos)
	case '|':
		for _, part := range r.parts {
			for end, n := range d.match(part, pos) {
				out[end] += n
			}
		}
	case 's':
		out[pos] = 1
		for _, part := range r.parts {
			next := make(map[int]int)
			for from, n := range out {
				for end, m := range d.match(part, from) {
					next[end] = min(next[end]+n*m, 1000)
				}
			}
			out = next
		}
	case '?', '*', '+':
		out = d.repeat(r, pos)
	}
	d.memo[key] = out
	return out
}

func (d *derivations) repeat(r *rule, pos int) map[int]int {
	out := map[int]int{pos: 1}
	for from := pos; from <= len(d.toks); from++ {
		if out[from] == 0 || r.op == '?' && from > pos {
			continue
		}
		for end, m := range d.match(r.parts[0], from) {
			if end > from {
				out[end] = min(out[end]+out[from]*m, 1000)
			}
		}
	}
	if r.op == '+' {
		out[pos]--
		if out[pos] == 0 {
			delete(out, pos)
		}
	}
	return out
}

// derive returns the number of derivations of toks from a rule, and the
// position of the first token that does not fit if there are none.
func derive(rules map[string]*rule, name string, toks []*token) (n int, at string) {
	var in []*token
	for i, t := range toks {
		if t.kind == tComment || t.kind == tNewline && i > 0 && toks[i-1].kind == tBlock {
			continue
		}
		in = append(in, t)
	}
	d := &derivations{rules: rules, toks: in, memo: make(map[memoKey]map[int]int)}
	n = d.match(&rule{op: 'n', text: name}, 0)[len(in)]
	if n == 0 {
		return 0, in[d.far].pos.String()
	}
	for _, t := range in {
		for _, part := range t.parts {
			if part.toks == nil {
				continue
			}
			inner := slices.Clone(part.toks)
			m, where := derive(rules, "Interpolated", inner)
			if m != 1 {
				return m, where
			}
		}
	}
	return n, ""
}

func grammar(t testing.TB) map[string]*rule {
	t.Helper()
	rules := loadGrammar(t)
	// The scanner ends the tokens of an interpolation with EOF.
	rules["Interpolated"] = (&ebnf{src: "Expr EOF"}).choice()
	return rules
}

// TestGrammarIsClosed checks that every name in the grammar is defined and
// used.
func TestGrammarIsClosed(t *testing.T) {
	rules := loadGrammar(t)
	used := map[string]bool{"File": true}
	var walk func(*rule)
	walk = func(r *rule) {
		if r.op == 'n' {
			used[r.text] = true
			if rules[r.text] == nil && terminals[r.text] == nil && !strings.Contains("NonNewline StringCharacter RawCharacter U", r.text) {
				t.Errorf("%s is not defined", r.text)
			}
		}
		for _, part := range r.parts {
			walk(part)
		}
	}
	for _, r := range rules {
		walk(r)
	}
	for _, name := range []string{"File", "Item", "Invoke", "Value", "Expr", "Template", "Slot"} {
		if rules[name] == nil || !used[name] {
			t.Errorf("%s is not defined or not used", name)
		}
	}
}

// TestGrammarMatchesParser compares the parser with the grammar on the
// examples of the specification, and on the same examples with one token
// removed, repeated, replaced or moved.
func TestGrammarMatchesParser(t *testing.T) {
	rules := grammar(t)
	checked, mutants := 0, 0
	for _, e := range SpecExamples(t) {
		_, toks, diags := parse("main.gdx", e.Src)
		if len(diags) > 0 {
			continue
		}
		checked++
		if n, at := derive(rules, "File", toks); n != 1 {
			t.Errorf("line %d: %d derivations (%s):\n%s", e.Line, n, at, e.Src)
			continue
		}
		for i, m := range mutate(toks) {
			if (i+checked)%mutantStep != 0 {
				continue
			}
			mutants++
			compareWithGrammar(t, rules, m)
		}
	}
	t.Logf("%d examples, %d mutants", checked, mutants)
	if checked < 200 || mutants < 1000 {
		t.Errorf("checked only %d examples and %d mutants", checked, mutants)
	}
}

// mutantStep selects one of so many mutants, to keep the test short.
const mutantStep = 10

func mutate(toks []*token) [][]*token {
	movable := func(i int) bool {
		k := toks[i].kind
		return k != tIndent && k != tDedent && k != tEOF && k != tNewline && k != tBlock
	}
	var out [][]*token
	for i := range toks {
		if !movable(i) {
			continue
		}
		out = append(out, slices.Delete(slices.Clone(toks), i, i+1), slices.Insert(slices.Clone(toks), i, toks[i]))
		for _, j := range []int{i + 1, (i*7 + 3) % len(toks)} {
			if j == i || !movable(j) {
				continue
			}
			m := slices.Clone(toks)
			m[i], m[j] = m[j], m[i]
			r := slices.Clone(toks)
			r[i] = r[j]
			out = append(out, m, r)
		}
	}
	return out
}

func compareWithGrammar(t *testing.T, rules map[string]*rule, toks []*token) {
	t.Helper()
	p := newParser("main.gdx", toks)
	p.file()
	text := func() string {
		var b strings.Builder
		for _, t := range toks {
			b.WriteString(t.text + " ")
		}
		return b.String()
	}
	n, at := derive(rules, "File", toks)
	accepted := true
	for _, d := range p.diags {
		if strings.HasPrefix(d.Message, "a space must separate") {
			return // the grammar cannot express it
		}
		// The other codes are for constraints that the grammar cannot express.
		accepted = accepted && d.Code != diag.UnexpectedToken && d.Code != diag.InvalidIndentation
	}
	if accepted && n != 1 || !accepted && n != 0 {
		t.Errorf("%d derivations (%s), but the parser says %v:\n%s", n, at, p.diags, text())
	}
}

// TestGrammarMatchesConformance checks the conformance suite itself: the
// grammar must derive what the suite accepts, and must stop where the suite
// says that a source does not match the grammar.
func TestGrammarMatchesConformance(t *testing.T) {
	rules := grammar(t)
	name := func(c conformance.SyntaxCase) string { return c.Name }
	conformance.Run(t, "../spec", "syntax", name, func(t *testing.T, c conformance.SyntaxCase) {
		_, toks, _ := parse("", c.Source)
		switch {
		case c.Error == nil:
			if n, at := derive(rules, "File", toks); n != 1 {
				t.Errorf("%d derivations (%s)", n, at)
			}
		case c.Error.Code == diag.UnexpectedToken:
			n, at := derive(rules, "File", toks)
			if strings.Contains(c.Name, "without a space") {
				return // the grammar says it in prose
			}
			if n != 0 || at != c.Error.At {
				t.Errorf("%d derivations, stopped at %s, want %s", n, at, c.Error.At)
			}
		}
	})
}
