// Package syntax parses and formats scenarios written in GDX, the language
// specified in spec/gdx.md. It also reads the YAML form of a scenario
// (spec/yaml.md) into the same tree. It checks structure only: names,
// types and schemas are the job of the checker.
package syntax

import (
	"sort"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
)

// Range is the source range of a node.
type Range struct {
	Start, End diag.Pos
}

// Position returns the range. It makes every node that embeds Range a Node.
func (r Range) Position() Range { return r }

// Node is a node of the syntax tree.
type Node interface{ Position() Range }

// File is a module: definitions, an executable scenario, or both.
type File struct {
	Name       string
	Doc        string // the description of the module
	Imports    []*Import
	Extensions []*Extension
	Decls      []Decl
	Steps      []Step
	Output     *Output // nil if the scenario publishes nothing
}

type (
	// Ident is a name.
	Ident struct {
		Range
		Name string
	}

	// QName is a name with a namespace: "http.get".
	QName struct {
		Range
		Parts  []string
		Starts []diag.Pos // of the parts
	}

	// Import is import "path" as name.
	Import struct {
		Range
		Path *String
		Name *Ident
	}

	// Extension is extension "name" as namespace.
	Extension struct {
		Range
		Path *String
		Name *Ident
	}
)

// Decl is a declaration at the top level of a file.
type Decl interface {
	Node
	decl()
}

type (
	// Param is an input of a scenario, a trait or a template.
	Param struct {
		Range
		Doc     string
		Primary bool
		Name    *Ident
		Type    *Type
		Default Expr // nil if the parameter is required
	}

	// Embed copies the fields of another contract.
	Embed struct {
		Range
		Type *Type
	}

	// Params is the block form of Param. An entry is a *Param or an *Embed.
	Params struct {
		Range
		Entries []Node
	}

	// Need declares a secret or a session that the caller provides.
	Need struct {
		Range
		Doc     string
		Session bool // false for a secret
		Name    *Ident
		Type    *Type
	}

	// TypeDecl declares a record type.
	TypeDecl struct {
		Range
		Doc     string
		Name    *Ident
		Formals []*Ident
		Members []Node // *Member or *Embed
	}

	// Member is a field of a record type.
	Member struct {
		Range
		Doc      string
		Name     *Ident
		Optional bool
		Type     *Type
		Default  Expr
	}

	// Resources declares static files.
	Resources struct {
		Range
		Assets []*Asset
	}

	// Asset is one static file.
	Asset struct {
		Range
		Name  *Ident
		Bytes bool // false for text
		Path  *String
	}

	// Sessions declares managed sessions.
	Sessions struct {
		Range
		Items []*Session
	}

	// Session is one managed session.
	Session struct {
		Range
		Name   *Ident
		Type   *QName
		Fields []*Field
	}

	// Defaults declares inherited configuration.
	Defaults struct {
		Range
		For    *QName // nil for execution policies
		Fields []*Field
	}

	// Handler is a deferred list of steps.
	Handler struct {
		Range
		Doc   string
		Name  *Ident
		Steps []Step
	}

	// Trait is reusable configuration.
	Trait struct {
		Range
		Doc      string
		Name     *Ident
		For      []*QName
		Params   []*Param
		Uses     []*Use
		Defaults []*Defaults
		Fields   []*Field
	}

	// Use applies a trait.
	Use struct {
		Range
		Name *QName
		Args []*Field
	}

	// Template is a pure transformation to text or data. Exactly one of
	// Text, Data and Source is set.
	Template struct {
		Range
		Doc      string
		Name     *Ident
		Returns  *Type
		Params   []*Param
		Values   []*Values
		Sections []*Section
		Text     Value
		Data     Value
		Source   *String
	}

	// Section is a named list of text fragments.
	Section struct {
		Range
		Name      *Ident
		Each      *Each
		When      Expr
		Separator Expr
		Text      Value
	}

	// Test checks the result of a template.
	Test struct {
		Range
		Name     *String
		Template *QName
		Input    Value
		Expect   Value
	}
)

func (*Param) decl()     {}
func (*Params) decl()    {}
func (*Need) decl()      {}
func (*TypeDecl) decl()  {}
func (*Resources) decl() {}
func (*Sessions) decl()  {}
func (*Defaults) decl()  {}
func (*Handler) decl()   {}
func (*Trait) decl()     {}
func (*Template) decl()  {}
func (*Test) decl()      {}

// Type is a type expression: string, list[T]?, types.Server.
type Type struct {
	Range
	Name     *QName
	Args     []*Type
	Nullable bool
}

// Step is an item of a sequence: an operation (*Invoke, *Group, *Slot or
// *MatchStep), or *Values.
type Step interface {
	Node
	step()
}

// InvokeForm is the way an invocation is written.
type InvokeForm uint8

// The forms of an invocation.
const (
	Direct    InvokeForm = iota // name argument
	Include                     // include target, and fill ... with target
	EmbedFill                   // embed target, which fills slots
)

type (
	// Values declares computed values.
	Values struct {
		Range
		Fields []*Field
	}

	// Common holds the properties that several kinds of steps share. The
	// parser accepts each of them only where the grammar allows it.
	Common struct {
		As          *Ident
		Each        *Each
		Concurrency Expr
		MaxFailures Expr
		When        Expr
		Description Expr // text for the progress display; nil if absent
		Sensitive   Expr // true, false or a list of result fields
		Uses        []*Use
		Policy      []*Field
		Notify      []*Ident
		Using       []*Field
		OnFailure   []Step
		Always      []Step
		Args        []*Field // the explicit args block
		Fields      []*Field // all other properties
		Output      *Output
	}

	// Invoke performs a registered operation or runs a scenario. Which of
	// the two a direct invocation is depends on what Name refers to.
	Invoke struct {
		Range
		Common
		Form    InvokeForm
		Name    *QName  // nil if Path is set
		Path    *String // Include and EmbedFill only
		Primary Expr    // Direct only; nil if absent
		Forward *Forward
		Fills   []*Fill
	}

	// Group is a list of steps with its own scope.
	Group struct {
		Range
		Common
		Name     *String
		Defaults []*Defaults
		Values   []*Values
		Sessions []*Sessions
		Handlers []*Handler
		Steps    []Step
	}

	// Forward passes the fields of a record as arguments.
	Forward struct {
		Range
		Source *QName
		Only   []*Ident
		Except []*Ident
	}

	// Fill implements a slot, with steps or with a scenario.
	Fill struct {
		Range
		Slot  *Ident
		As    *Ident
		Steps []Step
		// Output is the output of Steps.
		Output *Output
		With   *Invoke // nil for the form with steps
	}

	// Slot is an extension point.
	Slot struct {
		Range
		Common
		Name          *Ident
		Returns       []Node // *Member or *Embed
		Optional      bool
		HasDefault    bool
		Default       []Step
		DefaultOutput *Output
	}

	// MatchStep runs the steps of the case that has a pattern equal to X.
	MatchStep struct {
		Range
		X     Expr
		As    *Ident
		Cases []*Case
	}

	// Case is one case of a match. A case of a *MatchStep has Steps and an
	// optional Output; a case of a *Match has a Value.
	Case struct {
		Range
		Patterns []Expr // literals; nil for "else"
		Else     bool
		Steps    []Step
		Output   *Output
		Value    Value
	}

	// Output is "output: value" or "outputs:" with named values.
	Output struct {
		Range
		Type   *Type
		Value  Value    // nil for outputs
		Fields []*Field // nil for output
	}

	// Each is "name in expr" or "key, name in expr".
	Each struct {
		Range
		Key   *Ident // index or key, nil in the one-name form
		Value *Ident
		In    Expr
	}
)

func (*Values) step()    {}
func (*Invoke) step()    {}
func (*Group) step()     {}
func (*Slot) step()      {}
func (*MatchStep) step() {}

// Field is "key: value".
type Field struct {
	Range
	Key   string
	Value Value
}

// Value is the right side of a field: an Expr, *List in block form, *Record,
// *Collect, *Construct or *Match.
type Value interface {
	Node
	value()
}

type (
	// Record is an indented list of fields.
	Record struct {
		Range
		Fields []*Field
	}

	// Collect builds a list, or a map if Key is set.
	Collect struct {
		Range
		Each *Each
		When Expr
		Key  Expr
		Item Value
	}

	// Construct is a value of a declared type: the type and its fields.
	Construct struct {
		Range
		Type    *Type
		Forward *Forward
		Fields  []*Field
	}

	// Match is the value of the case that has a pattern equal to X.
	Match struct {
		Range
		X     Expr
		Cases []*Case
	}

	// BlockList is a list with one "-" per element.
	BlockList struct {
		Range
		Elems []Value
	}
)

// Expr is an expression.
type Expr interface {
	Value
	expr()
}

// LitKind is the kind of a Lit.
type LitKind uint8

// The kinds of literals.
const (
	NullLit LitKind = iota + 1
	BoolLit
	IntLit
	FloatLit
	DurationLit
)

type (
	// Lit is a literal other than a string. Text is the source text.
	Lit struct {
		Range
		Kind LitKind
		Text string
	}

	// String is a string in any of its forms, decoded.
	String struct {
		Range
		Parts []StringPart
	}

	// StringPart is text or, if X is set, an inserted value.
	StringPart struct {
		Text     string
		X        Expr
		Fragment bool   // $[...]: a list of text fragments
		Indent   string // added to each line of the fragments
		// At is the dollar sign of an insertion.
		At diag.Pos
		// Origins tie the bytes of Text to the source, in the order of
		// Text. A command line and a script report errors inside the text
		// (gdx.md, section 33.16).
		Origins []Origin
	}

	// Origin is the source of the text of a StringPart from the offset At
	// in Text on, up to the next origin. Without Fixed, the text is the
	// same as the source from Pos on. With Fixed, it was made by an escape
	// that starts at Pos. Text that the source does not have, such as the
	// space that joins two lines of a folded block, has an invalid Pos.
	Origin struct {
		At    int
		Pos   diag.Pos
		Fixed bool
	}

	// List is [a, b].
	List struct {
		Range
		Elems []Expr
	}

	// Paren is (x).
	Paren struct {
		Range
		X Expr
	}

	// Unary is -x or not x.
	Unary struct {
		Range
		Op string
		X  Expr
	}

	// Binary is x op y. Op is one of + - * / % == != < <= > >= in, not in,
	// and, or, ??.
	Binary struct {
		Range
		Op   string
		At   diag.Pos // the operator
		X, Y Expr
	}

	// Is is "x is T", "x is missing", "x is present", "x is null" or
	// "x has value".
	Is struct {
		Range
		At   diag.Pos // the word "is" or "has"
		X    Expr
		Test string // missing, present, null, value, or "" for a type
		Type *Type
	}

	// Cond is "then if cond else other".
	Cond struct {
		Range
		Then, If, Else Expr
	}

	// Select is x.name.
	Select struct {
		Range
		At   diag.Pos // the dot
		X    Expr
		Name *Ident
	}

	// Index is x[i].
	Index struct {
		Range
		At   diag.Pos // the opening bracket
		X, I Expr
	}

	// Call is name[T](args).
	Call struct {
		Range
		Func  *QName
		Types []*Type
		Args  []*Arg
	}

	// Pipe is "x |> func[T](args)": the call func[T](x, args).
	Pipe struct {
		Range
		X    Expr
		Call *Call
	}

	// Arg is an argument with an optional name.
	Arg struct {
		Range
		Name  *Ident
		Value Expr
	}
)

func (*Record) value()    {}
func (*Collect) value()   {}
func (*Construct) value() {}
func (*Match) value()     {}
func (*BlockList) value() {}

func (*Ident) value()  {}
func (*Lit) value()    {}
func (*String) value() {}
func (*List) value()   {}
func (*Paren) value()  {}
func (*Unary) value()  {}
func (*Binary) value() {}
func (*Is) value()     {}
func (*Cond) value()   {}
func (*Select) value() {}
func (*Index) value()  {}
func (*Call) value()   {}
func (*Pipe) value()   {}

func (*Ident) expr()  {}
func (*Lit) expr()    {}
func (*String) expr() {}
func (*List) expr()   {}
func (*Paren) expr()  {}
func (*Unary) expr()  {}
func (*Binary) expr() {}
func (*Is) expr()     {}
func (*Cond) expr()   {}
func (*Select) expr() {}
func (*Index) expr()  {}
func (*Call) expr()   {}
func (*Pipe) expr()   {}

// PosOf returns the position in the source of the byte i of the text, or an
// invalid position if the source has no such character.
func (p *StringPart) PosOf(i int) diag.Pos {
	n := sort.Search(len(p.Origins), func(k int) bool { return p.Origins[k].At > i }) - 1
	if n < 0 {
		return diag.Pos{}
	}
	o := p.Origins[n]
	if o.Fixed || !o.Pos.IsValid() {
		return o.Pos
	}
	pos := o.Pos
	pos.Offset += i - o.At
	pos.Col += utf8.RuneCountInString(p.Text[o.At:i])
	return pos
}

// Plain returns the value of a string without interpolation.
func (s *String) Plain() (text string, ok bool) {
	if len(s.Parts) == 0 {
		return "", true
	}
	return s.Parts[0].Text, len(s.Parts) == 1 && s.Parts[0].X == nil
}
