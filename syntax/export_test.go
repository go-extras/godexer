package syntax

import "github.com/go-extras/godexer/diag"

// ParseProperties parses src as the properties of a command, a group, an
// include, a slot or a template. The specification shows many of them
// without the line that they belong to.
func ParseProperties(src string) diag.List {
	var last diag.List
	for _, head := range []string{"x:\n", "group \"g\":\n", "include \"g\":\n", "embed \"g\":\n", "slot s:\n", "template t:\n", "handler h:\n"} {
		if _, last = Parse("spec", head+indent(src)); len(last) == 0 {
			return nil
		}
	}
	return last
}

func indent(src string) string {
	out := ""
	for _, line := range splitLines(src) {
		if line != "" {
			out += "    " + line
		}
		out += "\n"
	}
	return out
}

func splitLines(s string) []string {
	var out []string
	from := 0
	for i := range len(s) {
		if s[i] == '\n' {
			out = append(out, s[from:i])
			from = i + 1
		}
	}
	return out
}
