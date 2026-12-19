package syntax_test

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/go-extras/godexer/internal/conformance"
	"github.com/go-extras/godexer/syntax"
)

// TestConformance_YAML reads the source of every case of the yaml stage and
// compares its tree with the tree of its GDX text (spec/yaml.md, section 12).
func TestConformance_YAML(t *testing.T) {
	name := func(c conformance.YAMLCase) string { return c.Name }
	conformance.Run(t, "../spec", "yaml", name, func(t *testing.T, c conformance.YAMLCase) {
		if c.Files != nil {
			return // a project: the check stage reads it
		}
		tree, diags := syntax.ParseYAML(conformance.YAMLEntry, c.Source)
		if c.Error != nil {
			if len(diags) == 0 {
				t.Fatalf("accepted, want %s at %s", c.Error.Code, c.Error.At)
			}
			c.Error.ExpectIn(t, diags[0], conformance.YAMLEntry)
			return
		}
		if len(diags) > 0 {
			t.Fatal(diags)
		}
		if c.GDX == nil {
			t.Fatal("the case has neither gdx nor error")
		}
		want, diags := syntax.Parse(conformance.GDXEntry, *c.GDX)
		if len(diags) > 0 {
			t.Fatalf("the GDX text of the case: %v", diags)
		}
		if formatted, _ := syntax.Format(conformance.GDXEntry, *c.GDX); formatted != *c.GDX {
			t.Errorf("the GDX text of the case is not canonical; it is\n%s", formatted)
		}
		conformance.Erase(tree, conformance.YAMLEntry)
		conformance.Erase(want, conformance.GDXEntry)
		if !reflect.DeepEqual(tree, want) {
			t.Errorf("the trees differ\nYAML: %s\nGDX:  %s", dump(tree), dump(want))
		}
	})
}

// TestSpecYAMLExamples reads every YAML scenario that the specification
// shows.
func TestSpecYAMLExamples(t *testing.T) {
	count := 0
	for _, file := range []string{"../spec/yaml.md", "../spec/gdx.md", "../README.md"} {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var block []string
		inside := false
		for i, line := range strings.Split(string(text), "\n") {
			switch {
			case line == "```yaml":
				inside, block = true, nil
			case line == "```" && inside:
				inside = false
				src, ok := example(strings.Join(block, "\n")+"\n", strings.HasSuffix(file, "yaml.md"))
				if !ok {
					continue
				}
				count++
				if _, diags := syntax.ParseYAML("main.yaml", src); len(diags) > 0 {
					t.Errorf("%s, the example above line %d: %v", file, i+1, diags)
				}
			case inside:
				block = append(block, line)
			}
		}
	}
	if count < 30 {
		t.Errorf("found %d examples", count)
	}
}

// documentKeys start the examples that are a part of a document.
var documentKeys = []string{
	"description:", "imports:", "params:", "secrets:", "requiredSessions:", "types:", "resources:", "sessions:",
	"defaults:", "handlers:", "traits:", "templates:", "tests:", "steps:", "outputs:",
}

// example returns an example as a document. If parts is set, a part of a
// document gets the key "version", and steps get the key "steps". Other
// examples are not scenarios.
func example(src string, parts bool) (string, bool) {
	switch {
	case strings.HasPrefix(src, "version: 2\n"):
		return src, true
	case !parts:
		return "", false
	case strings.HasPrefix(src, "- "):
		return "version: 2\nsteps:\n" + regexp.MustCompile(`(?m)^(.)`).ReplaceAllString(src, "  $1"), true
	}
	for _, k := range documentKeys {
		if strings.HasPrefix(src, k) {
			return "version: 2\n" + src, true
		}
	}
	return "", false
}
