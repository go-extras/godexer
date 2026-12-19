# AGENTS.md

godexer runs declarative scenarios. Version 1 reads YAML and JSON; version 2 is
the GDX language, which is specified in `spec/` or, until that directory
exists, in `docs/design/`. These are the rules for every change, for people and
for coding agents.

## Where work happens

Work on a branch that starts at `origin/master`, in a linked worktree when
several changes are in progress. Do not touch changes that are not yours.
`master` accepts only squash merges of pull requests.

## Before the change

1. Find the nearest implementation, its caller, and its tests.
2. Open an issue before a change that alters behavior.
3. Make the smallest complete change. Fix the cause instead of weakening a
   check or an assertion.

## The language

- The specification decides. If the code has to differ, change the
  specification in the same pull request and say so in its description.
- The language does not depend on Go. Rules, grammar, diagnostic codes, and
  conformance cases are text and data that an implementation in another
  language can use.
- The code and the position of a diagnostic are part of the language. The text
  of the message is not.

## Go code

- `.golangci.yml` is a contract. Fix the code instead of weakening it. A
  `//nolint` comment names the linter and the reason.
- Every package has a package comment.
- The Go version is declared once, as the `toolchain` directive of `go.mod`.
  The `go` directive is the oldest version that users of the library need;
  raise it only on purpose.
- Use `go get` to change dependencies and commit `go.mod` with `go.sum`.

## Tests

- A bug fix has a regression test that fails without the fix.
- Tests are black-box by default and use table rows that hold data. Assertion
  helpers are the testing package or [quicktest](https://github.com/frankban/quicktest)
  as `qt`; testify is not allowed.
- Run `make test lint` before a pull request. `make coverage` and `make fuzz`
  run the other checks of CI.

## Text

Use plain American English in code, comments, documentation, issues, and pull
requests: short sentences, concrete nouns, active voice. Update the
documentation in the same change when behavior changes.

## Pull request descriptions

Use [the template](.github/pull_request_template.md), keep its headings, and
start with `Summary`. Describe the complete difference to `master`. Say which
checks passed, failed, or did not run.

### Before and after diagram

Every pull request has a simple fenced Mermaid diagram in `Expected outcome`
with the parts `Before` and `After (with this PR)`, showing the same scenario.
For internal changes, show what changes for a contributor.
