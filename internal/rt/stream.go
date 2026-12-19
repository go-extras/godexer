package rt

import "maps"

// Stream is a value of the type stream that refers to a file of a machine
// (network.md, section 10.1). It holds none of the bytes. A string or bytes
// in a place of the type stream stay what they are.
type Stream struct {
	File    string // the path of the file
	Session string // the name of the session of the machine; "local" for the engine's
	// Source is what the engine needs to read the file. It is nil in a
	// value that was read from a record or from the notation.
	Source any
}

// String is what a person sees in the place of the value.
func (s Stream) String() string { return "stream of " + s.File + " on " + s.Session }

// Bare returns the stream without its Source, as events and records show it.
func (s Stream) Bare() Stream { return Stream{File: s.File, Session: s.Session} }

// BareStreams returns a value whose streams have no Source. The value is
// copied only where it holds a stream.
func BareStreams(v any) any {
	out, _ := bare(v)
	return out
}

func bare(v any) (any, bool) {
	switch v := v.(type) {
	case Stream:
		return v.Bare(), true
	case []any:
		var out []any
		for i, el := range v {
			b, changed := bare(el)
			if changed && out == nil {
				out = append(make([]any, 0, len(v)), v[:i]...)
			}
			if out != nil {
				out = append(out, b)
			}
		}
		if out == nil {
			return v, false
		}
		return out, true
	case map[string]any:
		var out map[string]any
		for k, el := range v {
			b, changed := bare(el)
			if !changed {
				continue
			}
			if out == nil {
				out = maps.Clone(v)
			}
			out[k] = b
		}
		if out == nil {
			return v, false
		}
		return out, true
	}
	return v, false
}
