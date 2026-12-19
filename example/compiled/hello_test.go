//go:build unix

package compiled_test

import (
	"bytes"
	"context"
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/example/compiled"
	"github.com/go-extras/godexer/gdx"
)

func TestHello(t *testing.T) {
	c := qt.New(t)
	greeting := "Hi"
	var log bytes.Buffer
	out, err := compiled.Hello(context.Background(), compiled.HelloParams{
		Names: []string{"Ann", "Bob"}, Greeting: &greeting,
	}, gdx.Options{Log: &log})
	c.Assert(err, qt.IsNil)
	c.Check(out, qt.DeepEquals, compiled.HelloOutput{Lines: []string{"Hi, Ann!", "Hi, Bob!"}, Count: 2})
	c.Check(log.String(), qt.Equals, "- Greeting Ann ... done\n- Greeting Bob ... done\n")
}
