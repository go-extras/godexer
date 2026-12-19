package cmdline_test

import (
	"testing"

	qt "github.com/frankban/quicktest"

	"github.com/go-extras/godexer/internal/cmdline"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		text string
		want int64
		err  string
	}{
		{"1000000", 1000000, ""},
		{"512B", 512, ""},
		{"4KiB", 4 << 10, ""},
		{"512MiB", 512 << 20, ""},
		{"2GiB", 2 << 30, ""},
		{"1TiB", 1 << 40, ""},
		{"8388607TiB", 8388607 << 40, ""},
		{"8388608TiB", 0, `the size "8388608TiB" is larger than .*`},
		{"99999999999999999999", 0, `the size .* is larger than .*`},
		{"0", 0, `the size "0" is zero`},
		{"0MiB", 0, `the size "0MiB" is zero`},
		{"", 0, `"" is not a size.*`},
		{"-1", 0, `"-1" is not a size.*`},
		{"1.5GiB", 0, `"1.5GiB" is not a size.*`},
		{"10MB", 0, `"10MB" is not a size.*`},
		{"10mib", 0, `"10mib" is not a size.*`},
		{"10 MiB", 0, `"10 MiB" is not a size.*`},
		{"MiB", 0, `"MiB" is not a size.*`},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			c := qt.New(t)
			got, err := cmdline.ParseSize(tt.text)
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.Equals, tt.want)
		})
	}
}

func TestReadManifestLimits(t *testing.T) {
	tests := []struct {
		name, text string
		want       cmdline.ManifestLimits
		err        string
	}{
		{"both", "limits:\n  file: 512MiB\n  project: 2GiB\n", cmdline.ManifestLimits{File: 512 << 20, Project: 2 << 30}, ""},
		{"number of bytes", "limits:\n  file: 1000\n", cmdline.ManifestLimits{File: 1000}, ""},
		{"none", "secrets:\n  a: {env: A}\n", cmdline.ManifestLimits{}, ""},
		{"unknown limit", "limits:\n  files: 1MiB\n", cmdline.ManifestLimits{}, `limits.files: unknown limit; use file or project`},
		{"bad size", "limits:\n  file: 1MB\n", cmdline.ManifestLimits{}, `limits.file: "1MB" is not a size.*`},
		{"zero", "limits:\n  project: 0\n", cmdline.ManifestLimits{}, `limits.project: the size "0" is zero`},
		{"number above int64", "limits:\n  project: 18446744073709551615\n", cmdline.ManifestLimits{}, `limits.project: the size "18446744073709551615" is larger than .*`},
		{"no size", "limits:\n  file: [1]\n", cmdline.ManifestLimits{}, `limits.file: a size is a string .*`},
		{"not YAML", "limits: [", cmdline.ManifestLimits{}, "yaml: .*"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := qt.New(t)
			got, err := cmdline.ReadManifestLimits([]byte(tt.text))
			if tt.err != "" {
				c.Assert(err, qt.ErrorMatches, tt.err)
				return
			}
			c.Assert(err, qt.IsNil)
			c.Assert(got, qt.Equals, tt.want)
		})
	}
}
