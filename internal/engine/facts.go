package engine

import (
	"context"
	"errors"
	"strings"

	"github.com/go-extras/godexer/diag"
	"github.com/go-extras/godexer/internal/host"
)

// osReleaseFile describes the operating system on most systems of the Linux
// family.
const osReleaseFile = "/etc/os-release"

// facts describes a machine (contracts/core.yaml). It runs uname and reads
// osReleaseFile through the host, so it works through every session.
func facts(ctx context.Context, c *call) error {
	c.changed = new(false)
	exit, err := c.host.Exec(ctx, host.Process{Args: []string{"uname", "-s", "-n", "-r", "-m"}})
	if err == nil && (exit.Code == nil || *exit.Code != 0) {
		err = &host.Error{Code: diag.UnacceptedExitCode, Msg: "uname failed: " + strings.TrimSpace(exit.Stderr)}
	}
	if err != nil {
		return err
	}
	fields := strings.Fields(exit.Stdout)
	if len(fields) != 4 {
		return &host.Error{Code: diag.OperationFailed, Msg: "unexpected output of uname: " + strings.TrimSpace(exit.Stdout)}
	}
	kernel, hostname, release, machine := fields[0], fields[1], fields[2], fields[3]
	system := map[string]any{"id": strings.ToLower(kernel), "like": make([]any, 0), "version": release}
	text, err := c.host.ReadFile(ctx, osReleaseFile)
	switch known, ok := errors.AsType[*host.Error](err); {
	case err == nil:
		system = osRelease(text)
	case !ok || known.Code != diag.FileNotFound:
		return err
	}
	c.output = map[string]any{"os": system, "kernel": kernel, "machine": machine, "hostname": hostname}
	return nil
}

// osRelease reads the fields of os-release(5). A missing ID is "linux".
func osRelease(text string) map[string]any {
	values := make(map[string]string)
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		values[key] = unquote(value)
	}
	like := make([]any, 0)
	for id := range strings.FieldsSeq(values["ID_LIKE"]) {
		like = append(like, id)
	}
	out := map[string]any{"id": values["ID"], "like": like, "version": values["VERSION_ID"]}
	if out["id"] == "" {
		out["id"] = "linux"
	}
	if name, ok := values["VERSION_CODENAME"]; ok {
		out["codename"] = name
	}
	return out
}

// unquote removes the quotes of a value of os-release(5) and the escapes
// inside double quotes.
func unquote(v string) string {
	if len(v) < 2 || v[0] != v[len(v)-1] || v[0] != '"' && v[0] != '\'' {
		return v
	}
	quote, v := v[0], v[1:len(v)-1]
	if quote == '\'' {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); i++ {
		if v[i] == '\\' && i+1 < len(v) && strings.IndexByte("\"\\$`", v[i+1]) >= 0 {
			i++
		}
		b.WriteByte(v[i])
	}
	return b.String()
}
