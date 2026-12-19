//go:build unix

package host_test

import (
	"context"
	"encoding/pem"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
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
	testRequest(t, host.Local{})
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
