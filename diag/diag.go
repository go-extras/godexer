// Package diag holds source positions and diagnostics. It is shared by both
// frontends, the checker and the debugger. It is a tool-only package: the
// runtime has its own, smaller position type.
package diag

import (
	"fmt"
	"sort"
	"strings"
)

// Pos is a position in a source file. Offset is the byte offset and is the
// canonical value. Line and Col are 1-based; Col counts Unicode code points.
type Pos struct {
	Offset int
	Line   int
	Col    int
}

// IsValid reports whether the position was set.
func (p Pos) IsValid() bool { return p.Line > 0 }

func (p Pos) String() string { return fmt.Sprintf("%d:%d", p.Line, p.Col) }

// Span is a half-open range [Start, End) in one file.
type Span struct {
	File  string
	Start Pos
	End   Pos
}

func (s Span) String() string {
	if s.File == "" {
		return s.Start.String()
	}
	return s.File + ":" + s.Start.String()
}

// Severity of a diagnostic.
type Severity int

const (
	Error Severity = iota
	Warning
)

func (s Severity) String() string {
	if s == Warning {
		return "warning"
	}
	return "error"
}

// Suggestion is a proposed fix. If Replacement is set, replacing Span with it
// applies the fix.
type Suggestion struct {
	Message     string
	Span        Span
	Replacement string
}

// Related points at another place that explains a diagnostic, for example the
// first declaration of a duplicate name.
type Related struct {
	Span    Span
	Message string
}

// Diagnostic is one problem found in a scenario.
type Diagnostic struct {
	Severity    Severity
	Span        Span
	Code        string // one of the constants in this package
	Message     string
	Suggestions []Suggestion
	Related     []Related
}

func (d Diagnostic) String() string {
	var b strings.Builder
	b.WriteString(d.Span.String())
	b.WriteString(": ")
	if d.Severity == Warning {
		b.WriteString("warning: ")
	}
	b.WriteString(d.Message)
	for i, s := range d.Suggestions {
		if i == 0 {
			b.WriteString(", ")
		} else {
			b.WriteString("; ")
		}
		b.WriteString(s.Message)
	}
	return b.String()
}

// List is a list of problems. A non-empty list with at least one error
// is returned as the error of Load and Check.
type List []Diagnostic

func (ds List) Error() string {
	lines := make([]string, len(ds))
	for i, d := range ds {
		lines[i] = d.String()
	}
	return strings.Join(lines, "\n")
}

// HasErrors reports whether the list holds at least one error.
func (ds List) HasErrors() bool {
	for _, d := range ds {
		if d.Severity == Error {
			return true
		}
	}
	return false
}

// Err returns the list as an error, or nil if it holds no errors.
func (ds List) Err() error {
	if ds.HasErrors() {
		return ds
	}
	return nil
}

// Sort orders the diagnostics by file, position and code (portability.md,
// section 17).
func (ds List) Sort() {
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i].Span, ds[j].Span
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Start.Offset != b.Start.Offset {
			return a.Start.Offset < b.Start.Offset
		}
		return ds[i].Code < ds[j].Code
	})
}

// Suggest returns the candidate closest to name, or "" if none is close
// enough. It also matches names that differ only in case or in snake_case
// versus camelCase, which covers the most common mistake in field names.
func Suggest(name string, candidates []string) string {
	norm := normalize(name)
	best, bestDist := "", 1<<30
	for _, c := range candidates {
		if c == name {
			continue
		}
		if normalize(c) == norm {
			return c
		}
		d := distance(strings.ToLower(name), strings.ToLower(c))
		if d < bestDist {
			best, bestDist = c, d
		}
	}
	limit := max(len(name)/3, 1)
	if bestDist <= limit {
		return best
	}
	return ""
}

func normalize(s string) string {
	return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(s))
}

// distance is the edit distance between a and b, where a swap of two
// adjacent characters counts as one edit ("prot" for "port").
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}
