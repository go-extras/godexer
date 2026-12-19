//go:build unix

package host_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

// needCurl skips a test on a machine without the program curl.
func needCurl(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("the program curl is not installed")
	}
}

// server is a web server for the tests. It counts the requests.
func server(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	var hits atomic.Int64
	mux := http.NewServeMux()
	mux.HandleFunc("/text", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("X-Twice", "a")
		w.Header().Add("X-Twice", "b")
		_, _ = io.WriteString(w, "hello")
	})
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		user, password, _ := r.BasicAuth()
		w.Header().Set("X-Method", r.Method)
		w.Header().Set("X-Type", r.Header.Get("Content-Type"))
		w.Header().Set("X-Token", r.Header.Get("X-Token"))
		w.Header().Set("X-User", user+"|"+password)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/upload/", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Path", r.URL.Path)
		w.Header().Set("X-Method", r.Method)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(body)
	})
	mux.HandleFunc("/sum", func(w http.ResponseWriter, r *http.Request) {
		sum := sha256.New()
		n, err := io.Copy(sum, r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("X-Size", strconv.FormatInt(n, 10))
		w.Header().Set("X-Length", strconv.FormatInt(r.ContentLength, 10)) // -1 for chunks
		w.Header().Set("X-Method", r.Method)
		_, _ = io.WriteString(w, hex.EncodeToString(sum.Sum(nil)))
	})
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/text", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/missing", http.NotFound)
	mux.HandleFunc("/file", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "release 1\n")
	})
	mux.HandleFunc("/binary", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte{0, 1, 0xff, '\n'})
	})
	mux.HandleFunc("/cut", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = io.WriteString(w, "part")
		conn, _, err := http.NewResponseController(w).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s, &hits
}

func TestNetwork_Request(t *testing.T) {
	needCurl(t)
	onEach(t, testRequest)
}

func testRequest(t *testing.T, m host.Machine) {
	s, _ := server(t)
	tlsServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "secure")
	}))
	tlsServer.Config.ErrorLog = log.New(io.Discard, "", 0) // the handshakes that fail on purpose
	tlsServer.StartTLS()
	t.Cleanup(tlsServer.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw}))
	body := "a \"quoted\" \\ body\x00\nline"
	password := `p:a"ss`
	down := "127.0.0.1:" + strconv.FormatInt(closedPort(t), 10)

	tests := []struct {
		name    string
		r       host.Request
		status  int // 0 for none
		headers map[string]string
		body    string
		code    string
	}{
		{
			name: "get", r: host.Request{Transfer: host.Transfer{URL: s.URL + "/text"}, Method: "GET", MaxBody: 100},
			status: 200, headers: map[string]string{"x-twice": "a, b", "content-length": "5"}, body: "hello",
		},
		{
			name: "post with a body, a header and a login",
			r: host.Request{
				Transfer: host.Transfer{
					URL: s.URL + "/echo", Headers: map[string]string{"X-Token": "t0k3n"}, User: "me", Password: &password,
				},
				Method: "POST", Body: &body, MaxBody: 100,
			},
			status: 201, headers: map[string]string{"x-method": "POST", "x-type": "", "x-token": "t0k3n", "x-user": "me|" + password},
			body: host.Decode(body),
		},
		{
			name: "the author sets the type",
			r: host.Request{
				Transfer: host.Transfer{URL: s.URL + "/echo", Headers: map[string]string{"Content-Type": "application/json"}},
				Method:   "PUT", Body: new("{}"), MaxBody: 100,
			},
			status: 201, headers: map[string]string{"x-method": "PUT", "x-type": "application/json"}, body: "{}",
		},
		{
			name: "delete", r: host.Request{Transfer: host.Transfer{URL: s.URL + "/echo"}, Method: "DELETE", MaxBody: 100},
			status: 201, headers: map[string]string{"x-method": "DELETE"},
		},
		{
			name:   "a redirection is followed",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/redirect", Redirects: 10}, Method: "GET", MaxBody: 100},
			status: 200, body: "hello",
		},
		{
			name:   "a redirection is the answer without redirects",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/redirect"}, Method: "POST", MaxBody: 1000},
			status: 302, headers: map[string]string{"location": "/text"},
		},
		{
			name:   "too many redirections",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/loop", Redirects: 2}, Method: "GET", MaxBody: 100},
			status: 302, headers: map[string]string{"location": "/loop"},
		},
		{
			name:   "a status is no failure of the machine",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/missing"}, Method: "GET", MaxBody: 100},
			status: 404, body: "404 page not found\n",
		},
		{
			name:   "a body that is too large",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/text"}, Method: "GET", MaxBody: 4},
			status: 200, headers: map[string]string{"x-twice": "a, b"}, code: diag.DataTooLarge,
		},
		{
			name:   "a body that is not wanted",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/text"}, Method: "GET", MaxBody: -1},
			status: 200,
		},
		{
			name: "an empty body", r: host.Request{Transfer: host.Transfer{URL: s.URL + "/text"}, Method: "GET", MaxBody: 0},
			status: 200, code: diag.DataTooLarge,
		},
		{
			name:   "output that is not text",
			r:      host.Request{Transfer: host.Transfer{URL: s.URL + "/binary"}, Method: "GET", MaxBody: 100},
			status: 200, body: "\x00\x01\uFFFD\n",
		},
		{
			name: "unreachable",
			r: host.Request{
				Transfer: host.Transfer{URL: "http://" + down + "/", ConnectTimeout: 5 * time.Second}, Method: "GET", MaxBody: 100,
			},
			code: diag.ServerUnreachable,
		},
		{
			name: "a request does not speak ftp",
			r:    host.Request{Transfer: host.Transfer{URL: "ftp://" + down + "/a"}, Method: "GET", MaxBody: 100},
			code: diag.StartFailed,
		},
		{
			name: "an upload speaks ftp",
			r:    host.Request{Transfer: host.Transfer{URL: "ftp://" + down + "/a/"}, Method: "PUT", Upload: "/etc/hosts", MaxBody: -1},
			code: diag.ServerUnreachable,
		},
		{
			name: "interrupted",
			r:    host.Request{Transfer: host.Transfer{URL: s.URL + "/cut"}, Method: "GET", MaxBody: 1000},
			code: diag.TransferInterrupted,
		},
		{
			name: "not trusted",
			r:    host.Request{Transfer: host.Transfer{URL: tlsServer.URL}, Method: "GET", MaxBody: 100},
			code: diag.ServerNotTrusted,
		},
		{
			name:   "trusted with ca",
			r:      host.Request{Transfer: host.Transfer{URL: tlsServer.URL, CA: ca}, Method: "GET", MaxBody: 100},
			status: 200, body: "secure",
		},
		{
			name: "upload of a file that does not exist",
			r:    host.Request{Transfer: host.Transfer{URL: s.URL + "/upload/"}, Method: "PUT", Upload: "/no/such/file", MaxBody: -1},
			code: diag.FileNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := host.NetworkOf(m).Request(t.Context(), tt.r)
			c.Assert(code(err), qt.Equals, tt.code)
			status := 0
			if got.Status != nil {
				status = *got.Status
			}
			c.Assert(status, qt.Equals, tt.status)
			c.Assert(got.Body, qt.Equals, tt.body)
			for name, want := range tt.headers {
				c.Check(got.Headers[name], qt.Equals, want, qt.Commentf("the header %s", name))
			}
		})
	}
}

func TestNetwork_Upload(t *testing.T) {
	needCurl(t)
	onEach(t, testUpload)
}

func testUpload(t *testing.T, m host.Machine) {
	s, _ := server(t)
	dir := t.TempDir()
	write(t, dir+"/db.sql", "data\x00\n", 0o644)
	tests := []struct {
		name, url, method, path string
	}{
		{"put", s.URL + "/upload/named", "PUT", "/upload/named"},
		{"post", s.URL + "/upload/named", "POST", "/upload/named"},
		{"the name of the file is added", s.URL + "/upload/", "PUT", "/upload/db.sql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := host.NetworkOf(m).Request(t.Context(), host.Request{
				Transfer: host.Transfer{URL: tt.url}, Operation: "http.upload", Method: tt.method, Upload: dir + "/db.sql", MaxBody: 1000,
			})
			c.Assert(err, qt.IsNil)
			c.Assert(*got.Status, qt.Equals, 201)
			c.Assert(got.Headers["x-path"], qt.Equals, tt.path)
			c.Assert(got.Headers["x-method"], qt.Equals, tt.method)
			c.Assert(got.Body, qt.Equals, "data\x00\n")
		})
	}
}

func TestNetwork_Download(t *testing.T) {
	needCurl(t)
	onEach(t, testDownload)
}

func testDownload(t *testing.T, m host.Machine) {
	s, hits := server(t)
	sum := sha256.Sum256([]byte("release 1\n"))
	digest := hex.EncodeToString(sum[:])
	other := strings.Repeat("0", 64)
	down := "127.0.0.1:" + strconv.FormatInt(closedPort(t), 10)

	tests := []struct {
		name    string
		before  func(dir string) // prepares the directory
		to      string           // relative to the directory
		url     string
		sha256  string
		mode    *int
		changed bool
		code    string
		hits    int64  // the number of requests
		after   string // the content of the target afterward; "-" if it does not exist
		perm    os.FileMode
	}{
		{name: "new file", to: "app", url: "/file", changed: true, hits: 1, after: "release 1\n", perm: 0o644},
		{name: "new file with permissions", to: "app", url: "/file", mode: new(0o600), changed: true, hits: 1, after: "release 1\n", perm: 0o600},
		{
			name: "the same content", before: func(dir string) { write(t, dir+"/app", "release 1\n", 0o640) },
			to: "app", url: "/file", hits: 1, after: "release 1\n", perm: 0o640,
		},
		{
			name: "the same content, other permissions", before: func(dir string) { write(t, dir+"/app", "release 1\n", 0o640) },
			to: "app", url: "/file", mode: new(0o644), changed: true, hits: 1, after: "release 1\n", perm: 0o644,
		},
		{
			name: "other content keeps the permissions", before: func(dir string) { write(t, dir+"/app", "old", 0o600) },
			to: "app", url: "/file", changed: true, hits: 1, after: "release 1\n", perm: 0o600,
		},
		{
			name: "binary content", to: "app", url: "/binary", changed: true, hits: 1, after: "\x00\x01\xff\n", perm: 0o644,
		},
		{
			name: "a digest that the file has fetches nothing", before: func(dir string) { write(t, dir+"/app", "release 1\n", 0o644) },
			to: "app", url: "/file", sha256: digest, after: "release 1\n", perm: 0o644,
		},
		{name: "a digest that the content has", to: "app", url: "/file", sha256: digest, changed: true, hits: 1, after: "release 1\n", perm: 0o644},
		{
			name: "another digest", before: func(dir string) { write(t, dir+"/app", "old", 0o644) },
			to: "app", url: "/file", sha256: other, code: diag.DigestMismatch, hits: 1, after: "old", perm: 0o644,
		},
		{
			name: "a status that is not accepted", before: func(dir string) { write(t, dir+"/app", "old", 0o644) },
			to: "app", url: "/missing", code: diag.UnacceptedStatus, hits: 1, after: "old", perm: 0o644,
		},
		{name: "after a redirection", to: "app", url: "/redirect", changed: true, hits: 2, after: "hello", perm: 0o644},
		{
			name: "through a link", before: func(dir string) {
				write(t, dir+"/real", "old", 0o600)
				if err := os.Symlink("real", dir+"/app"); err != nil {
					t.Fatal(err)
				}
			},
			to: "app", url: "/file", changed: true, hits: 1, after: "release 1\n", perm: 0o600,
		},
		{name: "no directory", to: "no/app", url: "/file", code: diag.FileNotFound, after: "-"},
		{name: "unreachable over ftp", to: "app", url: "ftp://", code: diag.ServerUnreachable, after: "-"},
		{
			name: "a directory as the target", before: func(dir string) { _ = os.Mkdir(dir+"/app", 0o755) },
			to: "app", url: "/file", code: diag.WrongFileKind,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			dir := t.TempDir()
			if tt.before != nil {
				tt.before(dir)
			}
			hits.Store(0)
			changed, err := host.NetworkOf(m).Download(t.Context(), host.Download{
				Transfer: host.Transfer{URL: target(s.URL, tt.url, down), Redirects: 10}, To: dir + "/" + tt.to, SHA256: tt.sha256, Permissions: tt.mode,
			})
			c.Assert(code(err), qt.Equals, tt.code)
			c.Assert(changed, qt.Equals, tt.changed)
			c.Assert(hits.Load(), qt.Equals, tt.hits)
			entries, _ := filepath.Glob(dir + "/.godexer-*")
			c.Assert(entries, qt.HasLen, 0)
			if tt.after == "" {
				return
			}
			data, err := os.ReadFile(dir + "/" + tt.to)
			if tt.after == "-" {
				c.Assert(err, qt.IsNotNil)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(string(data), qt.Equals, tt.after)
			info, err := os.Stat(dir + "/" + tt.to)
			c.Assert(err, qt.IsNil)
			c.Assert(info.Mode().Perm(), qt.Equals, tt.perm)
		})
	}
}

// target returns the URL of a download: a path on the server, or a scheme
// with a server that does not listen.
func target(base, url, down string) string {
	if scheme, ok := strings.CutSuffix(url, "://"); ok {
		return scheme + "://" + down + "/app"
	}
	return base + url
}

// recorder keeps the processes that a machine runs.
type recorder struct {
	host.Host
	processes []host.Process
	env       map[string]string
}

func (r *recorder) Exec(ctx context.Context, p host.Process) (host.Exit, error) {
	r.processes = append(r.processes, p)
	if r.env != nil {
		p.Env = r.env
	}
	return r.Host.Exec(ctx, p)
}

// The URL, the headers, the body and the password never are arguments of a
// process.
func TestNetwork_PrivateDelivery(t *testing.T) {
	needCurl(t)
	c := qt.New(t)
	s, _ := server(t)
	r := &recorder{Host: host.Local{}}
	password, body := "pa55word", "b0dy"
	_, err := host.NetworkOf(r).Request(t.Context(), host.Request{
		Transfer: host.Transfer{URL: s.URL + "/echo?token=s3cret", Headers: map[string]string{"X-Token": "t0k3n"}, User: "me", Password: &password},
		Method:   "POST", Body: &body, MaxBody: 100,
	})
	c.Assert(err, qt.IsNil)
	_, err = host.NetworkOf(r).Download(t.Context(), host.Download{
		Transfer: host.Transfer{URL: s.URL + "/file?token=s3cret", Password: &password}, To: t.TempDir() + "/app",
	})
	c.Assert(err, qt.IsNil)
	c.Assert(r.processes, qt.Not(qt.HasLen), 0)
	for _, p := range r.processes {
		args := strings.Join(p.Args, " ")
		for _, secret := range []string{"s3cret", "t0k3n", password, body} {
			c.Assert(strings.Contains(args, secret), qt.IsFalse, qt.Commentf("%q is in %q", secret, args))
		}
	}
}

func TestNetwork_NoCurl(t *testing.T) {
	c := qt.New(t)
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	dir := t.TempDir()
	if err := os.Symlink(sh, dir+"/sh"); err != nil {
		t.Fatal(err)
	}
	r := &recorder{Host: host.Local{}, env: map[string]string{"PATH": dir}}
	_, err = host.NetworkOf(r).Request(t.Context(), host.Request{Transfer: host.Transfer{URL: "http://example.com/"}, Method: "GET"})
	c.Assert(code(err), qt.Equals, diag.StartFailed)
	_, err = host.NetworkOf(r).Download(t.Context(), host.Download{Transfer: host.Transfer{URL: "http://example.com/"}, To: dir + "/x"})
	c.Assert(code(err), qt.Equals, diag.StartFailed)
}

// A canceled transfer ends at once, with curl.
func TestNetwork_Canceled(t *testing.T) {
	needCurl(t)
	c := qt.New(t)
	release := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); s.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := host.NetworkOf(host.Local{}).Request(ctx, host.Request{Transfer: host.Transfer{URL: s.URL}, Method: "GET", MaxBody: 10})
	c.Assert(err, qt.ErrorIs, context.DeadlineExceeded)
	c.Assert(time.Since(start) < 2*time.Second, qt.IsTrue, qt.Commentf("it took %s", time.Since(start)))
}

func TestNetwork_Body(t *testing.T) {
	needCurl(t)
	onEach(t, testBody)
}

// testBody sends a body of several MiB from a file of the machine, and from a
// reader of the engine, and checks that it arrives intact.
func testBody(t *testing.T, m host.Machine) {
	s, _ := server(t)
	dir := t.TempDir()
	data := make([]byte, 5<<20+3)
	for i := range data {
		data[i] = byte(i * 7 % 251)
	}
	write(t, dir+"/big", string(data), 0o644)
	sum := sha256.Sum256(data)
	empty := sha256.Sum256(nil)
	text := "a body\x00"
	textSum := sha256.Sum256([]byte(text))
	tests := []struct {
		name   string
		r      host.Request
		sum    [32]byte
		size   int
		length int // -1 for a body in chunks
		code   string
	}{
		{
			name: "a file of the machine", r: host.Request{Method: "POST", BodyFile: dir + "/big"},
			sum: sum, size: len(data), length: len(data),
		},
		{
			name: "a reader of the engine", r: host.Request{Method: "PUT", BodySource: bytes.NewReader(data)},
			sum: sum, size: len(data), length: -1,
		},
		{
			name: "a value", r: host.Request{Method: "PATCH", Body: &text},
			sum: textSum, size: len(text), length: len(text),
		},
		{
			name: "an empty value", r: host.Request{Method: "POST", Body: new("")},
			sum: empty, length: 0,
		},
		{
			name: "a file that does not exist", r: host.Request{Method: "POST", BodyFile: dir + "/missing"},
			code: diag.FileNotFound,
		},
		{
			name: "a reader that fails", r: host.Request{Method: "POST", BodySource: &failing{text: "part", err: errSource}},
			code: diag.ConnectionLost,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			tt.r.Transfer = host.Transfer{URL: s.URL + "/sum"}
			tt.r.MaxBody = 100
			got, err := host.NetworkOf(m).Request(t.Context(), tt.r)
			c.Assert(code(err), qt.Equals, tt.code)
			if tt.code != "" {
				return
			}
			c.Assert(*got.Status, qt.Equals, 200)
			c.Assert(got.Headers["x-method"], qt.Equals, tt.r.Method)
			c.Assert(got.Headers["x-size"], qt.Equals, strconv.Itoa(tt.size))
			c.Assert(got.Headers["x-length"], qt.Equals, strconv.Itoa(tt.length))
			c.Assert(got.Body, qt.Equals, hex.EncodeToString(tt.sum[:]))
		})
	}
}

// TestNetwork_BodyMemory sends a body that is larger than the memory that the
// test lets the heap grow, from the engine to curl on the machine of the
// engine and on a machine over SSH.
func TestNetwork_BodyMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("it sends 256 MiB twice")
	}
	needCurl(t)
	const size = 256 << 20
	const bound = 32 << 20
	s, _ := server(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	remote := open(t, host.Settings{Type: "ssh", Values: login(server)})
	for _, m := range []host.Machine{host.Local{}, remote} {
		t.Run(m.Name(), func(t *testing.T) {
			c := qt.New(t)
			var got host.Response
			var err error
			grew := peak(t, func() {
				got, err = host.NetworkOf(m).Request(t.Context(), host.Request{
					Transfer: host.Transfer{URL: s.URL + "/sum"}, Method: "PUT", BodySource: &endless{limit: size}, MaxBody: 100,
				})
			})
			c.Assert(err, qt.IsNil)
			c.Assert(got.Headers["x-size"], qt.Equals, strconv.Itoa(size))
			t.Logf("the heap grew by %d KiB", grew>>10)
			c.Assert(grew < bound, qt.IsTrue, qt.Commentf("the heap grew by %d MiB", grew>>20))
		})
	}
}

func TestNetwork_Plan(t *testing.T) {
	needCurl(t)
	onEach(t, testPlan)
}

// testPlan compares a file with a digest and permissions, and checks that
// nothing was requested or changed.
func testPlan(t *testing.T, m host.Machine) {
	s, hits := server(t)
	dir := t.TempDir()
	write(t, dir+"/app", "release 1\n", 0o644)
	if err := os.Mkdir(dir+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("release 1\n"))
	digest := hex.EncodeToString(sum[:])
	other := strings.Repeat("0", 64)
	tests := []struct {
		name        string
		to, sha256  string
		permissions *int
		want        string // "true", "false" or "unknown"
		code        string
	}{
		{name: "a file that does not exist", to: dir + "/new", sha256: digest, want: "true"},
		{name: "a file that does not exist, without a digest", to: dir + "/new", want: "true"},
		{name: "the same digest", to: dir + "/app", sha256: digest, want: "false"},
		{name: "the same digest and permissions", to: dir + "/app", sha256: digest, permissions: new(0o644), want: "false"},
		{name: "other permissions", to: dir + "/app", sha256: digest, permissions: new(0o600), want: "true"},
		{name: "another digest", to: dir + "/app", sha256: other, want: "true"},
		{name: "no digest", to: dir + "/app", want: "unknown"},
		{name: "no directory", to: dir + "/missing/app", sha256: digest, code: diag.FileNotFound},
		{name: "a directory", to: dir + "/sub", sha256: digest, code: diag.WrongFileKind},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := host.NetworkOf(m).Plan(t.Context(), host.Download{
				Transfer: host.Transfer{URL: s.URL + "/file"}, To: tt.to, SHA256: tt.sha256, Permissions: tt.permissions,
			})
			c.Assert(code(err), qt.Equals, tt.code)
			if tt.code != "" {
				return
			}
			state := "unknown"
			if got != nil {
				state = strconv.FormatBool(*got)
			}
			c.Assert(state, qt.Equals, tt.want)
		})
	}
	c := qt.New(t)
	c.Assert(hits.Load(), qt.Equals, int64(0))
	entries, err := os.ReadDir(dir)
	c.Assert(err, qt.IsNil)
	c.Assert(len(entries), qt.Equals, 2)
	info, err := os.Stat(dir + "/app")
	c.Assert(err, qt.IsNil)
	c.Assert(info.Mode().Perm(), qt.Equals, os.FileMode(0o644))
}

// The configuration of curl, with the secrets, is never a file that a
// killed script could leave behind (spec/network.md, section 3).
func TestNetwork_ConfigurationNotOnDisk(t *testing.T) {
	needCurl(t)
	c := qt.New(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	password := "pa55word"
	secrets := []string{"s3cret", "t0k3n", password}
	var mu sync.Mutex
	var files, found []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// The transfer is under way: read every file that the script made.
		root, err := os.OpenRoot(tmp)
		if err != nil {
			return
		}
		defer root.Close()
		_ = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			data, _ := root.ReadFile(path)
			mu.Lock()
			defer mu.Unlock()
			files = append(files, path)
			for _, secret := range secrets {
				if strings.Contains(string(data), secret) {
					found = append(found, path+" holds "+secret)
				}
			}
			return nil
		})
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(s.Close)
	transfer := host.Transfer{URL: s.URL + "/?token=s3cret", Headers: map[string]string{"X-Token": "t0k3n"}, User: "me", Password: &password}
	_, err := host.NetworkOf(host.Local{}).Request(t.Context(), host.Request{Transfer: transfer, Method: "GET", MaxBody: 100})
	c.Assert(err, qt.IsNil)
	_, err = host.NetworkOf(host.Local{}).Download(t.Context(), host.Download{Transfer: transfer, To: tmp + "/app"})
	c.Assert(err, qt.IsNil)
	mu.Lock()
	defer mu.Unlock()
	c.Assert(files, qt.Not(qt.HasLen), 0) // the walk saw the private directories
	c.Assert(found, qt.HasLen, 0)
}
