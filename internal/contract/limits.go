package contract

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/go-extras/godexer/internal/rt"
)

// Check tests the value of an argument against the limits of the contract
// and the rules of operations.md, section 2. It does not look at the fields
// of a record, which have limits of their own.
func (a *CommandArg) Check(v any) error {
	if v == nil || v == rt.Missing {
		return nil
	}
	switch {
	case a.min != nil && rt.Compare(v, a.min) < 0:
		return fmt.Errorf("%s is less than %s", rt.Format(v), rt.Format(a.min))
	case a.max != nil && rt.Compare(v, a.max) > 0:
		return fmt.Errorf("%s is more than %s", rt.Format(v), rt.Format(a.max))
	}
	switch v := v.(type) {
	case string:
		if a.Enum != nil && !slices.Contains(a.Enum, v) {
			return fmt.Errorf("expected one of %s, found %q", strings.Join(a.Enum, ", "), v)
		}
	case []any:
		if len(v) < a.MinItems {
			return fmt.Errorf("a list of %d or more elements is needed", a.MinItems)
		}
	}
	if a.rule != nil {
		return a.rule(v)
	}
	return nil
}

// rules has the limits that a contract cannot state, by the names of the
// operation and the argument.
var rules = map[string]func(v any) error{
	"exec cmd": func(v any) error {
		list, _ := v.([]any)
		for i, el := range list {
			if i == 0 && el == "" {
				return errors.New("the name of the program is empty")
			}
			if err := checkText(el); err != nil {
				return err
			}
		}
		return nil
	},
	"exec env":     checkEnv,
	"exec workdir": checkPath,
	"sh shell": func(v any) error {
		if v == "" {
			return errors.New("the name of the shell is empty")
		}
		return checkText(v)
	},
	"sh script":  checkText,
	"sh env":     checkEnv,
	"sh workdir": checkPath,
}

func checkEnv(v any) error {
	env, _ := v.(map[string]any)
	for name, el := range env {
		if name == "" || strings.Contains(name, "=") {
			return fmt.Errorf("%q is no name of a variable", name)
		}
		if err := errors.Join(checkText(name), checkText(el)); err != nil {
			return err
		}
	}
	return nil
}

func checkPath(v any) error {
	if v == "" {
		return errors.New("the path is empty")
	}
	return checkText(v)
}

func checkText(v any) error {
	if s, _ := v.(string); strings.Contains(s, "\x00") {
		return errors.New("the text contains the character U+0000")
	}
	return nil
}

// networkRules has the rules of the operations of godexer/http
// (network.md, sections 4 and 7).
func networkRules() map[string]func(v any) error {
	web := checkURL("http", "https")
	files := checkURL("http", "https", "ftp", "ftps", "sftp")
	out := map[string]func(v any) error{
		"http.download url":    files,
		"http.upload to":       files,
		"http.download sha256": checkDigest,
		"http.download to":     checkPath,
	}
	for _, name := range []string{"get", "post", "put", "patch", "delete", "check", "download", "upload"} {
		name = "http." + name
		if out[name+" url"] == nil && name != "http.upload" {
			out[name+" url"] = web
		}
		out[name+" headers"] = checkHeaders
		out[name+" user"] = checkUser
		out[name+" ca"] = checkText
	}
	return out
}

// checkURL accepts an absolute URL with a server and one of the schemes.
func checkURL(schemes ...string) func(v any) error {
	return func(v any) error {
		s, _ := v.(string)
		u, err := url.Parse(s)
		switch {
		case err != nil || strings.ContainsAny(s, "\x00\r\n"):
			return errors.New("the URL is not valid")
		case !slices.Contains(schemes, strings.ToLower(u.Scheme)):
			return fmt.Errorf("the URL needs one of the schemes %s", strings.Join(schemes, ", "))
		case u.Host == "":
			return errors.New("the URL names no server")
		}
		return nil
	}
}

// checkHeaders accepts names that HTTP allows and values without a line
// break.
func checkHeaders(v any) error {
	headers, _ := v.(map[string]any)
	for name, value := range headers {
		if name == "" || strings.IndexFunc(name, func(r rune) bool { return !tokenChar(r) }) >= 0 {
			return fmt.Errorf("%q is no name of a header", name)
		}
		if s, _ := value.(string); strings.ContainsAny(s, "\x00\r\n") {
			return fmt.Errorf("the value of the header %s has a line break or U+0000", name)
		}
	}
	return nil
}

// tokenChar reports whether a character can be part of a token of HTTP.
func tokenChar(r rune) bool {
	return r < 0x7f && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
		strings.ContainsRune("!#$%&'*+-.^_`|~", r))
}

func checkUser(v any) error {
	if s, _ := v.(string); strings.Contains(s, ":") {
		return errors.New("the user name contains a colon")
	}
	return checkText(v)
}

func checkDigest(v any) error {
	s, _ := v.(string)
	if len(s) != 64 || strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEF", r) }) >= 0 {
		return errors.New("a SHA-256 digest has 64 hexadecimal digits")
	}
	return nil
}
