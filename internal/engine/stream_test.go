//go:build unix

package engine_test

import (
	"os"
	"runtime"
	"sync"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

// streams moves a file from the machine of the engine to a machine over SSH,
// back, and to another user of the machine of the engine.
const streams = `param host: string
param port: int
param key: string
param dir: string

secret password: string

sessions:
    here: local

    remote: ssh
        host: host
        port: port
        user: "me"
        password: password
        hostKey: key

    admin: sudo
        via: here

fs.stream "$dir/big" as original

remote.writefile "$dir/copy":
    content: original.output

remote.fs.stream "$dir/copy" as copy

writefile "$dir/back":
    content: copy.output

admin.writefile "$dir/admin":
    content: copy.output

here.exec ["cmp", "-", "$dir/big"]:
    stdin: copy.output
`

// TestStreams_BetweenMachines copies a file that is larger than the memory
// that the test lets the engine use.
func TestStreams_BetweenMachines(t *testing.T) {
	if testing.Short() {
		t.Skip("it moves 4 times 128 MiB")
	}
	const size = 128 << 20
	const bound = 32 << 20
	c := qt.New(t)
	sshtest.Sudo(t, "")
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	dir := t.TempDir()
	f, err := os.Create(dir + "/big")
	c.Assert(err, qt.IsNil)
	_, err = f.WriteAt([]byte("the end"), size-7) // the rest is zeros
	c.Assert(err, qt.IsNil)
	c.Assert(f.Close(), qt.IsNil)

	p := load(t, conformance.Program{Source: streams})
	env, err := eval.Bind(p, map[string]any{"host": server.Host, "port": server.Port, "key": server.Key, "dir": dir})
	c.Assert(err, qt.IsNil)
	c.Assert(eval.Secrets(p, env, map[string]any{"password": "open"}), qt.IsNil)
	e := &engine.Engine{Host: host.Local{}, Sessions: make(map[string]host.Machine)}
	grew := heapPeak(t, func() { _, err = e.Run(t.Context(), p, env) })
	c.Assert(err, qt.IsNil)
	t.Logf("the heap grew by %d KiB", grew>>10)
	c.Assert(grew < bound, qt.IsTrue, qt.Commentf("the heap grew by %d MiB", grew>>20))
	for _, name := range []string{"copy", "back", "admin"} {
		info, err := os.Stat(dir + "/" + name)
		c.Assert(err, qt.IsNil)
		c.Assert(info.Size(), qt.Equals, int64(size), qt.Commentf(name))
	}
}

// heapPeak samples the heap while fn runs and returns its largest growth.
func heapPeak(t *testing.T, fn func()) uint64 {
	t.Helper()
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)
	var top uint64
	done := make(chan struct{})
	var sampling sync.WaitGroup
	sampling.Go(func() {
		for {
			var s runtime.MemStats
			runtime.ReadMemStats(&s)
			top = max(top, s.HeapInuse)
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	})
	fn()
	close(done)
	sampling.Wait()
	return max(top, base.HeapInuse) - base.HeapInuse
}
