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
	Level  Level
	// Sensitive has the names of the fields of a result that are sensitive.
	Sensitive []string
	Span      diag.Span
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
	// Resources has the static files of the scenario, and then those of the
	// modules from which it takes over parameters.
	Resources []*Resources
	// Inputs are the parameters in the order of their declaration. A
	// default is evaluated after the defaults of the parameters in Reads.
	Inputs []*Param
	Needs  []*Need
	Head   []Step // the managed sessions, which are set up before the steps
	Steps  []Step
	// Handlers run after the steps; nil if the file declares none.
	Handlers *Handlers
	Output   Expr // nil if the scenario publishes nothing
	Tests    []*Test
}

// Handlers are the handlers of a scope (gdx.md, section 27).
type Handlers struct {
	// Pending holds the notifications of one execution of the scope. Its
	// value is made by the engine and is no value of the language.
	Pending *Var
	List    []*Handler
}

// Handler is a list of steps that runs at the end of its scope, once for
// all the notifications that it got.
type Handler struct {
	Name    string
	Span    diag.Span // the name
	Pending *Var      // that of its scope
	Steps   []Step
}

// Resources holds the contents of static files.
type Resources struct {
	Var    *Var // a record with a field for every file
	Values map[string]any
}

// Test compares the result of a template with an expected value.
type Test struct {
	Name      string
	Span      diag.Span
	Got, Want Expr
}

// Param is an input of a scenario.
type Param struct {
	Var     *Var
	Primary bool
	Default Expr // nil if the parameter is required
	// Reads has the variables that Default reads.
	Reads []*Var
	Doc   string
	// Also has the parameters of other modules that this one stands for.
	// The defaults that come from these modules read them.
	Also []*Var
}

// Step is an item of an execution sequence.
type Step interface{ step() }

// Need is a secret or a session that the caller of a scenario provides.
type Need struct {
	Var *Var
	Doc string
	// Session is the session type that is accepted, or "" for a secret.
	Session string
}

// Sessions declares managed sessions (sessions.md, section 2).
type Sessions struct{ Items []*Session }

// Session is a managed session. The value of its variable is made by the
// engine and is no value of the language.
type Session struct {
	Var      *Var
	Type     string
	Settings *Record
	Via      *Var // the session that it works through, or nil
}

// Binding gives a module a secret or a session.
type Binding struct {
	Need    *Var // of the module
	Value   Expr // of a secret
	Session *Var // of the caller
}

// Let computes values. Each value uses earlier ones only.
type Let struct {
	Vars   []*Var
	Values []Expr
}

// Execution is what an operation, a module invocation and a group have in
// common (execution.md, section 2).
type Execution struct {
	Name string    // of the contract, of the group, or the head for a module
	Span diag.Span // the head of the step
	// Var is the published result that the following steps use, or nil.
	Var *Var

	Each *Each // nil if the step is not repeated
	// Concurrency and MaxFailures are the limits of a repeated step or of
	// the steps of a group; each can be nil.
	Concurrency, MaxFailures Expr

	When Expr // nil if there is no guard
	// Skips says that the operation can skip itself, like exec with the
	// argument creates or removes (operations.md, section 3.6).
	Skips       bool
	Description Expr // nil if there is none
	Policies    []*Policy
	// Result is the result of one try. Output and the conditions among the
	// policies read it. It is nil for a group.
	Result *Var
	Output Expr // nil if the step publishes what it returns
	// Sensitive has the names of the fields of the result of one execution
	// that are not shown.
	Sensitive []string
	// Items says that the result of a repeated step collects the outputs.
	Items bool
	// Final is the result of one execution, which the hooks read. It is nil
	// if there are none.
	Final             *Var
	OnFailure, Always []Step
	// Notify has the handlers that a change schedules.
	Notify []*Handler
}

// Each repeats a step for the elements of a collection.
type Each struct {
	Key   *Var // the index or the key; nil if it has no name
	Value *Var
	In    Expr
}

// Policy is a setting of an execution.
type Policy struct {
	Name  string
	Value Expr
}

// Op performs an operation or runs a module (gdx.md, sections 12 and 13).
type Op struct {
	Execution
	// Module is the scenario that the step runs, or nil for an operation.
	Module *Program
	// Session is the session that performs the operation, or nil.
	Session *Var
	Args    *Record    // the arguments of the contract
	Mask    *Mask      // of the arguments
	Using   []*Binding // of a module
}

// Group runs steps in a scope of their own (execution.md, section 6).
type Group struct {
	Execution
	// Head has the values and the sessions of the group, which are evaluated
	// before its steps.
	Head     []Step
	Steps    []Step
	Handlers *Handlers // nil if the group declares none
	// Parallel says that Concurrency and MaxFailures are about the steps.
	Parallel bool
}

// Choice runs the steps of the case with a pattern equal to X
// (execution.md, section 7).
type Choice struct {
	Span  diag.Span // the word "match"
	X     Expr
	At    diag.Span // the place of the error if no case fits
	Cases []*Branch
	Var   *Var // the published result, or nil
}

// Branch is one case of a Choice.
type Branch struct {
	Patterns []any // nil for "else"
	Steps    []Step
	Output   Expr // nil if the case has none
}

func (*Let) step()      {}
func (*Sessions) step() {}
func (*Op) step()       {}
func (*Group) step()    {}
func (*Choice) step()   {}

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
		// NameAt is the position of the name of the field, if it is
		// written after a dot.
		NameAt diag.Pos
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

	// Fragment inserts texts as lines (gdx.md, section 22.2). It is a part
	// of an Interp.
	Fragment struct {
		Node
		X         Expr   // a list of strings
		Indent    string // of every line that is not empty
		Separator Expr   // nil for a line feed
	}

	// Render evaluates a template. The program has no steps but a Let.
	Render struct {
		Node
		Template *Program
		Args     *Record
		Frame    diag.Span // the place that errors in the template refer to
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
	case *Fragment:
		add(x.X, x.Separator)
	case *Render:
		add(x.Args)
	case *Match:
		add(x.X)
		for _, c := range x.Cases {
			add(c.Value)
		}
	}
	return out
}
