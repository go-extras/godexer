package contract

import (
	"errors"
	"fmt"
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
