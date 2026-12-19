# GDX portability rules

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

It fixes the details that two implementations of GDX could otherwise decide differently: the text form of a number, the order of map keys, the bytes of a JSON document. An implementation in any programming language follows these rules, whatever its standard library does by default. So does the runtime library of a compilation target.

Each rule says what the result is. Where the default of a common runtime differs, a note says so.

The error codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. Principles

- A value has the same meaning, the same text and the same serialized bytes in every implementation.
- No rule depends on the properties of Unicode characters. An implementation needs no Unicode tables, and the version of Unicode that its runtime knows does not change a result.
- No rule depends on a locale, a time zone, the operating system or the word size of the machine.
- An operation that cannot give an exact result fails with a defined code. It never rounds, wraps or truncates silently.
- Where a rule sets a limit, an implementation can support more. A scenario that needs more is not portable.

---

# 2. Text

## 2.1. Strings

A `string` is a sequence of Unicode scalar values: the code points U+0000 to U+D7FF and U+E000 to U+10FFFF. A string never holds a surrogate. It can hold U+0000, noncharacters and code points that Unicode has not assigned.

A code point is the unit of every text function: `len`, the indexes of a regular expression match, the columns of a source position.

No function normalizes text. `"é"` as one code point and `"é"` as two code points are different strings.

> A runtime that stores strings as UTF-16 (JavaScript, Java, C#) or as bytes (Go, Rust) must count and compare code points, not its own units.

## 2.2. Order

Strings are ordered code point by code point. The first difference decides. A string that is a prefix of another string is the smaller one.

This is the order of the UTF-8 bytes. It is not the order of UTF-16 code units, which puts U+10000 before U+E000.

The order is used by `<`, `<=`, `>`, `>=`, `sort`, `sortBy`, `min`, `max`, and for the keys of maps (section 8.2).

## 2.3. White space

White space is one of five characters: U+0009 (tab), U+000A (line feed), U+000C (form feed), U+000D (carriage return) and U+0020 (space).

`trim` removes white space from both ends of a string. It removes nothing else: U+000B, U+00A0 and U+FEFF stay.

The class `\s` of a regular expression is the same set.

## 2.4. Case

`lower` replaces the letters `A` to `Z` with `a` to `z`. `upper` replaces `a` to `z` with `A` to `Z`. All other characters stay as they are, including letters of other scripts.

## 2.5. Splitting and joining

| Function | Result |
|---|---|
| `lines(text)` | The parts between line feeds. A carriage return directly before a line feed is removed with it. A line feed at the end adds no empty element. `lines("")` is `[]` |
| `split(text, separator)` | The parts between the occurrences of the separator, found from left to right without overlap. The result has one element more than there are occurrences. `split("", ",")` is `[""]` |
| `join(items, separator)` | The elements with the separator between them. `join([], ",")` is `""` |
| `replace(text, old, new)` | The text with every occurrence of `old` replaced, found from left to right without overlap |
| `contains`, `startsWith`, `endsWith` | A comparison of code points. The empty string is contained in, starts and ends every string |

An empty `separator` and an empty `old` are the error `GDX4005`.

| Expression | Result |
|---|---|
| `lines("a\nb\n")` | `["a", "b"]` |
| `lines("a\r\n\r\nb")` | `["a", "", "b"]` |
| `lines("a\rb")` | `["a\rb"]` |
| `split("a,,b", ",")` | `["a", "", "b"]` |
| `split(",a,", ",")` | `["", "a", ""]` |
| `replace("aaa", "aa", "b")` | `"ba"` |

## 2.6. Text and bytes

`convert[bytes](text)` gives the UTF-8 encoding of the text.

A conversion from bytes to text is strict, with one exception. It is strict for `convert[string](bytes)`, for a text resource and for a source file: bytes that are not valid UTF-8 are an error. UTF-8 is valid only in its shortest form, without surrogates and up to U+10FFFF.

The exception is the output of a process (`stdout` and `stderr` of `exec`). It is decoded with the UTF-8 decoder of the WHATWG Encoding Standard. Bytes that are not valid are replaced by U+FFFD, one for each maximal part that could begin a character: the longest run of bytes that starts a valid sequence and stops where the sequence breaks. A byte that can begin no character is replaced on its own.

| Bytes | Text |
|---|---|
| `FF FE` | Two U+FFFD |
| `E2 82` and then the end, or a byte that does not continue it | One U+FFFD |
| `C0 80` | Two U+FFFD |
| `ED A0 80`, a surrogate | Three U+FFFD |
| `41 FF 42` | `A`, U+FFFD, `B` |

No conversion removes a byte order mark. U+FEFF at the start of a text is a character of the text.

---

# 3. Integers

An `int` is a whole number from -9223372036854775808 to 9223372036854775807 (64 bits, two's complement).

An integer literal is decimal, or octal after `0o`. Its value is at most 9223372036854775807. The one exception is `-9223372036854775808`: a minus sign directly before the literal `9223372036854775808` is accepted. A literal outside the range is the error `GDX2308`.

| Operation | Result | Error |
|---|---|---|
| `a + b`, `a - b`, `a * b` | The exact result | `GDX4001` if it is outside the range |
| `-a` | The exact result | `GDX4001` for the smallest integer |
| `a / b` | The quotient, rounded toward zero | `GDX4002` if `b` is 0; `GDX4001` for the smallest integer divided by -1 |
| `a % b` | `a - (a / b) * b`; it has the sign of `a` | `GDX4002` if `b` is 0 |

The smallest integer modulo -1 is 0.

| Expression | Result |
|---|---|
| `7 / 2` | `3` |
| `-7 / 2` | `-3` |
| `7 % -2` | `1` |
| `-7 % 2` | `-1` |

An integer never wraps around.

---

# 4. Floats

A `float` is a finite IEEE 754 binary64 number. There is no NaN, no infinity and no negative zero.

- `+`, `-`, `*` and `/` give the exact result rounded to the nearest float; a tie goes to the float with an even last bit. An implementation does not use wider intermediate precision and does not fuse a multiplication with an addition.
- A result that is negative zero is zero.
- A result that is too large, or that is not a number, is the error `GDX4003`.
- A division by zero is the error `GDX4002`, also for `0.0 / 0.0`.
- A result that is too small is the nearest float, which can be zero. This is not an error.

A float literal has digits before and after the point. It denotes the nearest float. A literal that rounds to infinity is the error `GDX2308`. An integer literal in the place of a float (gdx.md, section 8.5) is converted in the same way.

| Function | Result |
|---|---|
| `floor(x)` | The largest integer that is not greater than `x` |
| `ceil(x)` | The smallest integer that is not less than `x` |
| `round(x)` | The nearest integer; a tie goes away from zero: `round(2.5)` is `3`, `round(-2.5)` is `-3` |

The three functions return an `int`. A result outside the range of `int` is the error `GDX4001`.

> `Math.round` of JavaScript rounds -2.5 to -2, and `round` of Python rounds 2.5 to 2. Neither is the rule above.

The text form of a float is in section 9.

---

# 5. Durations

A `duration` is a whole number of nanoseconds in the range of `int`. This is about 292 years in each direction.

## 5.1. Literals

A duration literal is one or more parts. A part is a decimal number, with an optional fraction, and a unit.

| Unit | Nanoseconds |
|---|---|
| `ns` | 1 |
| `us` | 1,000 |
| `ms` | 1,000,000 |
| `s` | 1,000,000,000 |
| `m` | 60,000,000,000 |
| `h` | 3,600,000,000,000 |

The value is the sum of the parts, computed exactly in decimal. The parts can stand in any order, and a unit can occur more than once: `90m`, `1h30m` and `30m1h` are equal. There is no unit above the hour.

Every part must be a whole number of nanoseconds, and the sum must be in the range. `1.5ns` and `3000000h` are the error `GDX2308`.

## 5.2. Arithmetic

| Operation | Result | Error |
|---|---|---|
| `a + b`, `a - b`, `-a` | The exact result | `GDX4001` outside the range |
| `d * n`, `n * d` | The exact result | `GDX4001` outside the range |
| `d / n` | The quotient, rounded toward zero | `GDX4002` if `n` is 0; `GDX4001` outside the range |
| `d / e` | An `int`: the quotient of the two numbers of nanoseconds, rounded toward zero | `GDX4002` if `e` is `0s` |

`timeout / 1s` gives the number of whole seconds of `timeout`.

## 5.3. Text form

Zero is `0s`. For another value, take its size without the sign and split it into hours, minutes, seconds, milliseconds, microseconds and nanoseconds, each as large as possible in this order. Write the parts that are not zero, in this order, each as a whole number and its unit. Put `-` in front of a negative value.

| Value | Text |
|---|---|
| `90m` | `1h30m` |
| `1500ms` | `1s500ms` |
| `0.25s` | `250ms` |
| `100h` | `100h` |
| `-30s` | `-30s` |
| `1h0m5s` | `1h5s` |

`parse[duration]` reads this form back, and so does the scanner of a `.gdx` file.

---

# 6. Datetimes

A `datetime` is an instant with a precision of one nanosecond. It has no offset and no time zone. The calendar is the Gregorian calendar, applied to all years. A day has 86,400 seconds; there are no leap seconds.

The range is from `0001-01-01T00:00:00Z` to `9999-12-31T23:59:59.999999999Z`.

## 6.1. Parsing

`parse[datetime]` accepts this form of RFC 3339 and no other:

```text
YYYY-MM-DD "T" HH:MM:SS ("." 1 to 9 digits)? ("Z" | ("+" | "-") HH:MM)
```

- `T` and `Z` are upper case. A space in the place of `T` is not accepted.
- The date exists in the calendar. The hour is 00 to 23, the minute and the second are 00 to 59. A second of 60 is not accepted.
- The offset is 00:00 to 23:59. `-00:00` means the same as `+00:00`.
- The offset is used to compute the instant. It is not kept.
- The instant is in the range.

Text that does not fit is the error `GDX4006`.

## 6.2. Text form

The text form is the instant in UTC, with `Z`. The fraction of a second is left out when it is zero. Otherwise it has as few digits as it needs, from 1 to 9, without zeros at the end.

| Parsed text | Text form |
|---|---|
| `2026-03-01T13:00:00+01:00` | `2026-03-01T12:00:00Z` |
| `2026-03-01T12:00:00.500000000Z` | `2026-03-01T12:00:00.5Z` |

## 6.3. Arithmetic and order

| Operation | Result | Error |
|---|---|---|
| `t + d`, `d + t`, `t - d` | A `datetime` | `GDX4001` outside the range |
| `t - u` | A `duration` | `GDX4001` outside the range of `duration` |

Datetimes are ordered and compared by their instant.

The language has no function that reads the clock. The current time comes from an operation or from an argument.

---

# 7. Booleans, null and bytes

A `bool` is `true` or `false`. It has no order, and no other value is converted to it implicitly.

`null` is one value.

`bytes` is a sequence of octets. `len` gives their number. Two values are equal when all octets are equal. Bytes have no order and no text form; they cannot be interpolated. In JSON and YAML they are a string in base64: the alphabet of RFC 4648, section 4, with padding and without line breaks.

---

# 8. Lists, maps and records

## 8.1. Lists

A list keeps the order of its elements. The first index is 0. `x[i]` with an index below 0, or not below the length, is the error `GDX4004`. `at(x, i)` gives a missing value instead.

## 8.2. Maps

The keys of a map are strings, and each key occurs once. A map does not remember the order in which its entries were made.

Every traversal of a map goes through its keys in ascending order (section 2.2): `each`, `collect`, `keys`, `values`, serialization, and the events of an engine.

> A runtime whose maps iterate in insertion order (JavaScript, Python) or in a random order (Go) must sort the keys. A runtime that sorts strings by UTF-16 units must not use that order.

`merge` takes the entry of the last map that has the key. `pick` and `omit` ignore names that are not keys.

## 8.3. Records

The fields of a record type have the order of their declaration. The fields of an embedded record stand at the place of `embed`. The fields of an anonymous record have the order in which the source writes them.

This order is visible in serialization only. Two records with the same fields and values are equal, whatever their order.

The order belongs to the type, not to the value. A record is written in the field order of the static type of the expression that is serialized. Where a common type is formed from several record types, it has the field order of the first (gdx.md, section 4.11).

## 8.4. Results

The `items` of a repeated operation or group stand in the order of the input collection, also when the iterations ran concurrently and finished in another order.

## 8.5. Sorting and selection

| Function | Rule |
|---|---|
| `sort` | Ascending. The order of equal elements does not matter, because equal elements are the same value |
| `sortBy` | Ascending by the named field. Stable: elements with equal fields keep their input order |
| `unique` | Keeps the first of several equal elements, in input order |
| `reverse` | The elements in reverse order |
| `flatten` | Joins the lists of a list of lists. It removes one level |
| `take(x, n)`, `drop(x, n)` | The first `n` elements, and the rest. `n` larger than the length is not an error; a negative `n` is `GDX4005` |
| `chunk(x, n)` | Lists of `n` elements each, in input order; the last one can be shorter. An empty list gives an empty list. `n` below 1 is `GDX4005` |
| `first`, `last`, `at` | The element, or a missing value if there is none |
| `min`, `max` | The smallest and the largest value. An empty list is `GDX4005` |

The field of `sortBy` has an ordered type, and it is neither optional nor nullable. If the name of the field is a constant, the checker checks this.

---

# 9. Text form of values

Interpolation and `convert[string]` give the same text.

| Type | Text |
|---|---|
| `string` | The string |
| `int` | Decimal digits without leading zeros; `-` before a negative number; never `+` |
| `float` | See below |
| `bool` | `true` or `false` |
| `duration` | Section 5.3 |
| `datetime` | Section 6.2 |

No other type has a text form.

## 9.1. Floats

Zero is `0.0`.

For another float `x`, take its size without the sign. Find the shortest sequence of decimal digits `d1 d2 … dk` and the integer `n` such that the number `0.d1d2…dk × 10^n`, rounded to the nearest float, is that size. `d1` is not 0. If several sequences of this length exist, take the one whose number is nearest to the float; if two are equally near, take the one whose last digit is even.

Then write:

| Condition | Text |
|---|---|
| `k <= n <= 21` | The digits, then `n - k` zeros, then `.0` |
| `0 < n < k` | The first `n` digits, then `.`, then the other digits |
| `-6 < n <= 0` | `0.`, then `-n` zeros, then the digits |
| Otherwise | `d1`; then `.` and the other digits if `k > 1`; then `e`, the sign `+` or `-` of `n - 1`, and the size of `n - 1` in decimal |

Put `-` in front of a negative float.

| Float | Text |
|---|---|
| 1 | `1.0` |
| 0.1 | `0.1` |
| 1/3 | `0.3333333333333333` |
| 123456789.125 | `123456789.125` |
| 10^20 | `100000000000000000000.0` |
| 10^21 | `1e+21` |
| 0.000001 | `0.000001` |
| 0.00000015 | `1.5e-7` |
| The largest float | `1.7976931348623157e+308` |
| The smallest positive float | `5e-324` |

This is the algorithm of ECMAScript for `Number::toString`, which RFC 8785 also uses, with one change: a text that would have no `.` and no `e` gets `.0`. The text of a float can therefore always be told from the text of an integer.

> `String(1)` of JavaScript gives `1`. `strconv.FormatFloat(x, 'g', -1, 64)` of Go writes 1000000 as `1e+06`. `repr` of Python writes 10^16 as `1e+16`. An implementation writes the digits and the exponent itself, or adjusts the result of its runtime.

---

# 10. Parsing and conversion

## 10.1. parse

`parse[T](text)` accepts exactly the text below. Text that does not fit, or a value outside the range of the type, is the error `GDX4006`.

```text
int       = "-"? digit+
float     = "-"? digit+ ("." digit+)? (("e" | "E") ("+" | "-")? digit+)?
bool      = "true" | "false"
duration  = "-"? (digit+ ("." digit+)? unit)+
unit      = "ns" | "us" | "ms" | "s" | "m" | "h"
datetime  = the form of section 6.1
digit     = "0" … "9"
```

- An `int` is decimal. Leading zeros are accepted: `parse[int]("007")` is 7.
- A `float` is the nearest float of the decimal number. The text can have the form of an integer: `parse[float]("3")` is `3.0`. `-0` and `-0.0` give zero. A number that rounds to infinity is an error; a number that rounds to zero is not.
- A `duration` follows section 5.1, with an optional minus sign for the whole value.
- `parse[string]` returns its argument.

Nothing around the value is accepted: no white space, no `+`, no digit separators, no prefix such as `0x` or `0o`, no `inf` or `nan`, no other spelling of `true` and `false`.

A scalar type of an extension is parsed by the rule of its contract.

For every scalar value `v` of a standard type, `parse[T](convert[string](v))` is `v`.

## 10.2. convert

`convert[T](value)` works on typed values. It does not read text as a number.

| From | To | Result | Error `GDX4006` when |
|---|---|---|---|
| `int` | `float` | The float with the same value | No float has exactly this value |
| `float` | `int` | The integer with the same value | The float has a fraction, or is outside the range |
| A scalar type | `string` | The text form of section 9 | |
| `string` | `bytes` | The UTF-8 encoding | |
| `bytes` | `string` | The decoded text | The bytes are not valid UTF-8 |
| `T?` | `T` | The value | The value is null |
| `any` | `T` | The value | The value does not have the type `T` and does not convert to it by a rule of this table |
| `list[A]` | `list[B]` | Every element converted | An element fails |
| `map[A]` | `map[B]` | Every value converted | A value fails |
| `T` | `T`, `T?`, `any` | The value | |

Every integer up to 2^53 in size converts to a float. A larger one converts only if a float has exactly its value.

A value that becomes `any` keeps its value and its dynamic type. Section 11.2 says what happens to a record.

The checker rejects a pair of types that is not in the table (`GDX2301`).

## 10.3. bind

`bind[T](value)` builds a value of the type `T` from data that is already decoded. `T` is a record type, or a list, a map or a nullable type that contains one. The source is a value of the type `any`, a map or a record.

`bind` follows the rules of section 12.3 for a decoded document:

- A field of the source that the target does not declare is an error.
- A field that is missing in the source takes its default. Without a default, an optional field stays missing, and a required field is an error.
- A null in the source blocks the default. It is an error for a field that is not nullable.
- A value must have the type of its field. The only conversion is from an `int` to a `float` field, by the rule of section 10.2.

An error is `GDX6103`. It names the place in the source as a JSON Pointer.

---

# 11. Evaluation

## 11.1. Order

Operands and arguments are evaluated from left to right, each of them once. An error ends the evaluation; nothing to the right of it is evaluated.

These constructs evaluate only what they need:

| Construct | Evaluated |
|---|---|
| `a and b` | `b` only if `a` is true |
| `a or b` | `b` only if `a` is false |
| `a ?? b` | `b` only if `a` is missing or null |
| `default(a, b)` | `b` only if `a` is missing |
| `x if c else y` | `c` first, then `x` or `y` |
| `match` | The subject, then the value of the chosen case |

An error is never turned into a missing value. `parse[int]("x") ?? 0` fails.

A stage of a pipeline is evaluated like a call with the value on its left as the first argument.

## 11.2. Values of the type any

A value of the type `any` has a dynamic type: `null`, `bool`, `int`, `float`, `string`, `duration`, `datetime`, `bytes`, a scalar type of an extension, `list[any]` or `map[any]`.

A typed value that is assigned to `any` keeps its value.

| Typed value | Under `any` |
|---|---|
| A scalar, `bytes` or `null` | The same value with the same dynamic type |
| `list[T]` | A list of its elements, each treated by this table |
| `map[T]` | A map of its entries, each treated by this table |
| A record | A map of the fields that are present, each treated by this table |

A record that becomes `any` loses the order of its fields: it is a map, and a map is written with its keys in ascending order.

A document that is decoded to `any` never holds a duration, a datetime or bytes. It holds the strings of the document.

A field read and an index on a value of the type `any` do not fail because something is absent.

| Expression | Result |
|---|---|
| `v.name`, `v["name"]` | The entry of a map. A missing value if the map has no such key, or if `v` is missing or null. `GDX4009` if `v` is anything else |
| `v[i]` | The element of a list. A missing value if the index is outside the list, or if `v` is missing or null. `GDX4009` if `v` is anything else |
| `v is T` | gdx.md, section 8.8 |
| `v == w` | gdx.md, section 8.8 |

The result of a field read or an index has the type `any` and is possibly missing. A chain is therefore missing as a whole when one step finds nothing, and the author handles this once, at its end:

```gdx
values:
    name: convert[string](reply.data.items[0].name ?? "")
    port: reply.data.port if reply.data.port is int else 22
```

This holds for `any` only. A possibly missing value of another type is handled before a field of it is read (gdx.md, section 5.7).

Every other use of a value of the type `any` needs `convert`, `bind` or a test with `is` first.

## 11.3. Computed maps

`collect` with `key` fails with `GDX4007` if two elements give the same key.

---

# 12. JSON

## 12.1. Writing

`json(value)` gives exactly this text.

| Value | Text |
|---|---|
| `null` | `null` |
| `bool` | `true` or `false` |
| `int` | The text form of section 9 |
| `float` | The text form of section 9.1 |
| `string` | A JSON string, see below |
| `duration`, `datetime` | A JSON string of the text form |
| `bytes` | A JSON string of the base64 form (section 7) |
| `list` | `[`, the elements separated by `,`, `]` |
| `map` | `{`, the entries as `"key":value` separated by `,`, `}`, in ascending order of the keys |
| Record | As a map, with the fields in the order of section 8.3. A missing field is left out. A null field is written as `null` |
| `any` | The text of its dynamic type |

There is no white space and no line break at the end.

A JSON string starts and ends with `"`. Inside it:

| Character | Written as |
|---|---|
| `"` | `\"` |
| `\` | `\\` |
| U+0008, U+000C, U+000A, U+000D, U+0009 | `\b`, `\f`, `\n`, `\r`, `\t` |
| Any other character below U+0020 | `\u00` and two lowercase hexadecimal digits |
| Every other character | Itself, in UTF-8 |

`/`, `<`, `>`, `&`, U+007F, U+2028 and U+2029 are not escaped.

> `encoding/json` of Go escapes `<`, `>`, `&`, U+2028 and U+2029 by default, and `JSON.stringify` of JavaScript writes the float 1 as `1`. Neither is the text above.

`json(value, indent: n)` with `n` from 1 to 16 gives the same document on several lines:

- Every element of a list and every entry of a map or a record that is not empty starts on its own line, indented by `n` spaces for every level of nesting.
- The closing bracket stands on its own line, indented like the line that opened it.
- A key is followed by `: `, a colon and one space.
- An empty list is `[]`, an empty map or record is `{}`.
- A line ends with a line feed. The document does not end with one.

`indent: 0` is the form without white space.

A value with a sensitive part gives a sensitive text.

## 12.2. Reading

`json.decode[T](text)` accepts a document of RFC 8259 and nothing more:

- No comments, no comma after the last element, no single quotes, no `NaN` or `Infinity`, no number with a leading zero or a leading `+`.
- Exactly one value, with nothing after it except white space of JSON.
- A byte order mark at the start is an error.
- In a string, `\uXXXX` escapes that form a surrogate pair give one character. Half of a pair is an error.
- An object with the same key twice is the error `GDX6102`. This holds for the whole document, also for a part that `at` does not select.

A document that is not valid is the error `GDX6101`.

`at` is a JSON Pointer of RFC 6901. The empty pointer selects the whole document. An index of an array is `0` or digits without a leading zero. A pointer that selects nothing, including `-` for an array, is the error `GDX6104`.

## 12.3. From a document to a value

The selected value is converted to the target type `T`.

| Target | Accepted | Result |
|---|---|---|
| `any` | Any value | `null`, `bool`, `string`; a number as below; an array as `list[any]`; an object as `map[any]` |
| `bool` | `true`, `false` | |
| `int` | A number without fraction and without exponent, in the range | |
| `float` | Any number | The nearest float; it must be finite |
| `string` | A string | |
| `duration`, `datetime` | A string in the form of section 10.1 | |
| `bytes` | A string in base64 with padding and without white space | |
| `list[E]` | An array | Every element converted to `E` |
| `map[E]` | An object | Every value converted to `E` |
| Record | An object | See below |
| `T?` | `null`, or what `T` accepts | |

For the target `any`, a number without fraction and without exponent is an `int`; it must be in the range of `int`. Every other number is a `float`. So `1` is an integer, and `1.0` and `1e3` are floats. `-0` is the integer 0.

For the target `int`, `1.0` and `1e3` are not accepted. The form of the number decides, not its value.

For a record:

- A key of the object that is not a field is an error.
- A field without a key takes its default. Without a default, an optional field stays missing, and a required field is an error.
- A `null` blocks the default. It is an error for a field that is not nullable.

A value that does not fit is the error `GDX6103`. The error names the place of the value as a JSON Pointer from the root of the document, the expected type and what was found. If several values do not fit, the first one in the order of the document is reported.

---

# 13. YAML

## 13.1. Writing

`yaml(value)` gives a document in block style. A line ends with a line feed, and so does the document. There is no `---`, no tag, no anchor and no comment.

Scalars:

| Value | Text |
|---|---|
| `null` | `null` |
| `bool` | `true` or `false` |
| `int`, `float` | The text form of section 9 |
| `string` | Plain or quoted, see below |
| `duration`, `datetime`, `bytes` | As the string of the text form or of the base64 form |

A string is written plain, without quotes, if it matches `[A-Za-z_][A-Za-z0-9_.-]*` and is not one of the words `null`, `true`, `false`, `yes`, `no`, `on`, `off`, `y`, `n` and `nan` in any mix of upper and lower case. Every other string is written in double quotes, with the escapes of a JSON string (section 12.1). In addition, the characters U+007F to U+009F, U+2028, U+2029, U+FEFF, U+FFFE and U+FFFF are written as `\u` and four lowercase hexadecimal digits.

The keys of a map and the names of record fields follow the same rule.

Collections, with `I` for the indentation of the current level:

- An empty list is `[]`. An empty map or record is `{}`. Both are written like a scalar.
- An entry of a map or a record is `I`, the key, `:`, and then: a space and the value, if the value is a scalar or empty; otherwise a line feed and the value at the indentation `I` plus two spaces.
- An element of a list is `I`, `-`, a space, and then: the value, if it is a scalar or empty; otherwise the value at the indentation `I` plus two spaces, where its first line continues the line of the `-`.
- Maps are written in ascending order of their keys, records in the order of their fields. A missing field is left out.

```yaml
name: web01
ports:
  - 80
  - 443
labels: {}
checks:
  - path: "/health"
    interval: "30s"
  - path: "/ready"
    interval: "1m"
```

A text of several lines is one quoted line with `\n`. The form is canonical, not pretty.

## 13.2. Reading

`yaml.decode[T](text)` reads YAML 1.2 with the core schema.

- The stream holds one document. Several documents are the error `GDX6105`. An empty stream is the value null.
- A plain scalar is resolved by the core schema and by nothing else:

  | Type | Plain scalars |
  |---|---|
  | null | `null`, `Null`, `NULL`, `~`, and the empty scalar |
  | bool | `true`, `True`, `TRUE`, `false`, `False`, `FALSE` |
  | int | `[-+]?[0-9]+`, `0o[0-7]+`, `0x[0-9a-fA-F]+` |
  | float | `[-+]?(\.[0-9]+\|[0-9]+(\.[0-9]*)?)([eE][-+]?[0-9]+)?` |
  | string | Everything else |

  `yes`, `no`, `on` and `off` are strings. `.inf` and `.nan` are not accepted (`GDX6103`).
- A quoted scalar and a block scalar are strings.
- A tag is accepted only if it is `!`, `!!null`, `!!bool`, `!!int`, `!!float`, `!!str`, `!!seq` or `!!map`. Another tag is the error `GDX6105`.
- An alias stands for a copy of its node. `<<` is an ordinary key; a merge does not take place.
- The key of a mapping is a scalar. Its text is the key, without resolution: the key `80` is the string `"80"`. Another kind of key is the error `GDX6105`. The same key twice is the error `GDX6102`.

The value is then converted as in section 12.3, with two differences:

- For the targets `string`, `duration`, `datetime` and `bytes`, a plain scalar that does not resolve to null is taken as its text. `version: 1.20` gives the string `1.20` for a `string` field, and `enabled: true` gives the string `true`.
- A plain scalar that resolves to null is null for every target, as in JSON. `name: null`, `name: ~` and `name:` without a value give null for the target `string?`. For the target `string` they are the error `GDX6103`. The string `null` is written in quotes.
- For the target `int`, a scalar must resolve to an integer. For `float`, it can resolve to an integer or to a float.

`at` and the errors work as for JSON.

> Many YAML libraries implement YAML 1.1, where `yes` is a truth value and `010` is octal. An implementation that uses one must correct the resolution of plain scalars.

---

# 14. Regular expressions

The functions `regex.*` use one syntax. It is a subset of the syntax of RE2. Without the flag `i`, a pattern of the subset means what it means in RE2.

A pattern that is not in the subset is an error: `GDX2310` for a constant pattern, `GDX4011` for a computed one. An implementation does not accept more than the subset, also if its regular expression library does.

## 14.1. Syntax

```text
pattern     = flags? alternation
flags       = "(?" ("i" | "m" | "s")+ ")"
alternation = sequence ("|" sequence)*
sequence    = item*
item        = atom quantifier?
quantifier  = ("*" | "+" | "?" | "{" n "}" | "{" n ",}" | "{" n "," m "}") "?"?
atom        = character | escape | "." | class | "^" | "$"
            | "(" alternation ")" | "(?:" alternation ")"
class       = "[" "^"? member+ "]"
member      = single ("-" single)? | "\d" | "\D" | "\w" | "\W" | "\s" | "\S"
```

| Element | Meaning |
|---|---|
| `character` | Any character except `\ . + * ? ( ) [ ] { } \| ^ $`; it matches itself |
| `\` and an ASCII punctuation character | That character |
| `\n`, `\r`, `\t`, `\f`, `\v` | U+000A, U+000D, U+0009, U+000C, U+000B |
| `\xHH`, `\x{H…}` | The code point with this hexadecimal number; 1 to 6 digits in braces |
| `\d`, `\D` | `[0-9]` and its complement |
| `\w`, `\W` | `[0-9A-Za-z_]` and its complement |
| `\s`, `\S` | White space of section 2.3 and its complement |
| `\b`, `\B` | A position between a `\w` character and a character that is not one, or the edge of the text; and every other position |
| `.` | Any character except U+000A |
| `^`, `$` | The start and the end of the text |
| `( )` | A group. The groups are numbered from 1 in the order of their opening parentheses |
| `(?: )` | A group without a number |
| `*`, `+`, `?` | Zero or more, one or more, zero or one; as many as possible |
| `{n}`, `{n,}`, `{n,m}` | Exactly `n`, at least `n`, from `n` to `m`; `n` and `m` are at most 1000, and `n` is not greater than `m` |
| A quantifier followed by `?` | The same, with as few as possible |

Inside a class, `single` is a character, or one of the escapes for a single character. `]`, `[`, `\` and `^` are written with a backslash, and so is `-` unless it is the first or the last member. The ends of a range are in ascending order.

Flags stand at the start of the pattern and hold for the whole pattern.

| Flag | Effect |
|---|---|
| `i` | The letters `A` to `Z` and `a` to `z` match both cases, in characters and in classes. Nothing else changes |
| `m` | `^` also matches after a line feed, and `$` also before one |
| `s` | `.` also matches a line feed |

Not in the subset: backreferences, lookahead and lookbehind, named groups, flags inside a pattern, classes such as `\pL` and `[[:alpha:]]`, `\A`, `\z`, `\Q…\E`, possessive quantifiers, and every escape that the table does not list.

Two more restrictions keep the result the same in every regular expression library:

- A quantifier is not followed by another quantifier, and it does not follow `^`, `$`, `\b` or `\B`.
- A quantifier other than `?` is not applied to an item that can match the empty text, such as `(a*)` or `(a|)`.

> With the flag `i`, RE2 also matches a few characters outside ASCII, such as U+212A for `k`. An implementation that uses RE2 expands the ASCII letters itself instead of passing the flag on. An implementation that uses a library with other defaults translates `\d`, `\w`, `\s`, `\b`, `.` and `$` to the meaning above.

## 14.2. Matching

A pattern is searched in the text; it does not have to match the whole text. `^…$` requires that.

Of all matches, the one that starts first is taken. Of the matches that start at the same place, the one is taken that a search finds first when it tries the alternatives of `|` from left to right, and tries more repetitions before fewer for a quantifier, or fewer before more for a quantifier with `?`.

A group that took no part in the match has the empty text. A group inside a repetition has the text of its last repetition.

`regex.findAll`, `regex.replace` and `regex.split` go through the matches of a text as follows:

1. The search starts at the beginning.
2. Find the first match at or after the current position. If there is none, stop.
3. If the match is empty and starts where the previous match ended, skip it.
4. Otherwise it is the next match.
5. Continue behind the match, or one character further if the match is empty.

| Function | Result |
|---|---|
| `regex.matches` | `true` if the text has a match |
| `regex.find` | For the first match, a list: the matched text, then the text of every group. A missing value if there is no match |
| `regex.findAll` | The list of all matches, each in the form of `regex.find` |
| `regex.replace` | The text with every match replaced by the expanded replacement |
| `regex.split` | The parts of the text between the matches that are not empty. Without such a match, the list has the text as its only element |
| `regex.escape` | The text with `\` before each of the characters `\ . + * ? ( ) [ ] { } \| ^ $` |

In a replacement, `$0` is the matched text, `$1` to `$9` are groups, `${n}` is the group with the number `n`, and `$$` is a dollar sign. `$` before anything else, and the number of a group that the pattern does not have, are the error `GDX4005`.

| Expression | Result |
|---|---|
| `regex.find("nginx/1.26.0", '([0-9]+)\.([0-9]+)')` | `["1.26", "1", "26"]` |
| `regex.findAll("a1b22", '[0-9]+')` | `[["1"], ["22"]]` |
| `regex.replace("abxd", 'x*', "-")` | `"-a-b-d-"` |
| `regex.replace("2026-03-01", '(\d+)-(\d+)-(\d+)', '$3.$2.$1')` | `"01.03.2026"` |
| `regex.split("a  b \t c", '\s+')` | `["a", "b", "c"]` |

## 14.3. Limits

An implementation accepts every pattern of up to 1000 characters. It should match in a time that grows linearly with the text. An implementation that cannot guarantee this stops a match that takes too long with the error `GDX4012`.

---

# 15. Other functions with a fixed result

## 15.1. Versions

`version.lt`, `version.le`, `version.eq`, `version.ge` and `version.gt` compare two versions. A version is one or more decimal numbers separated by dots: `1.26.0`, `22.04`, `8`. Other text is the error `GDX4005`.

The numbers are compared from left to right as whole numbers of any size; leading zeros do not count. A version with fewer numbers is continued with zeros.

| Expression | Result |
|---|---|
| `version.lt("1.9", "1.10")` | `true` |
| `version.eq("10.4", "10.4.0")` | `true` |
| `version.eq("22.04", "22.4")` | `true` |

A version with letters, such as a package version, is reduced to its numbers first, for example with `regex.find`.

## 15.2. Quoting and escaping

| Function | Result |
|---|---|
| `quote.sh(text)` | `'`, the text with every `'` replaced by `'\''`, `'`. The empty text gives `''`. A text with U+0000 is the error `GDX4005` |
| `quote.gdx(text)` | A GDX string in double quotes that evaluates to the text. `\`, `"`, U+000A, U+000D and U+0009 are written as `\\`, `\"`, `\n`, `\r` and `\t`; `$` as `$$`; other characters below U+0020, and U+007F, as `\u` and four lowercase hexadecimal digits |
| `escape.html(text)` | `&`, `<`, `>`, `"` and `'` replaced by `&amp;`, `&lt;`, `&gt;`, `&quot;` and `&#39;` |
| `escape.xml(text)` | `&`, `<`, `>`, `"` and `'` replaced by `&amp;`, `&lt;`, `&gt;`, `&quot;` and `&apos;` |
| `escape.url(text)` | Every byte of the UTF-8 encoding written as `%` and two uppercase hexadecimal digits, except the letters `A` to `Z` and `a` to `z`, the digits, and `-`, `.`, `_`, `~` |

---

# 16. Typed values in data files

Conformance cases, plans and events hold GDX values in JSON or in YAML. The notation below keeps the type of every value. It is safe for a reader whose numbers are floats.

| Value | Notation |
|---|---|
| `null` | `null` |
| `bool` | `true`, `false` |
| `string` | A string |
| `int` | A number without fraction and exponent, if its size is at most 9007199254740991; or `{"$int": "…"}` with the decimal text, for any integer |
| `float` | `{"$float": "…"}` with the text form of section 9.1 |
| `duration` | `{"$duration": "…"}` with the text form of section 5.3 |
| `datetime` | `{"$datetime": "…"}` with the text form of section 6.2 |
| `bytes` | `{"$bytes": "…"}` in base64 |
| `list` | An array |
| `map` | `{"$map": {…}}` with the entries |
| Record | An object with the fields that are present |
| A missing value on its own | `{"$missing": true}` |
| A sensitive value; in the record of a run, also a value that the record does not hold (command-line.md, "History") | `{"$redacted": true}` |
| A value that is unknown in a dry run (dry-run.md, section 3) | `{"$unknown": true}` |
| A stream that is a file on a machine ([network.md](network.md), section 10.5) | `{"$stream": {"file": "…", "session": "…"}}` with the path and the name of the session, or `local` |

Rules:

- A marker is an object with exactly one key, and this key is one of `$int`, `$float`, `$duration`, `$datetime`, `$bytes`, `$map`, `$missing`, `$redacted`, `$unknown` and `$stream`. Every other object is a record.
- A record field whose name starts with `$` is written with one more `$` in front. A record can have several such fields, and it never looks like a marker.
- The object inside `$map` holds the entries of the map. Its keys are the keys of the map as they are, also if they start with `$`.
- A missing field of a record is left out.
- A float is never written as a bare number, and an integer never as `{"$float": …}`.
- A reader accepts the text of `$float`, `$duration` and `$datetime` in the form of section 10.1. A writer uses the text form.

Two notations are equal if they denote the same value: the two forms of an integer are equal, and the order of the keys of an object does not matter.

The notation gives the fields of a record but not their order. Where the order matters, the type of the record gives it. A data file names a type in the grammar of gdx.md, section 33.2.

A sensitive value never appears in a data file in another form than `{"$redacted": true}`.

`$stream` appears only in what an engine writes: events, the record of a run and the result of a run. A stream is never a parameter, so arguments never hold it.

---

# 17. Source positions and diagnostics

A source file is a sequence of bytes in UTF-8. Bytes that are not valid UTF-8, U+0000, and a carriage return without a line feed behind it are the error `GDX1001`. A byte order mark is not skipped; at the start of a file it is the error `GDX1007`.

A position has a line and a column.

- The first line is line 1. A line ends with a line feed. A carriage return before the line feed belongs to the end of the line.
- The first character of a line is in column 1. Every code point counts as one column, also a tab and a character that a terminal shows wider or not at all.
- A position inside a string, a block literal or an interpolation is a position in the file, like any other.

An implementation can also give the offset in bytes from the start of the file, starting at 0. The offset is not compared between implementations.

A diagnostic has a code, a position and a message.

- The code and the position are normative. The position is the first character of the thing that [diagnostics.yaml](diagnostics.yaml) names for the code.
- The message, a suggestion and the end of a range are not normative.
- If a file has several errors, an implementation reports them in the order of their positions. If two have the same position, the one with the smaller code comes first. The first one is normative. An implementation should report every error that does not follow from an earlier one.
- The order in which an implementation examines a file does not matter. The rules of gdx.md, section 29.7, make sure that an error causes no second diagnostic, so every order of work gives the same first diagnostic.
- In a project of several files, the files are ordered by their names (section 2.2). The name of a file is its path from the root of the project (gdx.md, section 13.2). The first diagnostic of the first file that has one is normative.
- The stages apply to a project as a whole. If one file has an error of syntax, no file gets a diagnostic of the check.
- A diagnostic of a later stage is reported only if the earlier stages found no error.

An error during evaluation or execution has the position of the source that failed, as [diagnostics.yaml](diagnostics.yaml) says for its code. A compiled program reports the same position.

---

# 18. Limits

An implementation accepts at least the sizes below. Beyond them it can stop with the code in the table.

| Limit | At least | Code |
|---|---|---|
| Nesting of blocks, brackets, interpolations and operators in a source file | 64 levels | `GDX1102` |
| Nesting of a JSON or YAML document | 100 levels | `GDX4012` |
| Length of a regular expression | 1000 characters | `GDX4012` |
| Number of nodes of a YAML document after the expansion of aliases | 1,000,000 | `GDX4012` |
| Size of a string, a list or a map | What the memory allows | `GDX4012` |
| Size of one file of a project (gdx.md, section 13.2) | 256 MiB (268,435,456 bytes) | `GDX2107` |
| Size of all files of a project together | 1 GiB (1,073,741,824 bytes) | `GDX2107` |

The sizes of a project are the defaults. A tool can let a person set other limits for a project ([command-line.md](command-line.md), "The project"); a file above a limit that a person set is `GDX2107` as well.

A conformance case does not test the space between a guaranteed size and the point where an implementation stops.
