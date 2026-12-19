package contract

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/go-extras/godexer/internal/types"
)

// Policy is a setting of how an operation is executed (execution.md,
// section 3.1).
type Policy struct {
	Name string
	Type types.Type
	// Condition marks a policy that judges the result of a try.
	Condition bool
	// Module marks a policy that a module invocation can have too.
	Module bool
	check  func(v any) error
}

// Check tests a value against the limits of the policy.
func (p *Policy) Check(v any) error {
	if v == nil || p.check == nil {
		return nil
	}
	return p.check(v)
}

// Categories are the kinds of failures that "retryOn" names (execution.md,
// section 3.2).
var Categories = []string{"connection", "execution", "timeout", "decode"}

var policies = []*Policy{
	{Name: "timeout", Type: types.Of(types.Duration).OrNull(), Module: true, check: func(v any) error {
		if d, _ := v.(time.Duration); d <= 0 {
			return errors.New("the duration must be above 0s")
		}
		return nil
	}},
	{Name: "attempts", Type: types.Of(types.Int), check: AtLeastOne},
	{Name: "delay", Type: types.Of(types.Duration), check: notNegative},
	{Name: "backoff", Type: types.Of(types.String), check: oneOf("constant", "exponential")},
	{Name: "maxDelay", Type: types.Of(types.Duration).OrNull(), check: notNegative},
	{Name: "allowFail", Type: types.Of(types.Bool), Module: true},
	{Name: "recovery", Type: types.Of(types.String), check: oneOf("fail", "retry", "reconcile")},
	{Name: "retryOn", Type: types.ListOf(types.Of(types.String)), check: func(v any) error {
		list, _ := v.([]any)
		for _, el := range list {
			if err := oneOf(Categories...)(el); err != nil {
				return err
			}
		}
		return nil
	}},
	{Name: "changedWhen", Type: types.Of(types.Bool), Condition: true},
	{Name: "failedWhen", Type: types.Of(types.Bool), Condition: true},
}

// FindPolicy returns the policy with a name, or nil.
func FindPolicy(name string) *Policy {
	for _, p := range policies {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// PolicyNames returns the names of all policies.
func PolicyNames() []string {
	out := make([]string, len(policies))
	for i, p := range policies {
		out[i] = p.Name
	}
	return out
}

// AtLeastOne is the limit of "attempts", "concurrency" and "maxFailures".
func AtLeastOne(v any) error {
	if n, _ := v.(int64); n < 1 {
		return fmt.Errorf("%d is less than 1", n)
	}
	return nil
}

func notNegative(v any) error {
	if d, _ := v.(time.Duration); d < 0 {
		return errors.New("the duration is negative")
	}
	return nil
}

func oneOf(words ...string) func(any) error {
	return func(v any) error {
		if s, _ := v.(string); !slices.Contains(words, s) {
			return fmt.Errorf("expected one of %s, found %q", strings.Join(words, ", "), v)
		}
		return nil
	}
}
