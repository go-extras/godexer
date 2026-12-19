package validatecmd_test

import (
	"bytes"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/cmd/godexer/shared"
	validatecmd "github.com/go-extras/godexer/cmd/godexer/validate"
)

// TestExamples checks every .gdx file of the examples, so that they stay
// valid when the language changes.
func TestExamples(t *testing.T) {
	var files []string
	err := filepath.WalkDir("../../../example", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ".gdx") {
			files = append(files, path)
		}
		return err
	})
	qt.Assert(t, err, qt.IsNil)
	qt.Assert(t, files, qt.Not(qt.HasLen), 0)
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			c := qt.New(t)
			cmd := validatecmd.New(&shared.Context{}).Cmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetArgs([]string{path})
			c.Assert(cmd.Execute(), qt.IsNil)
			c.Assert(out.String(), qt.Equals, "Scenario is valid.\n")
		})
	}
}
