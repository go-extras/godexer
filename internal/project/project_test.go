package project_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/project"
)

// firstError loads main.gdx and returns its first diagnostic, or nil.
func firstError(c *qt.C, load func() (*project.Scenario, error)) *diag.Diagnostic {
	_, err := load()
	if err == nil {
		return nil
	}
	e, ok := errors.AsType[*project.SourceError](err)
	c.Assert(ok, qt.IsTrue, qt.Commentf("%v", err))
	return &e.List[0]
}

func TestLoad_Size(t *testing.T) {
	full := strings.Repeat("x", project.MaxFileSize)
	tests := []struct {
		name  string
		files map[string]string
		code  string // "" if the scenario is accepted
		line  int
	}{
		{
			name: "file at the limit",
			files: map[string]string{
				"main.gdx": "resources:\n    a: text \"./a.raw\"\n\noutput: len(resources.a)\n",
				"a.raw":    full,
			},
		},
		{
			name: "file over the limit",
			files: map[string]string{
				"main.gdx": "resources:\n    a: text \"./a.raw\"\n\noutput: len(resources.a)\n",
				"a.raw":    full + "x",
			},
			code: diag.FileTooLarge, line: 2,
		},
		{
			name: "module over the limit",
			files: map[string]string{
				"main.gdx": "import \"./lib.gdx\" as lib\n\nlib\n",
				"lib.gdx":  "message \"x\"\n#" + full,
			},
			code: diag.FileTooLarge, line: 1,
		},
		{
			name: "project over the limit",
			files: map[string]string{
				"main.gdx": "resources:\n    a: text \"./a.raw\"\n    b: text \"./b.raw\"\n    c: text \"./c.raw\"\n    d: text \"./d.raw\"\n\noutput: len(resources.a)\n",
				"a.raw":    full, "b.raw": full, "c.raw": full, "d.raw": full,
			},
			code: diag.FileTooLarge, line: 5,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			files := fstest.MapFS{}
			for name, text := range tt.files {
				files[name] = &fstest.MapFile{Data: []byte(text)}
			}
			got := firstError(c, func() (*project.Scenario, error) { return project.Load(files, "main.gdx", nil) })
			if tt.code == "" {
				c.Assert(got, qt.IsNil)
				return
			}
			c.Assert(got, qt.IsNotNil)
			c.Assert(got.Code, qt.Equals, tt.code, qt.Commentf("%v", got))
			c.Assert(got.Span.File, qt.Equals, "main.gdx")
			c.Assert(got.Span.Start.Line, qt.Equals, tt.line)
		})
	}
}

func TestDir(t *testing.T) {
	big := strings.Repeat("x", project.MaxFileSize-1)
	tests := []struct {
		name  string
		files map[string]string // in the project
		links map[string]string // in the project, to a path relative to the project
		code  string            // "" if the scenario is accepted
		at    string            // the position of the error
	}{
		{
			name:  "link inside the project",
			files: map[string]string{"main.gdx": "import \"./lib.gdx\" as lib\n\nlib\n", "real/lib.gdx": "message \"x\"\n"},
			links: map[string]string{"lib.gdx": "real/lib.gdx"},
		},
		{
			name:  "module through a link out of the project",
			files: map[string]string{"main.gdx": "import \"./lib.gdx\" as lib\n\nlib\n"},
			links: map[string]string{"lib.gdx": "../outside/lib.gdx"},
			code:  diag.InvalidPath, at: "1:8",
		},
		{
			name:  "directory through a link out of the project",
			files: map[string]string{"main.gdx": "import \"./sub/lib.gdx\" as lib\n\nlib\n"},
			links: map[string]string{"sub": "../outside"},
			code:  diag.InvalidPath, at: "1:8",
		},
		{
			name:  "resource through a link out of the project",
			files: map[string]string{"main.gdx": "resources:\n    a: text \"./a.raw\"\n\noutput: resources.a\n"},
			links: map[string]string{"a.raw": "../outside/a.raw"},
			code:  diag.InvalidPath, at: "2:13",
		},
		{
			name: "file with several names counts once",
			files: map[string]string{
				"main.gdx": "resources:\n    a: text \"./a.raw\"\n    b: text \"./b.raw\"\n    c: text \"./c.raw\"\n" +
					"    d: text \"./d.raw\"\n    e: text \"./e.raw\"\n\noutput: len(resources.a)\n",
				"a.raw": big,
			},
			links: map[string]string{"b.raw": "a.raw", "c.raw": "a.raw", "d.raw": "a.raw", "e.raw": "a.raw"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			tmp := t.TempDir()
			root := filepath.Join(tmp, "project")
			outside := map[string]string{"outside/lib.gdx": "message \"x\"\n", "outside/a.raw": "x"}
			for name, text := range outside {
				write(c, filepath.Join(tmp, name), text)
			}
			for name, text := range tt.files {
				write(c, filepath.Join(root, name), text)
			}
			for name, target := range tt.links {
				link := filepath.Join(root, filepath.FromSlash(name))
				target, err := filepath.Rel(filepath.Dir(link), filepath.Join(root, filepath.FromSlash(target)))
				c.Assert(err, qt.IsNil)
				if err := os.Symlink(target, link); err != nil {
					t.Skipf("symbolic links are not available: %v", err)
				}
			}
			// The root is reached through a link too.
			via := filepath.Join(tmp, "via")
			if err := os.Symlink("project", via); err != nil {
				t.Skipf("symbolic links are not available: %v", err)
			}
			got := firstError(c, func() (*project.Scenario, error) {
				files, err := project.Dir(via)
				c.Assert(err, qt.IsNil)
				return project.Load(files, "main.gdx", nil)
			})
			if tt.code == "" {
				c.Assert(got, qt.IsNil)
				return
			}
			c.Assert(got, qt.IsNotNil)
			c.Assert(got.Code, qt.Equals, tt.code, qt.Commentf("%v", got))
			c.Assert(got.Span.File, qt.Equals, "main.gdx")
			c.Assert(got.Span.Start.String(), qt.Equals, tt.at)
		})
	}
}

func write(c *qt.C, path, text string) {
	c.Assert(os.MkdirAll(filepath.Dir(path), 0o755), qt.IsNil)
	c.Assert(os.WriteFile(path, []byte(text), 0o600), qt.IsNil)
}

// A backslash is part of a name, not a separator, on every system
// (spec/gdx.md, section 13.2). On Windows the name is refused.
func TestDir_Backslash(t *testing.T) {
	c := qt.New(t)
	root := t.TempDir()
	write(c, filepath.Join(root, "sub", "lib.gdx"), "message \"x\"\n")
	files, err := project.Dir(root)
	c.Assert(err, qt.IsNil)
	_, err = files.Open("sub/lib.gdx")
	c.Assert(err, qt.IsNil)
	_, err = files.Open(`sub\lib.gdx`)
	c.Assert(err, qt.IsNotNil)
}
