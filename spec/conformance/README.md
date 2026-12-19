# Conformance suite

The suite describes the behavior of the language as data. An implementation in
any programming language can read it and compare its own results. If the suite
and an implementation disagree, one of them has a bug; the specification
decides which.

There is one directory per stage. An implementation that supports only some
stages runs only their directories.

| Directory | Stage | Result |
|---|---|---|
| `syntax` | Parsing and formatting | Accepted or rejected, canonical text |

## Files

A file is YAML 1.2 with one mapping. Its only key is `cases`, a list. Read it
with a parser that keeps strings as they are: the sources contain tabs,
trailing spaces and carriage returns, written with escapes.

## Cases of the `syntax` stage

| Key | Meaning |
|---|---|
| `name` | Unique within the file |
| `source` | Text of a `.gdx` file |
| `formatted` | Canonical text of the source. Formatting it again must not change it |
| `error` | The source is rejected. `code` is a code from [diagnostics.yaml](../diagnostics.yaml), `at` is `line:column` |

A case has `formatted` or `error`, never both. A case without either must be
accepted.

`error` is the first error in the order of positions. An implementation can
report more errors after it. Their number, and the text of all messages, are
its own choice.
