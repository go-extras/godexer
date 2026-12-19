package host

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"sync"

	"github.com/go-extras/godexer/diag"
)

// The bytes of a stream move in pieces of a bounded size (network.md,
// section 10.4): io.Copy uses a buffer of 32 KiB, and every reader and
// writer here passes on what it gets without keeping it.

// watched is a reader that keeps its first error other than io.EOF and
// counts the bytes that it gave.
type watched struct {
	r  io.Reader
	mu sync.Mutex
	n  int64
	// err is the error of the reader. A failure of the side that writes
	// is not counted here.
	err error
}

func (w *watched) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.n += int64(n)
	if err != nil && !errors.Is(err, io.EOF) && w.err == nil {
		w.err = err
	}
	return n, err
}

// failure returns the error of the reader, or nil.
func (w *watched) failure() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *watched) count() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.n
}

// bounded is a reader that tests for the end of ctx between two pieces.
type bounded struct {
	ctx context.Context //nolint:containedctx // it belongs to one read
	r   io.Reader
}

func (b bounded) Read(p []byte) (int, error) {
	if b.ctx.Err() != nil {
		return 0, context.Cause(b.ctx)
	}
	return b.r.Read(p)
}

// localFile is a file of the machine that runs the program, opened for a
// stream.
type localFile struct {
	bounded
	f *os.File
}

func (l *localFile) Read(p []byte) (int, error) {
	n, err := l.bounded.Read(p)
	if err != nil && !errors.Is(err, io.EOF) && l.ctx.Err() == nil {
		err = fileError(err)
	}
	return n, err
}

func (l *localFile) Close() error { return l.f.Close() }

// openLocal opens a regular file for reading. A named pipe or a device
// could block the read for any time.
func openLocal(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fileError(err)
	}
	if !info.Mode().IsRegular() {
		return nil, &Error{Code: diag.WrongFileKind, Msg: path + " is not a regular file"}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fileError(err)
	}
	return f, nil
}

// OpenFile implements Host.
func (Local) OpenFile(ctx context.Context, path string) (io.ReadCloser, error) {
	f, err := openLocal(path)
	if err != nil {
		return nil, err
	}
	return &localFile{bounded: bounded{ctx: ctx, r: f}, f: f}, nil
}

// sameFiles reports whether two files have the same bytes. It reads them in
// pieces.
func sameFiles(ctx context.Context, a, b string) (bool, error) {
	fa, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer fa.Close()
	fb, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer fb.Close()
	ia, errA := fa.Stat()
	ib, errB := fb.Stat()
	if err := errors.Join(errA, errB); err != nil || ia.Size() != ib.Size() {
		return false, err
	}
	const piece = 32 << 10
	bufA, bufB := make([]byte, piece), make([]byte, piece)
	for {
		if ctx.Err() != nil {
			return false, context.Cause(ctx)
		}
		na, errA := io.ReadFull(fa, bufA)
		nb, errB := io.ReadFull(fb, bufB)
		if !bytes.Equal(bufA[:na], bufB[:nb]) {
			return false, nil
		}
		endA := errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF)
		endB := errors.Is(errB, io.EOF) || errors.Is(errB, io.ErrUnexpectedEOF)
		switch {
		case endA && endB:
			return true, nil
		case endA != endB:
			return false, nil
		case errA != nil || errB != nil:
			return false, errors.Join(errA, errB)
		}
	}
}

// pipeFile is the reading side of a file that a script prints.
type pipeFile struct {
	*io.PipeReader
	cancel context.CancelFunc
}

// Close ends the script and closes the pipe.
func (p *pipeFile) Close() error {
	p.cancel()
	return p.PipeReader.Close()
}

// afterMark passes on what is written after the first line that a script
// begins its output with. It keeps at most the length of that line.
type afterMark struct {
	w     io.Writer
	mark  []byte
	seen  []byte
	found bool
}

func (a *afterMark) Write(p []byte) (int, error) {
	if a.found {
		return a.w.Write(p)
	}
	buf := append(append([]byte(nil), a.seen...), p...)
	i := bytes.Index(buf, a.mark)
	if i < 0 {
		if keep := len(a.mark) - 1; len(buf) > keep {
			buf = buf[len(buf)-keep:]
		}
		a.seen = append([]byte(nil), buf...)
		return len(p), nil
	}
	a.found, a.seen = true, nil
	if rest := buf[i+len(a.mark):]; len(rest) > 0 {
		if _, err := a.w.Write(rest); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}
