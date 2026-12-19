package host

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/go-extras/godexer/diag"
)

// remote is a machine that is reached over SSH (sessions.md, section 4.2).
type remote struct {
	posix
	client *ssh.Client
	name   string
	gone   chan struct{} // closed when the connection has ended

	mu    sync.Mutex
	count int           // of the channels that are open
	freed chan struct{} // closed when one of them ends
}

// errNotSent is the cause of a lost connection if the operation did not reach
// the machine.
var errNotSent = errors.New("the connection was lost before the operation started")

func openSSH(ctx context.Context, s Settings) (Machine, error) {
	user, port := setting[string](s, "user"), setting[int64](s, "port")
	addr := net.JoinHostPort(setting[string](s, "host"), strconv.FormatInt(port, 10))
	methods, done, err := logins(s)
	if err != nil {
		return nil, err
	}
	defer done()
	keys, err := hostKeys(s, addr)
	if err != nil {
		return nil, err
	}
	out := &remote{name: user + "@" + addr, gone: make(chan struct{}), freed: make(chan struct{})}
	if port == 22 {
		out.name = user + "@" + setting[string](s, "host")
	}

	limit := setting[time.Duration](s, "connectTimeout")
	dialing, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out.client, err = connect(dialing, s.Via, addr, &ssh.ClientConfig{
		User: user, Auth: methods, HostKeyCallback: keys.check, HostKeyAlgorithms: keys.algorithms,
	})
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return nil, context.Cause(ctx)
	case dialing.Err() != nil:
		return nil, &Error{Code: diag.HostUnreachable, Msg: fmt.Sprintf("%s did not answer within %s", addr, limit)}
	case keys.err != nil:
		return nil, keys.err
	default:
		return nil, loginError(err)
	}

	out.posix = posix{run: out.exec, refused: noShell}
	go func() {
		_ = out.client.Wait() // it always returns an error
		close(out.gone)
	}()
	if every := setting[time.Duration](s, "keepAlive"); every > 0 {
		go out.watch(every)
	}
	return out, nil
}

// connect opens the connection, through another machine if via is set.
func connect(ctx context.Context, via Machine, addr string, config *ssh.ClientConfig) (*ssh.Client, error) {
	dial := (&net.Dialer{}).DialContext
	if via, ok := via.(*remote); ok {
		dial = via.client.DialContext
	}
	conn, err := dial(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	// A connection through another machine has no deadlines.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	c, channels, requests, err := ssh.NewClientConn(conn, addr, config)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, channels, requests), nil
}

// loginError finds out why a connection could not be used.
func loginError(err error) error {
	code, msg := diag.HostUnreachable, err.Error()
	// The package ssh has no type for these errors. The second text is that
	// of a server that gives up after too many keys.
	if strings.Contains(msg, "unable to authenticate") || strings.Contains(strings.ToLower(msg), "authentication failures") {
		code, msg = diag.AuthenticationFailed, "the machine did not accept the user: "+strings.TrimPrefix(msg, "ssh: handshake failed: ")
	}
	return &Error{Code: code, Msg: msg}
}

// logins returns the ways to log in, in the order of sessions.md, section
// 4.2. done ends the use of the agent.
func logins(s Settings) (methods []ssh.AuthMethod, done func(), err error) {
	done = func() {}
	signers := make([]ssh.Signer, 0)
	if identity := setting[string](s, "identity"); identity != "" {
		signer, err := parseIdentity(identity, setting[string](s, "passphrase"))
		if err != nil {
			return nil, nil, err
		}
		signers = append(signers, signer)
	}
	if setting[bool](s, "agent") {
		// "agent: true" asks for the agent of the environment.
		conn, err := net.Dial("unix", os.Getenv("SSH_AUTH_SOCK")) //nolint:gosec,noctx // the socket of the agent is local
		if err == nil {
			done = func() { _ = conn.Close() }
			var more []ssh.Signer
			more, err = agent.NewClient(conn).Signers()
			signers = append(signers, more...)
		}
		// Another way to log in can still work.
		if err != nil && len(signers) == 0 && setting[string](s, "password") == "" {
			done()
			return nil, nil, &Error{Code: diag.AuthenticationFailed, Msg: "the SSH agent cannot be used: " + err.Error()}
		}
	}
	// All keys are one method: the package ssh uses every method once.
	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeys(signers...))
	}
	if password := setting[string](s, "password"); password != "" {
		methods = append(methods, ssh.Password(password))
	}
	return methods, done, nil
}

func parseIdentity(text, passphrase string) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey([]byte(text))
	if _, locked := errors.AsType[*ssh.PassphraseMissingError](err); locked && passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(text), []byte(passphrase))
	}
	if err != nil {
		return nil, &Error{Code: diag.AuthenticationFailed, Msg: "the private key cannot be used: " + err.Error()}
	}
	return signer, nil
}

// ---------------------------------------------------------------------------

// Name implements Machine.
func (m *remote) Name() string { return m.name }

// Alive implements Machine.
func (m *remote) Alive() bool {
	select {
	case <-m.gone:
		return false
	default:
		return true
	}
}

// Close implements Machine.
func (m *remote) Close() error {
	if !m.Alive() {
		return nil
	}
	return m.client.Close()
}

// watch asks the machine from time to time whether it is there, and ends the
// connection if three times in a row it does not answer.
func (m *remote) watch(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	answered := make(chan struct{}, 1)
	for missed := 0; ; {
		select {
		case <-m.gone:
			return
		case <-answered:
			missed = 0
		case <-ticker.C:
			if missed++; missed > 3 {
				_ = m.client.Close()
				return
			}
			if missed == 1 {
				go func() {
					// Every answer counts, also that the request is unknown.
					if _, _, err := m.client.SendRequest("keepalive@openssh.com", true, nil); err == nil {
						answered <- struct{}{}
					}
				}()
			}
		}
	}
}

// channel opens a channel for one command. Servers have a limit for their
// number, so if one is refused it waits for another one to end. The server
// can count a channel a little longer than the client, so a refusal without
// other channels is tried again a few times.
func (m *remote) channel() (*ssh.Session, error) {
	for try := 1; ; try++ {
		m.mu.Lock()
		freed := m.freed
		m.mu.Unlock()
		s, err := m.client.NewSession()
		m.mu.Lock()
		if err == nil {
			m.count++
			m.mu.Unlock()
			return s, nil
		}
		others := m.count > 0
		m.mu.Unlock()
		if _, refused := errors.AsType[*ssh.OpenChannelError](err); !refused || !others && try > 5 {
			return nil, err
		}
		var later <-chan time.Time
		if !others {
			later = time.After(time.Duration(try) * 50 * time.Millisecond)
		}
		select {
		case <-freed:
		case <-later:
		case <-m.gone:
			return nil, errNotSent
		}
	}
}

// release says that a channel of channel has ended.
func (m *remote) release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.count--
	close(m.freed)
	m.freed = make(chan struct{})
}

// command is a program that runs on the machine.
type command struct {
	stdout, stderr buffer
	output         io.Writer         // gets the standard output if it is not nil
	input          *watched          // the input of the program
	started        chan *ssh.Session // gets the channel of the program
	ended          chan error
}

// exec runs a program. The user's shell there splits the command line, so
// every argument is in quotes. "exec" lets the program replace that shell:
// some shells would wait for it, and report a signal as an exit code.
func (m *remote) exec(ctx context.Context, args []string, input io.Reader, output io.Writer) (Exit, error) {
	words := []string{"exec"}
	for _, arg := range args {
		words = append(words, quote(arg))
	}
	c := &command{started: make(chan *ssh.Session, 1), ended: make(chan error, 1), output: output, input: &watched{r: input}}
	go func() { c.ended <- m.start(c, strings.Join(words, " ")) }()

	var err error
	select {
	case err = <-c.ended:
	case <-m.gone:
		// What arrived before the loss is still being read.
		select {
		case err = <-c.ended:
		case <-time.After(stopGrace):
			err = &ssh.ExitMissingError{}
		}
	case <-ctx.Done():
		// The request to end the program is sent before the operation is
		// given up: a session that is closed right after it would drop it.
		// The program itself is not awaited (sessions.md, section 5.1).
		stopped := make(chan struct{})
		go func() { c.stop(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(stopGrace): // the machine does not read
		}
		return Exit{Stdout: c.stdout.text(), Stderr: c.stderr.text()}, context.Cause(ctx)
	}
	out := Exit{Stdout: c.stdout.text(), Stderr: c.stderr.text()}
	failed, _ := errors.AsType[*ssh.ExitError](err)
	switch {
	case c.input.failure() != nil:
		out.Started = true // the caller learns why from the error
		return out, c.input.failure()
	case err == nil:
		out.Code = new(0)
		return out, nil
	case failed != nil && failed.Signal() == "":
		out.Code = new(failed.ExitStatus())
		return out, nil
	case failed != nil:
		return out, &Error{Code: diag.EndedBySignal, Msg: "the program was ended by the signal " + failed.Signal()}
	case errors.Is(err, errNotSent):
		return out, &Error{Code: diag.HostUnreachable, Msg: err.Error()}
	}
	if refused, ok := errors.AsType[*ssh.OpenChannelError](err); ok {
		return out, &Error{Code: diag.StartFailed, Msg: "the machine does not let the user run a command: " + refused.Error()}
	}
	return out, &Error{Code: diag.ConnectionLost, Msg: "the connection to " + m.name + " was lost"}
}

func (m *remote) start(c *command, line string) error {
	s, err := m.channel()
	if err != nil {
		if _, refused := errors.AsType[*ssh.OpenChannelError](err); !refused {
			err = errNotSent
		}
		return err
	}
	defer m.release()
	defer func() { _ = s.Close() }()
	in, err := s.StdinPipe()
	if err != nil {
		return err
	}
	s.Stdout, s.Stderr = &c.stdout, &c.stderr
	if c.output != nil {
		s.Stdout = c.output
	}
	if err := s.Start(line); err != nil {
		return err
	}
	c.started <- s // a signal before the start would reach no program
	go func() {
		_, _ = io.Copy(in, c.input) // the program can end without reading it
		if c.input.failure() != nil {
			// A program that got a part of its input is ended. The signal
			// goes first: the end of the input could let it finish.
			_ = s.Signal(ssh.SIGTERM)
			_ = s.Close()
		}
		_ = in.Close()
	}()
	return s.Wait()
}

// stop asks the machine to end the program, and gives it up. It returns when
// the request is sent, or when the program has ended or did not start.
func (c *command) stop() {
	select {
	case s := <-c.started:
		_ = s.Signal(ssh.SIGTERM)
		_ = s.Close()
	case <-c.ended:
	}
}

func noShell(raw Exit) error {
	return &Error{
		Code: diag.StartFailed,
		Msg:  "the machine did not run sh: " + cmp.Or(lastLine(Decode(raw.Stderr)), lastLine(Decode(raw.Stdout)), "it gave no reason"),
	}
}
