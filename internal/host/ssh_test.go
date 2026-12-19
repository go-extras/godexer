//go:build unix

package host_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	qt "github.com/frankban/quicktest"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
	"github.com/go-extras/godexer/internal/sshtest"
)

// with returns settings with some values changed. A nil value removes one.
func with(base, changes map[string]any) map[string]any {
	out := maps.Clone(base)
	for k, v := range changes {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = v
	}
	return out
}

// knownLine returns a line of a file of known hosts for a server.
func knownLine(t *testing.T, s *sshtest.Server, key string) string {
	t.Helper()
	parsed, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	addr := net.JoinHostPort(s.Host, strconv.FormatInt(s.Port, 10))
	return knownhosts.Line([]string{addr}, parsed) + "\n"
}

func TestSSH_Open(t *testing.T) {
	signer, identity := sshtest.NewKey(t)
	lockedSigner, locked := sshtest.NewKey(t, "phrase")
	_, other := sshtest.NewKey(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open", Keys: []string{
		string(ssh.MarshalAuthorizedKey(signer.PublicKey())), string(ssh.MarshalAuthorizedKey(lockedSigner.PublicKey())),
	}})
	stranger := sshtest.Start(t, sshtest.Options{})
	dir := t.TempDir()
	write(t, dir+"/known", knownLine(t, server, server.Key), 0o600)
	write(t, dir+"/wrong", knownLine(t, server, stranger.Key), 0o600)
	write(t, dir+"/revoked", "@revoked "+knownLine(t, server, server.Key), 0o600)
	base := login(server)

	tests := []struct {
		name    string
		changes map[string]any
		code    string
	}{
		{"password", nil, ""},
		{"wrong password", map[string]any{"password": "closed"}, diag.AuthenticationFailed},
		{"key", map[string]any{"password": nil, "identity": identity}, ""},
		{"key that is not accepted", map[string]any{"password": nil, "identity": other}, diag.AuthenticationFailed},
		{"key that is not accepted, then the password", map[string]any{"identity": other}, ""},
		{"key that is no key", map[string]any{"identity": "text"}, diag.AuthenticationFailed},
		{"key with a passphrase", map[string]any{"password": nil, "identity": locked, "passphrase": "phrase"}, ""},
		{"key without its passphrase", map[string]any{"password": nil, "identity": locked}, diag.AuthenticationFailed},
		{"key with a wrong passphrase", map[string]any{"password": nil, "identity": locked, "passphrase": "x"}, diag.AuthenticationFailed},
		{"other host key", map[string]any{"hostKey": stranger.Key}, diag.HostKeyRejected},
		{"host key that is no key", map[string]any{"hostKey": "text"}, diag.HostKeyRejected},
		{"known host", map[string]any{"hostKey": nil, "knownHosts": dir + "/known"}, ""},
		{"unknown host", map[string]any{"hostKey": nil, "knownHosts": dir + "/none"}, diag.HostKeyRejected},
		{"host with another key", map[string]any{"hostKey": nil, "knownHosts": dir + "/wrong"}, diag.HostKeyRejected},
		{"host with another key, verify new", map[string]any{"hostKey": nil, "knownHosts": dir + "/wrong", "verify": "new"}, diag.HostKeyRejected},
		{"revoked key", map[string]any{"hostKey": nil, "knownHosts": dir + "/revoked", "verify": "new"}, diag.HostKeyRejected},
		{"no server", map[string]any{"port": closedPort(t)}, diag.HostUnreachable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, err := host.Open(t.Context(), host.Settings{Type: "ssh", Values: with(base, tt.changes)})
			if m != nil {
				defer m.Close()
			}
			qt.Assert(t, code(err), qt.Equals, tt.code, qt.Commentf("%v", err))
		})
	}
}

func closedPort(t *testing.T) int64 {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := int64(l.Addr().(*net.TCPAddr).Port) //nolint:forcetypeassert // it is a TCP listener
	_ = l.Close()
	return port
}

// A machine that accepts the connection but never answers is unreachable
// after connectTimeout.
func TestSSH_ConnectTimeout(t *testing.T) {
	c := qt.New(t)
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	c.Assert(err, qt.IsNil)
	defer l.Close()
	var held []net.Conn
	var mu sync.Mutex
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range held {
			_ = conn.Close()
		}
	}()
	values := map[string]any{
		"host": "127.0.0.1", "port": int64(l.Addr().(*net.TCPAddr).Port), "user": "me", "password": "x", //nolint:forcetypeassert // TCP
		"hostKey": sshtest.Start(t, sshtest.Options{}).Key, "connectTimeout": 200 * time.Millisecond,
	}
	start := time.Now()
	_, err = host.Open(t.Context(), host.Settings{Type: "ssh", Values: values})
	c.Assert(code(err), qt.Equals, diag.HostUnreachable)
	c.Assert(time.Since(start) < 5*time.Second, qt.IsTrue)
}

// verify: "new" adds a machine to the file of known hosts, and then it is
// known.
func TestSSH_LearnHostKey(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	file := t.TempDir() + "/ssh/known_hosts"
	values := with(login(server), map[string]any{"hostKey": nil, "knownHosts": file})
	_, err := host.Open(t.Context(), host.Settings{Type: "ssh", Values: values})
	c.Assert(code(err), qt.Equals, diag.HostKeyRejected)

	m := open(t, host.Settings{Type: "ssh", Values: with(values, map[string]any{"verify": "new"})})
	c.Assert(m.Close(), qt.IsNil)
	data, err := os.ReadFile(file)
	c.Assert(err, qt.IsNil)
	c.Assert(string(data), qt.Equals, knownLine(t, server, server.Key))
	info, err := os.Stat(file)
	c.Assert(err, qt.IsNil)
	c.Assert(info.Mode().Perm(), qt.Equals, os.FileMode(0o600))

	open(t, host.Settings{Type: "ssh", Values: values})
}

func TestSSH_Agent(t *testing.T) {
	c := qt.New(t)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	c.Assert(err, qt.IsNil)
	agentSigner, err := ssh.NewSignerFromKey(key)
	c.Assert(err, qt.IsNil)
	server := sshtest.Start(t, sshtest.Options{Keys: []string{string(ssh.MarshalAuthorizedKey(agentSigner.PublicKey()))}})
	keyring := agent.NewKeyring()
	c.Assert(keyring.Add(agent.AddedKey{PrivateKey: key}), qt.IsNil)
	dir, err := os.MkdirTemp("", "gdx") // a socket path has a short limit
	c.Assert(err, qt.IsNil)
	defer os.RemoveAll(dir)
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", dir+"/agent")
	c.Assert(err, qt.IsNil)
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_ = agent.ServeAgent(keyring, conn)
			}()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", dir+"/agent")
	values := with(login(server), map[string]any{"password": nil, "agent": true})
	m := open(t, host.Settings{Type: "ssh", Values: values})
	out, err := m.Exec(t.Context(), host.Process{Args: []string{"echo", "hi"}})
	c.Assert(err, qt.IsNil)
	c.Assert(out.Stdout, qt.Equals, "hi\n")

	t.Setenv("SSH_AUTH_SOCK", dir+"/none")
	_, err = host.Open(t.Context(), host.Settings{Type: "ssh", Values: values})
	c.Assert(code(err), qt.Equals, diag.AuthenticationFailed)
}

func TestSSH_LostConnection(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	m := open(t, host.Settings{Type: "ssh", Values: login(server)})
	go func() {
		time.Sleep(300 * time.Millisecond)
		server.Cut()
	}()
	out, err := m.Exec(t.Context(), host.Process{Args: []string{"sh", "-c", "echo started; sleep 10"}})
	c.Assert(code(err), qt.Equals, diag.ConnectionLost)
	c.Assert(out.Stdout, qt.Equals, "started\n")
	c.Assert(out.Code, qt.IsNil)
	for end := time.Now().Add(5 * time.Second); m.Alive() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	c.Assert(m.Alive(), qt.IsFalse)

	// The next operation did not reach the machine.
	_, err = m.Exec(t.Context(), host.Process{Args: []string{"true"}})
	c.Assert(code(err), qt.Equals, diag.HostUnreachable)
}

func TestSSH_KeepAlive(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	values := with(login(server), map[string]any{"keepAlive": 50 * time.Millisecond})
	m := open(t, host.Settings{Type: "ssh", Values: values})
	time.Sleep(300 * time.Millisecond)
	c.Assert(m.Alive(), qt.IsTrue) // the machine answers
	server.Freeze()
	for end := time.Now().Add(5 * time.Second); m.Alive() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	c.Assert(m.Alive(), qt.IsFalse)
}

func TestSSH_Canceled(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	m := open(t, host.Settings{Type: "ssh", Values: login(server)})
	ctx, cancel := context.WithTimeoutCause(t.Context(), 300*time.Millisecond, errors.New("enough"))
	defer cancel()
	start := time.Now()
	out, err := m.Exec(ctx, host.Process{Args: []string{"sh", "-c", "echo a; sleep 30"}})
	c.Assert(err, qt.ErrorMatches, "enough")
	c.Assert(out.Stdout, qt.Equals, "a\n")
	c.Assert(time.Since(start) < 5*time.Second, qt.IsTrue)
	c.Assert(m.Alive(), qt.IsTrue)
}

// A canceled program ends on the machine, also when the session is closed
// at once after the cancellation, as the engine does at the end of a run.
func TestSSH_CanceledProgramEnds(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open"})
	m := open(t, host.Settings{Type: "ssh", Values: login(server)})
	pidFile := filepath.Join(t.TempDir(), "pid")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		for !exists(pidFile) {
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
	}()
	_, err := m.Exec(ctx, host.Process{Args: []string{"sh", "-c", `echo $$ > "$0.tmp" && mv "$0.tmp" "$0" && exec sleep 30`, pidFile}})
	c.Assert(err, qt.ErrorIs, context.Canceled)
	c.Assert(m.Close(), qt.IsNil)

	data, err := os.ReadFile(pidFile)
	c.Assert(err, qt.IsNil)
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	c.Assert(err, qt.IsNil)
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			c.Fatalf("the program %d still runs", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// A server that allows one command at a time makes the others wait.
func TestSSH_SessionLimit(t *testing.T) {
	c := qt.New(t)
	server := sshtest.Start(t, sshtest.Options{Password: "open", MaxSessions: 1})
	m := open(t, host.Settings{Type: "ssh", Values: login(server)})
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			out, err := m.Exec(t.Context(), host.Process{Args: []string{"sh", "-c", "sleep 0.1; echo " + strconv.Itoa(i)}})
			if err == nil && out.Stdout != strconv.Itoa(i)+"\n" {
				err = errors.New("output " + out.Stdout)
			}
			errs[i] = err
		})
	}
	wg.Wait()
	for _, err := range errs {
		c.Assert(err, qt.IsNil)
	}
	c.Assert(server.Logins(), qt.Equals, 1)
}

func TestSSH_Via(t *testing.T) {
	c := qt.New(t)
	jump := sshtest.Start(t, sshtest.Options{Password: "open"})
	target := sshtest.Start(t, sshtest.Options{Password: "open"})
	through := open(t, host.Settings{Type: "ssh", Values: login(jump)})
	m := open(t, host.Settings{Type: "ssh", Values: login(target), Via: through})
	out, err := m.Exec(t.Context(), host.Process{Args: []string{"echo", "hi"}})
	c.Assert(err, qt.IsNil)
	c.Assert(out.Stdout, qt.Equals, "hi\n")
	c.Assert(target.Logins(), qt.Equals, 1)
	c.Assert(strings.HasPrefix(m.Name(), "me@127.0.0.1:"), qt.IsTrue)
}

// Values of the environment that are no names of the shell reach the
// program through "env", unless they are sensitive.
func TestSSH_Environment(t *testing.T) {
	home := t.TempDir()
	write(t, home+"/marker", "", 0o644)
	if err := os.Mkdir(home+"/sub", 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, home+"/sub/inner", "", 0o644)
	server := sshtest.Start(t, sshtest.Options{Password: "open", Dir: home})
	m := open(t, host.Settings{Type: "ssh", Values: login(server)})
	tests := []struct {
		name   string
		p      host.Process
		stdout string
		code   string
	}{
		{"plain", host.Process{Args: []string{"sh", "-c", `printf %s "$A"`}, Env: map[string]string{"A": "it's $x"}}, "it's $x", ""},
		{"no name of the shell", host.Process{Args: []string{"printenv", "A.B"}, Env: map[string]string{"A.B": "1"}}, "1\n", ""},
		{"no name of the shell, sensitive", host.Process{
			Args: []string{"true"}, Env: map[string]string{"A.B": "1"}, Private: true,
		}, "", diag.NoPrivateDelivery},
		{"home directory", host.Process{Args: []string{"ls"}}, "marker\nsub\n", ""},
		{"directory relative to home", host.Process{Args: []string{"ls"}, Dir: "sub"}, "inner\n", ""},
		{"directory that is missing", host.Process{Args: []string{"ls"}, Dir: "nope"}, "", diag.StartFailed},
		{"input with the mark", host.Process{Args: []string{"cat"}, Stdin: "gdx-x ok\nrest"}, "gdx-x ok\nrest", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := m.Exec(t.Context(), tt.p)
			qt.Assert(t, code(err), qt.Equals, tt.code, qt.Commentf("%v", err))
			qt.Assert(t, out.Stdout, qt.Equals, tt.stdout)
		})
	}
}

func TestSudo(t *testing.T) {
	sshtest.Sudo(t, "swordfish")
	tests := []struct {
		name     string
		password string
		open     string // the code of the failure to open
		exec     string // the code of the failure of an operation
	}{
		{"password", "swordfish", "", ""},
		{"wrong password", "fish", diag.ElevationFailed, ""},
		{"no password", "", "", diag.ElevationFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			values := map[string]any{"user": "root"}
			if tt.password != "" {
				values["password"] = tt.password
			}
			m, err := host.Open(t.Context(), host.Settings{Type: "sudo", Values: values, Via: host.Local{}})
			c.Assert(code(err), qt.Equals, tt.open)
			if err != nil {
				return
			}
			c.Assert(m.Name(), qt.Equals, "root on local")
			_, err = m.Exec(t.Context(), host.Process{Args: []string{"true"}})
			c.Assert(code(err), qt.Equals, tt.exec)
		})
	}
}
