package gdx

import (
	"fmt"
	"time"

	"github.com/go-extras/godexer/internal/rt"
)

// Duration is a duration of GDX. Its text is the text form of GDX, such as
// "1m30s", in JSON too.
type Duration time.Duration

// MarshalText returns the text form.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(rt.Format(time.Duration(d))), nil
}

// UnmarshalText reads the text form.
func (d *Duration) UnmarshalText(text []byte) error {
	v, ok := rt.ParseDuration(string(text))
	if !ok {
		return fmt.Errorf("%q is not a valid duration", text)
	}
	*d = Duration(v)
	return nil
}
