# The GDX specification

This directory defines GDX, the scenario language of godexer, Version 2. Everything that an implementation of the language has to follow is here, as text and as data. An implementation can be written in any programming language, and a scenario can be compiled into any programming language.

The Go code in this repository is one implementation. It is not part of the definition. Where it disagrees with this directory, the code is wrong.

## Files

| File | Content | Status |
|---|---|---|
| [gdx.md](gdx.md) | The language: syntax, types, execution, contracts, grammar | Normative, Draft 3 |
| [yaml.md](yaml.md) | The YAML form of a scenario: files, the GDX text that a YAML file denotes, positions, diagnostics | Normative |
| [portability.md](portability.md) | Text forms, ranges, ordering, JSON and YAML, regular expressions, source positions | Normative |
| [operations.md](operations.md) | The primitive operations and the state operations, the result of an operation, failures, the end of a run | Normative |
| [execution.md](execution.md) | Repetition, groups, selection, policies, hooks, deadlines and cancellation | Normative |
| [dry-run.md](dry-run.md) | Dry runs: what is performed, unknown values, the prediction of handlers, the report | Normative |
| [resume.md](resume.md) | Resumed runs: which steps are taken from the record of an earlier run, values that are not kept, unknown outcomes | Normative |
| [secrets.md](secrets.md) | Sensitive values: levels, sinks, redaction, sources of secrets | Normative |
| [sessions.md](sessions.md) | Sessions: lifetime, the session types, operations on another machine, lost connections | Normative |
| [events.md](events.md) | The format of the event stream, version 1 | Normative for a stream of events |
| [contracts/functions.yaml](contracts/functions.yaml) | Signatures and error cases of the standard functions | Normative |
| [contracts/core.yaml](contracts/core.yaml) | Contracts of the core operations and of the interface `host` | Normative in part; the file says where |
| [contracts/ssh.yaml](contracts/ssh.yaml) | Contract of the session type `ssh` | Normative |
| [contracts/http.yaml](contracts/http.yaml) | Contracts of the extension `godexer/http` | Normative |
| [diagnostics.yaml](diagnostics.yaml) | Codes of diagnostics and their positions | Normative |
| [command-line.md](command-line.md) | How a tool turns the parameters of a scenario into options | Normative for tools |
| [conformance/](conformance/) | Test cases as data | Tests, not law |
| [roadmap.md](roadmap.md) | What is planned and what is left out, with reasons | Not normative |
| [network.md](network.md), [contracts/http.yaml](contracts/http.yaml) | Network operations and byte streams | Normative in part; the file says where |

Not written yet: the format of the checked plan, and the protocol for extensions in a separate process. This document says what they must contain.

## What is normative

The observable behavior of an implementation is normative. Its structure is not.

Normative:

- Whether a source file is accepted.
- The code and the position of the first diagnostic (portability.md, section 17).
- The canonical text that the formatter writes.
- The value of every expression, including its type, its text form and its serialized form.
- The meaning of a plan: every engine runs every valid plan with the same result.
- The events of a run and its result, for the same answers of the outside world.

Not normative:

- The text of a message, a suggestion, colors and layout.
- The syntax tree and every other internal representation.
- The names of packages, types and functions in an implementation.
- Timing, and the order of events of work that runs concurrently, beyond what the language defines.

If two files of this directory disagree:

1. The grammar of gdx.md, section 33, decides over examples and prose about syntax.
2. A contract file decides over the tables of gdx.md, section 31.
3. portability.md decides over gdx.md about the details of values.
4. A conformance case never decides. A case that contradicts the text is a bug in the case.

## Stages

An implementation is a chain of stages. Each stage has defined input and output, so that stages of different implementations can be combined and tested alone.

```text
source text
    |  parse                         diagnostics GDX1xxx, canonical text
    v
syntax tree (not normative)
    |  check   <- contracts, profile     diagnostics GDX2xxx
    v
plan
    |  run     <- arguments, secrets, sessions
    v
events, result                       errors GDX4xxx, GDX5xxx, GDX6xxx

plan
    |  compile <- a target
    v
program in another language, which gives the same events and result
```

| Stage | Input | Output | An implementation of this stage alone is |
|---|---|---|---|
| Syntax | Source text | Diagnostics, canonical text | A formatter, an editor plugin |
| Check | Source files, contracts, a profile | Diagnostics, a plan | A linter, the front end of a compiler |
| Evaluate | A plan without operations, arguments | A value or an error | A library of the values and standard functions |
| Run | A plan, arguments, secrets, sessions | Events, a result | An engine |
| Compile | A plan | A program | A compilation target |

An implementation says which stages it provides. An engine that reads plans needs no parser. A code generator needs neither a parser nor an engine.

## Contracts and profiles

A scenario is checked against contracts, never against code. A contract describes an operation, a function, a session type or a type in YAML, with the types of GDX only (gdx.md, section 30).

The implementation of a contract can be:

| Kind | Where it runs | Notes |
|---|---|---|
| Built in | Inside the engine or the runtime library | The primitive operations (gdx.md, section 31.3) |
| GDX module | Wherever GDX runs | The composed operations. Portable to every engine and target without more work |
| Separate process | Next to the engine | For an extension in any language. It needs the protocol below |

A profile lists what an engine or a target provides: extensions with their versions, session types, operations, and optional capabilities. The checker takes a profile as input and reports `GDX2104` for anything outside it. A scenario therefore fails at the check, not during the run, when it is moved to a place that lacks something.

The format of a profile is not fixed yet. It is a YAML document with the same names that contracts use.

The profile of the Go engine has the core library, the session types `local` and `sudo`, and the extensions `godexer/ssh` and `godexer/http`. A profile that has an extension binds it to its short name without a declaration: `ssh`, `http`.

## Two ways to use GDX

| | Executor | Embedded or compiled |
|---|---|---|
| What it is | An installed command runs scenario files | A program contains scenarios |
| Modules and resources come from | A project directory | Files inside the program, or code generated at build time |
| The check happens | When the command starts a run, or on request | At build time, or when the program loads the scenario |
| Extensions that are not built in | Separate processes, named in the project manifest and its lock file | Linked into the program, or GDX modules, or separate processes |
| Arguments | Options and an argument file ([command-line.md](command-line.md)), decoded against the contract of the scenario | Values that the program passes, or its own command line by the same rules |
| Secrets and sessions | Providers that the command is configured with | Providers that the program supplies |
| Events | Printed, or written as a stream | Passed to the program |
| Profile | That of the installed engine | That of the program or of the target |

The language, the contracts, the diagnostics, the plan and the events are the same in both. The rules for paths (gdx.md, section 13.2) do not depend on where files are stored, so a project directory and the files inside a program give the same modules.

With the same source files, contracts and profile, an implementation gives the same diagnostics and the same plan in both ways. With the same answers from the outside world, a run gives the same events and the same result.

Nothing is fetched from a network while a scenario is checked or run. A command that installs extensions or modules is a separate step.

## The plan

The plan is the output of the check and the input of every engine and every code generator. Its format will be specified in JSON, with a version number of its own. These requirements are fixed now:

- **Complete.** An engine or a generator needs no source text and no checker. Every name is resolved. Every expression has its type and its presence. Every call names one signature of one function.
- **Explicit order.** The order of evaluation, of steps, of handlers, of cleanup and of failure paths is written out. Nothing is left to a convention of an implementation language.
- **Low level enough for a simple generator.** Shorthand is removed: pipelines are calls, `outputs` is a record, a repeated command is a repeated scope, a trait is applied, a command line is a list of words, and `sh` is an `exec`. Retries, guards, hooks and the publication of results are distinct steps of the plan.
- **No reference to an implementation.** An operation is named by its contract. A plan contains no call into a library of any language.
- **Typed.** Values use the notation of portability.md, section 16. Types are written in the grammar of gdx.md, section 33.2, and record types are listed with their fields in order.
- **Positions kept.** Every node has the position of its source, and every logical frame (gdx.md, section 28.3) is present, so that an engine and a compiled program report errors and events alike.
- **Protected values marked.** The plan says which values are sensitive and which sink each argument is. It contains no secret value.
- **Resources included or named.** A static resource is in the plan, or the plan names it with a digest.

Two checkers can produce different plans for one source. What counts is that every engine gives the same events and result for both. A checker is deterministic: the same input gives the same plan, byte for byte.

## Events

A run reports events. [events.md](events.md) gives them a format: JSON, one object for each event. These requirements hold for every report of events:

- An event belongs to a logical frame and names its position in the source.
- An iteration of a repeated step is a frame of its own. It carries its index in the order of the collection, starting at 0, and its key if the collection is a map.
- The start of an operation carries its description (gdx.md, section 12.8) and its arguments, with sensitive values redacted.
- The end of an operation carries its common result fields.
- While a process runs, its output can be reported in pieces, each with the operation and the stream that it belongs to. The size of a piece is not defined, and a piece does not split a character. The result of the operation holds the complete text in any case. An operation that is marked as sensitive reports no pieces.
- The events of one frame are in order. Events of frames that run concurrently can interleave; a test compares them frame by frame.
- Durations and timestamps are in the events but are not compared by tests.
- In a dry run, the end of a step also says whether the step is planned or unknown, and carries the diff of a file that would change (dry-run.md, section 9).
- In a resumed run, the end of a step says whether its result was taken from the record of the earlier run (resume.md, section 4). A taken operation has no start.

## Extensions in a separate process

An executor gets an extension that is not built in as a separate program. The protocol between the engine and that program will be specified. These requirements are fixed now:

- The extension publishes its contracts. The check uses only them and starts no extension code.
- Messages are JSON, and values use the notation of portability.md, section 16.
- The engine keeps control of order, retries, concurrency, cancellation and redaction. The extension performs single operations and function calls.
- The engine starts only programs that the lock file of the project names.

[roadmap.md](roadmap.md) discusses WebAssembly as a second form for extensions.

## Compilation targets

A compilation target turns a plan into a program in another language. Go is the first target. The design must not close the way for others.

A target consists of a generator and a runtime library. The library provides:

- The values, operators and standard functions, exactly as portability.md and contracts/functions.yaml define them.
- The rules of execution: guards, repetition, limits, retries, hooks, handlers, cancellation, redaction.
- The primitive operations and session types (gdx.md, section 31.3).
- The events.

The composed operations of the standard library are GDX modules. A target gets them by compiling them, without writing them again.

A target publishes its profile. The checker reports what a scenario uses and the target lacks.

How generated code calls the runtime library is the business of the target: the representation of values in memory, who frees it, how an error and a cancellation return. It is not part of the language.

## Conformance

Conformance cases are data in [conformance/](conformance/). A harness in any language reads them. [conformance/README.md](conformance/README.md) defines the cases of the syntax stage and how to run them.

The cases of the later stages have these fields. They use `name`, `source` and `error` like the syntax cases.

**Check**

| Field | Meaning |
|---|---|
| `name` | The name of the case |
| `source` | The text of the scenario; or |
| `files` | A map from the name of a file to its text, for a case with modules. The names are paths from the root of the project. The entry is `main.gdx` |
| `contracts` | Contract documents in addition to those of this directory |
| `profile` | A profile, for a case about `GDX2104` |
| `ok` | `true` if the check finds no error; or |
| `error` | `code`, `at` as `line:column`, and `file` with the name of the file if the error is not in the entry |

`error` is the first diagnostic: by name of the file, then by position, then by code (gdx.md, section 29.7).

**Evaluate**

The scenario of an evaluation case uses no operation. It declares parameters and types, computes values and ends with `output`.

| Field | Meaning |
|---|---|
| `name`, `source`, `files` | As above |
| `args` | The arguments, a record in the notation of portability.md, section 16 |
| `output` | The expected output, in the same notation; or |
| `error` | `code` and `at` of the evaluation error, and `file` if it is not `main.gdx` |

A case can have several files: modules, external templates and resources.

**Run**

A run case replaces the machines with a script.

| Field | Meaning |
|---|---|
| `name`, `source`, `files`, `args` | As above |
| `world` | The script: a list of entries, each for one operation on a machine |
| `status` | The expected status of the run: `success` or `failed`; `refused` for a resumed run whose record cannot be used |
| `output` | The expected output of the scenario, in the notation of portability.md, section 16 |
| `error` | For a failed run: `code` and `at`; `file` if the failure is not in the entry file; `frames` if it is inside a module; `message` for the code `GDX5001` |
| `calls` | The operations that the run performs, in their order |
| `cancelAt` | The time on the clock of the case at which the run is canceled |
| `machines`, `sessions` | The scripted machines of the case by name, and the machines of the required sessions of the entry scenario (sessions.md, section 9) |
| `dryRun` | `true` for a dry run. dry-run.md, section 10, gives the keys that such a case adds to the entries of `calls` |
| `earlier`, `unknown` | For a resumed run: the earlier run that the case continues, and the decision for steps with an unknown outcome (resume.md, section 12) |

An entry of `world`:

| Key | Meaning |
|---|---|
| `machine` | `local` for the machine that runs the engine, or the name of a machine of `machines` |
| `operation` | An operation of `host`: `exec`, `readfile`, `writefile`, `fs.stat` or `fs.list`; `fs.open`, the read of a stream from a file of the machine; or a network operation by its name, such as `http.get` (network.md) |
| `args` | Arguments that the operation must have, in the notation of portability.md, section 16. An argument that is not listed is not compared |
| `result` | The result fields that the machine returns: `exitCode`, `stdout` and `stderr` for `exec`; `output` for `readfile`, `fs.stat` and `fs.list`; `changed` for `writefile`; `content` for `fs.open`, a string or `bytes`; for a network operation, see [conformance/README.md](conformance/README.md) |
| `failure` | The failure that the machine reports: `code`, and optionally `message`. It can stand next to `result`, for a process that was ended by a signal, and for `fs.open`, whose read then fails after the content |
| `duration` | How long the operation takes on the clock of the case. Without it, no time |

An entry of `calls` has `operation` and `args` with the same meaning, `machine` for an operation of `host`, and `description` if the case compares it.

A module invocation that is entered has an entry of its own in `calls`. In the place of `operation` it has `module`, with the name of the file of the module. Its `args` are the parameters of the module after binding and defaults; as always, a parameter that is not listed is not compared. The entries of the steps of the module follow it. An entry of a step that stands in another file than the entry file has `file`, with the name of that file.

`frames` of an error lists the invocations that led to the failure, from the innermost to the entry file, each as `name:line:column`.

`secrets` gives the values of the secrets of the entry scenario, by name. In `calls` and in `output`, a value that is not public is `{$redacted: true}`. In the `args` of an entry of `world` the real value stands, because the machine receives it (secrets.md, section 10).

A run case has a clock of its own. It starts at zero and moves only when something takes time: `sleep`, a wait between two tries, and an operation whose entry has `duration`. Nothing waits in real time. A deadline and `cancelAt` are moments on this clock. An operation that is ended before its `duration` is over returns nothing: for `exec`, `stdout` and `stderr` are empty and `exitCode` is null.

`calls` has two more kinds of entries:

- A wait between two tries is an entry with the single key `wait` and the duration. A wait of `0s` has no entry. Every try is an entry of its own.
- Where steps run at the same time, their order is not fixed. An entry with the single key `interleaved` holds a list of sequences. The engine must perform all their entries, each sequence in its order; how the sequences mix does not matter. A case gives every iteration, or every step of a batch, as one sequence.

The steps of a hook are entries like all others.

Rules:

- The script stands for the machine, not for the engine. It returns what a machine observes, such as the exit code of a process. The engine under test applies `okCodes` and `readOnly`, evaluates `output`, and decides how the run goes on.
- `message`, `sleep` and `fail` are performed by the engine and have no entry in `world`. `sleep` does not wait in a test.
- An operation is answered by the first entry that was not used before and that has its machine, its operation and its arguments. An operation without such an entry fails the case. So does an entry that is not used.
- `calls` lists every operation that started, also `message`, `sleep` and `fail`. An operation that was skipped is not listed. Neither is one that a resumed run took from the record.
- A composed operation, such as `facts` or `package`, has one entry in `calls`. The calls of `host` that it makes are answered by entries of `world` and are not listed in `calls`.
- An invocation of `sh` is an `exec` (operations.md, section 3.7). In `world` and in `calls` it is an entry of `exec`, with the `cmd` and the `env` of that section. A command line is the list of its words.
- The `duration` of a result is never part of a case.
- A stream (network.md, section 10) is read by the operation that takes it. If its file is on the machine of that operation, the argument of `world` is `{$stream: {file: …}}` and the machine reads the file itself. Otherwise the engine reads the stream through `fs.open` of the machine of the file, and the argument is the content that it read. `fs.stream` itself makes no call of `host`; its entry in `calls` has no `machine` when its session is not open yet.

**Which stages an implementation must pass**

| Implementation | Stages |
|---|---|
| Formatter | Syntax |
| Checker | Syntax, Check |
| Engine that reads source | All |
| Engine that reads plans | Evaluate, Run, with plans from a conforming checker |
| Compilation target | Evaluate, Run: each case is compiled and the program is run |

## Versions

The language has a version (2) and the specification has a draft number. A source file selects the language version (gdx.md, section 36.1). A plan, an event stream and the extension protocol will each carry a format version of their own, so that they can change without a new language version.
