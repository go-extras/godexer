#!/usr/bin/env bash
# The Go toolchain is declared once, as the "toolchain" directive of go.mod.
# Workflows read it with go-version-file, and golangci-lint takes its version
# from go.mod. A second copy would stay behind when a dependency bump moves the
# first one.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

status=0
if ! grep -Eq '^toolchain go[0-9.]+$' go.mod; then
	echo 'go.mod has no toolchain directive' >&2
	status=1
fi
if grep -nE '^[[:space:]]*go-version:' .github/workflows/*.yml; then
	echo 'use "go-version-file: go.mod" instead of "go-version"' >&2
	status=1
fi
if grep -nE '^[[:space:]]*go:[[:space:]]*[^[:space:]]' .golangci.yml; then
	echo 'remove the "go" key, golangci-lint reads go.mod' >&2
	status=1
fi
exit "$status"
