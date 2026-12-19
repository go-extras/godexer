package syntax

import "github.com/go-extras/godexer/diag"

type kind uint8

const (
	tEOF kind = iota
	tNewline
	tIndent
	tDedent
	tWord // identifier or keyword; keywords are contextual
	tInt
	tFloat
	tDuration
	tString // "..."
	tRaw    // '...'
	tBlock  // | > f| f>
	tOp
	tDash // "-" of a list element
	tComment
	tIllegal // already reported
)

// token is a lexical token. The parser sets tight and unary, which only the
// formatter reads.
type token struct {
	kind kind
	text string // source text; for a block, the marker
	pos  diag.Pos
	end  diag.Pos

	parts []part // tString, tRaw and tBlock: the decoded content
	block *block // tBlock

	doc     string // "##" comment lines directly above, on the first token of a line
	blank   bool   // an empty line precedes the line of this token
	virtual bool   // line break and indent of "- key: value"

	tight bool // "[", "(" or "?" that belongs to the token before it
	unary bool // "-" as a sign
}

// part is a piece of a string: text, or the tokens of an expression.
type part struct {
	text     string
	pos, end diag.Pos
	toks     []*token // nil for text
	fragment bool     // $[...]
	indent   string   // indentation of a fragment
	origins  []Origin // of the text
}

// block is the source of a block literal.
type block struct {
	lines   []string // without the margin and without trailing empty lines
	empty   int      // number of trailing empty lines
	comment string   // comment after the marker
}

func (t *token) isWord(s string) bool { return t.kind == tWord && t.text == s }
func (t *token) isOp(s string) bool   { return t.kind == tOp && t.text == s }

// reserved words cannot name a value or a command. They can be field names.
var reserved = map[string]bool{
	"true": true, "false": true, "null": true, "missing": true, "present": true,
	"and": true, "or": true, "not": true, "in": true, "is": true, "has": true,
	"if": true, "else": true, "as": true, "match": true,
}

func (t *token) describe() string {
	switch t.kind {
	case tEOF:
		return "end of file"
	case tNewline:
		return "end of line"
	case tIndent:
		return "an indented line"
	case tDedent:
		return "end of the block"
	case tString, tRaw:
		return "a string"
	case tBlock:
		return "a block literal"
	case tDash:
		return `"-"`
	}
	return `"` + t.text + `"`
}
