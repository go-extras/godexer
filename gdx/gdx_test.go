//go:build unix

package gdx_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/gdx"
)

const scenario = `param name: string = "world"
param fail: bool = false

secret token: string

exec ["sh", "-c", "test -n \"$$TOKEN\" && echo hello $name"] as hello:
    description: "Greeting $name"
    env:
        TOKEN: token
    output: trim(result.stdout)

fail "asked to fail":
    when: fail

outputs:
    text: hello.output
`

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		files   gdx.Files
		args    string
		secrets map[string]string
		out     string
		log     string
		code    string // of a *gdx.Error
		at      string
		args2   bool // an error of the arguments
	}{
		{
			name: "defaults", files: gdx.Files{"main.gdx": scenario}, secrets: map[string]string{"token": "t"},
			out: `{"text":"hello world"}`, log: "- Greeting world ... done\n",
		},
		{
			name: "arguments", files: gdx.Files{"main.gdx": scenario}, args: `{"name": "Ann"}`,
			secrets: map[string]string{"token": "t"}, out: `{"text":"hello Ann"}`, log: "- Greeting Ann ... done\n",
		},
		{
			name: "failure", files: gdx.Files{"main.gdx": scenario}, args: `{"fail": true}`,
			secrets: map[string]string{"token": "t"}, log: "- Greeting world ... done\n- fail (main.gdx:12:1) ... failed (GDX5001)\n", code: "GDX5001", at: "main.gdx:12:1",
		},
		{
			name: "secret that the process rejects", files: gdx.Files{"main.gdx": scenario},
			secrets: map[string]string{"token": ""}, log: "- Greeting world ... failed (GDX5101)\n", code: "GDX5101", at: "main.gdx:6:1",
		},
		{name: "no output", files: gdx.Files{"main.gdx": "sleep 0s\n"}},
		{name: "missing secret", files: gdx.Files{"main.gdx": scenario}, args2: true},
		{name: "unknown argument", files: gdx.Files{"main.gdx": scenario}, args: `{"nme": "x"}`, args2: true},
		{name: "argument of a wrong type", files: gdx.Files{"main.gdx": scenario}, args: `{"name": 1}`, args2: true},
		{name: "not JSON", files: gdx.Files{"main.gdx": scenario}, args: `{`, args2: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			s, err := gdx.Load(tt.files, "main.gdx")
			c.Assert(err, qt.IsNil)
			var log bytes.Buffer
			var args []byte
			if tt.args != "" {
				args = []byte(tt.args)
			}
			out, err := s.Run(context.Background(), args, gdx.Options{Secrets: tt.secrets, Log: &log})
			c.Check(log.String(), qt.Equals, tt.log)
			switch {
			case tt.args2:
				c.Assert(err, qt.ErrorIs, gdx.ErrArguments)
			case tt.code != "":
				e, ok := errors.AsType[*gdx.Error](err)
				c.Assert(ok, qt.IsTrue, qt.Commentf("%v", err))
				c.Check(e.Code, qt.Equals, tt.code)
				c.Check(e.File+":"+itoa(e.Line)+":"+itoa(e.Column), qt.Equals, tt.at)
				c.Check(e.Error(), qt.Contains, tt.at+": error["+tt.code+"]")
			default:
				c.Assert(err, qt.IsNil)
				c.Check(string(out), qt.Equals, tt.out)
				c.Check(s.HasOutput(), qt.Equals, tt.out != "")
			}
		})
	}
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name  string
		files gdx.Files
		entry string
		err   string
	}{
		{name: "module", files: gdx.Files{"main.gdx": "import \"./lib/m.gdx\" as m\n\nm\n", "lib/m.gdx": "message \"hi\"\n"}, entry: "main.gdx"},
		{name: "errors", files: gdx.Files{"main.gdx": "mesage \"a\"\n"}, entry: "main.gdx", err: `(?s)main.gdx:1:1: error\[GDX2004\]: unknown operation "mesage".*`},
		{name: "no entry", files: gdx.Files{}, entry: "main.gdx", err: `failed to read scenario: file does not exist`},
		{name: "missing module", files: gdx.Files{"main.gdx": "import \"./m.gdx\" as m\n"}, entry: "main.gdx", err: `(?s).*GDX.*`},
		{name: "YAML form", files: gdx.Files{"main.yaml": "version: 2\nimports:\n  m: ./lib/m.gdx\nsteps:\n  - m:\n", "lib/m.gdx": "message \"hi\"\n"}, entry: "main.yaml"},
		{name: "errors in the YAML form", files: gdx.Files{"main.json": `{"version": 2, "steps": [{"mesage": "a"}]}`}, entry: "main.json", err: `(?s)main.json:1:28: error\[GDX2004\].*`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			_, err := gdx.Load(tt.files, tt.entry)
			if tt.err == "" {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
		})
	}
}

func TestLoadWith(t *testing.T) {
	const main = "resources:\n    app: bytes \"./app\"\n\noutput: len(resources.app)\n"
	app := strings.Repeat("x", 1000)
	tooLarge := `(?s)main.gdx:2:\d+: error\[GDX2107\].*`
	tests := []struct {
		name  string
		files fs.FS
		opts  gdx.LoadOptions
		err   string
	}{
		{
			// 16 MiB was the limit before; a built program is often larger.
			name:  "17 MiB with the defaults",
			files: fstest.MapFS{"main.gdx": {Data: []byte(main)}, "app": {Data: make([]byte, 17<<20)}},
		},
		{
			name:  "file at the limit",
			files: fstest.MapFS{"main.gdx": {Data: []byte(main)}, "app": {Data: []byte(app)}},
			opts:  gdx.LoadOptions{MaxFileSize: 1000},
		},
		{
			name:  "file over the limit",
			files: fstest.MapFS{"main.gdx": {Data: []byte(main)}, "app": {Data: []byte(app)}},
			opts:  gdx.LoadOptions{MaxFileSize: 999},
			err:   tooLarge,
		},
		{
			name:  "project over the limit",
			files: fstest.MapFS{"main.gdx": {Data: []byte(main)}, "app": {Data: []byte(app)}},
			opts:  gdx.LoadOptions{MaxProjectSize: 1000},
			err:   tooLarge,
		},
		{
			name:  "limit of files in memory",
			files: gdx.Files{"main.gdx": main, "app": app},
			opts:  gdx.LoadOptions{MaxFileSize: 999},
			err:   tooLarge,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			_, err := gdx.LoadWith(tt.files, "main.gdx", tt.opts)
			if tt.err == "" {
				c.Assert(err, qt.IsNil)
				return
			}
			c.Assert(err, qt.ErrorMatches, tt.err)
		})
	}
}

func TestFiles(t *testing.T) {
	c := qt.New(t)
	files := gdx.Files{"a.gdx": "text", "dir/b": ""}
	f, err := files.Open("a.gdx")
	c.Assert(err, qt.IsNil)
	info, err := f.Stat()
	c.Assert(err, qt.IsNil)
	c.Check(info.Name(), qt.Equals, "a.gdx")
	c.Check(info.Size(), qt.Equals, int64(4))
	c.Check(info.IsDir(), qt.IsFalse)
	c.Check(f.Close(), qt.IsNil)
	data, err := fs.ReadFile(files, "dir/b")
	c.Assert(err, qt.IsNil)
	c.Check(data, qt.HasLen, 0)
	_, err = files.Open("c")
	c.Check(err, qt.ErrorIs, fs.ErrNotExist)
	_, err = files.ReadFile("../a.gdx")
	c.Check(err, qt.ErrorIs, fs.ErrInvalid)
}

func TestDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		text string
	}{
		{0, `"0s"`},
		{90 * time.Second, `"1m30s"`},
		{1500 * time.Millisecond, `"1s500ms"`},
	}
	for _, tt := range tests {
		c := qt.New(t)
		data, err := json.Marshal(gdx.Duration(tt.d))
		c.Assert(err, qt.IsNil)
		c.Check(string(data), qt.Equals, tt.text)
		var back gdx.Duration
		c.Assert(json.Unmarshal(data, &back), qt.IsNil)
		c.Check(time.Duration(back), qt.Equals, tt.d)
	}
	var d gdx.Duration
	qt.Check(t, json.Unmarshal([]byte(`"5 seconds"`), &d), qt.ErrorMatches, `.*is not a valid duration`)
}

func TestRun_Resume(t *testing.T) {
	c := qt.New(t)
	t.Chdir(t.TempDir())
	s, err := gdx.Load(gdx.Files{"main.gdx": `exec ["sh", "-c", "echo first >> log"]

exec ["test", "-e", "ok"]

exec ["sh", "-c", "echo third >> log"]
`}, "main.gdx")
	c.Assert(err, qt.IsNil)
	var record []byte
	keep := func(data []byte) { record = data }
	_, err = s.Run(t.Context(), nil, gdx.Options{Record: keep})
	c.Assert(err, qt.Not(qt.IsNil))
	c.Assert(os.WriteFile("ok", nil, 0o600), qt.IsNil)

	failed := record
	_, err = s.Run(t.Context(), nil, gdx.Options{Resume: failed, Record: keep})
	c.Assert(err, qt.IsNil)
	log, err := os.ReadFile("log")
	c.Assert(err, qt.IsNil)
	c.Check(string(log), qt.Equals, "first\nthird\n")
	var rec struct {
		Resumes string `json:"resumes"`
		Status  string `json:"status"`
	}
	c.Assert(json.Unmarshal(record, &rec), qt.IsNil)
	c.Check(rec.Status, qt.Equals, "success")
	c.Check(rec.Resumes, qt.Not(qt.Equals), "")

	// A run that succeeded has nothing left.
	_, err = s.Run(t.Context(), nil, gdx.Options{Resume: record})
	c.Check(errors.Is(err, gdx.ErrRefused), qt.IsTrue)
	_, err = s.Run(t.Context(), []byte(`{}`), gdx.Options{Resume: []byte(`{"version": 7}`)})
	c.Check(errors.Is(err, gdx.ErrRefused), qt.IsTrue)
}
