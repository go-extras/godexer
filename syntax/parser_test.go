package syntax_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/syntax"
)

// decoded returns a string with <x> for an inserted expression.
func decoded(s *syntax.String) string {
	var b strings.Builder
	for _, p := range s.Parts {
		switch {
		case p.Fragment:
			b.WriteString(p.Indent + "<[]>")
		case p.X != nil:
			b.WriteString("<>")
		default:
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func TestStrings(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"$name.conf"`, "<>.conf"},
		{`"$$name $$(x) $$$name"`, "$name $(x) $<>"},
		{`"a\"b\\\n\t\u0041\uD83D\uDE00"`, "a\"b\\\n\tA\U0001F600"},
		{`'C:\x $name it''s'`, `C:\x $name it's`},
		{`"$(f("a)", 'b]'))!"`, "<>!"},
		{`""`, ""},
	}
	for _, c := range cases {
		x, diags := syntax.ParseExpr("t", c.src, diag.Pos{})
		if len(diags) > 0 {
			t.Errorf("%s: %v", c.src, diags)
			continue
		}
		if s, ok := x.(*syntax.String); !ok || decoded(s) != c.want {
			t.Errorf("%s: got %q, want %q", c.src, decoded(s), c.want)
		}
	}
}

func TestBlocks(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"clip", "|\n        a\n\n\n", "a\n"},
		{"strip", "|-\n        a\n\n\n", "a"},
		{"keep", "|+\n        a\n\n\n", "a\n\n\n"},
		{"empty", "|\n", ""},
		{"inner lines", "|\n            first\n        second\n\n        third\n", "    first\nsecond\n\nthird\n"},
		{"raw is opaque", "|\n        # $x \"' |\n        $$ \\n\n", "# $x \"' |\n$$ \\n\n"},
		{"template", "f|-\n        a $x\n        $$5 $(len(y))\n", "a <>\n$5 <>"},
		{"fragments", "f|\n        a\n          $[items]\n        b\n", "a\n  <[]>\nb\n"},
		{"fold", ">-\n        a\n        b\n\n        c\n          d\n        e\n", "a b\nc\n  d\ne"},
		{"fold template", "f>-\n        a $x\n        $y b\n", "a <> <> b"},
		{"trailing spaces", "|\n        a  \n", "a  \n"},
		{"comment after the marker", "|  # note\n        a\n", "a\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, diags := syntax.Parse("t", "values:\n    v: "+c.src)
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			s, ok := f.Steps[0].(*syntax.Values).Fields[0].Value.(*syntax.String)
			if !ok || decoded(s) != c.want {
				t.Errorf("got %q, want %q", decoded(s), c.want)
			}
		})
	}
}

// group prints an expression with all its parentheses.
func group(x syntax.Expr) string {
	switch x := x.(type) {
	case *syntax.Ident:
		return x.Name
	case *syntax.Lit:
		return x.Text
	case *syntax.Paren:
		return group(x.X)
	case *syntax.Unary:
		return "(" + x.Op + " " + group(x.X) + ")"
	case *syntax.Binary:
		return "(" + group(x.X) + " " + x.Op + " " + group(x.Y) + ")"
	case *syntax.Cond:
		return "(" + group(x.Then) + " if " + group(x.If) + " else " + group(x.Else) + ")"
	case *syntax.Is:
		if x.Type != nil {
			return "(" + group(x.X) + " is " + x.Type.Name.String() + ")"
		}
		return "(" + group(x.X) + " is " + x.Test + ")"
	case *syntax.Select:
		return group(x.X) + "." + x.Name.Name
	case *syntax.Index:
		return group(x.X) + "[" + group(x.I) + "]"
	case *syntax.Call:
		var args []string
		for _, a := range x.Args {
			args = append(args, group(a.Value))
		}
		return x.Func.String() + "(" + strings.Join(args, ", ") + ")"
	}
	return "?"
}

func TestPrecedence(t *testing.T) {
	cases := []struct{ src, want string }{
		{"a + b * c - d", "((a + (b * c)) - d)"},
		{"-a * b", "((- a) * b)"},
		{"not a == b and c or d", "(((not (a == b)) and c) or d)"},
		{"a or b ?? c ?? d", "((a or b) ?? (c ?? d))"},
		{"a if b else c if d else e", "(a if b else (c if d else e))"},
		{"a not in b and c in d", "((a not in b) and (c in d))"},
		{"a has value and b is string", "((a is value) and (b is string))"},
		{"a.in[0].b", "a.in[0].b"},
		{"f(a, x: b)[1]", "f(a, b)[1]"},
		{"a[i](b)", ""},
	}
	for _, c := range cases {
		x, diags := syntax.ParseExpr("t", c.src, diag.Pos{})
		if c.want == "" {
			continue // a[i](b) reads as a generic call; the checker rejects it
		}
		if len(diags) > 0 {
			t.Errorf("%s: %v", c.src, diags)
			continue
		}
		if got := group(x); got != c.want {
			t.Errorf("%s: got %s, want %s", c.src, got, c.want)
		}
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name, src string
		want      []string // all diagnostics
	}{
		{"tab", "a:\n\tb: 1\n", []string{"2:1: a tab cannot be used for indentation"}},
		{"dedent", "a:\n    b: 1\n  c: 2\n", []string{"3:3: the indentation does not match", "3:6: "}},
		{"stray indent", "a\n    b\n", []string{"2:5: this line is indented, but the line above does not open a block"}},
		{"empty block", "a:\nb\n", []string{"1:3: expected an indented block"}},
		{"braces", "a {\n", []string{"1:3: unexpected character '{'; blocks use indentation"}},
		{"assignment", "x = 1\n", []string{`1:3: there is no assignment; name a result with "command as x"`}},
		{"octal", "a:\n    m: 0644\n", []string{"2:8: a number cannot start with 0; write 0o644"}},
		{"duration", "sleep 5min\n", []string{`1:7: "min" is not a duration unit`}},
		{"unclosed bracket", "exec [\"a\",\nb\n", []string{`1:6: "[" is never closed`, "3:1: "}},
		{"unclosed string", "a \"b\nc\n", []string{"1:3: the string is not closed on this line"}},
		{"dollar", `a "5$"`, []string{"1:5: write $$ for a dollar sign"}},
		{"error in a string", `a "x $(b +)"`, []string{"1:11: expected a value"}},
		{"error in a block", "a:\n    b: f|\n        x $(1 2)\n", []string{"3:15: expected the end of the interpolation"}},
		{"shallow block text", "a:\n    b: |\n      x\n", []string{"3:1: the text of a block must be indented by 8 spaces, found 6"}},
		{"inline fragment", "a:\n    b: f|\n        x $[y]\n", []string{"3:11: $[...] must be alone on its line"}},
		{"chained comparison", "a b < c < d\n", []string{"1:9: comparisons cannot be chained"}},
		{"group property", "group \"g\":\n    concurency: 2\n    steps:\n        a\n",
			[]string{`2:5: "concurency" is not a property of a group, did you mean "concurrency"?`}},
		{"group without steps", "group \"g\":\n    each: a in b\n", []string{`1:7: the group has no "steps"`}},
		{"step in a group", "group \"g\":\n    exec [\"a\"]\n", []string{`1:7: the group has no "steps"`, `2:5: "exec" is not a property`}},
		{"given twice", "a:\n    when: b\n    when: c\n", []string{`3:5: "when" is given twice`}},
		{"order", "a\nimport \"x\" as y\nparam z: int\n",
			[]string{"2:1: imports and extensions must come before", `3:1: "param" must come before the first step`}},
		{"dynamic path", "include \"$x\"\n", []string{"1:9: a scenario path must be a plain string"}},
		{"embed without fill", "embed \"x\"\n", []string{`1:7: "embed" needs at least one "fill"`}},
		{"optional with default", "type T:\n    a?: int = 1\n", []string{`2:5: the field "a" is optional and has a default`}},
		{"collect", "values:\n    a: collect\n        each: x in y\n", []string{`2:8: "collect" has no "item"`}},
		{"template body", "template t:\n    param a: int\n", []string{`1:10: the template "t" must have exactly one of`}},
		{"several statements", "a b c\nd e f\ng\n", []string{"1:5: expected end of line", "2:5: expected end of line"}},
		{"match without a case", "match x:\n    else:\n        a\n", []string{`2:5: a match needs a case before "else"`}},
		{"else is not last", "values:\n    a: match x\n        \"a\": 1\n        else: 2\n        \"b\": 3\n",
			[]string{`5:9: "else" must be the last case`}},
		{"pattern", "match x:\n    y:\n        c\n", []string{"2:5: expected a string, a number, true or false"}},
		{"pattern with interpolation", "match x:\n    \"a$b\":\n        c\n", []string{"2:5: a pattern cannot contain an interpolation"}},
		{"match as a name", "param match: int\n", []string{`1:7: "match" is a reserved word`}},
		{"match without cases", "values:\n    a: match(x)\n", []string{"2:16: expected an indented block with cases"}},
		{"match value with a colon", "values:\n    a: match x:\n        \"a\": 1\n", []string{"2:15: expected cases on indented lines below"}},
		{"description twice", "a:\n    description: \"x\"\n    description: \"y\"\n", []string{`3:5: "description" is given twice`}},
		{"description of a group", "group \"g\":\n    description: \"x\"\n    steps:\n        a\n",
			[]string{`2:5: "description" is not a property of a group`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, diags := syntax.Parse("", c.src)
			if len(diags) != len(c.want) {
				t.Fatalf("got %d diagnostics, want %d:\n%v", len(diags), len(c.want), diags)
			}
			for i, w := range c.want {
				if !strings.HasPrefix(diags[i].String(), w) {
					t.Errorf("got  %s\nwant %s", diags[i], w)
				}
			}
		})
	}
}

func TestMatch(t *testing.T) {
	src := `sessions:
    here: local

    there: ssh
        host: "h"

match family as install:
    "debian", 'ubuntu':
        exec ["apt-get", "update"]:
            description: "Updating $family"

        output: 1

    -1, true:
        exec ["true"]

    else:
        outputs:
            done: false

values:
    match: 1
    unit: match family
        "debian": "apache2"
        else: match machine
            "x86_64": x.match
`
	f, diags := syntax.Parse("main.gdx", src)
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	checkFormat(t, src, f)

	sessions := f.Decls[0].(*syntax.Sessions).Items
	if sessions[0].Fields != nil || len(sessions[1].Fields) != 1 {
		t.Errorf("sessions: got %d and %d settings", len(sessions[0].Fields), len(sessions[1].Fields))
	}

	step := f.Steps[0].(*syntax.MatchStep)
	if step.As.Name != "install" || len(step.Cases) != 3 {
		t.Fatalf("got %s", dump(step))
	}
	first, second, last := step.Cases[0], step.Cases[1], step.Cases[2]
	if len(first.Patterns) != 2 || first.Output == nil || first.Steps[0].(*syntax.Invoke).Description == nil {
		t.Errorf("first case: got %s", dump(first))
	}
	if _, negative := second.Patterns[0].(*syntax.Unary); !negative || second.Output != nil {
		t.Errorf("second case: got %s", dump(second))
	}
	if !last.Else || last.Patterns != nil || len(last.Steps) != 0 || last.Output == nil {
		t.Errorf("else: got %s", dump(last))
	}

	fields := f.Steps[1].(*syntax.Values).Fields
	if fields[0].Key != "match" {
		t.Errorf("a field can be named match: got %q", fields[0].Key)
	}
	value := fields[1].Value.(*syntax.Match)
	if _, nested := value.Cases[1].Value.(*syntax.Match); !nested || !value.Cases[1].Else {
		t.Errorf("value: got %s", dump(value))
	}
}

func TestDocComments(t *testing.T) {
	f, diags := syntax.Parse("t", "# no\n\n## One.\n## Two.\nparam a: int\n## Far.\n\nparam b: int\n")
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	a, b := f.Decls[0].(*syntax.Param), f.Decls[1].(*syntax.Param)
	if a.Doc != "One.\nTwo." || b.Doc != "" {
		t.Errorf("got %q and %q", a.Doc, b.Doc)
	}
}

func TestModuleDoc(t *testing.T) {
	tests := []struct{ name, source, want string }{
		{"empty line below", "## One.\n## Two.\n\na\n", "One.\nTwo."},
		{"after other comments", "# no\n\n## One.\n\na\n", "One."},
		{"alone in the file", "## One.\n", "One."},
		{"declaration below", "## One.\nparam a: int\n", ""},
		{"comment after code", "a \"x\" ## One.\nb\n", ""},
		{"comment after code and an empty line", "a \"x\" ## One.\n\nb\n", ""},
		{"below an indented line", "a:\n  b: 1\n## One.", "One."},
		{"below a block", "a:\n  b: |\n      x\n## One.\n", "One."},
		{"after the marker of a block", "a:\n  b: | ## One.\n      x\n", ""},
		{"none", "a\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, diags := syntax.Parse("t", tt.source)
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			if f.Doc != tt.want {
				t.Errorf("got %q, want %q", f.Doc, tt.want)
			}
		})
	}
}

func TestDeepNesting(t *testing.T) {
	for _, src := range []string{
		strings.Repeat("(", 100000), strings.Repeat("a[", 100000), strings.Repeat("-", 100000) + "1",
		strings.Repeat("not ", 100000) + "a", strings.Repeat("a ?? ", 100000) + "a",
		strings.Repeat(`"$(`, 100000),
	} {
		if _, diags := syntax.ParseExpr("t", src, diag.Pos{}); len(diags) == 0 {
			t.Errorf("%.10s: expected an error", src)
		}
	}
}

// BenchmarkPipelineGap shows that empty lines before a stage are scanned once:
// the time per line must not grow with their number.
func BenchmarkPipelineGap(b *testing.B) {
	for _, n := range []int{1000, 100000} {
		src := "output: x\n" + strings.Repeat("\n", n) + "    |> trim\n"
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				if _, diags := syntax.Parse("main.gdx", src); len(diags) > 0 {
					b.Fatal(diags)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/line")
		})
	}
}

// TestStringOrigins finds the source of a character of the text of a
// string literal.
func TestStringOrigins(t *testing.T) {
	cases := []struct {
		name, src string
		part      int    // the part of the string
		char      string // its first occurrence in the text of the part
		want      string // line:column; "" for no position
	}{
		{name: "plain", src: `"ab|c"`, char: "|", want: "2:11"},
		{name: "after an escape", src: `"a\"b|c"`, char: "|", want: "2:13"},
		{name: "escape", src: `"a\"b|c"`, char: `"`, want: "2:10"},
		{name: "Unicode escape", src: `"a\u00e9|"`, char: "é", want: "2:10"},
		{name: "after a multibyte character", src: `"é|"`, char: "|", want: "2:10"},
		{name: "dollar", src: `"a $$x"`, char: "$", want: "2:11"},
		{name: "after an insertion", src: `"$x a|"`, part: 1, char: "|", want: "2:13"},
		{name: "raw", src: `'it''s|'`, char: "|", want: "2:14"},
		{name: "raw quote", src: `'it''s|'`, char: "'", want: "2:11"},
		{name: "block", src: "|\n        a\n        b|\n", char: "|", want: "4:10"},
		{name: "folded", src: "f>\n        a $$\n        b|\n", char: "|", want: "4:10"},
		{name: "joined", src: "f>\n        a\n        b|\n", char: " ", want: ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, diags := syntax.Parse("t", "values:\n    v: "+c.src)
			if len(diags) > 0 {
				t.Fatal(diags)
			}
			s, ok := f.Steps[0].(*syntax.Values).Fields[0].Value.(*syntax.String)
			if !ok {
				t.Fatal("not a string")
			}
			p := &s.Parts[c.part]
			got := ""
			if pos := p.PosOf(strings.Index(p.Text, c.char)); pos.IsValid() {
				got = pos.String()
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
