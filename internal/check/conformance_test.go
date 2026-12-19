package check_test

import (
	"testing"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
)

func TestConformance(t *testing.T) {
	name := func(c conformance.CheckCase) string { return c.Name }
	conformance.Run(t, "../../spec", "check", name, func(t *testing.T, c conformance.CheckCase) {
		_, diags := check.Check(conformance.Entry, c.Read)
		switch {
		case c.Error == nil && len(diags) > 0:
			t.Error(diags)
		case c.Error != nil && len(diags) == 0:
			t.Errorf("accepted, want %s at %s", c.Error.Code, c.Error.At)
		case c.Error != nil:
			c.Error.Expect(t, diags[0])
		}
	})
}
