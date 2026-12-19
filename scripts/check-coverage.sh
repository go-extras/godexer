#!/usr/bin/env bash
# Runs the tests with coverage and fails below the threshold.
set -euo pipefail

threshold="${COVERAGE_THRESHOLD:-70.0}"
profile="${COVERAGE_PROFILE:-coverage.out}"

go test -covermode=atomic -coverprofile="$profile" ./...

coverage="$(go tool cover -func="$profile" | awk '/^total:/ {gsub(/%/, "", $3); print $3}')"

awk -v coverage="$coverage" -v threshold="$threshold" 'BEGIN {
	if (coverage + 0 < threshold + 0) {
		printf "coverage %.1f%% is below the threshold of %.1f%%\n", coverage, threshold
		exit 1
	}
	printf "coverage %.1f%% meets the threshold of %.1f%%\n", coverage, threshold
}'
