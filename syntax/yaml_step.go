package syntax

import (
	"gopkg.in/yaml.v3"

	"github.com/go-extras/godexer/diag"
)

// The keys of steps (yaml.md, section 7).
var (
	operationKeys = []string{
		"as", "each", "concurrency", "maxFailures", "when", "description", "sensitive", "use", "forward",
		"args", "using", "policy", "notify", "onFailure", "always", "output", "outputType", "outputs",
	}
	groupKeys = []string{
		"as", "each", "concurrency", "maxFailures", "when", "use", "onFailure", "always", "output", "outputType", "outputs",
		"steps", "values", "defaults", "sessions", "handlers",
	}
	slotKeys           = []string{"as", "when", "args", "using", "returns", "default", "optional"}
	implementationKeys = []string{"steps", "output", "outputType", "outputs"}
)

func with(first string, list ...string) []string { return append([]string{first}, list...) }

// steps writes a sequence of steps.
func (y *yreader) steps(n *yaml.Node, indent int) {
	if !y.kind(n, yaml.SequenceNode, "a sequence of steps") {
		return
	}
	for _, s := range n.Content {
		y.step(s, indent)
	}
}

func (y *yreader) step(n *yaml.Node, indent int) {
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 || n.Style&yaml.TaggedStyle != 0 {
		if !y.empty(n) {
			y.errorf(diag.UnexpectedNode, y.pos(n), "a step is a mapping whose first key says what the step does")
		}
		return
	}
	switch first := n.Content[0].Value; first {
	case "values":
		k := y.fixed(n, "a values step", "values")
		y.line(indent)
		y.put("values:", y.pos(n.Content[0]))
		y.record(k.get("values"), indent+indentWidth)
	case "group":
		y.group(y.fixed(n, "a group", with(first, groupKeys...)...), indent)
	case "include", "embed":
		allowed := with(first, operationKeys...)
		if first == "embed" {
			allowed = append(allowed, "fills")
		}
		y.include(y.fixed(n, "an "+first+" step", allowed...), indent)
	case "match":
		y.matchStep(y.fixed(n, "a match step", "match", "as", "cases", "else"), indent)
	case "slot":
		y.slot(y.fixed(n, "a slot", with(first, slotKeys...)...), indent)
	default:
		y.operation(y.fixed(n, "an operation", with(first, operationKeys...)...), indent)
	}
}

// alias writes " as name" and the colon that opens the block of the step,
// if the step has more keys.
func (y *yreader) alias(k keys) {
	if a := k.byID["as"]; a != nil {
		y.put(" as ", y.pos(a.key))
		y.source(a.val, ruleID, "a name")
	}
	for _, e := range k.list[1:] {
		if e.key.Value != "as" {
			y.put(":", y.last)
			return
		}
	}
}

func (y *yreader) operation(k keys, indent int) {
	if len(k.list) == 0 {
		return
	}
	head := k.list[0]
	y.line(indent)
	y.source(head.key, ruleHead, "the head of a step")
	if !isEmpty(head.val) {
		y.value(head.val, exprPlace)
	}
	y.alias(k)
	y.properties(k, indent+indentWidth)
}

func (y *yreader) include(k keys, indent int) {
	if len(k.list) == 0 {
		return
	}
	head := k.list[0]
	if head.key.Value == "embed" && !y.require(k, y.pos(head.key), `"embed"`, "fills") {
		return
	}
	y.line(indent)
	y.put(head.key.Value+" ", y.pos(head.key))
	y.target(head.val)
	y.alias(k)
	y.properties(k, indent+indentWidth)
}

// target writes the alias of a module or the path of a scenario.
func (y *yreader) target(n *yaml.Node) {
	if !y.scalar(n, "a module or a path") {
		return
	}
	if isID(n.Value) {
		y.source(n, ruleID, "a module")
		return
	}
	y.staticText(n, "a path")
}

// properties writes the keys of an operation, an include or an embed after
// the first.
func (y *yreader) properties(k keys, indent int) {
	output := false
	for _, e := range k.list[1:] {
		switch e.key.Value {
		case "as":
		case "output", "outputType", "outputs":
			if !output {
				y.output(k, indent)
			}
			output = true
		case "fills":
			y.fills(e.val, indent)
		default:
			y.property(e, indent)
		}
	}
	y.limits(k)
}

// limits reports a limit of repetitions without "each".
func (y *yreader) limits(k keys) {
	if k.has("each") || k.list[0].key.Value == "group" {
		return
	}
	for _, name := range []string{"concurrency", "maxFailures"} {
		if v := k.get(name); v != nil {
			y.errorf(diag.MissingPart, y.pos(v), `a limit on repetitions needs "each"`)
		}
	}
}

// property writes a property of a step (yaml.md, section 7.3).
func (y *yreader) property(e entry, indent int) {
	at := y.pos(e.key)
	switch name := e.key.Value; name {
	case "each", "when", "forward":
		y.line(indent)
		fn := map[string]grammarRule{"each": ruleEach, "when": ruleExpr, "forward": ruleForward}[name]
		y.put(map[string]string{"each": "each: ", "when": "when: ", "forward": "forward "}[name], at)
		y.source(e.val, fn, "the value of "+name)
	case "concurrency", "maxFailures", "description", "sensitive":
		y.line(indent)
		y.put(name+":", at)
		y.value(e.val, exprPlace)
	case "use":
		y.uses(e.val, indent)
	case "args", "using", "policy", "values":
		y.line(indent)
		y.put(name+":", at)
		y.record(e.val, indent+indentWidth)
	case "notify":
		y.notify(e, indent)
	case "onFailure", "always", "steps":
		y.line(indent)
		y.put(map[string]string{"onFailure": "on failure:", "always": "always:", "steps": "steps:"}[name], at)
		y.steps(e.val, indent+indentWidth)
	case "defaults":
		y.defaults(e.val, indent)
	case "sessions":
		y.line(indent)
		y.put("sessions:", at)
		y.sessions(e.val, indent+indentWidth)
	case "handlers":
		y.handlers(e.val, indent)
	}
}

func (y *yreader) notify(e entry, indent int) {
	y.line(indent)
	y.put("notify: ", y.pos(e.key))
	if e.val.Kind != yaml.SequenceNode {
		y.source(e.val, ruleID, "the name of a handler")
		return
	}
	if !y.kind(e.val, yaml.SequenceNode, "a sequence of handlers") {
		return
	}
	y.put("[", y.pos(e.val))
	for i, h := range e.val.Content {
		if i > 0 {
			y.put(", ", y.last)
		}
		y.source(h, ruleID, "the name of a handler")
	}
	y.put("]", y.last)
}

// output writes the output of a scenario, a step or an implementation.
func (y *yreader) output(k keys, indent int) {
	if !y.exclusive(k, "output", "outputs") || !y.exclusive(k, "outputType", "outputs") {
		return
	}
	if t := k.byID["outputType"]; t != nil && !k.has("output") {
		y.errorf(diag.MissingPart, y.pos(t.key), `"outputType" needs "output"`)
		return
	}
	y.line(indent)
	if o := k.byID["outputs"]; o != nil {
		y.put("outputs:", y.pos(o.key))
		y.record(o.val, indent+indentWidth)
		return
	}
	o := k.byID["output"]
	y.put("output:", y.pos(o.key))
	if t := k.get("outputType"); t != nil {
		y.put(" ", y.pos(t))
		y.source(t, ruleType, "a type")
		y.put(" =", y.last)
	}
	y.value(o.val, valuePlace)
}

// implementation writes steps with an optional output.
func (y *yreader) implementation(n *yaml.Node, extra []string, at diag.Pos, indent int) {
	k := y.fixed(n, "an implementation", append(extra, implementationKeys...)...)
	if !k.has("steps") && !k.has("output") && !k.has("outputs") {
		y.errorf(diag.MissingPart, at, `an implementation has "steps", an output or both`)
		return
	}
	if s := k.get("steps"); s != nil {
		y.steps(s, indent)
	}
	if k.has("output") || k.has("outputs") || k.has("outputType") {
		y.output(k, indent)
	}
}

func (y *yreader) fills(n *yaml.Node, indent int) {
	for _, f := range y.entries(n, "a mapping of fills") {
		if f.val.Kind != yaml.MappingNode {
			y.kind(f.val, yaml.MappingNode, "a fill")
			continue
		}
		y.line(indent)
		y.put("fill ", y.pos(f.key))
		y.source(f.key, ruleID, "the name of a slot")
		if !hasKey(f.val, "with") {
			y.fill(f, indent)
			continue
		}
		k := y.fixed(f.val, "a fill", append([]string{"with", "steps"}, operationKeys...)...)
		if !y.exclusive(k, "with", "steps") {
			continue
		}
		if a := k.byID["as"]; a != nil {
			y.errorf(diag.UnexpectedKey, y.pos(a.key), `a fill "with" a scenario has no "as"`)
			continue
		}
		y.put(" with ", y.pos(k.byID["with"].key))
		y.target(k.get("with"))
		k.list = append([]entry{*k.byID["with"]}, without(k.list, "with")...)
		y.alias(k)
		y.properties(k, indent+indentWidth)
	}
}

// fill writes a fill with steps.
func (y *yreader) fill(f entry, indent int) {
	if a := keyValue(f.val, "as"); a != nil {
		y.put(" as ", y.pos(a))
		y.source(a, ruleID, "a name")
	}
	y.put(":", y.pos(f.key))
	y.implementation(f.val, []string{"as"}, y.pos(f.key), indent+indentWidth)
}

func hasKey(n *yaml.Node, name string) bool { return keyValue(n, name) != nil }

// keyValue returns the value of a key of a mapping, or nil.
func keyValue(n *yaml.Node, name string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return n.Content[i+1]
		}
	}
	return nil
}

func without(list []entry, name string) []entry {
	var out []entry
	for _, e := range list {
		if e.key.Value != name {
			out = append(out, e)
		}
	}
	return out
}

func (y *yreader) group(k keys, indent int) {
	if len(k.list) == 0 {
		return
	}
	head := k.list[0]
	if !y.require(k, y.pos(head.key), "the group", "steps") {
		return
	}
	y.line(indent)
	y.put("group ", y.pos(head.key))
	y.groupName(head.val)
	y.alias(k)
	y.properties(k, indent+indentWidth)
}

// groupName writes the name of a group: text that can hold expressions.
func (y *yreader) groupName(n *yaml.Node) {
	if !y.scalar(n, "the name of a group") {
		return
	}
	d := datum{s: y.span(n)}
	switch {
	case n.Style&yaml.TaggedStyle != 0 && n.Tag == "!literal":
		d.pieces = []piece{{from: 0, to: len(n.Value)}}
	case n.Style&yaml.TaggedStyle != 0:
		y.errorf(diag.UnexpectedNode, y.pos(n), "the tag %s is not accepted on the name of a group", n.Tag)
		return
	default:
		var ok bool
		if d, ok = y.pieces(d, false); !ok {
			return
		}
	}
	y.quoted(d.s, d.pieces)
}

func (y *yreader) matchStep(k keys, indent int) {
	if len(k.list) == 0 {
		return
	}
	head := k.list[0]
	if !y.require(k, y.pos(head.key), "the match", "cases") {
		return
	}
	y.line(indent)
	y.put("match ", y.pos(head.key))
	y.source(head.val, ruleExpr, "the subject of a match")
	if a := k.byID["as"]; a != nil {
		y.put(" as ", y.pos(a.key))
		y.source(a.val, ruleID, "a name")
	}
	y.put(":", y.last)
	cases := k.get("cases")
	if !y.kind(cases, yaml.SequenceNode, "a sequence of cases") {
		return
	}
	for _, c := range cases.Content {
		ck := y.fixed(c, "a case", append([]string{"case"}, implementationKeys...)...)
		at := y.introducer(c, nil)
		if !y.require(ck, at, "the case", "case") {
			continue
		}
		y.line(indent + indentWidth)
		y.patterns(ck.get("case"))
		y.put(":", y.last)
		y.implementation(c, []string{"case"}, at, indent+2*indentWidth)
	}
	if e := k.byID["else"]; e != nil {
		y.line(indent + indentWidth)
		y.put("else:", y.pos(e.key))
		y.implementation(e.val, nil, y.pos(e.key), indent+2*indentWidth)
	}
}

func (y *yreader) slot(k keys, indent int) {
	if len(k.list) == 0 || !y.exclusive(k, "optional", "default") {
		return
	}
	head := k.list[0]
	y.line(indent)
	y.put("slot ", y.pos(head.key))
	y.source(head.val, ruleID, "the name of a slot")
	y.alias(k)
	inner := indent + indentWidth
	for _, e := range k.list[1:] {
		switch e.key.Value {
		case "returns":
			y.line(inner)
			y.put("returns:", y.pos(e.key))
			y.members(e.val, inner+indentWidth)
		case "default":
			y.line(inner)
			y.put("default:", y.pos(e.key))
			y.implementation(e.val, nil, y.pos(e.key), inner+indentWidth)
		case "optional":
			y.line(inner)
			y.put("optional: ", y.pos(e.key))
			y.source(e.val, ruleTrue, `"optional"`)
		default:
			y.property(e, inner)
		}
	}
}
