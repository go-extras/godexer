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
| `yaml` | Reading the YAML form | Rejected, or the GDX text that a YAML file denotes |
| `check` | Names, types and constants | Accepted or rejected |
| `evaluate` | Parameters, values and expressions, without operations | The output, or an error |
| `run` | Operations, against scripted machines | The operations that ran, the status, and the output or an error |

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

## Cases of the `yaml` stage

[yaml.md](../yaml.md), section 12, defines the keys of a case: `source` with
`gdx` or `error`, or `files` with `ok` or `error`. The entry of a case with
`files` is `main.yaml`, or `main.gdx` if there is no such file.

## Cases of the `check` stage

| Key | Meaning |
|---|---|
| `name` | Unique within the file |
| `source` | Text of a `.gdx` file. It has no syntax errors |
| `files` | Instead of `source`: the texts of several files by their names. The entry is `main.gdx` |
| `ok` | `true` if the source must be accepted |
| `error` | As above, and `file` if the error is not in `main.gdx`. Its position depends on no order of work: see [gdx.md](../gdx.md), section 29.7 |

## Cases of the `evaluate` stage

| Key | Meaning |
|---|---|
| `name` | Unique within the file |
| `source` | Text of a `.gdx` file that the check accepts |
| `args` | The supplied arguments by name, in the notation of [portability.md](../portability.md), section 16 |
| `output` | The output in the same notation. `{$missing: true}` if the scenario declares none |
| `error` | The error that ends the evaluation, with its code and position |

The notation does not keep the order of the fields of a record. Cases where
the order matters compare the text that `json` or `yaml` returns.

## Cases of the `run` stage

A script stands for the machines that a scenario works on. [The overview of
the specification](../README.md) defines the keys of a case and the rules of
the script.

`output` is missing if the scenario declares none.

A network operation of the extension `godexer/http` (network.md) is an entry
of `world` with its name, such as `http.get`, as an operation of `host` is.
The script stands for the machine and the server together:

| Operation | `args` that reach the machine | `result` |
|---|---|---|
| `http.get`, `http.post`, `http.put`, `http.patch`, `http.delete` | `url`, `headers`, `body`, `user`, `password`, `ca`, `connectTimeout`, `redirects`, `maxBody` | `statusCode`, `headers` with names in lower case, and `body` |
| `http.check` | `url`, `headers`, `user`, `password`, `ca`, `connectTimeout`, `redirects` | `statusCode` |
| `http.download` | `url`, `to`, `sha256` in lower case, `permissions`, `headers`, `user`, `password`, `ca`, `connectTimeout`, `redirects` | `changed` |
| `http.upload` | `path`, `to`, `method`, `headers`, `user`, `password`, `ca`, `connectTimeout` | `statusCode`, missing for a scheme without a status |

`redirects` is `0` where the operation follows none. A missing `password` is
null, and a missing `headers` is an empty map. `body` is missing without a
body. It is a stream as the README of the specification says for every
stream: `{$stream: {file: …}}` for a file of the machine of the request, and
otherwise the content that the engine read, a string or `bytes`.

`read` has no machine. It reads a stream through `fs.open` of the machine of
the file, also of `local`.

The engine under test judges what the machine returns: it applies `expect`,
compares the length of `body` with `maxBody` (`GDX5008`), and sets `outcome`
and `changed`. A failure of the transfer, such as `GDX5501` or `GDX5505`, is
a `failure` of the entry. For `http.download` the machine does the whole
work, including the digest (`GDX5506`) and a status outside 200 to 299
(`GDX5503`).

The cases do not test how a machine reaches the network. Tests against real
servers do that, as for the session types.

A case with `dryRun: true` makes a dry run. [dry-run.md](../dry-run.md),
section 10, defines what `world` and `calls` hold in such a case. In a dry
run `http.download` compares and fetches nothing (network.md, section 9.3):
its entry in `world` has `dryRun: true` among its `args`, and its `result`
has `changed` as `true`, `false`, or null if only the content of the URL can
tell.

A case with `earlier` makes two runs: an earlier run, and a run that
continues it from its record. [resume.md](../resume.md), section 12, defines
the keys of such a case.
