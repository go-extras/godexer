//go:build unix

package engine_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/internal/engine"
	"github.com/go-extras/godexer/internal/eval"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

// bodies sends a file as the body of requests: from the machine of the
// request, and from another machine through the engine. It also reads a
// small file of another machine with read.
const bodies = `param host: string
param port: int
param key: string
param dir: string
param url: string

secret password: string

sessions:
    remote: ssh
        host: host
        port: port
        user: "me"
        password: password
        hostKey: key

fs.stream "$dir/big" as here

remote.fs.stream "$dir/big" as there

remote.fs.stream "$dir/version" as version

http.post url as same:
    body: here.output

http.put url as through:
    body: there.output

remote.http.patch url as remoteSame:
    body: there.output

read version.output as text:
    limit: 16

outputs:
    same: [same.body, same.headers["x-size"] ?? ""]
    through: [through.body, through.headers["x-size"] ?? ""]
    remoteSame: [remoteSame.body, remoteSame.headers["x-size"] ?? ""]
    text: text.output
`

// TestNetwork_BodyFromStreams sends a file that is larger than the memory
// that the test lets the engine use.
func TestNetwork_BodyFromStreams(t *testing.T) {
	if testing.Short() {
		t.Skip("it sends 3 times 64 MiB")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("the program curl is not installed")
	}
	const size = 64 << 20
	const bound = 32 << 20
	c := qt.New(t)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.New()
		n, _ := io.Copy(sum, r.Body)
		w.Header().Set("X-Size", strconv.FormatInt(n, 10))
		_, _ = io.WriteString(w, hex.EncodeToString(sum.Sum(nil)))
	}))
	t.Cleanup(s.Close)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	dir := t.TempDir()
	want := []any{bigFile(t, dir+"/big", size), strconv.Itoa(size)}
	c.Assert(os.WriteFile(dir+"/version", []byte("1.2.0\n"), 0o600), qt.IsNil)

	p := load(t, conformance.Program{Source: bodies})
	env, err := eval.Bind(p, map[string]any{
		"host": server.Host, "port": server.Port, "key": server.Key, "dir": dir, "url": s.URL,
	})
	c.Assert(err, qt.IsNil)
	c.Assert(eval.Secrets(p, env, map[string]any{"password": "open"}), qt.IsNil)
	e := &engine.Engine{Host: host.Local{}, Sessions: make(map[string]host.Machine)}
	var out any
	grew := heapPeak(t, func() { out, err = e.Run(t.Context(), p, env) })
	c.Assert(err, qt.IsNil)
	t.Logf("the heap grew by %d KiB", grew>>10)
	c.Assert(grew < bound, qt.IsTrue, qt.Commentf("the heap grew by %d MiB", grew>>20))
	c.Assert(out, qt.DeepEquals, map[string]any{
		"same": want, "through": want, "remoteSame": want, "text": []byte("1.2.0\n"),
	})
}

// bigFile writes a file of a size that is not text, and returns its SHA-256
// digest.
func bigFile(t *testing.T, path string, size int) string {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i % 253)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
