package diag_test

import (
	"testing"

	"github.com/go-extras/godexer/diag"
)

func TestSuggest(t *testing.T) {
	fields := []string{"cmd", "env", "allowFail", "when", "timeout", "retry", "desc", "notify", "stdout", "exitCode"}
	cases := map[string]string{
		"allow_fail": "allowFail", // the mistake from the issue text
		"allowfail":  "allowFail",
		"AllowFail":  "allowFail",
		"exit_code":  "exitCode",
		"exitcode":   "exitCode",
		"comand":     "",
		"cmds":       "cmd",
		"tiemout":    "timeout",
		"retries":    "",
		"wehn":       "when",
		"descr":      "desc",
		"xyz":        "",
		"cmd":        "", // an exact match needs no suggestion
	}
	for in, want := range cases {
		if got := diag.Suggest(in, fields); got != want {
			t.Errorf("Suggest(%q) = %q, want %q", in, got, want)
		}
	}
}
