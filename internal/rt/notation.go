package rt

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/go-extras/godexer/internal/types"
)

// Notation converts a value to the form that data files use for typed values
// (portability.md, section 16). The result consists of the types of a decoded
// JSON document.
func Notation(v any, t types.Type) any {
	one := func(key, text string) any { return map[string]any{key: text} }
	switch v := v.(type) {
	case missing:
		return map[string]any{"$missing": true}
	case redacted, notKept: // a record holds neither (command-line.md, "History")
		return map[string]any{"$redacted": true}
	case unknownValue:
		return map[string]any{"$unknown": true}
	case int64:
		if v > 1<<53-1 || v < -(1<<53-1) {
			return one("$int", Format(v))
		}
	case float64:
		return one("$float", Format(v))
	case time.Duration:
		return one("$duration", Format(v))
	case time.Time:
		return one("$datetime", Format(v))
	case []byte:
		return one("$bytes", base64.StdEncoding.EncodeToString(v))
	case Stream: // never its bytes (network.md, section 10.5)
		return map[string]any{"$stream": map[string]any{"file": v.File, "session": v.Session}}
	case []any:
		out := make([]any, len(v))
		for i, e := range entries(v, t) {
			out[i] = Notation(e.value, e.t)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for _, e := range entries(v, t) {
			key := e.key
			if t.Kind == types.Record && strings.HasPrefix(key, "$") {
				key = "$" + key
			}
			out[key] = Notation(e.value, e.t)
		}
		if t.Kind == types.Record {
			return out
		}
		return map[string]any{"$map": out}
	}
	return v
}

var notations = map[string]types.Kind{
	"$int": types.Int, "$float": types.Float, "$duration": types.Duration, "$datetime": types.Datetime,
}

// markers are the keys that an object with one key cannot have as a record.
var markers = map[string]bool{
	"$int": true, "$float": true, "$duration": true, "$datetime": true, "$bytes": true,
	"$map": true, "$missing": true, "$redacted": true, "$unknown": true, "$stream": true,
}

// FromNotation reads the form that Notation writes. A record becomes a map
// with the fields that are present.
func FromNotation(v any) (any, error) {
	switch v := v.(type) {
	case int:
		return int64(v), nil
	case float64:
		return nil, fmt.Errorf("the number %v must be written as $float", v)
	case []any:
		out := make([]any, len(v))
		for i, el := range v {
			x, err := FromNotation(el)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return out, nil
	case map[string]any:
		for k, el := range v {
			if len(v) == 1 && markers[k] {
				return fromNotation(k, el)
			}
		}
		return notationFields(v)
	}
	return v, nil
}

func fromNotation(key string, v any) (any, error) {
	if k, ok := notations[key]; ok {
		return Parse(str(v), k)
	}
	switch key {
	case "$bytes":
		return base64.StdEncoding.DecodeString(str(v))
	case "$missing":
		return Missing, nil
	case "$redacted":
		return Redacted, nil
	case "$unknown":
		return Unknown, nil
	case "$stream":
		fields := dict(v)
		file, _ := fields["file"].(string)
		session, _ := fields["session"].(string)
		return Stream{File: file, Session: session}, nil
	case "$map":
		out := make(map[string]any)
		for k, el := range dict(v) {
			x, err := FromNotation(el)
			if err != nil {
				return nil, err
			}
			out[k] = x
		}
		return out, nil
	}
	return nil, fmt.Errorf("a value written as %s cannot be read", key)
}

func notationFields(m map[string]any) (any, error) {
	out := make(map[string]any, len(m))
	for k, el := range m {
		x, err := FromNotation(el)
		if err != nil {
			return nil, err
		}
		out[strings.TrimPrefix(k, "$")] = x
	}
	return out, nil
}
