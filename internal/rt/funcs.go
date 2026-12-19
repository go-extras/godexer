package rt

import (
	"fmt"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

// function implements a standard function. The checker guarantees the number
// and the types of the arguments: one for every argument of the contract,
// with defaults filled in, and then the variadic ones. t holds the type
// arguments.
type function func(args []any, t []types.Type) (any, error)

// Call calls a standard function. The functions "default" and "render" are
// not here: they do not evaluate all arguments.
func Call(name string, args []any, t []types.Type) (any, error) {
	f, ok := functions[name]
	if !ok {
		return nil, fault(diag.UnknownFunction, "the function "+name+" is not implemented")
	}
	return f(args, t)
}

// Implemented reports whether a standard function exists.
func Implemented(name string) bool {
	_, ok := functions[name]
	return ok
}

// The contracts guarantee the types, so these helpers do not fail.

func str(v any) string          { s, _ := v.(string); return s }
func integer(v any) int64       { n, _ := v.(int64); return n }
func list(v any) []any          { l, _ := v.([]any); return l }
func dict(v any) map[string]any { m, _ := v.(map[string]any); return m }

// pure adapts a function that cannot fail.
func pure[T any](f func(a []any) T) function {
	return func(a []any, _ []types.Type) (any, error) { return f(a), nil }
}

// partial adapts a function that can fail.
func partial[T any](f func(a []any) (T, error)) function {
	return func(a []any, _ []types.Type) (any, error) {
		v, err := f(a)
		if err != nil {
			return nil, err
		}
		return v, nil
	}
}

// matching adapts a function with a text and a pattern.
func matching(f func(p *Pattern, a []any) (any, error)) function {
	return func(a []any, _ []types.Type) (any, error) {
		p, err := CompilePattern(str(a[1]))
		if err != nil {
			return nil, err
		}
		return f(p, a)
	}
}

var functions = map[string]function{
	"trim":       pure(func(a []any) string { return strings.Trim(str(a[0]), "\t\n\f\r ") }),
	"lower":      pure(func(a []any) string { return strings.Map(lower, str(a[0])) }),
	"upper":      pure(func(a []any) string { return strings.Map(upper, str(a[0])) }),
	"startsWith": pure(func(a []any) bool { return strings.HasPrefix(str(a[0]), str(a[1])) }),
	"endsWith":   pure(func(a []any) bool { return strings.HasSuffix(str(a[0]), str(a[1])) }),
	"contains":   pure(func(a []any) bool { return strings.Contains(str(a[0]), str(a[1])) }),
	"lines":      pure(func(a []any) []any { return lines(str(a[0])) }),
	"split": partial(func(a []any) ([]any, error) {
		if str(a[1]) == "" {
			return nil, fault(diag.InvalidArgument, "the separator is empty")
		}
		return anys(strings.Split(str(a[0]), str(a[1]))), nil
	}),
	"replace": partial(func(a []any) (string, error) {
		if str(a[1]) == "" {
			return "", fault(diag.InvalidArgument, "the text to replace is empty")
		}
		return strings.ReplaceAll(str(a[0]), str(a[1]), str(a[2])), nil
	}),
	"join": pure(func(a []any) string {
		parts := make([]string, len(list(a[0])))
		for i, v := range list(a[0]) {
			parts[i] = str(v)
		}
		return strings.Join(parts, str(a[1]))
	}),

	"regex.matches": matching(func(p *Pattern, a []any) (any, error) { return p.re.MatchString(str(a[0])), nil }),
	"regex.find": matching(func(p *Pattern, a []any) (any, error) {
		if m := p.re.FindStringSubmatchIndex(str(a[0])); m != nil {
			return groups(str(a[0]), m), nil
		}
		return Missing, nil
	}),
	"regex.findAll": matching(func(p *Pattern, a []any) (any, error) {
		out := make([]any, 0)
		for _, m := range p.matches(str(a[0])) {
			out = append(out, groups(str(a[0]), m))
		}
		return out, nil
	}),
	"regex.replace": matching(func(p *Pattern, a []any) (any, error) { return p.replace(str(a[0]), str(a[2])) }),
	"regex.split":   matching(func(p *Pattern, a []any) (any, error) { return p.split(str(a[0])), nil }),
	"regex.escape":  pure(func(a []any) string { return escapePattern(str(a[0])) }),

	"len": pure(length),
	"at": pure(func(a []any) any {
		v, err := Index(a[0], a[1])
		if err != nil {
			return Missing
		}
		return v
	}),
	"first":   pure(func(a []any) any { return element(list(a[0]), 0) }),
	"last":    pure(func(a []any) any { return element(list(a[0]), len(list(a[0]))-1) }),
	"flatten": pure(flatten),
	"unique":  pure(unique),
	"reverse": pure(func(a []any) []any {
		out := slices.Clone(list(a[0]))
		slices.Reverse(out)
		return out
	}),
	"take": partial(func(a []any) ([]any, error) {
		n, err := count(a, 0)
		return list(a[0])[:n], err
	}),
	"drop": partial(func(a []any) ([]any, error) {
		n, err := count(a, 0)
		return list(a[0])[n:], err
	}),
	"chunk": partial(chunk),

	"keys": pure(func(a []any) []any { return anys(SortedKeys(dict(a[0]))) }),
	"values": pure(func(a []any) []any {
		out := make([]any, 0)
		for _, k := range SortedKeys(dict(a[0])) {
			out = append(out, dict(a[0])[k])
		}
		return out
	}),
	"merge": pure(merge),
	"pick": pure(func(a []any) map[string]any {
		out := make(map[string]any)
		for _, k := range list(a[1]) {
			if v, ok := dict(a[0])[str(k)]; ok {
				out[str(k)] = v
			}
		}
		return out
	}),
	"omit": pure(func(a []any) map[string]any {
		out := maps.Clone(dict(a[0]))
		for _, k := range list(a[1]) {
			delete(out, str(k))
		}
		return out
	}),
	"emptyMap": pure(func([]any) map[string]any { return make(map[string]any) }),

	"sort": pure(func(a []any) []any {
		out := slices.Clone(list(a[0]))
		slices.SortStableFunc(out, Compare)
		return out
	}),
	"sortBy": sortBy,
	"min":    partial(func(a []any) (any, error) { return extreme(a, -1) }),
	"max":    partial(func(a []any) (any, error) { return extreme(a, 1) }),
	"floor":  partial(func(a []any) (int64, error) { return whole(a, math.Floor) }),
	"ceil":   partial(func(a []any) (int64, error) { return whole(a, math.Ceil) }),
	"round":  partial(func(a []any) (int64, error) { return whole(a, math.Round) }),

	"parse":   func(a []any, t []types.Type) (any, error) { return Parse(str(a[0]), t[0].Kind) },
	"convert": func(a []any, t []types.Type) (any, error) { return Convert(a[0], t[0]) },
	"bind":    func(a []any, t []types.Type) (any, error) { return Bind(a[0], t[0], "") },

	"json":        toJSON,
	"yaml":        toYAML,
	"json.decode": decode(decodeJSON),
	"yaml.decode": decode(decodeYAML),

	"quote.gdx": pure(func(a []any) string { return quoteGDX(str(a[0])) }),
	"quote.sh": partial(func(a []any) (string, error) {
		if strings.ContainsRune(str(a[0]), 0) {
			return "", fault(diag.InvalidArgument, "the text contains U+0000")
		}
		return "'" + strings.ReplaceAll(str(a[0]), "'", `'\''`) + "'", nil
	}),
	"escape.html": pure(func(a []any) string { return htmlEscapes.Replace(str(a[0])) }),
	"escape.xml":  pure(func(a []any) string { return xmlEscapes.Replace(str(a[0])) }),
	"escape.url":  pure(func(a []any) string { return escapeURL(str(a[0])) }),

	"version.lt": version(func(c int) bool { return c < 0 }),
	"version.le": version(func(c int) bool { return c <= 0 }),
	"version.eq": version(func(c int) bool { return c == 0 }),
	"version.ge": version(func(c int) bool { return c >= 0 }),
	"version.gt": version(func(c int) bool { return c > 0 }),

	"expose": pure(func(a []any) any { return a[0] }),
}

func lower(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return swapCase(c)
	}
	return c
}

func upper(c rune) rune {
	if c >= 'a' && c <= 'z' {
		return swapCase(c)
	}
	return c
}

func anys(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func lines(s string) []any {
	parts := strings.Split(s, "\n")
	for i := range len(parts) - 1 {
		parts[i] = strings.TrimSuffix(parts[i], "\r")
	}
	if parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return anys(parts)
}

func length(a []any) int64 {
	switch v := a[0].(type) {
	case string:
		return int64(utf8.RuneCountInString(v))
	case []byte:
		return int64(len(v))
	case map[string]any:
		return int64(len(v))
	}
	return int64(len(list(a[0])))
}

func element(l []any, i int) any {
	if i < 0 || i >= len(l) {
		return Missing
	}
	return l[i]
}

func flatten(a []any) []any {
	out := make([]any, 0)
	for _, v := range list(a[0]) {
		out = append(out, list(v)...)
	}
	return out
}

func unique(a []any) []any {
	out := make([]any, 0)
	for _, v := range list(a[0]) {
		if !Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// count returns the second argument, limited to the length of the list.
func count(a []any, least int64) (int, error) {
	n := integer(a[1])
	if n < least {
		return 0, fault(diag.InvalidArgument, formatInt(n)+" is less than "+formatInt(least))
	}
	return int(min(n, int64(len(list(a[0]))))), nil
}

func chunk(a []any) ([]any, error) {
	if _, err := count(a, 1); err != nil {
		return nil, err
	}
	l, out := list(a[0]), make([]any, 0)
	for len(l) > 0 {
		n := int(min(integer(a[1]), int64(len(l))))
		out = append(out, l[:n:n])
		l = l[n:]
	}
	return out, nil
}

func merge(a []any) map[string]any {
	out := make(map[string]any)
	for _, m := range a {
		maps.Copy(out, dict(m))
	}
	return out
}

func sortBy(a []any, t []types.Type) (any, error) {
	name := str(a[1])
	f, ok := t[0].Field(name)
	if !ok || f.Optional || !f.Type.Satisfies("ordered") {
		return nil, fault(diag.InvalidArgument, "the elements have no field "+name+" with an order that is always present")
	}
	out := slices.Clone(list(a[0]))
	slices.SortStableFunc(out, func(x, y any) int { return Compare(dict(x)[name], dict(y)[name]) })
	return out, nil
}

// extreme implements min and max, for one list or for several values.
func extreme(a []any, sign int) (any, error) {
	if l, ok := a[0].([]any); ok {
		a = l
	}
	if len(a) == 0 {
		return nil, fault(diag.InvalidArgument, "the list is empty")
	}
	best := a[0]
	for _, v := range a[1:] {
		if Compare(v, best)*sign > 0 {
			best = v
		}
	}
	return best, nil
}

func whole(a []any, f func(float64) float64) (int64, error) {
	x, _ := a[0].(float64)
	if x = f(x); x < -(1<<63) || x >= 1<<63 {
		return 0, overflow("the result")
	}
	return int64(x), nil
}

// quoteGDX returns a string literal that evaluates to s.
func quoteGDX(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		i := strings.IndexRune("\\\"\n\r\t$", r)
		switch {
		case i >= 0:
			b.WriteString([]string{`\\`, `\"`, `\n`, `\r`, `\t`, `$$`}[i])
		case r < ' ' || r == 0x7F:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

var (
	htmlEscapes = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")
	xmlEscapes  = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
)

func escapeURL(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.IndexByte("-._~", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

var versionForm = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)

// CheckVersion reports whether a text is a version (portability.md, section
// 15.1).
func CheckVersion(s string) bool { return versionForm.MatchString(s) }

func version(test func(int) bool) function {
	return func(a []any, _ []types.Type) (any, error) {
		for _, v := range a {
			if !CheckVersion(str(v)) {
				return nil, fault(diag.InvalidArgument, fmt.Sprintf("%q is not a version", str(v)))
			}
		}
		x, y := strings.Split(str(a[0]), "."), strings.Split(str(a[1]), ".")
		for i := range max(len(x), len(y)) {
			if c := part(x, i).Cmp(part(y, i)); c != 0 {
				return test(c), nil
			}
		}
		return test(0), nil
	}
}

func part(version []string, i int) *big.Int {
	n := new(big.Int)
	if i < len(version) {
		n.SetString(version[i], 10)
	}
	return n
}
