package syntax

import (
	"errors"
	"fmt"
	"io"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// This file reads the YAML form of a scenario (spec/yaml.md). A YAML file
// denotes a GDX text. The reader writes that text, with the position in the
// YAML file of every byte, parses it with the parser of GDX, and moves the
// positions of the tree and of the diagnostics into the YAML file.

// IsYAMLName reports whether the name of a file says that it is read as YAML
// (yaml.md, section 2.1).
func IsYAMLName(name string) bool {
	switch path.Ext(name) {
	case ".yaml", ".yml", ".json":
		return true
	}
	return false
}

// IsVersion2 reports whether a YAML or JSON file is a scenario of Version 2:
// the root of its document is a mapping with the key "version" (yaml.md,
// section 2.2). A file that is not well-formed YAML is not.
func IsVersion2(src []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(src, &doc); err != nil || len(doc.Content) == 0 {
		return false
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Kind == yaml.ScalarNode && root.Content[i].Value == "version" {
			return true
		}
	}
	return false
}

// ParseFile parses a file of a project in the form that its name gives.
func ParseFile(name, src string) (*File, diag.List) {
	if IsYAMLName(name) {
		return ParseYAML(name, src)
	}
	return Parse(name, src)
}

// ParseYAML parses a scenario in the YAML form. The tree is the one that the
// GDX text of the file gives, with positions in the YAML file. It is nil if
// there are errors.
func ParseYAML(name, src string) (*File, diag.List) {
	text, y := yamlText(name, src)
	if len(y.diags) > 0 {
		return nil, y.finish(y.diags, false)
	}
	f, diags := Parse(name, text)
	y.tree(reflect.ValueOf(f), make(map[uintptr]bool))
	return f, y.finish(diags, true)
}

// yamlText returns the GDX text of a YAML scenario. The reader holds the
// diagnostics of the YAML form.
func yamlText(name, src string) (string, *yreader) {
	y := &yreader{name: name, src: src}
	y.lines = append(y.lines, 0)
	for i := range len(src) {
		if src[i] == '\n' {
			y.lines = append(y.lines, i+1)
		}
	}
	if root := y.load(); root != nil {
		y.document(root)
	}
	if len(y.out) > 0 {
		y.put("\n", y.last)
	}
	return string(y.out), y
}

// yreader translates a YAML scenario into GDX text.
type yreader struct {
	name  string
	src   string
	lines []int // the offset of the start of every line
	diags diag.List

	out    []byte
	origin []diag.Pos // the position in the YAML file of every byte of out
	last   diag.Pos   // the origin of line breaks and indentation
	key    int        // the column of the first token of the current line, from 0
}

func (y *yreader) errorf(code string, at diag.Pos, format string, args ...any) {
	y.diags = append(y.diags, diag.Diagnostic{
		Span:    diag.Span{File: y.name, Start: at, End: at},
		Code:    code,
		Message: fmt.Sprintf(format, args...),
	})
}

// finish sorts the diagnostics and keeps the first one per position.
func (y *yreader) finish(diags diag.List, move bool) diag.List {
	out := make(diag.List, 0, len(diags))
	for _, d := range diags {
		if move {
			d = y.moveDiag(d)
		}
		out = append(out, d)
	}
	out.Sort()
	var kept diag.List
	for i, d := range out {
		if i == 0 || d.Span.Start != out[i-1].Span.Start || d.Span.File != out[i-1].Span.File {
			kept = append(kept, d)
		}
	}
	return kept
}

// at returns the position of a line and a column of the YAML file.
func (y *yreader) at(line, col int) diag.Pos {
	if line < 1 || line > len(y.lines) {
		return diag.Pos{Offset: len(y.src), Line: max(line, 1), Col: max(col, 1)}
	}
	off := y.lines[line-1]
	for c := 1; c < col && off < len(y.src) && y.src[off] != '\n'; c++ {
		_, size := utf8.DecodeRuneInString(y.src[off:])
		off += size
	}
	return diag.Pos{Offset: off, Line: line, Col: col}
}

func (y *yreader) pos(n *yaml.Node) diag.Pos { return y.at(n.Line, n.Column) }

// ---------------------------------------------------------------------------
// The document and the YAML subset (yaml.md, sections 2 and 3)

var lineOfError = regexp.MustCompile(`line (\d+)`)

// load checks the text and the YAML subset, and returns the root mapping.
func (y *yreader) load() *yaml.Node {
	lx := newLexer(y.name, y.src, diag.Pos{})
	if !lx.checkText() {
		y.diags = append(y.diags, lx.diags...)
		return nil
	}
	if strings.HasPrefix(y.src, byteOrderMark) {
		y.errorf(diag.InvalidCharacter, y.at(1, 1), "the file starts with a byte order mark; save it without one")
		return nil
	}
	if y.directive() {
		return nil
	}
	dec := yaml.NewDecoder(strings.NewReader(y.src))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if !errors.Is(err, io.EOF) {
			y.malformed(err)
			return nil
		}
		y.errorf(diag.UnsupportedVersion, y.at(1, 1), "the file holds no scenario; a scenario of Version 2 starts with \"version: 2\"")
		return nil
	}
	var second yaml.Node
	switch err := dec.Decode(&second); {
	case err == nil:
		y.errorf(diag.UnsupportedYAML, y.pos(&second), "a scenario is one YAML document")
		return nil
	case !errors.Is(err, io.EOF):
		y.malformed(err)
		return nil
	}
	if len(doc.Content) == 0 {
		y.errorf(diag.UnsupportedVersion, y.at(1, 1), "the file holds no scenario; a scenario of Version 2 starts with \"version: 2\"")
		return nil
	}
	root := doc.Content[0]
	if y.subset(root, 1); len(y.diags) > 0 {
		return nil
	}
	return y.version(root)
}

func (y *yreader) malformed(err error) {
	line := 1
	if m := lineOfError.FindStringSubmatch(err.Error()); m != nil {
		line, _ = strconv.Atoi(m[1])
	}
	y.errorf(diag.MalformedYAML, y.at(line, 1), "the file is not well-formed YAML: %s", strings.TrimPrefix(err.Error(), "yaml: "))
}

// directive reports a directive before the document.
func (y *yreader) directive() bool {
	for i, start := range y.lines {
		line := y.src[start:]
		if end := strings.IndexByte(line, '\n'); end >= 0 {
			line = line[:end]
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "%"):
			y.errorf(diag.UnsupportedYAML, y.at(i+1, 1), "a scenario has no YAML directives")
			return true
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			continue
		}
		return false
	}
	return false
}

// tags are the tags that the YAML form defines.
var tags = map[string]bool{"!literal": true, "!match": true, "!collect": true, "!construct": true}

// subset reports anchors, aliases, other tags, keys that are not scalars,
// merge keys, duplicate keys and too deep nesting anywhere in the document.
func (y *yreader) subset(n *yaml.Node, depth int) {
	at := y.pos(n)
	switch {
	case depth > maxDepth:
		y.errorf(diag.TooDeep, at, "the nesting is too deep")
		return
	case n.Kind == yaml.AliasNode:
		y.errorf(diag.UnsupportedYAML, at, "a scenario has no aliases; repeat a value with values, traits or modules")
		return
	case n.Anchor != "":
		y.errorf(diag.UnsupportedYAML, at, "a scenario has no anchors; repeat a value with values, traits or modules")
	case n.Style&yaml.TaggedStyle != 0 && !tags[n.Tag]:
		y.errorf(diag.UnsupportedYAML, at, "the tag %s is not part of the YAML form; the tags are !literal, !match, !collect and !construct", n.Tag)
	case n.Style&yaml.TaggedStyle == 0 && strings.HasPrefix(y.src[at.Offset:], "!"):
		y.errorf(diag.UnsupportedYAML, at, "the tag ! is not part of the YAML form")
	case n.Style&yaml.DoubleQuotedStyle != 0 && surrogate(y.src[at.Offset:]):
		y.errorf(diag.MalformedYAML, at, "an escape names a surrogate code point; write the character itself")
	}
	if n.Kind != yaml.MappingNode {
		for _, c := range n.Content {
			y.subset(c, depth+1)
		}
		return
	}
	seen := make(map[string]bool)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k := n.Content[i]
		switch {
		case k.Kind != yaml.ScalarNode:
			y.errorf(diag.UnsupportedYAML, y.pos(k), "a key is a scalar")
		case k.Tag == "!!merge":
			y.errorf(diag.UnsupportedYAML, y.pos(k), "a scenario has no merge keys")
		case seen[k.Value]:
			y.errorf(diag.DuplicateYAMLKey, y.pos(k), "the key %q is given twice", k.Value)
		case k.Style&yaml.TaggedStyle != 0 && k.Tag != "!literal":
			y.errorf(diag.UnsupportedYAML, y.pos(k), "the tag %s is not accepted on a key", k.Tag)
		}
		seen[k.Value] = true
		y.subset(k, depth+1)
		y.subset(n.Content[i+1], depth+1)
	}
}

// surrogate reports whether the double-quoted scalar at the start of src has
// an escape of a surrogate code point (yaml.md, section 3.1).
func surrogate(src string) bool {
	if !strings.HasPrefix(src, `"`) {
		return false
	}
	for i := 1; i < len(src) && src[i] != '"'; i++ {
		if src[i] != '\\' {
			continue
		}
		var digits string
		switch {
		case strings.HasPrefix(src[i:], `\u`) && i+6 <= len(src):
			digits = src[i+2 : i+6]
		case strings.HasPrefix(src[i:], `\U`) && i+10 <= len(src):
			digits = src[i+2 : i+10]
		}
		if r, err := strconv.ParseUint(digits, 16, 32); err == nil && r >= 0xD800 && r <= 0xDFFF {
			return true
		}
		i++ // the escaped character
	}
	return false
}

// version checks the key "version" and returns the root mapping.
func (y *yreader) version(root *yaml.Node) *yaml.Node {
	if root.Kind != yaml.MappingNode || len(root.Content) == 0 {
		y.errorf(diag.UnsupportedVersion, y.at(1, 1), `a scenario of Version 2 is a mapping that starts with "version: 2"`)
		return nil
	}
	for i := 0; i < len(root.Content); i += 2 {
		k, v := root.Content[i], root.Content[i+1]
		if k.Value != "version" {
			continue
		}
		if i > 0 {
			y.errorf(diag.UnexpectedKey, y.pos(k), `"version" is the first key of the document`)
			return nil
		}
		if v.Kind != yaml.ScalarNode || v.Style != 0 || v.Value != "2" {
			y.errorf(diag.UnsupportedVersion, y.pos(v), "the version of the language is 2")
			return nil
		}
		return root
	}
	y.errorf(diag.UnsupportedVersion, y.at(1, 1), `a scenario of Version 2 starts with "version: 2"`)
	return nil
}

// ---------------------------------------------------------------------------
// Mappings

// entry is a key and its value.
type entry struct{ key, val *yaml.Node }

// entries returns the entries of a mapping, or reports a node of another
// kind. A mapping without entries is an error too.
func (y *yreader) entries(n *yaml.Node, what string) []entry {
	if !y.kind(n, yaml.MappingNode, what) {
		return nil
	}
	var out []entry
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, entry{n.Content[i], n.Content[i+1]})
	}
	return out
}

// kind reports a node that is not of the kind that its place needs.
func (y *yreader) kind(n *yaml.Node, k yaml.Kind, what string) bool {
	if y.empty(n) {
		return false
	}
	if n.Kind != k {
		y.errorf(diag.UnexpectedNode, y.pos(n), "expected %s", what)
		return false
	}
	if len(n.Content) == 0 && k != yaml.ScalarNode {
		y.errorf(diag.UnexpectedNode, y.pos(n), "expected %s, found an empty %s", what, map[yaml.Kind]string{yaml.MappingNode: "mapping", yaml.SequenceNode: "sequence"}[k])
		return false
	}
	return true
}

// empty reports a value that is left empty (yaml.md, section 3.4).
func (y *yreader) empty(n *yaml.Node) bool {
	if isEmpty(n) {
		y.errorf(diag.AmbiguousScalar, y.pos(n), "the value is empty; write null for null and \"\" for the empty string")
		return true
	}
	return false
}

func isEmpty(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.Value == "" && n.Style == 0
}

// keys is a mapping with fixed keys.
type keys struct {
	list []entry
	byID map[string]*entry
}

func (k keys) has(name string) bool { return k.byID[name] != nil }

func (k keys) get(name string) *yaml.Node {
	if e := k.byID[name]; e != nil {
		return e.val
	}
	return nil
}

// fixed reads a mapping with fixed keys and reports the keys that it does not
// accept.
func (y *yreader) fixed(n *yaml.Node, what string, allowed ...string) keys {
	out := keys{byID: make(map[string]*entry)}
	for _, e := range y.entries(n, what) {
		if !slices.Contains(allowed, e.key.Value) {
			hint := ""
			if s := diag.Suggest(e.key.Value, allowed); s != "" {
				hint = fmt.Sprintf(", did you mean %q?", s)
			}
			y.errorf(diag.UnexpectedKey, y.pos(e.key), "%q is not a key of %s%s", e.key.Value, what, hint)
			continue
		}
		out.list = append(out.list, e)
	}
	for i := range out.list {
		out.byID[out.list[i].key.Value] = &out.list[i]
	}
	return out
}

// require reports the keys that are missing, at the place that introduces the
// mapping.
func (y *yreader) require(k keys, at diag.Pos, what string, names ...string) bool {
	ok := true
	for _, name := range names {
		if !k.has(name) {
			y.errorf(diag.MissingPart, at, "%s has no %q", what, name)
			ok = false
		}
	}
	return ok
}

// exclusive reports the second of two keys that exclude each other.
func (y *yreader) exclusive(k keys, a, b string) bool {
	if !k.has(a) || !k.has(b) {
		return true
	}
	second := k.byID[a].key
	if p, q := y.pos(k.byID[b].key), y.pos(second); p.Offset > q.Offset {
		second = k.byID[b].key
	}
	y.errorf(diag.ConflictingParts, y.pos(second), "%q and %q exclude each other", a, b)
	return false
}

// introducer returns the position that a missing key of the mapping n is
// reported at: the key that holds it, or its tag, or its first key.
func (y *yreader) introducer(n, key *yaml.Node) diag.Pos {
	switch {
	case n.Style&yaml.TaggedStyle != 0:
		return y.pos(n)
	case key != nil:
		return y.pos(key)
	case n.Kind == yaml.MappingNode && len(n.Content) > 0:
		return y.pos(n.Content[0])
	}
	return y.pos(n)
}

// ---------------------------------------------------------------------------
// Output

// put writes text whose bytes all come from one position.
func (y *yreader) put(s string, at diag.Pos) {
	y.out = append(y.out, s...)
	for range len(s) {
		y.origin = append(y.origin, at)
	}
	y.last = at
}

// line starts a new line with indent spaces.
func (y *yreader) line(indent int) {
	if len(y.out) > 0 {
		y.put("\n", y.last)
	}
	y.put(strings.Repeat(" ", indent), y.last)
	y.key = indent
}

// ---------------------------------------------------------------------------
// Positions of the tree

// start returns the position in the YAML file of an offset in the text.
func (y *yreader) start(p diag.Pos) diag.Pos {
	switch {
	case len(y.origin) == 0:
		return diag.Pos{Line: 1, Col: 1}
	case p.Offset >= 0 && p.Offset < len(y.origin):
		return y.origin[p.Offset]
	}
	return y.origin[len(y.origin)-1]
}

// end returns the position after the character that ends before p.
func (y *yreader) end(p diag.Pos) diag.Pos {
	if p.Offset <= 0 || len(y.origin) == 0 {
		return y.start(p)
	}
	q := y.start(diag.Pos{Offset: p.Offset - 1})
	if q.Offset < len(y.src) {
		_, size := utf8.DecodeRuneInString(y.src[q.Offset:])
		q.Offset += size
	}
	q.Col++
	return q
}

// tree moves every position of a tree into the YAML file.
func (y *yreader) tree(v reflect.Value, seen map[uintptr]bool) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		y.tree(v.Elem(), seen)
	case reflect.Interface:
		if !v.IsNil() {
			y.tree(v.Elem(), seen)
		}
	case reflect.Slice:
		for i := range v.Len() {
			y.tree(v.Index(i), seen)
		}
	case reflect.Struct:
		y.structure(v, seen)
	}
}

func (y *yreader) structure(v reflect.Value, seen map[uintptr]bool) {
	if !v.CanSet() {
		return
	}
	switch x := v.Interface().(type) {
	case diag.Pos:
		v.Set(reflect.ValueOf(y.start(x)))
		return
	case Range:
		r := Range{y.start(x.Start), y.end(x.End)}
		if r.End.Offset < r.Start.Offset {
			r.End = r.Start
		}
		v.Set(reflect.ValueOf(r))
		return
	}
	for _, f := range v.Fields() {
		y.tree(f, seen)
	}
}

// moveDiag moves the positions of a diagnostic of the GDX text into the YAML
// file.
func (y *yreader) moveDiag(d diag.Diagnostic) diag.Diagnostic {
	d.Span = y.moveSpan(d.Span)
	d.Related = append([]diag.Related(nil), d.Related...)
	for i := range d.Related {
		d.Related[i].Span = y.moveSpan(d.Related[i].Span)
	}
	d.Suggestions = append([]diag.Suggestion(nil), d.Suggestions...)
	for i := range d.Suggestions {
		// A replacement of GDX text does not fit the YAML file.
		d.Suggestions[i].Span = y.moveSpan(d.Suggestions[i].Span)
		d.Suggestions[i].Replacement = ""
	}
	return d
}

func (y *yreader) moveSpan(s diag.Span) diag.Span {
	if s.File != y.name {
		return s
	}
	s.Start, s.End = y.start(s.Start), y.end(s.End)
	if s.End.Offset < s.Start.Offset {
		s.End = s.Start
	}
	return s
}
