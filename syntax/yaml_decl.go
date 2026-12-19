package syntax

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// rank is the order of the keys of the document (yaml.md, section 6).
var rank = map[string]int{
	"version": 1, "description": 2, "imports": 3, "extensions": 3,
	"params": 4, "secrets": 4, "requiredSessions": 4, "types": 4, "resources": 4, "sessions": 4,
	"defaults": 4, "handlers": 4, "traits": 4, "templates": 4, "tests": 4,
	"steps": 5, "output": 6, "outputType": 6, "outputs": 6,
}

var documentKeys = slices.Sorted(maps.Keys(rank))

// document writes the declarations, the steps and the output.
func (y *yreader) document(root *yaml.Node) {
	k := y.fixed(root, "the document", documentKeys...)
	prev := 0
	for _, e := range k.list {
		if r := rank[e.key.Value]; r < prev {
			y.errorf(diag.UnexpectedKey, y.pos(e.key), "%q must come before the keys of steps and output", e.key.Value)
		} else {
			prev = r
		}
	}
	if d := k.get("description"); d != nil {
		if y.doc(d, 0); len(y.out) > 0 {
			y.put("\n", y.last) // the comment of the module is followed by an empty line
		}
	}
	output := false
	for _, e := range k.list {
		switch e.key.Value {
		case "version", "description":
		case "output", "outputType", "outputs":
			if !output {
				y.output(k, 0)
			}
			output = true
		case "steps":
			y.steps(e.val, 0)
		default:
			y.declaration(e)
		}
	}
}

func (y *yreader) declaration(e entry) {
	switch e.key.Value {
	case "imports", "extensions":
		y.links(e)
	case "params":
		y.line(0)
		y.put("params:", y.pos(e.key))
		for _, p := range y.entries(e.val, "a mapping of parameters") {
			y.param(p, indentWidth, "")
		}
	case "secrets", "requiredSessions":
		y.needs(e)
	case "types":
		for _, t := range y.entries(e.val, "a mapping of types") {
			y.typeDecl(t)
		}
	case "resources":
		y.resources(e)
	case "sessions":
		y.line(0)
		y.put("sessions:", y.pos(e.key))
		y.sessions(e.val, indentWidth)
	case "defaults":
		y.defaults(e.val, 0)
	case "handlers":
		y.handlers(e.val, 0)
	case "traits":
		for _, t := range y.entries(e.val, "a mapping of traits") {
			y.trait(t)
		}
	case "templates":
		for _, t := range y.entries(e.val, "a mapping of templates") {
			y.template(t)
		}
	case "tests":
		for _, t := range y.entries(e.val, "a mapping of tests") {
			y.test(t)
		}
	}
}

// links writes imports and extensions.
func (y *yreader) links(e entry) {
	word := map[string]string{"imports": "import ", "extensions": "extension "}[e.key.Value]
	for _, l := range y.entries(e.val, "a mapping of aliases") {
		y.line(0)
		y.put(word, y.pos(l.key))
		y.staticText(l.val, "a path")
		y.put(" as ", y.pos(l.key))
		y.source(l.key, ruleID, "an alias")
	}
}

// embedKey writes the key "embed Q" of a parameter or a field, and reports
// whether the key has this form.
func (y *yreader) embedKey(e entry, indent int, fn grammarRule) bool {
	const word = "embed "
	if !strings.HasPrefix(e.key.Value, word) {
		return false
	}
	if !isEmpty(e.val) {
		y.errorf(diag.UnexpectedNode, y.pos(e.val), `the value after "embed" is empty`)
		return true
	}
	s := y.span(e.key)
	y.line(indent)
	y.put(word, s.node)
	if y.check(s, len(word), len(s.value), fn, s.pos(len(s.value))) {
		y.putSpan(s, len(word), len(s.value))
	}
	return true
}

// param writes a parameter. prefix is "" in the block params: of a scenario
// and "param " in a trait or a template.
func (y *yreader) param(e entry, indent int, prefix string) {
	if prefix == "" && y.embedKey(e, indent, ruleQName) {
		return
	}
	allowed := []string{"type", "default", "description"}
	if prefix == "" {
		allowed = append(allowed, "primary")
	}
	k := y.fixed(e.val, "a parameter", allowed...)
	if !y.require(k, y.pos(e.key), "the parameter", "type") {
		return
	}
	y.doc(k.get("description"), indent)
	y.line(indent)
	y.put(prefix, y.pos(e.key))
	if p := k.byID["primary"]; p != nil {
		y.put("primary ", y.pos(p.key))
		if !y.check(y.span(p.val), 0, len(p.val.Value), ruleTrue, y.pos(p.val)) {
			return
		}
	}
	y.typed(e.key, "", k)
}

// typed writes "name: T = default" of a parameter or a field.
func (y *yreader) typed(name *yaml.Node, mark string, k keys) {
	y.source(name, ruleID, "a name")
	y.put(mark+": ", y.pos(name))
	y.source(k.get("type"), ruleType, "a type")
	if d := k.byID["default"]; d != nil {
		y.put(" =", y.pos(d.key))
		y.value(d.val, exprPlace)
	}
}

// members writes the fields of a type or of the result of a slot.
func (y *yreader) members(n *yaml.Node, indent int) {
	for _, e := range y.entries(n, "a mapping of fields") {
		if y.embedKey(e, indent, ruleType) {
			continue
		}
		k := y.fixed(e.val, "a field", "type", "default", "optional", "description")
		if !y.require(k, y.pos(e.key), "the field", "type") || !y.exclusive(k, "optional", "default") {
			continue
		}
		y.doc(k.get("description"), indent)
		y.line(indent)
		mark := ""
		if o := k.byID["optional"]; o != nil {
			if !y.check(y.span(o.val), 0, len(o.val.Value), ruleTrue, y.pos(o.val)) {
				continue
			}
			mark = "?"
		}
		y.typed(e.key, mark, k)
	}
}

func (y *yreader) needs(e entry) {
	word := map[string]string{"secrets": "secret ", "requiredSessions": "session "}[e.key.Value]
	for _, n := range y.entries(e.val, "a mapping of "+strings.TrimSpace(word)+"s") {
		k := y.fixed(n.val, "a "+strings.TrimSpace(word), "type", "description")
		if !y.require(k, y.pos(n.key), "the "+strings.TrimSpace(word), "type") {
			continue
		}
		y.doc(k.get("description"), 0)
		y.line(0)
		y.put(word, y.pos(n.key))
		y.typed(n.key, "", k)
	}
}

func (y *yreader) typeDecl(e entry) {
	k := y.fixed(e.val, "a type", "fields", "description")
	if !y.require(k, y.pos(e.key), "the type", "fields") {
		return
	}
	y.doc(k.get("description"), 0)
	y.line(0)
	y.put("type ", y.pos(e.key))
	y.source(e.key, ruleTypeName, "the name of a type")
	y.put(":", y.pos(e.key))
	y.members(k.get("fields"), indentWidth)
}

func (y *yreader) resources(e entry) {
	y.line(0)
	y.put("resources:", y.pos(e.key))
	for _, r := range y.entries(e.val, "a mapping of resources") {
		k := y.fixed(r.val, "a resource", "text", "bytes")
		if !y.exclusive(k, "text", "bytes") {
			continue
		}
		if len(k.list) == 0 {
			y.errorf(diag.MissingPart, y.pos(r.key), `the resource has "text" or "bytes"`)
			continue
		}
		y.line(indentWidth)
		y.source(r.key, ruleID, "the name of a resource")
		f := k.list[0]
		y.put(": "+f.key.Value+" ", y.pos(f.key))
		y.staticText(f.val, "a path")
	}
}

// sessions writes managed sessions.
func (y *yreader) sessions(n *yaml.Node, indent int) {
	for _, s := range y.entries(n, "a mapping of sessions") {
		k := y.fixed(s.val, "a session", "type", "settings")
		if !y.require(k, y.pos(s.key), "the session", "type") {
			continue
		}
		y.line(indent)
		y.source(s.key, ruleID, "the name of a session")
		y.put(": ", y.pos(s.key))
		y.source(k.get("type"), ruleQName, "a session type")
		if set := k.get("settings"); set != nil {
			y.record(set, indent+indentWidth)
		}
	}
}

// defaults writes a sequence of defaults.
func (y *yreader) defaults(n *yaml.Node, indent int) {
	if !y.kind(n, yaml.SequenceNode, "a sequence of defaults") {
		return
	}
	for _, d := range n.Content {
		k := y.fixed(d, "an entry of defaults", "set", "for")
		if !y.require(k, y.introducer(d, nil), "the entry", "set") {
			continue
		}
		y.line(indent)
		y.put("defaults", y.introducer(d, nil))
		if f := k.get("for"); f != nil {
			y.put(" for ", y.pos(f))
			y.source(f, ruleQName, "an operation")
		}
		y.put(":", y.last)
		y.record(k.get("set"), indent+indentWidth)
	}
}

func (y *yreader) handlers(n *yaml.Node, indent int) {
	for _, h := range y.entries(n, "a mapping of handlers") {
		k := y.fixed(h.val, "a handler", "steps", "description")
		if !y.require(k, y.pos(h.key), "the handler", "steps") {
			continue
		}
		y.doc(k.get("description"), indent)
		y.line(indent)
		y.put("handler ", y.pos(h.key))
		y.source(h.key, ruleID, "the name of a handler")
		y.put(":", y.pos(h.key))
		y.steps(k.get("steps"), indent+indentWidth)
	}
}

func (y *yreader) trait(e entry) {
	k := y.fixed(e.val, "a trait", "description", "for", "params", "use", "defaults", "set")
	if !k.has("params") && !k.has("use") && !k.has("defaults") && !k.has("set") {
		y.errorf(diag.MissingPart, y.pos(e.key), `a trait has "params", "use", "defaults" or "set"`)
		return
	}
	y.doc(k.get("description"), 0)
	y.line(0)
	y.put("trait ", y.pos(e.key))
	y.source(e.key, ruleID, "the name of a trait")
	if f := k.get("for"); f != nil && y.kind(f, yaml.SequenceNode, "a sequence of operations") {
		y.put(" for ", y.pos(f))
		for i, q := range f.Content {
			if i > 0 {
				y.put(", ", y.last)
			}
			y.source(q, ruleQName, "an operation")
		}
	}
	y.put(":", y.pos(e.key))
	for _, p := range k.list {
		switch p.key.Value {
		case "params":
			for _, a := range y.entries(p.val, "a mapping of parameters") {
				y.param(a, indentWidth, "param ")
			}
		case "use":
			y.uses(p.val, indentWidth)
		case "defaults":
			y.defaults(p.val, indentWidth)
		case "set":
			y.traitSet(p.val)
		}
	}
}

// traitSet writes the properties that a trait sets.
func (y *yreader) traitSet(n *yaml.Node) {
	for _, f := range y.entries(n, "a mapping of properties") {
		if !isID(f.key.Value) || f.key.Value == "defaults" {
			y.errorf(diag.UnexpectedToken, y.pos(f.key), "%q cannot be the name of a property of a trait", f.key.Value)
			continue
		}
		y.line(indentWidth)
		y.dataKey(f.key)
		y.put(":", y.pos(f.key))
		y.value(f.val, valuePlace)
	}
}

// uses writes the traits that a declaration or a step applies.
func (y *yreader) uses(n *yaml.Node, indent int) {
	if !y.kind(n, yaml.SequenceNode, "a sequence of traits") {
		return
	}
	for _, u := range n.Content {
		y.line(indent)
		if u.Kind == yaml.ScalarNode {
			y.put("use ", y.pos(u))
			y.source(u, ruleQName, "the name of a trait")
			continue
		}
		es := y.entries(u, "the name of a trait or a mapping with one key")
		if len(es) == 0 {
			continue
		}
		if len(es) > 1 {
			y.errorf(diag.UnexpectedKey, y.pos(es[1].key), "a trait is applied with one key: its name")
			continue
		}
		y.put("use ", y.pos(es[0].key))
		y.source(es[0].key, ruleQName, "the name of a trait")
		y.put(":", y.pos(es[0].key))
		y.record(es[0].val, indent+indentWidth)
	}
}

func (y *yreader) template(e entry) {
	k := y.fixed(e.val, "a template", "description", "returns", "params", "values", "sections", "text", "data", "source")
	var bodies []entry
	for _, b := range k.list {
		if b.key.Value == "text" || b.key.Value == "data" || b.key.Value == "source" {
			bodies = append(bodies, b)
		}
	}
	switch len(bodies) {
	case 0:
		y.errorf(diag.MissingPart, y.pos(e.key), `the template has one of "text", "data" and "source"`)
		return
	case 1:
	default:
		y.errorf(diag.ConflictingParts, y.pos(bodies[1].key), `the template has one of "text", "data" and "source"`)
		return
	}
	y.doc(k.get("description"), 0)
	y.line(0)
	y.put("template ", y.pos(e.key))
	y.source(e.key, ruleID, "the name of a template")
	if r := k.get("returns"); r != nil {
		y.put(" returns ", y.pos(r))
		y.source(r, ruleType, "a type")
	}
	y.put(":", y.pos(e.key))
	for _, p := range k.list {
		switch p.key.Value {
		case "params":
			for _, a := range y.entries(p.val, "a mapping of parameters") {
				y.param(a, indentWidth, "param ")
			}
		case "values":
			y.line(indentWidth)
			y.put("values:", y.pos(p.key))
			y.record(p.val, 2*indentWidth)
		case "sections":
			for _, s := range y.entries(p.val, "a mapping of sections") {
				y.section(s)
			}
		}
	}
	b := bodies[0]
	y.line(indentWidth)
	y.put(b.key.Value+":", y.pos(b.key))
	if b.key.Value == "source" {
		y.put(" ", y.pos(b.val))
		y.staticText(b.val, "a path")
		return
	}
	y.value(b.val, valuePlace)
}

func (y *yreader) section(e entry) {
	k := y.fixed(e.val, "a section", "each", "when", "separator", "text")
	if !y.require(k, y.pos(e.key), "the section", "text") {
		return
	}
	y.line(indentWidth)
	y.put("section ", y.pos(e.key))
	y.source(e.key, ruleID, "the name of a section")
	y.put(":", y.pos(e.key))
	for _, p := range k.list {
		if p.key.Value == "text" {
			continue
		}
		y.line(2 * indentWidth)
		y.put(p.key.Value+":", y.pos(p.key))
		switch p.key.Value {
		case "each":
			y.put(" ", y.pos(p.val))
			y.source(p.val, ruleEach, `"each"`)
		case "when":
			y.put(" ", y.pos(p.val))
			y.source(p.val, ruleExpr, `"when"`)
		default:
			y.value(p.val, exprPlace)
		}
	}
	y.line(2 * indentWidth)
	y.put("text:", y.pos(k.byID["text"].key))
	y.value(k.get("text"), valuePlace)
}

func (y *yreader) test(e entry) {
	k := y.fixed(e.val, "a test", "template", "input", "expect")
	if !y.require(k, y.pos(e.key), "the test", "template", "expect") {
		return
	}
	y.line(0)
	y.put("test ", y.pos(e.key))
	y.staticText(e.key, "the name of a test")
	y.put(":", y.pos(e.key))
	y.line(indentWidth)
	y.put("template: ", y.pos(k.byID["template"].key))
	y.source(k.get("template"), ruleQName, "the name of a template")
	for _, name := range []string{"input", "expect"} {
		if !k.has(name) {
			continue
		}
		y.line(indentWidth)
		y.put(name+":", y.pos(k.byID[name].key))
		y.value(k.get(name), valuePlace)
	}
}
