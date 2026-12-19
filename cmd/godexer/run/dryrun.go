package runcmd

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/rt"
)

// dryReport collects the report of a dry run for a person (dry-run.md,
// section 9.3).
type dryReport struct {
	place func(diag.Span) diag.Span

	mu      sync.Mutex
	lines   []string
	planned int // operations
	unknown int // steps
}

func (d *dryReport) report(ev engine.Event) {
	if ev.Kind != engine.Finished || ev.State == "" || ev.Group || ev.Module != "" && ev.State == "planned" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	at := d.place(ev.Span).String()
	if ev.State == "unknown" {
		d.unknown++
		what := ev.Operation
		if ev.Handler != "" {
			what = "handler " + ev.Handler
		}
		d.lines = append(d.lines, fmt.Sprintf("%s: %s: unknown, depends on a value that only a run gives", at, what))
		return
	}
	d.planned++
	line := fmt.Sprintf("%s: %s: planned, %s", at, ev.Operation, changedText(ev.Result["changed"]))
	switch {
	case ev.Args["path"] != nil:
		line += fmt.Sprintf(", %v", ev.Args["path"])
	case ev.Args["cmd"] != nil:
		line += fmt.Sprintf(", %v", ev.Args["cmd"])
	}
	if ev.Description != "" {
		line += ": " + ev.Description
	}
	d.lines = append(d.lines, line)
	if failure, ok := errors.AsType[*eval.Error](ev.Failure); ok {
		d.lines = append(d.lines, fmt.Sprintf("    failed in the dry run, after work that was left out: %s %s",
			failure.Code, failure.Message))
	}
	if ev.Diff != nil {
		d.lines = append(d.lines, "    "+strings.ReplaceAll(strings.TrimSuffix(unifiedDiff(ev.Diff.Before, ev.Diff.After), "\n"), "\n", "\n    "))
	}
}

func changedText(v any) string {
	switch v {
	case true:
		return "changes something"
	case false:
		return "changes nothing"
	case nil:
		return "may change something"
	case rt.Unknown:
		return "change unknown"
	}
	return fmt.Sprint(v)
}

// write writes the report.
func (d *dryReport) write(w io.Writer) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	var b strings.Builder
	for _, l := range d.lines {
		b.WriteString(l + "\n")
	}
	switch {
	case d.planned == 0 && d.unknown == 0:
		b.WriteString("Nothing to do: a run would change nothing.\n")
	default:
		fmt.Fprintf(&b, "%d %s planned, %d %s unknown.\n",
			d.planned, plural(d.planned, "operation", "operations"), d.unknown, plural(d.unknown, "step", "steps"))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func plural(n int, one, more string) string {
	if n == 1 {
		return one
	}
	return more
}

// maxDiffLines limits the texts that unifiedDiff compares line by line.
const maxDiffLines = 2000

// unifiedDiff shows the lines that differ between two texts. before is nil
// for a file that a run creates.
func unifiedDiff(before *string, after string) string {
	var old []string
	if before != nil {
		old = splitLines(*before)
	}
	lines := splitLines(after)
	var b strings.Builder
	if before == nil {
		b.WriteString("new file\n")
	}
	if len(old) > maxDiffLines || len(lines) > maxDiffLines {
		for _, l := range old {
			b.WriteString("-" + l + "\n")
		}
		for _, l := range lines {
			b.WriteString("+" + l + "\n")
		}
		return b.String()
	}
	// The longest common subsequence of the lines, from the end.
	common := make([][]int, len(old)+1)
	for i := range common {
		common[i] = make([]int, len(lines)+1)
	}
	for i := range slices.Backward(old) {
		for j := len(lines) - 1; j >= 0; j-- {
			if old[i] == lines[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(old) || j < len(lines) {
		switch {
		case i < len(old) && j < len(lines) && old[i] == lines[j]:
			b.WriteString(" " + old[i] + "\n")
			i, j = i+1, j+1
		case i < len(old) && (j == len(lines) || common[i+1][j] >= common[i][j+1]):
			b.WriteString("-" + old[i] + "\n")
			i++
		default:
			b.WriteString("+" + lines[j] + "\n")
			j++
		}
	}
	return b.String()
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}
