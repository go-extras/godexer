# Contributing to godexer

Thanks for your interest in improving godexer. This page covers reporting an issue, proposing a change, and the checks that a change has to pass. [AGENTS.md](AGENTS.md) has the rules for the code, the language, and pull requests.

## Code of Conduct

Participation is covered by the [Code of Conduct](CODE_OF_CONDUCT.md).

## Ways to contribute

- Ask questions and discuss ideas in [Discussions](https://github.com/go-extras/godexer/discussions)
- Report bugs and request features via GitHub Issues; the issue forms ask for what is needed
- Improve documentation (README, examples, comments)
- Triage issues, reproduce problems, and share workarounds
- Submit pull requests for fixes and enhancements

## Reporting issues

Before filing a new issue:
- Search existing issues to avoid duplicates
- Include minimal, reproducible examples (code snippets and the scenario YAML if relevant)
- Provide environment details: OS, Go version (`go version`), and the library version (commit or tag)
- Share expected vs actual behavior and logs if possible

Link: https://github.com/go-extras/godexer/issues

## Development setup

Requirements:
- Go 1.26+ (CI runs on 1.27.x)
- golangci-lint (optional, recommended)

Common tasks:

```sh
make build      # the godexer command
make test       # tests with the race detector
make lint       # golangci-lint and the repository checks
make coverage   # tests and the coverage threshold
make fuzz       # the parser and the formatter for 30 seconds
```

## Dependencies

- Use `go get` to add or update dependencies; do not edit `go.mod` by hand.
- Run `go mod tidy` and commit both `go.mod` and `go.sum`.


Examples:

```sh
# Run the local example
go run ./example/local

# See example/ssh/main.go for flags used to run the SSH example
```

## Testing guidelines

- Prefer table-driven tests
- Use frankban/quicktest with the alias `qt` (import as `qt`).
- In table-driven tests, use `t.Run()` for subtests; within each subtest initialize a new quicktest instance: `c := qt.New(t)`.
- Prefer `qt.IsNotNil(value)` over `qt.Not(qt.IsNil(value))` for nil checks.
- Keep happy-path and error-path cases clearly separated (dedicated subtests or distinct test functions).
- Write tests in `*_test.go` files and the `_test` package when practical.

## Style and conventions

- Go formatting: `gofmt` or `goimports`.
- Keep public APIs documented with GoDoc comments.
- Write all code comments and documentation in English.
- Maintain clear, minimal, and focused changes.
- Add comments for non-obvious logic.

## Branching and pull requests

- Create feature branches from `master`.
- Keep pull requests small and focused; include tests and docs updates.
- Ensure `make test lint` passes locally; run `go mod tidy`.
- CI runs the build, tests with the race detector, lint, govulncheck, a short fuzz run, and a coverage check (70%). A pull request must pass all checks, and its review conversations must be resolved.
- Use the [pull request template](.github/pull_request_template.md).

## Commit messages

- Use clear, imperative-style messages (e.g., "Add X", "Fix Y")
- Reference issues when applicable (e.g., "Fixes #123")

## Versioning and releases

- The project follows semantic versioning where practical; current status is Alpha and may include breaking changes

## Security

Report a vulnerability with a [private report](https://github.com/go-extras/godexer/security/advisories/new). Do not open a public issue for it.

## License

By contributing, you agree that your contributions will be licensed under the project’s MIT License.

