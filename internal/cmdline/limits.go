package cmdline

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"

	"gopkg.in/yaml.v3"
)

// sizeUnits are the factors of the units of a size (spec/command-line.md,
// "The project").
var sizeUnits = map[string]int64{"": 1, "B": 1, "KiB": 1 << 10, "MiB": 1 << 20, "GiB": 1 << 30, "TiB": 1 << 40}

var sizeForm = regexp.MustCompile(`^([0-9]+)(B|KiB|MiB|GiB|TiB)?$`)

// ParseSize reads a size in bytes: digits with an optional unit B, KiB,
// MiB, GiB or TiB, such as 512MiB. The size is greater than zero.
func ParseSize(text string) (int64, error) {
	m := sizeForm.FindStringSubmatch(text)
	if m == nil {
		return 0, fmt.Errorf("%q is not a size: write digits and an optional unit B, KiB, MiB, GiB or TiB, as in 512MiB", text)
	}
	n, ok := new(big.Int).SetString(m[1], 10)
	if !ok {
		return 0, fmt.Errorf("%q is not a size", text)
	}
	n.Mul(n, big.NewInt(sizeUnits[m[2]]))
	switch {
	case n.Sign() == 0:
		return 0, fmt.Errorf("the size %q is zero", text)
	case !n.IsInt64():
		return 0, fmt.Errorf("the size %q is larger than %d bytes", text, int64(math.MaxInt64))
	}
	return n.Int64(), nil
}

// ManifestLimits are the limits of size that godexer.yaml sets. A field
// that the file does not set is zero.
type ManifestLimits struct {
	File    int64
	Project int64
}

// ReadManifestLimits reads the key "limits" of godexer.yaml.
func ReadManifestLimits(data []byte) (ManifestLimits, error) {
	var doc struct {
		Limits map[string]any `yaml:"limits"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ManifestLimits{}, err
	}
	var out ManifestLimits
	var errs []error
	for _, key := range slices.Sorted(maps.Keys(doc.Limits)) {
		v := doc.Limits[key]
		var at *int64
		switch key {
		case "file":
			at = &out.File
		case "project":
			at = &out.Project
		default:
			errs = append(errs, fmt.Errorf("limits.%s: unknown limit; use file or project", key))
			continue
		}
		var text string
		switch v := v.(type) {
		case string:
			text = v
		case int:
			text = strconv.Itoa(v)
		case int64: // a large number on a 32-bit system
			text = strconv.FormatInt(v, 10)
		case uint64: // a number above the largest int64
			text = strconv.FormatUint(v, 10)
		default:
			errs = append(errs, fmt.Errorf("limits.%s: a size is a string such as 512MiB, or a number of bytes", key))
			continue
		}
		size, err := ParseSize(text)
		if err != nil {
			errs = append(errs, fmt.Errorf("limits.%s: %w", key, err))
			continue
		}
		*at = size
	}
	return out, errors.Join(errs...)
}
