// Package ir is the checked form of a scenario, the plan that spec/README.md
// describes. The checker produces it; the evaluator and the code generators
// read it. Names are resolved, shorthand is removed, and every expression has
// its type and its source position.
package ir

import (
	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

// Var is a resolved name. It gets its value exactly once.
type Var struct {
	Name   string
	Type   types.Type
	Maybe  bool // the value can be missing
	Result bool // the result of an operation
	Span   diag.Span
}

// Program is a checked scenario.
type Program struct {
	Name string // of its file
	Doc  string
	// EntryPoint is false for a file that has only declarations.
	EntryPoint bool
	// Args is the record of the supplied arguments, Params the record of
	// the resolved parameters.
	Args, Params *Var
	// AlsoArgs has the same role as Args in the defaults of the parameters
	// that the scenario takes over from other modules.
	AlsoArgs []*Var
	// Inputs are the parameters in an order in which each default uses
	// earlier parameters only.
	Inputs []*Param
	Steps  []Step
	Output Expr // nil if the scenario publishes nothing
}

// Param is an input of a scenario.
type Param struct {
	Var     *Var
	Primary bool
	Default Expr // nil if the parameter is required
	Doc     string
	// Also has the parameters of other modules that this one stands for.
	// The defaults that come from these modules read them.
	Also []*Var
}

// Step is an item of an execution sequence.
type Step interface{ step() }

// Let computes values. Each value uses earlier ones only.
type Let struct {
	Vars   []*Var
	Values []Expr
}

// Op performs an operation (gdx.md, section 12).
type Op struct {
	Name string // the name of its contract, or the head for a module
	// Module is the scenario that the step runs, or nil for an operation.
	Module *Program
	Span   diag.Span // the head of the invocation
	// Result is the result of the operation, which Output uses. Var is the
	// name that following steps use, or nil.
	Result *Var
	Var    *Var

	When        Expr    // nil if there is no guard
	Description Expr    // nil if there is none
	Args        *Record // the arguments of the contract
	Output      Expr    // nil if the operation publishes what it returns
}

func (*Let) step() {}
func (*Op) step()  {}

// Expr is an expression.
type Expr interface{ Base() *Node }

// Node holds what all expressions have in common.
type Node struct {
	Span  diag.Span
	At    diag.Pos // the position of an evaluation error
	Type  types.Type
	Maybe bool // the value can be missing
}

// Base returns the common part.
func (n *Node) Base() *Node { return n }

type (
	// Lit is a constant. Text is the source text of a number that can
	// still become a float.
	Lit struct {
		Node
		Value any
		Text  string
	}

	// Ref reads a variable.
	Ref struct {
		Node
		Var *Var
	}

	// Select reads a field of a record, or an entry of a dynamic value.
	Select struct {
		Node
		X    Expr
		Name string
	}

	// Index reads an element of a list or a map.
	Index struct {
		Node
		X, I Expr
	}

	// Unary is "-" or "not".
	Unary struct {
		Node
		Op string
		X  Expr
	}

	// Binary is an operation on two values: arithmetic, comparison, "in",
	// "not in", "and", "or". The last two evaluate Y only if needed.
	Binary struct {
		Node
		Op   string
		X, Y Expr
	}

	// Default is Y if X is missing, or also if X is null.
	Default struct {
		Node
		Null bool // "??"
		X, Y Expr
	}

	// Cond is "then if cond else other".
	Cond struct {
		Node
		If, Then, Else Expr
	}

	// Is tests presence ("missing", "present", "null", "value") or, if
	// Test is empty, a type.
	Is struct {
		Node
		X      Expr
		Test   string
		Target types.Type
	}

	// Call calls a standard function. Args has one value for every argument
	// of the contract, and then the variadic ones.
	Call struct {
		Node
		Func  string
		Sig   int          // the index of the signature
		Types []types.Type // one for every type parameter
		Args  []Expr
		Order []int // the order of evaluation, if it is not that of Args
	}

	// Interp joins the text of values.
	Interp struct {
		Node
		Parts []Expr
	}

	// List builds a list.
	List struct {
		Node
		Elems []Expr
	}

	// Record builds a record or a map. A field with a missing value is left
	// out.
	Record struct {
		Node
		Fields []*Field
	}

	// Field is one field of a Record.
	Field struct {
		Name  string
		Value Expr
	}

	// Collect builds a list, or a map if Key is set.
	Collect struct {
		Node
		Index *Var // index or key of the element; nil if unused
		Value *Var
		In    Expr
		When  Expr
		Key   Expr
		Item  Expr
	}

	// Match is the value of the case with a pattern equal to X.
	Match struct {
		Node
		X     Expr
		Cases []*Case
	}

	// Case is one case of a Match.
	Case struct {
		Patterns []any // nil for "else"
		Value    Expr
	}
)

// Children returns the direct parts of an expression.
func Children(x Expr) []Expr {
	var out []Expr
	add := func(parts ...Expr) {
		for _, p := range parts {
			if p != nil {
				out = append(out, p)
			}
		}
	}
	switch x := x.(type) {
	case *Select:
		add(x.X)
	case *Index:
		add(x.X, x.I)
	case *Unary:
		add(x.X)
	case *Binary:
		add(x.X, x.Y)
	case *Default:
		add(x.X, x.Y)
	case *Cond:
		add(x.Then, x.If, x.Else)
	case *Is:
		add(x.X)
	case *Call:
		add(x.Args...)
	case *Interp:
		add(x.Parts...)
	case *List:
		add(x.Elems...)
	case *Record:
		for _, f := range x.Fields {
			add(f.Value)
		}
	case *Collect:
		add(x.In, x.When, x.Key, x.Item)
	case *Match:
		add(x.X)
		for _, c := range x.Cases {
			add(c.Value)
		}
	}
	return out
}
