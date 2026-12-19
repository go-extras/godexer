package runcmd

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/history"
)

// checkResume tests the options of a resumed run (spec/command-line.md,
// "Resume").
func (c *Command) checkResume() error {
	switch {
	case c.resumeUnknown != "" && c.resume == "":
		return shared.NewExitErrorf(shared.ExitArguments, "--resume-unknown needs --resume")
	case c.resumeUnknown != "" && c.resumeUnknown != engine.Repeat && c.resumeUnknown != engine.Done:
		return shared.NewExitErrorf(shared.ExitArguments, "--resume-unknown is %s or %s, not %q", engine.Repeat, engine.Done, c.resumeUnknown)
	case c.resume != "" && c.dryRun:
		return shared.NewExitErrorf(shared.ExitArguments, "--resume cannot be given together with --dry-run")
	case c.resume != "" && c.history == "":
		return shared.NewExitErrorf(shared.ExitArguments, "--resume needs --history")
	}
	return nil
}

// recording starts the record of a run, or returns nil without --history.
// For --resume it finds and tests the earlier record, writes the record of
// the run before the first step, and gives the engine the earlier record.
func (c *Command) recording(w io.Writer, path string, s *shared.Scenario, args map[string]any, e *engine.Engine) (*history.Recorder, error) {
	if c.history == "" {
		return nil, nil
	}
	record := history.Start(path, currentUser(), hostName(), nil)
	record.Describe(history.Digest(s.Entry, s.Files()), args, e.Machines(s.Program))
	if c.resume == "" {
		if _, err := history.Write(c.history, record.Snapshot()); err != nil {
			fmt.Fprintf(w, "the record of the run could not be written: %v\n", err)
		}
		return record, nil
	}
	earlier, err := c.earlier(s, args, e)
	if err != nil {
		return nil, err
	}
	record.Continue(earlier)
	if _, err := history.Write(c.history, record.Snapshot()); err != nil {
		return nil, shared.NewExitErrorf(shared.ExitFailed, "the run did not start, because its record cannot be written: %w", err)
	}
	records, err := history.List(c.history)
	if err != nil {
		return nil, shared.NewExitError(shared.ExitFailed, err)
	}
	if other := history.Continued(records, earlier.ID, record.ID()); other != "" { // started at the same moment
		_ = history.Remove(c.history, record.ID())
		return nil, refused("the run %s continues the run %s already", other, earlier.ID)
	}
	found, err := history.Earlier(earlier, nil)
	if err != nil {
		_ = history.Remove(c.history, record.ID())
		return nil, refused("%w", err)
	}
	e.Resume = &engine.Resume{Earlier: found, Decision: c.resumeUnknown}
	return record, nil
}

// earlier finds the record that --resume names and tests it (resume.md,
// section 2).
func (c *Command) earlier(s *shared.Scenario, args map[string]any, e *engine.Engine) (*history.Record, error) {
	records, err := history.List(c.history)
	if err != nil {
		return nil, shared.NewExitError(shared.ExitFailed, err)
	}
	var rec *history.Record
	for i := range records {
		if records[i].ID == c.resume || c.resume == "last" && i == len(records)-1 {
			rec = &records[i]
		}
	}
	if rec == nil {
		return nil, refused("there is no run %s in %s", c.resume, c.history)
	}
	if other := history.Continued(records, rec.ID, ""); other != "" {
		return nil, refused("the run %s was continued by the run %s; continue that one", rec.ID, other)
	}
	if err := history.Check(rec, history.Digest(s.Entry, s.Files()), args, e.Machines(s.Program)); err != nil {
		return nil, refused("%w", err)
	}
	return rec, nil
}

// refused is the error of a record that cannot be continued. Nothing ran.
func refused(format string, a ...any) error {
	err := fmt.Errorf(format, a...)
	if !errors.Is(err, history.ErrRefused) {
		err = fmt.Errorf("%w: %w", history.ErrRefused, err)
	}
	return shared.NewExitError(shared.ExitArguments, err)
}

// nameUndecided names the steps that failed with GDX5401 and the choices
// (spec/command-line.md, "Resume").
func nameUndecided(w io.Writer, record *history.Recorder) {
	steps := record.Undecided()
	if len(steps) == 0 {
		return
	}
	fmt.Fprintf(w, `The outcome of these steps in the earlier run is unknown, and it is not safe to perform them again:
    %s
Continue the run with --resume %s and one of:
    --resume-unknown=repeat  to perform them again
    --resume-unknown=done    if they did their work
`, strings.Join(steps, "\n    "), record.ID())
}
