package rt

import (
	"encoding/base64"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

// Limits of documents. portability.md, section 18, requires at least 100
// levels and 1,000,000 nodes.
const (
	maxDepth = 1000
	maxNodes = 2_000_000
)

// decode parses a document, selects the part at a JSON Pointer and converts
// it to a type.
func decode(parse func(string) (any, error)) function {
	return func(args []any, t []types.Type) (any, error) {
		at := str(args[1])
		steps, err := parsePointer(at)
		if err != nil {
			return nil, err
		}
		doc, err := parse(str(args[0]))
		if err != nil {
			return nil, err
		}
		for _, step := range steps {
			if doc = child(doc, step); doc == Missing {
				return nil, &Fault{Code: diag.PathNotFound, Msg: "the document has no such element", Path: at}
			}
		}
		return Bind(doc, t[0], at)
	}
}

// parsePointer splits a JSON Pointer (RFC 6901).
func parsePointer(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}
	steps := strings.Split(s, "/")
	for i, step := range steps {
		rest := strings.ReplaceAll(strings.ReplaceAll(step, "~0", ""), "~1", "")
		if i == 0 && step != "" || strings.Contains(rest, "~") {
			return nil, fault(diag.InvalidArgument, strconv.Quote(s)+" is not a JSON Pointer")
		}
		steps[i] = strings.NewReplacer("~1", "/", "~0", "~").Replace(step)
	}
	return steps[1:], nil
}

func child(doc any, step string) any {
	switch c := doc.(type) {
	case object:
		return Key(c.values, step)
	case []any:
		if i, err := strconv.Atoi(step); err == nil && strconv.Itoa(i) == step && i >= 0 && i < len(c) {
			return c[i]
		}
	}
	return Missing
}

// ---------------------------------------------------------------------------
// JSON

// jsonReader reads a document of RFC 8259 and nothing more. It is written by
// hand because encoding/json accepts duplicate keys and replaces invalid
// escapes.
type jsonReader struct {
	text  string
	pos   int
	depth int
}

func decodeJSON(text string) (any, error) {
	r := &jsonReader{text: text}
	v, err := r.value()
	if err != nil {
		return nil, err
	}
	if r.space(); r.pos < len(r.text) {
		return nil, r.fail("unexpected text after the value")
	}
	return v, nil
}

func (r *jsonReader) fail(msg string) error {
	before := r.text[:min(r.pos, len(r.text))]
	line := strings.Count(before, "\n") + 1
	col := utf8.RuneCountInString(before[strings.LastIndexByte(before, '\n')+1:]) + 1
	return fault(diag.MalformedDocument, "line "+strconv.Itoa(line)+", column "+strconv.Itoa(col)+": "+msg)
}

func (r *jsonReader) space() {
	for r.pos < len(r.text) && strings.IndexByte(" \t\n\r", r.text[r.pos]) >= 0 {
		r.pos++
	}
}

// accept skips white space and then c, if it is next.
func (r *jsonReader) accept(c byte) bool {
	r.space()
	if r.pos < len(r.text) && r.text[r.pos] == c {
		r.pos++
		return true
	}
	return false
}

func (r *jsonReader) value() (any, error) {
	r.space()
	for word, v := range map[string]any{"null": nil, "true": true, "false": false} {
		if strings.HasPrefix(r.text[r.pos:], word) {
			r.pos += len(word)
			return v, nil
		}
	}
	switch {
	case r.accept('"'):
		return r.str()
	case r.accept('['):
		return r.array()
	case r.accept('{'):
		return r.object()
	}
	return r.number()
}

func (r *jsonReader) number() (any, error) {
	start := r.pos
	r.next("-")
	if !r.next("0") && !r.digits() {
		r.pos = start
		return nil, r.fail("expected a value")
	}
	if r.next(".") && !r.digits() {
		return nil, r.fail("expected a digit")
	}
	if r.next("eE") {
		r.next("+-")
		if !r.digits() {
			return nil, r.fail("expected a digit")
		}
	}
	return number(r.text[start:r.pos]), nil
}

// next skips one of the characters, without white space before it.
func (r *jsonReader) next(chars string) bool {
	if r.pos < len(r.text) && strings.IndexByte(chars, r.text[r.pos]) >= 0 {
		r.pos++
		return true
	}
	return false
}

func (r *jsonReader) digits() bool {
	start := r.pos
	for r.next("0123456789") {
	}
	return r.pos > start
}

func (r *jsonReader) array() (any, error) {
	return r.nested(']', make([]any, 0), func(out any) (any, error) {
		v, err := r.value()
		list, _ := out.([]any)
		return append(list, v), err
	})
}

func (r *jsonReader) object() (any, error) {
	return r.nested('}', object{}, func(out any) (any, error) {
		o, _ := out.(object)
		if !r.accept('"') {
			return nil, r.fail("expected a key")
		}
		key, err := r.str()
		if err != nil {
			return nil, err
		}
		if !r.accept(':') {
			return nil, r.fail(`expected ":"`)
		}
		v, err := r.value()
		if err == nil && !o.set(key, v) {
			err = fault(diag.DuplicateDocumentKey, "the key "+strconv.Quote(key)+" occurs twice in one object")
		}
		return o, err
	})
}

// nested reads elements, separated by commas, up to the closing bracket.
func (r *jsonReader) nested(end byte, out any, element func(any) (any, error)) (any, error) {
	if r.depth++; r.depth > maxDepth {
		return nil, fault(diag.LimitExceeded, "the document is nested too deeply")
	}
	defer func() { r.depth-- }()
	if r.accept(end) {
		return out, nil
	}
	for {
		var err error
		if out, err = element(out); err != nil {
			return nil, err
		}
		if r.accept(end) {
			return out, nil
		}
		if !r.accept(',') {
			return nil, r.fail(`expected "," or ` + strconv.Quote(string(end)))
		}
	}
}

// str reads a string after the opening quote.
func (r *jsonReader) str() (string, error) {
	var b strings.Builder
	for r.pos < len(r.text) {
		c := r.text[r.pos]
		switch {
		case c == '"':
			r.pos++
			return b.String(), nil
		case c < ' ':
			return "", r.fail("a control character must be escaped")
		case c != '\\':
			b.WriteByte(c)
			r.pos++
			continue
		}
		r.pos++
		if r.next("u") {
			char, ok := r.unicode()
			if !ok {
				return "", r.fail("invalid escape")
			}
			b.WriteRune(char)
			continue
		}
		i := -1
		if r.pos < len(r.text) {
			i = strings.IndexByte(`"\/bfnrt`, r.text[r.pos])
		}
		if i < 0 {
			return "", r.fail("invalid escape")
		}
		b.WriteByte("\"\\/\b\f\n\r\t"[i])
		r.pos++
	}
	return "", r.fail("the string is not closed")
}

// unicode reads the digits after "\u", and the second half of a pair.
func (r *jsonReader) unicode() (rune, bool) {
	first, ok := r.hex()
	if !ok || !utf16.IsSurrogate(first) {
		return first, ok
	}
	if !strings.HasPrefix(r.text[r.pos:], `\u`) {
		return 0, false
	}
	r.pos += 2
	second, ok := r.hex()
	char := utf16.DecodeRune(first, second)
	return char, ok && char != utf8.RuneError
}

func (r *jsonReader) hex() (rune, bool) {
	if r.pos+4 > len(r.text) {
		return 0, false
	}
	n, err := strconv.ParseUint(r.text[r.pos:r.pos+4], 16, 16)
	if err != nil {
		return 0, false
	}
	r.pos += 4
	return rune(n), true
}

// ---------------------------------------------------------------------------
// YAML

func decodeYAML(text string) (any, error) {
	d := yaml.NewDecoder(strings.NewReader(text))
	var doc yaml.Node
	if err := d.Decode(&doc); errors.Is(err, io.EOF) {
		return nil, nil
	} else if err != nil {
		return nil, fault(diag.MalformedDocument, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	if err := d.Decode(new(yaml.Node)); err == nil {
		return nil, fault(diag.UnsupportedDocument, "the stream has several documents")
	} else if !errors.Is(err, io.EOF) {
		return nil, fault(diag.MalformedDocument, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	r := &yamlReader{strings: findBangs(text)}
	return r.value(&doc, 0)
}

// bang matches the tag "!", which makes every scalar a string. The library
// drops it, so it is looked up in the text.
var bang = regexp.MustCompile(`(&\S+\s+)?!(\s|$)`)

// findBangs returns the places, as line and column, where a node with the
// tag "!" can start.
func findBangs(text string) map[[2]int]bool {
	out := make(map[[2]int]bool)
	if !strings.Contains(text, "!") {
		return out
	}
	for i, line := range strings.Split(text, "\n") {
		col, done := 1, 0
		for _, at := range bang.FindAllStringIndex(line, -1) {
			col += utf8.RuneCountInString(line[done:at[0]])
			done = at[0]
			out[[2]int{i + 1, col}] = true
		}
	}
	return out
}

type yamlReader struct {
	nodes   int
	strings map[[2]int]bool // the nodes with the tag "!"
}

var yamlTags = map[string]bool{
	"!": true, "!!null": true, "!!bool": true, "!!int": true, "!!float": true, "!!str": true, "!!seq": true, "!!map": true,
}

func (r *yamlReader) value(n *yaml.Node, depth int) (any, error) {
	if r.nodes++; r.nodes > maxNodes || depth > maxDepth {
		return nil, fault(diag.LimitExceeded, "the document is too large")
	}
	tagged := n.Style&yaml.TaggedStyle != 0
	if tagged && !yamlTags[n.ShortTag()] {
		return nil, fault(diag.UnsupportedDocument, "line "+strconv.Itoa(n.Line)+": the tag "+n.Tag+" is not supported")
	}
	switch n.Kind {
	case yaml.DocumentNode:
		return r.value(n.Content[0], depth)
	case yaml.AliasNode:
		return r.value(n.Alias, depth)
	case yaml.SequenceNode:
		out := make([]any, len(n.Content))
		for i, c := range n.Content {
			v, err := r.value(c, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case yaml.MappingNode:
		return r.mapping(n, depth)
	}
	const quoted = yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle
	if n.Style&quoted != 0 && (!tagged || n.ShortTag() == "!!str") || tagged && n.ShortTag() == "!!str" || r.strings[[2]int{n.Line, n.Column}] {
		return n.Value, nil
	}
	return plain(n.Value), nil
}

func (r *yamlReader) mapping(n *yaml.Node, depth int) (any, error) {
	out := object{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i]
		if key.Kind == yaml.AliasNode {
			key = key.Alias
		}
		if key.Kind != yaml.ScalarNode {
			return nil, fault(diag.UnsupportedDocument, "line "+strconv.Itoa(key.Line)+": a key must be a scalar")
		}
		v, err := r.value(n.Content[i+1], depth+1)
		if err != nil {
			return nil, err
		}
		if !out.set(key.Value, v) {
			return nil, fault(diag.DuplicateDocumentKey, "line "+strconv.Itoa(key.Line)+": the key "+strconv.Quote(key.Value)+" occurs twice in one mapping")
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Writing

// toJSON implements json(value, indent).
func toJSON(args []any, t []types.Type) (any, error) {
	step := integer(args[1])
	if step < 0 || step > 16 {
		return nil, fault(diag.InvalidArgument, "the indent "+formatInt(step)+" is outside 0 to 16")
	}
	w := &writer{step: int(step)}
	w.json(args[0], t[0], 0)
	return w.String(), nil
}

type writer struct {
	strings.Builder
	step int
}

// entry is an element of a list, or an entry of a map or a record.
type entry struct {
	key   string
	value any
	t     types.Type
}

// entries lists what a collection holds, in the order of serialization.
func entries(v any, t types.Type) []entry {
	var out []entry
	switch c := v.(type) {
	case []any:
		for _, el := range c {
			out = append(out, entry{"", el, elem(t)})
		}
	case map[string]any:
		if t.Kind == types.Record {
			for _, f := range t.Fields {
				if el, ok := c[f.Name]; ok {
					out = append(out, entry{f.Name, el, f.Type})
				}
			}
			return out
		}
		for _, k := range SortedKeys(c) {
			out = append(out, entry{k, c[k], elem(t)})
		}
	}
	return out
}

// text returns the text of a scalar, and whether it is written as a string.
func text(v any) (string, bool) {
	switch v := v.(type) {
	case nil:
		return "null", false
	case []byte:
		return base64.StdEncoding.EncodeToString(v), true
	case bool, int64, float64:
		return Format(v), false
	}
	return Format(v), true
}

func (w *writer) line(level int) {
	if w.step > 0 {
		w.WriteString("\n" + strings.Repeat(" ", level*w.step))
	}
}

func (w *writer) json(v any, t types.Type, level int) {
	brackets := "[]"
	switch v.(type) {
	case []any:
	case map[string]any:
		brackets = "{}"
	default:
		s, quoted := text(v)
		if quoted {
			s = quoteJSON(s, false)
		}
		w.WriteString(s)
		return
	}
	w.WriteByte(brackets[0])
	items := entries(v, t)
	for i, e := range items {
		if i > 0 {
			w.WriteByte(',')
		}
		w.line(level + 1)
		if brackets == "{}" {
			w.WriteString(quoteJSON(e.key, false) + ":")
			if w.step > 0 {
				w.WriteByte(' ')
			}
		}
		w.json(e.value, e.t, level+1)
	}
	if len(items) > 0 {
		w.line(level)
	}
	w.WriteByte(brackets[1])
}

// quoteJSON writes a JSON string. A YAML string has more escapes.
func quoteJSON(s string, yamlText bool) string {
	const hex = "0123456789abcdef"
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range s {
		i := strings.IndexRune("\"\\\b\f\n\r\t", c)
		switch {
		case i >= 0:
			b.WriteString(`\` + `"\bfnrt`[i:i+1])
		case c < ' ', yamlText && (c >= 0x7F && c <= 0x9F || c == 0x2028 || c == 0x2029 || c == 0xFEFF || c >= 0xFFFE && c <= 0xFFFF):
			b.WriteString(`\u`)
			for shift := 12; shift >= 0; shift -= 4 {
				b.WriteByte(hex[c>>shift&15])
			}
		default:
			b.WriteRune(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// toYAML implements yaml(value).
func toYAML(args []any, t []types.Type) (any, error) {
	w := &writer{}
	w.yaml(args[0], t[0], 0)
	return w.String(), nil
}

// yaml writes a value and a line feed. The first line has no indentation.
func (w *writer) yaml(v any, t types.Type, level int) {
	items := entries(v, t)
	if len(items) == 0 {
		w.WriteString(yamlScalar(v) + "\n")
		return
	}
	_, isList := v.([]any)
	for i, e := range items {
		if i > 0 {
			w.WriteString(strings.Repeat("  ", level))
		}
		if isList {
			w.WriteString("- ")
			w.yaml(e.value, e.t, level+1)
			continue
		}
		w.WriteString(yamlString(e.key) + ":")
		if len(entries(e.value, e.t)) == 0 {
			w.WriteByte(' ')
		} else {
			w.WriteString("\n" + strings.Repeat("  ", level+1))
		}
		w.yaml(e.value, e.t, level+1)
	}
}

func yamlScalar(v any) string {
	switch v.(type) {
	case []any:
		return "[]"
	case map[string]any:
		return "{}"
	}
	s, quoted := text(v)
	if quoted {
		return yamlString(s)
	}
	return s
}

var (
	yamlPlain = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	yamlWords = map[string]bool{
		"null": true, "true": true, "false": true, "yes": true, "no": true,
		"on": true, "off": true, "y": true, "n": true, "nan": true,
	}
)

func yamlString(s string) string {
	if yamlPlain.MatchString(s) && !yamlWords[strings.ToLower(s)] {
		return s
	}
	return quoteJSON(s, true)
}

// CheckPointer reports whether a text is a JSON Pointer.
func CheckPointer(s string) bool {
	_, err := parsePointer(s)
	return err == nil
}

// Document decodes the entries of a document whose root is a mapping. An
// empty text has no entries. Bind converts them to their types.
func Document(text, format string) (map[string]any, error) {
	decoder := decodeYAML
	if format == "json" {
		decoder = decodeJSON
	}
	if strings.TrimSpace(text) == "" {
		return make(map[string]any), nil
	}
	doc, err := decoder(text)
	if err != nil {
		return nil, err
	}
	o, ok := doc.(object)
	if !ok && doc != plain("") {
		return nil, fault(diag.InvalidExternalData, "expected a mapping, found "+found(doc))
	}
	return o.values, nil
}

// JSON returns the text of a value (portability.md, section 12.1).
func JSON(v any, t types.Type) string {
	w := &writer{}
	w.json(v, t, 0)
	return w.String()
}
