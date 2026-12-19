.PHONY: help build test coverage fuzz fmt lint clean

FUZZTIME ?= 30s

help:
	@echo "Available targets:"
	@echo "  build      Build the godexer command"
	@echo "  test       Run the tests with the race detector"
	@echo "  coverage   Run the tests and check the coverage threshold"
	@echo "  fuzz       Fuzz the parsers, the formatter and the checker, each for FUZZTIME (30s)"
	@echo "  fmt        Format the Go code"
	@echo "  lint       Run golangci-lint and the repository checks"
	@echo "  clean      Remove build artifacts"

build:
	go build -o bin/godexer ./cmd/godexer

test:
	go test -race ./...

coverage:
	scripts/check-coverage.sh

fuzz:
	scripts/run-fuzz.sh FuzzFormat $(FUZZTIME) ./syntax
	scripts/run-fuzz.sh FuzzParseYAML $(FUZZTIME) ./syntax
	scripts/run-fuzz.sh FuzzSoundness $(FUZZTIME) ./internal/engine

fmt:
	golangci-lint fmt

lint:
	golangci-lint run ./...
	scripts/check-go-version.sh

clean:
	rm -rf bin dist coverage.out
