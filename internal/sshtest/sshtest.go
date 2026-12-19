// Package sshtest has an SSH server for tests. It runs the commands that it
// gets on the machine of the test, as the user who runs the test.
package sshtest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"

	"golang.org/x/crypto/ssh"
)

// Server is an SSH server on a port of the loopback interface.
type Server struct {
	Host string
	Port int64
	// Key is the public key of the server as a line of authorized_keys.
	Key string

	config   *ssh.ServerConfig
	options  Options
	listener net.Listener
	ctx      context.Context //nolint:containedctx // it ends the programs with the server

	mu     sync.Mutex
	conns  []net.Conn
	logins int
	open   int
	frozen chan struct{} // closed when the server reads again; nil if it reads
}

// Options says what a server accepts.
type Options struct {
	Password string   // "" for no password
	Keys     []string // the accepted keys, as lines of authorized_keys
	Dir      string   // the home directory of the user
	// MaxSessions is the number of commands that one connection can run at
	// the same time, or 0 for any.
	MaxSessions int
}

// Start starts a server that ends with the test.
func Start(t testing.TB, o Options) *Server {
	t.Helper()
	signer, _ := NewKey(t)
	s := &Server{options: o, ctx: t.Context(), Key: string(ssh.MarshalAuthorizedKey(signer.PublicKey())), config: &ssh.ServerConfig{}}
	if o.Password != "" {
		s.config.PasswordCallback = func(_ ssh.ConnMetadata, got []byte) (*ssh.Permissions, error) {
			if string(got) != o.Password {
				return nil, errRefused
			}
			return nil, nil
		}
	}
	if o.Keys != nil {
		s.config.PublicKeyCallback = func(_ ssh.ConnMetadata, got ssh.PublicKey) (*ssh.Permissions, error) {
			if !slices.Contains(o.Keys, string(ssh.MarshalAuthorizedKey(got))) {
				return nil, errRefused
			}
			return nil, nil
		}
	}
	s.config.AddHostKey(signer)
	var err error
	if s.listener, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(s.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	s.Host = host
	if s.Port, err = strconv.ParseInt(port, 10, 64); err != nil {
		t.Fatal(err)
	}
	var serving sync.WaitGroup
	serving.Go(s.serve)
	t.Cleanup(func() {
		_ = s.listener.Close()
		s.Cut()
		serving.Wait()
	})
	return s
}

var errRefused = errors.New("not accepted")

// NewKey returns a key and its text in the format of OpenSSH, locked with
// the passphrase if there is one.
func NewKey(t testing.TB, passphrase ...string) (signer ssh.Signer, text string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if signer, err = ssh.NewSignerFromKey(key); err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if len(passphrase) > 0 {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, "", []byte(passphrase[0]))
	}
	if err != nil {
		t.Fatal(err)
	}
	return signer, string(pem.EncodeToMemory(block))
}

// Logins returns how many connections logged in.
func (s *Server) Logins() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins
}

// Freeze stops reading from the connections that are open, as a machine that
// has vanished from the network. Close ends it.
func (s *Server) Freeze() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.frozen == nil {
		s.frozen = make(chan struct{})
	}
}

// gate is a connection that the server can stop reading from.
type gate struct {
	net.Conn
	server *Server
}

func (g gate) Read(b []byte) (int, error) {
	g.server.mu.Lock()
	frozen := g.server.frozen
	g.server.mu.Unlock()
	if frozen != nil {
		<-frozen
	}
	return g.Conn.Read(b)
}

// Cut ends all connections without a word.
func (s *Server) Cut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.conns {
		_ = c.Close()
	}
	s.conns = nil
	if s.frozen != nil {
		close(s.frozen)
		s.frozen = nil
	}
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		go s.connection(gate{conn, s})
	}
}

func (s *Server) connection(conn net.Conn) {
	_, channels, requests, err := ssh.NewServerConn(conn, s.config)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.logins++
	s.mu.Unlock()
	go ssh.DiscardRequests(requests)
	for c := range channels {
		switch c.ChannelType() {
		case "session":
			go s.session(c)
		case "direct-tcpip":
			go s.forward(c)
		default:
			_ = c.Reject(ssh.UnknownChannelType, "not supported")
		}
	}
}

// forward connects a channel with an address.
func (s *Server) forward(c ssh.NewChannel) {
	var to struct {
		Host     string
		Port     uint32
		From     string
		FromPort uint32
	}
	if err := ssh.Unmarshal(c.ExtraData(), &to); err != nil {
		_ = c.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	conn, err := (&net.Dialer{}).DialContext(s.ctx, "tcp", net.JoinHostPort(to.Host, strconv.FormatUint(uint64(to.Port), 10)))
	if err != nil {
		_ = c.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	defer conn.Close()
	channel, requests, err := c.Accept()
	if err != nil {
		return
	}
	defer channel.Close()
	go ssh.DiscardRequests(requests)
	go func() { _, _ = io.Copy(conn, channel) }()
	_, _ = io.Copy(channel, conn)
}

// enter counts a session, and refuses it if there are too many.
func (s *Server) enter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.options.MaxSessions > 0 && s.open >= s.options.MaxSessions {
		return false
	}
	s.open++
	return true
}

func (s *Server) session(c ssh.NewChannel) {
	if !s.enter() {
		_ = c.Reject(ssh.ResourceShortage, "too many sessions")
		return
	}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.open--
	}()
	channel, requests, err := c.Accept()
	if err != nil {
		return
	}
	defer channel.Close()
	var cmd *exec.Cmd
	ended := make(chan error, 1)
	for {
		select {
		case err := <-ended:
			report(channel, err)
			return
		case r, ok := <-requests:
			if !ok { // the client has left
				return
			}
			var arg struct{ Text string }
			_ = ssh.Unmarshal(r.Payload, &arg)
			switch {
			case r.Type == "exec" && cmd == nil:
				cmd = exec.CommandContext(s.ctx, "sh", "-c", arg.Text) //nolint:gosec // the test wants to run it
				cmd.Dir, cmd.Stdout, cmd.Stderr = s.options.Dir, channel, channel.Stderr()
				in, _ := cmd.StdinPipe()
				err := cmd.Start()
				_ = r.Reply(err == nil, nil)
				if err != nil {
					return
				}
				go func() {
					_, _ = io.Copy(in, channel)
					_ = in.Close()
				}()
				go func() { ended <- cmd.Wait() }()
			case r.Type == "signal" && cmd != nil && arg.Text == string(ssh.SIGTERM):
				_ = cmd.Process.Signal(syscall.SIGTERM)
			default:
				_ = r.Reply(false, nil)
			}
		}
	}
}

// report tells the client how a command ended.
func report(c ssh.Channel, err error) {
	if err == nil {
		_, _ = c.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{}))
		return
	}
	failed, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return
	}
	if code := failed.ExitCode(); code >= 0 {
		_, _ = c.SendRequest("exit-status", false, ssh.Marshal(struct{ Code uint32 }{uint32(code)})) //nolint:gosec // it is small
		return
	}
	name := "KILL"
	if status, ok := failed.Sys().(syscall.WaitStatus); ok && status.Signal() == syscall.SIGTERM {
		name = "TERM"
	}
	_, _ = c.SendRequest("exit-signal", false, ssh.Marshal(struct {
		Signal     string
		CoreDumped bool
		Message    string
		Language   string
	}{Signal: name}))
}

// Sudo puts a program "sudo" into PATH that runs everything as the same
// user. If password is not "", it asks for it.
func Sudo(t testing.TB, password string) {
	t.Helper()
	dir := t.TempDir()
	const script = `#!/bin/sh
ask=
while [ $# -gt 0 ]; do
case $1 in
-n) ;;
-S) ask=1;;
-p) shift;;
-u) shift;;
--) shift; break;;
*) echo "sudo: unknown option $1" >&2; exit 1;;
esac
shift
done
if [ -n "$FAKE_SUDO_PASSWORD" ]; then
[ -n "$ask" ] || { echo "sudo: a password is required" >&2; exit 1; }
IFS= read -r got
[ "$got" = "$FAKE_SUDO_PASSWORD" ] || { echo "Sorry, try again." >&2; echo "sudo: no password was provided" >&2; exit 1; }
fi
exec "$@"
`
	if err := os.WriteFile(dir+"/sudo", []byte(script), 0o700); err != nil { //nolint:gosec // it is a program
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	if setter, ok := t.(interface{ Setenv(key, value string) }); ok {
		setter.Setenv("PATH", dir+":"+path)
		setter.Setenv("FAKE_SUDO_PASSWORD", password)
	}
}
