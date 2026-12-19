package rt

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/types"
)

func formatInt(n int64) string { return strconv.FormatInt(n, 10) }

// Format returns the text form of a scalar value (portability.md, section 9).
func Format(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int64:
		return formatInt(v)
	case float64:
		return formatFloat(v)
	case time.Duration:
		return formatDuration(v)
	case time.Time:
		return v.UTC().Format("2006-01-02T15:04:05.999999999Z")
	}
	return ""
}

// formatFloat writes the shortest decimal number that reads back as f. The
// text always has a point or an exponent.
func formatFloat(f float64) string {
	if f == 0 {
		return "0.0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	// The digits are "d.ddde±xx"; n is the position of the decimal point.
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	n, _ := strconv.Atoi(exponent)
	n++
	k := len(digits)
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k) + ".0"
	case 0 < n && n < k:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	if k > 1 {
		digits = digits[:1] + "." + digits[1:]
	}
	plus := ""
	if n-1 > 0 {
		plus = "+"
	}
	return sign + digits + "e" + plus + strconv.Itoa(n-1)
}

type unit struct {
	name string
	size int64
}

var units = []unit{
	{"h", int64(time.Hour)}, {"m", int64(time.Minute)}, {"s", int64(time.Second)},
	{"ms", int64(time.Millisecond)}, {"us", int64(time.Microsecond)}, {"ns", 1},
}

func formatDuration(d time.Duration) string {
	if d == 0 {
		return "0s"
	}
	var b strings.Builder
	rest := uint64(d) //nolint:gosec // the size of the smallest duration fits in uint64 only
	if d < 0 {
		b.WriteByte('-')
		rest = -rest
	}
	for _, u := range units {
		size := uint64(u.size) //nolint:gosec // a positive constant
		if n := rest / size; n > 0 {
			b.WriteString(strconv.FormatUint(n, 10) + u.name)
			rest %= size
		}
	}
	return b.String()
}

// The forms that parse accepts (portability.md, section 10.1).
var (
	intForm      = regexp.MustCompile(`^-?[0-9]+$`)
	floatForm    = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
	durationForm = regexp.MustCompile(`^-?([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+$`)
	durationPart = regexp.MustCompile(`([0-9.]+)([a-z]+)`)
	datetimeForm = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
)

// Parse implements parse[T] for a scalar type.
func Parse(s string, k types.Kind) (any, error) {
	switch k {
	case types.String:
		return s, nil
	case types.Bool:
		if s == "true" || s == "false" {
			return s == "true", nil
		}
	case types.Int:
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && intForm.MatchString(s) {
			return n, nil
		}
	case types.Float:
		if f, err := strconv.ParseFloat(s, 64); floatForm.MatchString(s) && err == nil {
			return Float(f)
		}
	case types.Duration:
		if d, ok := ParseDuration(s); ok {
			return d, nil
		}
	case types.Datetime:
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil && datetimeForm.MatchString(s) {
			if v, err := instant(t); err == nil {
				return v, nil
			}
		}
	}
	return nil, fault(diag.ConversionFailed, strconv.Quote(s)+" is not a valid "+k.String())
}

// ParseDuration reads a duration. Every part must be a whole number of
// nanoseconds, and the sum must be in the range.
func ParseDuration(s string) (time.Duration, bool) {
	if !durationForm.MatchString(s) {
		return 0, false
	}
	total := new(big.Int)
	for _, m := range durationPart.FindAllStringSubmatch(s, -1) {
		part, _ := new(big.Rat).SetString(m[1])
		for _, u := range units {
			if u.name == m[2] {
				part.Mul(part, new(big.Rat).SetInt64(u.size))
			}
		}
		if !part.IsInt() {
			return 0, false
		}
		total.Add(total, part.Num())
	}
	if s[0] == '-' {
		total.Neg(total)
	}
	return time.Duration(total.Int64()), total.IsInt64()
}

// ParseLiteral returns the value of a number or a duration literal, and
// whether it is in the range of its type. The text can start with "-".
func ParseLiteral(text string, k types.Kind) (any, bool) {
	switch k {
	case types.Int:
		base := 10
		if strings.Contains(text, "0o") {
			base, text = 8, strings.Replace(text, "0o", "", 1)
		}
		n, err := strconv.ParseInt(text, base, 64)
		return n, err == nil
	case types.Float:
		f, err := strconv.ParseFloat(text, 64)
		return f + 0, err == nil && !math.IsInf(f, 0)
	}
	d, ok := ParseDuration(text)
	return d, ok
}
