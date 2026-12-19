// Package historycmd implements the `godexer history` command.
package historycmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/history"
)

// Command implements `godexer history`.
type Command struct {
	cmd  *cobra.Command
	last bool
	json bool
}

// New creates the history command.
func New(*shared.Context) *Command {
	c := &Command{}
	c.cmd = &cobra.Command{
		Use:   "history <directory> [id]",
		Short: "List the runs that 'godexer run --history' recorded, or show one",
		Long: `List the runs that 'godexer run --history <directory>' recorded, the oldest
first, or show the steps of one run: by its id, or the last one with --last.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.RangeArgs(1, 2)(cmd, args); err != nil {
				return shared.NewExitError(shared.ExitArguments, err)
			}
			return nil
		},
		RunE: c.run,
	}
	c.cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return shared.NewExitError(shared.ExitArguments, err)
	})
	f := c.cmd.Flags()
	f.BoolVar(&c.last, "last", false, "Show the last run")
	f.BoolVar(&c.json, "json", false, "Print the records as JSON")
	return c
}

// Cmd returns the cobra command.
func (c *Command) Cmd() *cobra.Command { return c.cmd }

func (c *Command) run(cmd *cobra.Command, args []string) error {
	records, err := history.List(args[0])
	if err != nil {
		return shared.NewExitError(shared.ExitFailed, err)
	}
	out := cmd.OutOrStdout()
	if len(args) == 1 && !c.last {
		if c.json {
			return printJSON(out, records)
		}
		for _, r := range records {
			fmt.Fprintf(out, "%s  %s  %-8s %-7s %3d changed  %s\n", r.ID, r.Started.Local().Format(time.DateTime),
				r.User, r.Status, r.Changes(), r.Scenario)
		}
		return nil
	}
	var found *history.Record
	switch {
	case len(args) == 2:
		for i := range records {
			if records[i].ID == args[1] {
				found = &records[i]
			}
		}
	case len(records) > 0:
		found = &records[len(records)-1]
	}
	if found == nil {
		return shared.NewExitErrorf(shared.ExitArguments, "no such run in %s", args[0])
	}
	if c.json {
		return printJSON(out, found)
	}
	show(out, found)
	return nil
}

func printJSON(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

// show prints one run for a person.
func show(w io.Writer, r *history.Record) {
	fmt.Fprintf(w, "run %s of %s\n", r.ID, r.Scenario)
	took := "still running"
	if r.Ended != nil {
		took = "took " + r.Ended.Sub(r.Started).Round(time.Millisecond).String()
	}
	fmt.Fprintf(w, "by %s on %s, %s, %s\n", r.User, r.Host, r.Started.Local().Format(time.DateTime), took)
	if r.Resumes != "" {
		fmt.Fprintf(w, "continues the run %s\n", r.Resumes)
	}
	fmt.Fprintf(w, "%s, %d changed\n", r.Status, r.Changes())
	if r.Error != nil {
		fmt.Fprintf(w, "error: %s\n", describe(r.Error))
	}
	for _, s := range r.Steps {
		changed := "maybe changed"
		if s.Changed != nil {
			changed = map[bool]string{true: "changed", false: "not changed"}[*s.Changed]
		}
		what := s.Operation
		if s.Module != "" {
			what = "module " + s.Module
		}
		var more []string
		if s.Machine != "" {
			more = append(more, "on "+s.Machine)
		}
		if s.Index != nil {
			more = append(more, fmt.Sprintf("item %d", *s.Index))
		}
		if s.Error != nil {
			more = append(more, describe(s.Error))
		}
		switch {
		case s.Taken:
			more = append(more, "taken from the earlier run")
		case s.Done:
			more = append(more, "counts as done")
		}
		fmt.Fprintf(w, "  %s  %s: %s, %s", s.At, what, s.Status, changed)
		if len(more) > 0 {
			fmt.Fprintf(w, " (%s)", strings.Join(more, ", "))
		}
		fmt.Fprintln(w)
	}
}

func describe(f *history.Failure) string {
	text := f.Message
	if f.Code != "" {
		text = f.Code + ": " + text
	}
	if f.At != "" {
		text += " at " + f.At
	}
	return text
}
