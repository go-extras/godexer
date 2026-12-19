package check_test

import (
	"reflect"
	"testing"

	"github.com/go-extras/godexer/internal/check"
	"github.com/go-extras/godexer/internal/conformance"
)

// TestConformance_YAML checks the projects of the yaml stage, and checks
// both forms of every other case: if the GDX text is a valid program, the
// YAML source gives the same plan (spec/yaml.md, section 12).
func TestConformance_YAML(t *testing.T) {
	compared := 0
	name := func(c conformance.YAMLCase) string { return c.Name }
	conformance.Run(t, "../../spec", "yaml", name, func(t *testing.T, c conformance.YAMLCase) {
		switch {
		case c.Files != nil:
			project(t, c)
		case c.GDX != nil:
			want, diags := check.Check(conformance.GDXEntry, c.ReadGDX)
			if diags.HasErrors() {
				return // a fragment that is not a program
			}
			got, diags := check.Check(conformance.YAMLEntry, c.Read)
			if diags.HasErrors() {
				t.Fatalf("the GDX text is valid, the YAML source is not: %v", diags)
			}
			conformance.Erase(got, conformance.YAMLEntry)
			conformance.Erase(want, conformance.GDXEntry)
			if !reflect.DeepEqual(got, want) {
				t.Error("the two forms give different plans")
			}
			compared++
		}
	})
	if compared < 10 {
		t.Errorf("only %d cases compare the plans of both forms", compared)
	}
}

func project(t *testing.T, c conformance.YAMLCase) {
	_, diags := check.Check(c.Entry(), c.Read)
	switch {
	case c.Error == nil && diags.HasErrors():
		t.Error(diags)
	case c.Error != nil && len(diags) == 0:
		t.Errorf("accepted, want %s at %s", c.Error.Code, c.Error.At)
	case c.Error != nil:
		c.Error.ExpectIn(t, diags[0], c.Entry())
	case !c.OK:
		t.Error(`a project case has "ok" or "error"`)
	}
}
