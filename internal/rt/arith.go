package rt

import (
	"math"
	"time"

	"github.com/go-extras/godexer/diag"
)

// Negate returns -v.
func Negate(v any) (any, error) {
	switch v := v.(type) {
	case int64:
		return arithInt("-", 0, v)
	case float64:
		return Float(-v)
	case time.Duration:
		n, err := arithInt("-", 0, int64(v))
		return time.Duration(n), err
	}
	return nil, operands("-", v, v)
}

// Arith applies one of the operators + - * / % (gdx.md, section 8.5).
func Arith(op string, l, r any) (any, error) {
	switch a := l.(type) {
	case int64:
		switch b := r.(type) {
		case int64:
			return arithInt(op, a, b)
		case time.Duration:
			n, err := arithInt(op, a, int64(b))
			return time.Duration(n), err
		}
	case float64:
		if b, ok := r.(float64); ok {
			return arithFloat(op, a, b)
		}
	case string:
		if b, ok := r.(string); ok {
			return a + b, nil
		}
	case time.Duration:
		return arithDuration(op, a, r)
	case time.Time:
		switch b := r.(type) {
		case time.Duration:
			if op == "+" {
				return addTime(a, b)
			}
			return subTime(a, b)
		case time.Time:
			return since(a, b)
		}
	}
	return nil, operands(op, l, r)
}

func operands(op string, l, r any) error {
	return fault(diag.InvalidOperands, "operator "+op+" is not defined for "+KindOf(l).String()+" and "+KindOf(r).String())
}

func arithInt(op string, a, b int64) (int64, error) {
	var c int64
	var ok bool
	switch op {
	case "+":
		c = a + b
		ok = (c > a) == (b > 0)
	case "-":
		c = a - b
		ok = (c < a) == (b > 0)
	case "*":
		c = a * b
		ok = a == 0 || c/a == b && (a != -1 || b != math.MinInt64)
	default:
		if b == 0 {
			return 0, fault(diag.DivisionByZero, "division by zero")
		}
		if op == "%" {
			if b == -1 {
				return 0, nil
			}
			return a % b, nil
		}
		ok = a != math.MinInt64 || b != -1
		if ok {
			c = a / b
		}
	}
	if !ok {
		return 0, overflow("the result")
	}
	return c, nil
}

func arithFloat(op string, a, b float64) (any, error) {
	// The conversions keep the compiler from fusing two operations.
	switch op {
	case "+":
		return Float(float64(a + b))
	case "-":
		return Float(float64(a - b))
	case "*":
		return Float(float64(a * b))
	}
	if b == 0 {
		return nil, fault(diag.DivisionByZero, "division by zero")
	}
	return Float(a / b)
}

// Float checks and normalizes the result of a float operation: it is finite,
// and there is no negative zero.
func Float(f float64) (any, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fault(diag.NotFinite, "the result is not a finite number")
	}
	return f + 0, nil
}

func arithDuration(op string, a time.Duration, r any) (any, error) {
	switch b := r.(type) {
	case time.Duration:
		n, err := arithInt(op, int64(a), int64(b))
		if op == "/" {
			return n, err
		}
		return time.Duration(n), err
	case int64:
		n, err := arithInt(op, int64(a), b)
		return time.Duration(n), err
	case time.Time:
		return addTime(b, a)
	}
	return nil, operands(op, a, r)
}

// The range of datetime, in seconds since 1970.
const (
	minSecond = -62135596800 // 0001-01-01T00:00:00Z
	maxSecond = 253402300799 // 9999-12-31T23:59:59Z
)

func addTime(t time.Time, d time.Duration) (any, error) {
	return instant(t.Add(d))
}

func subTime(t time.Time, d time.Duration) (any, error) {
	if d == math.MinInt64 { // -d does not exist
		return instant(t.Add(math.MaxInt64).Add(1))
	}
	return instant(t.Add(-d))
}

func instant(t time.Time) (any, error) {
	if s := t.Unix(); s < minSecond || s > maxSecond {
		return nil, overflow("the datetime")
	}
	return t.UTC(), nil
}

func since(a, b time.Time) (any, error) {
	seconds := a.Unix() - b.Unix()
	nanos := int64(a.Nanosecond() - b.Nanosecond())
	// With equal signs the product is never larger than the result.
	if seconds > 0 && nanos < 0 {
		seconds, nanos = seconds-1, nanos+int64(time.Second)
	} else if seconds < 0 && nanos > 0 {
		seconds, nanos = seconds+1, nanos-int64(time.Second)
	}
	n, err := arithInt("*", seconds, int64(time.Second))
	if err == nil {
		n, err = arithInt("+", n, nanos)
	}
	return time.Duration(n), err
}

// Less reports the result of one of the operators < <= > >=.
func Less(op string, a, b any) bool {
	c := Compare(a, b)
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	}
	return c >= 0
}

// In implements the operator "in" for a list or a map.
func In(v, collection any) bool {
	if list, ok := collection.([]any); ok {
		return Contains(list, v)
	}
	key, _ := v.(string)
	_, found := dict(collection)[key]
	return found
}

// Index returns an element of a list or an entry of a map. An entry can be
// missing.
func Index(x, i any) (any, error) {
	if m, ok := x.(map[string]any); ok {
		return Key(m, str(i)), nil
	}
	list, _ := x.([]any)
	n, _ := i.(int64)
	if n < 0 || n >= int64(len(list)) {
		return nil, fault(diag.IndexOutOfRange, "the index "+formatInt(n)+" is outside a list of "+formatInt(int64(len(list)))+" elements")
	}
	return list[n], nil
}

// Navigate reads an element or an entry of a value of the type any. What is
// not there is missing (portability.md, section 11.2).
func Navigate(x, i any) (any, error) {
	if x == nil || x == Missing {
		return Missing, nil
	}
	switch i := i.(type) {
	case string:
		if m, ok := x.(map[string]any); ok {
			return Key(m, i), nil
		}
	case int64:
		if list, ok := x.([]any); ok {
			if i < 0 || i >= int64(len(list)) {
				return Missing, nil
			}
			return list[i], nil
		}
	}
	return nil, fault(diag.DynamicTypeMismatch, "a value of the type "+KindOf(x).String()+" has no element with an index of the type "+KindOf(i).String())
}

// Key returns an entry of a map, or Missing.
func Key(m map[string]any, name string) any {
	if v, ok := m[name]; ok {
		return v
	}
	return Missing
}
