package engine

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/rt"
)

// streamSource says where the file of a stream is: on the machine of a
// session, or on the machine of the engine if the session is nil
// (network.md, section 10.1).
type streamSource struct {
	session *session
}

// fsStream makes a stream of a file. It touches no machine: it does not
// look whether the file exists, and it does not open the session.
func fsStream(_ context.Context, c *call) error {
	c.changed = new(false)
	name := "local"
	if c.session != nil {
		name = c.session.name
	}
	c.output = rt.Stream{File: arg[string](c, "path"), Session: name, Source: &streamSource{session: c.session}}
	return nil
}

// readStream is read: it reads a stream into bytes, and holds at most
// limit bytes and one more (network.md, section 10.2).
func readStream(ctx context.Context, c *call) error {
	c.changed = new(false)
	limit := arg[int64](c, "limit")
	in, err := c.stream(ctx, "source")
	if err != nil {
		return err
	}
	defer in.close()
	data := []byte(in.text)
	if in.reader != nil {
		if data, err = io.ReadAll(io.LimitReader(in.reader, limit+1)); err != nil {
			return err
		}
	}
	if int64(len(data)) > limit {
		return &host.Error{Code: diag.DataTooLarge, Msg: fmt.Sprintf("the stream has more than %d bytes", limit)}
	}
	c.output = data
	return nil
}

// input is the value of an argument of the type stream, as an operation
// takes it. At most one of its fields is set.
type input struct {
	text   string        // the bytes of a string or of bytes
	file   string        // a file of the machine of the operation
	reader io.ReadCloser // the bytes of a file of another machine
}

// close ends the read of a file of another machine.
func (in input) close() {
	if in.reader != nil {
		_ = in.reader.Close()
	}
}

// stream returns the value of an argument of the type stream. A file stays
// on its machine if the operation runs there; otherwise its bytes pass
// through the engine, piece by piece (network.md, section 10.4). The session
// of the file is opened if it is not open. An error is a *sourceError.
func (c *call) stream(ctx context.Context, name string) (input, error) {
	switch v := c.args[name].(type) {
	case string:
		return input{text: v}, nil
	case []byte:
		return input{text: string(v)}, nil
	case rt.Stream:
		src, _ := v.Source.(*streamSource)
		if src == nil { // a bug: a record never gives a stream back
			return input{}, &sourceError{err: &host.Error{Code: diag.OperationFailed, Msg: "the stream of " + v.File + " has no source"}}
		}
		m, err := c.sourceMachine(ctx, src)
		if err != nil {
			return input{}, &sourceError{err: err, session: src.session}
		}
		if any(m) == any(c.host) {
			return input{file: v.File}, nil
		}
		r, err := m.OpenFile(ctx, v.File)
		if err != nil {
			return input{}, &sourceError{err: err, session: src.session, machine: m}
		}
		return input{reader: &sourceReader{r: r, err: sourceError{session: src.session, machine: m}}}, nil
	}
	return input{}, nil
}

// sourceMachine returns the machine with the file of a stream.
func (c *call) sourceMachine(ctx context.Context, src *streamSource) (host.Machine, error) {
	if src.session == nil {
		return c.Host, nil
	}
	return src.session.acquire(ctx, c.event)
}

// sourceError is a failure of the source of a stream. The operation that
// reads it fails with the code of the failure, at its own position
// (network.md, section 10.4).
type sourceError struct {
	err     error
	session *session     // of the source; nil for the machine of the engine
	machine host.Machine // of the source, if it was reached
}

func (e *sourceError) Error() string { return e.err.Error() }

func (e *sourceError) Unwrap() error { return e.err }

// sourceReader marks the errors of a source.
type sourceReader struct {
	r   io.ReadCloser
	err sourceError // without the error itself
}

func (s *sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		failed := s.err
		failed.err = err
		return n, &failed
	}
	return n, err
}

func (s *sourceReader) Close() error { return s.r.Close() }

// fromSource returns the failure of an operation whose stream failed, or
// nil if err is no such failure.
func (o *operation) fromSource(ctx context.Context, err error) error {
	failed, ok := errors.AsType[*sourceError](err)
	if !ok {
		return nil
	}
	known, isHost := errors.AsType[*host.Error](failed.err)
	switch {
	case eval.NotKept(failed.err):
		return failed.err
	case !isHost:
		return o.stopped(ctx, failed.err)
	case known.Code == diag.ConnectionLost && failed.session != nil && failed.machine != nil:
		failed.session.lost(failed.machine)
	}
	return failure(o.op.Span, known.Code, known.Error())
}
