package host

import (
	"cmp"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/go-extras/godexer/diag"
)

// hostKeyCheck decides whether a machine is the expected one (sessions.md,
// section 4.2).
type hostKeyCheck struct {
	addr       string
	file       string        // of known hosts
	key        ssh.PublicKey // the only key to accept, or nil
	learn      bool          // accept a machine that the file does not mention
	algorithms []string      // the kinds of keys to ask the machine for
	err        error         // why the key was rejected
}

// keyAlgorithms has the kinds of host keys in the order of their preference.
// Certificates are not used.
var keyAlgorithms = []string{
	ssh.KeyAlgoED25519, ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256,
}

// algorithmsOf returns the algorithms that a kind of key can be used with.
func algorithmsOf(key ssh.PublicKey) []string {
	if key.Type() == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256}
	}
	return []string{key.Type()}
}

func rejected(format string, args ...any) error {
	return &Error{Code: diag.HostKeyRejected, Msg: fmt.Sprintf(format, args...)}
}

func hostKeys(s Settings, addr string) (*hostKeyCheck, error) {
	out := &hostKeyCheck{addr: addr, learn: setting[string](s, "verify") == "new"}
	if text := setting[string](s, "hostKey"); text != "" {
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(text))
		if err != nil {
			return nil, rejected(`"hostKey" is not a public key`)
		}
		out.key, out.algorithms = key, algorithmsOf(key)
		return out, nil
	}
	if out.file = setting[string](s, "knownHosts"); out.file == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, rejected("no file of known hosts: %v", err)
		}
		out.file = filepath.Join(home, ".ssh", "known_hosts")
	}
	// A machine can have several keys. Ask for one that the file has.
	nobody, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil, err
	}
	known, err := out.known(nobody)
	if err != nil {
		return nil, err
	}
	if known == nil && !out.learn {
		return nil, rejected("%s is not in %s", knownhosts.Normalize(addr), out.file)
	}
	out.algorithms = keyAlgorithms
	if known != nil {
		out.algorithms = slices.DeleteFunc(slices.Clone(keyAlgorithms), func(name string) bool {
			return !slices.ContainsFunc(known, func(k knownhosts.KnownKey) bool { return slices.Contains(algorithmsOf(k.Key), name) })
		})
	}
	return out, nil
}

// errSame says that the file has exactly the key in question.
var errSame = errors.New("known")

// known returns the keys that the file has for the machine, and errSame if
// key is one of them.
func (c *hostKeyCheck) known(key ssh.PublicKey) ([]knownhosts.KnownKey, error) {
	find, err := knownhosts.New(c.file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, rejected("the file of known hosts cannot be used: %v", err)
	}
	err = find(c.addr, &net.TCPAddr{}, key)
	if err == nil {
		return nil, errSame
	}
	if differs, ok := errors.AsType[*knownhosts.KeyError](err); ok {
		return c.plain(differs.Want)
	}
	if _, ok := errors.AsType[*knownhosts.RevokedError](err); ok {
		return nil, rejected("the key of %s is marked as revoked in %s", c.addr, c.file)
	}
	return nil, rejected("%v", err)
}

// plain returns the entries that are not for certificate authorities.
func (c *hostKeyCheck) plain(keys []knownhosts.KnownKey) ([]knownhosts.KnownKey, error) {
	text, err := os.ReadFile(c.file)
	if err != nil {
		return nil, rejected("the file of known hosts cannot be used: %v", err)
	}
	lines := strings.Split(string(text), "\n")
	var out []knownhosts.KnownKey
	for _, k := range keys {
		if k.Line > len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[k.Line-1]), "@cert-authority") {
			out = append(out, k)
		}
	}
	return out, nil
}

// learning is held while a machine is added to a file of known hosts.
var learning sync.Mutex

// check is an ssh.HostKeyCallback. It keeps the error, because the package
// ssh returns only its text.
func (c *hostKeyCheck) check(_ string, _ net.Addr, key ssh.PublicKey) error {
	c.err = c.accept(key)
	return c.err
}

func (c *hostKeyCheck) accept(key ssh.PublicKey) error {
	fingerprint := key.Type() + " " + ssh.FingerprintSHA256(key)
	if c.key != nil {
		if string(c.key.Marshal()) != string(key.Marshal()) {
			return rejected("the key of %s is %s, not the one of %q", c.addr, fingerprint, "hostKey")
		}
		return nil
	}
	learning.Lock()
	defer learning.Unlock()
	known, err := c.known(key)
	switch {
	case errors.Is(err, errSame):
		return nil
	case err != nil:
		return err
	case known != nil:
		return rejected("the key of %s is %s, which differs from line %d of %s", c.addr, fingerprint, known[0].Line, c.file)
	case !c.learn:
		return rejected("%s is not in %s", knownhosts.Normalize(c.addr), c.file)
	}
	if err := c.add(key); err != nil {
		return rejected("the key of %s cannot be added to the file of known hosts: %v", c.addr, err)
	}
	return nil
}

// add writes a line at the end of the file.
func (c *hostKeyCheck) add(key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(c.file), 0o700); err != nil {
		return err
	}
	old, err := os.ReadFile(c.file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	line := knownhosts.Line([]string{c.addr}, key) + "\n"
	if len(old) > 0 && !strings.HasSuffix(string(old), "\n") {
		line = "\n" + line
	}
	f, err := os.OpenFile(c.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	return cmp.Or(err, f.Close())
}
