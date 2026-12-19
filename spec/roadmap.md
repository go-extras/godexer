# GDX roadmap

This document is not normative. It records where the design is heading and why, so that today's decisions do not close a way that is wanted later.

## The goal

GDX and godexer should be a light alternative to Ansible. Light means few concepts and a quick start. It does not mean fewer safety checks.

Two ways of use have the same weight:

- **Executor.** An installed `godexer` command runs scenario files from a directory or a repository, on the local machine or on many hosts, with no build step.
- **Embedded.** A program contains its scenarios: loaded through an API, or compiled into source code of the program's language, and shipped as one file.

A feature of Ansible is not copied because Ansible has it. Each item below is measured by the tasks that it serves.

## Where each need is covered

"Language" means gdx.md. "Contract" means a standard operation, a function or a session type with a contract in `contracts/`. "Tool" means the command-line tool or the API of an engine.

| Need | Language | Contract | Tool | Left out |
|---|---|---|---|---|
| Inventory | Typed data, `each`, sessions per iteration | A dynamic source is an operation | Reads argument files | A separate inventory language |
| Privilege elevation | Sessions that use sessions | Session type `sudo` | | A `become` property |
| Facts | `match` on the result | Operation `facts` | | Implicit gathering |
| State operations | `changed`, `readOnly`, `notify` | Composed operations in GDX | | |
| Check mode and diffs | Planning, unknown values | Capabilities `planning`, `diff` | `plan` command | |
| Handlers | `handler`, `notify` | | | |
| Batches, rolling runs, failure limits | `each`, `concurrency`, `maxFailures` | Function `chunk` | | A `serial` keyword |
| Unreachable hosts | Failed iteration, `outcome` | | Report | A separate host state |
| Running a part | Parameters, `when`, small modules | | Runs any module file | Tags |
| Secrets at rest | `secret` declarations only | | Secret providers | Encrypted text in scenarios |
| Sharing modules | `extension`, `import` | Extensions made of GDX modules | Fetching, vendoring, lock file | Fetching during a run |
| Requirements on the target | | Session types | | An agent, an interpreter |

### Inventory

An inventory is data, and GDX already has typed data. A host is a record, the inventory is a list or a map of records, and a variable of a host is a field with a type.

```gdx
type Host:
    name: string
    address: string
    user: string = "deploy"
    roles: list[string] = []

param hosts: list[Host]
param only: list[string] = []

values:
    selected: collect
        each: host in hosts
        when: len(only) == 0 or host.name in only
        item: host
```

- **Where it comes from.** The executor decodes an argument file in YAML or JSON against the input contract of the scenario (gdx.md, section 17.5). An error names the path in the file. A program passes values through the API. A dynamic source, such as a cloud API, is an operation that returns the same type.
- **How a run selects a part.** The scenario declares a parameter and filters, as above. The tool only passes arguments.
- **Left out.** Group variables, variable precedence and host patterns. A default belongs to the record type, and a difference between groups is a value that the scenario computes, for example with `match`.

Open point: a standard record type `Host` and a standard argument name would let the tool offer `--limit` without knowing the scenario. This is a convention, not a language feature. It can wait until real scenarios show the common shape.

### Privilege elevation

Draft 2 has no word about it. Draft 3 solves it without a new concept: `sudo` is a session type that works through another session (gdx.md, section 25.9).

- For one operation: name the session, `admin.exec` in place of `remote.exec`.
- For a group: declare the session in the group.
- For a module: the caller passes the session with the privileges that it wants to grant. The module declares `session target: host` and does not know.

A password for `sudo` is a secret setting of the session. It goes to the standard input of `sudo` and never into an argument.

Left out: a `become` property on operations. It would be a second way to say what a session already says, and it would need a rule for every place where it can stand.

### Facts

`facts` returns a typed record with the operating system, its version, the kernel and the machine type (contracts/core.yaml). It is an ordinary operation: it runs when the scenario calls it, and its cost is visible. Nothing is gathered implicitly at the start of a run.

`facts` is a composed operation. It reads `/etc/os-release` and calls `uname` through `host`, so it works for every session type without more code.

### State operations and the meaning of "changed"

The operations for files, directories, packages, repositories, services, users and scheduled jobs are composed operations: GDX modules on top of `host`, published as commands (gdx.md, section 30.10). Their contracts and modules are not written yet. They are the next large piece of work after the engine.

The language already has what they need:

- `changed` has three states (gdx.md, section 16.3): `true` when the operation observed that it altered the state, `false` when it found the desired state or only read, and null when it cannot tell. An arbitrary process is null unless `changedWhen` says more.
- The usual shape is: a probe with `readOnly: true`, a guard on its result, and the action with `changedWhen`. The result of the module aggregates its steps.
- `notify` runs a handler only after a definite change.

A composed operation that only wraps one command for one package manager is easy. The value is in the contract: one `package` operation with the same arguments on every system, chosen by `match` on `facts`.

### Check mode and diffs

gdx.md, section 29.6, defines planning. For composed operations it works without extra design: in a dry run the probes run, because they are read-only, and the guarded actions are reported as planned. A value that depends on an action that did not run is unknown, and the plan shows it as such.

The tool needs a `plan` command, a way to show diffs, and a setting for how far it trusts `readOnly: true` on a process (gdx.md, section 12.7).

### Handlers, batches and rolling runs

Handlers exist (gdx.md, section 27). A run over hosts is a group with `each`, `concurrency` and `maxFailures` (section 15).

`concurrency: 2` is a sliding window: a third host starts when one of two has finished. A rolling update in batches, with a check between the batches, uses the function `chunk` (gdx.md, section 15.8). No `serial` keyword is needed.

A host that cannot be reached fails its iteration. The steps for this host stop, the other hosts continue within `maxFailures`, and the aggregate result lists every iteration with its error. A later group that should skip the failed hosts iterates over the outputs of the first group, which hold the hosts that succeeded.

### Running a part of a scenario

Left out as a language feature. A tag in Ansible is an untyped switch that every task has to carry. GDX has two typed tools for the same need:

- A parameter and a guard on a group.
- Small modules. Every file is a module, and the executor can run any of them directly.

Open point: if this proves too heavy in practice, the tool could accept the names of top-level groups to run. That needs no change of the language.

### Secrets at rest

A scenario never contains a secret value. It declares `secret name: type`, and a provider supplies the value (gdx.md, section 24).

For the executor this means a provider for an encrypted file next to the project, in an existing format such as age or SOPS, and providers for the environment and for a vault. A program supplies its own provider.

Left out: encrypted text inside scenario files. It would bring key management into the language and would make every tool that reads a scenario handle ciphertext.

### Sharing and versioning of modules

The project manifest and its lock file (gdx.md, section 30.3) already pin extensions. An extension can consist of GDX modules only (section 30.10), so the same mechanism shares modules: a name, a version and a digest.

The tool fetches packages into a directory of the project. A check or a run reads only that directory and never the network. A program embeds the same directory. Where packages are published, in a registry or in version control, is a decision for the tool.

### What a target host needs

A POSIX shell and SSH. No interpreter such as Python and no agent.

In detail:

- The session type `ssh` runs processes and transfers files. Where the server offers SFTP, it uses it for files and for file metadata. Otherwise it uses `cat` and the standard input of a process.
- The composed operations use the commands that the task itself needs (`apt-get`, `systemctl`, `useradd`) and a few POSIX tools.
- `sudo` is needed only where a scenario uses that session type.

One point needs care in the design of `sudo`: file metadata without SFTP has no portable command, since `stat` differs between systems.

A way to go faster later, without changing the requirement: compile the part of a scenario that concerns one host into a small program, copy it to the host and run it there. A module written against `host` runs unchanged with the session type `local`. This replaces many round trips by one. It depends on the LLVM target below and is not planned yet.

## The executor without a build step

- **Project root.** The directory that holds `godexer.yaml`, found from the entry file upward. Without a manifest, the directory of the entry file.
- **Modules and resources.** Relative paths inside the root (gdx.md, section 13.2).
- **Arguments.** Files and flags given to the command.
- **Extensions.** Those built into the command, GDX packages in the project directory, and separate processes that the lock file names. The protocol for separate processes is the precondition for any extension that is neither built in nor written in GDX.
- **Checking.** Every run starts with the full check. The result is the same plan that a build step would produce.

## Compilation targets

A scenario can be compiled into code of any language. The input of every generator is the checked plan (README.md).

The division into primitive and composed operations keeps a new target small: it writes the values and functions, the rules of execution, and the primitive operations. Everything above is GDX and is compiled like the scenario.

### Go

The first target. The plan becomes Go source that uses a runtime package, and the result is one binary. This serves the embedded way of use.

### LLVM

A target of its own: the plan becomes LLVM IR, and LLVM produces machine code. No Go is in the chain.

Decided: the runtime library of this target is written in Rust.

Why it is worth doing:

- One generator gives native code for every platform that LLVM supports, and WebAssembly.
- The programs are small. In a trial, a scenario with one process, a pipeline, an interpolation and a condition gave a 35 KB binary with a minimal runtime in C; the same program in Go has 1.8 MB.
- A runtime that is not written in Go is the real test of the claim that the language does not depend on Go. It must pass the same evaluation and run cases as the Go runtime.

What it costs:

- The runtime library: text, JSON and YAML, files, processes, SSH, TLS, concurrency, cancellation and cleanup. SSH and TLS will dominate its size.
- Debug information that maps machine code to positions in `.gdx` files.

How the pieces fit:

- Generated IR calls the runtime through a C ABI. The representation of text, bytes, lists, maps and records, of missing and null, the ownership of memory, and the way an error and a cancellation come back are described by the target, not by the language.
- The Rust runtime can be shipped as LLVM bitcode and merged with the generated IR. Its functions then become internal and are optimized together with the scenario. A trial gave 320 KB for the runtime with the Rust standard library merged, and 377 KB as a static library.
- Bitcode is specific to a platform, so it is shipped for each one. The LLVM that compiles a scenario must not be older than the LLVM of the Rust compiler that made the bitcode.
- To compile a scenario, a user needs the LLVM code generator and a linker. No Rust toolchain is needed.

What this target requires from the plan is already a requirement in README.md: explicit order of evaluation, explicit cleanup and failure paths, and no operation that is described as a call into a library.

### WebAssembly

WebAssembly could have three roles.

1. **A target for a scenario.** It follows from the LLVM target. A module cannot start a process or open a connection itself, so the host must provide the primitive operations.
2. **A form for extensions.** A module can be loaded by an engine in any language and runs in a sandbox. This fits pure functions, encoders and decoders well: they need nothing from the host. An operation that needs sockets or processes needs imports from the host, or the protocol for separate processes.
3. **The parser and the checker in an editor or a browser.** This already works: the current Go code builds for WASI without changes, and formatting runs. Running a scenario fails there, as expected, because no process can be started.

The primitive operations are the natural interface between a module and its host: the same list serves compiled scenarios and extensions. The contracts are free of any implementation language, so an interface description for WebAssembly can be generated from them when it is needed.

Assessment: do role 3 when an editor integration wants it. Specify the protocol for separate processes first, because it works for every language today. Consider WebAssembly for functions after that. Do not fix an interface format now; the component model is still moving.

### Other languages

Python or TypeScript as targets are possible through the same plan. Nothing is planned. Nothing in the plan or in the contracts stands in the way.

## Suggested order of work

1. The checker: names, types, presence, with `contracts/functions.yaml`. Evaluation cases.
2. The formats of the plan and of events. Run cases with a scripted world.
3. The engine with the primitive operations: `local`, `ssh`, `sudo`.
4. The composed operations in GDX with their contracts: `facts`, files and directories, packages, services, users.
5. The executor: `run`, `check`, `plan`, argument files, secret providers, packages in the project directory.
6. The Go target.
7. The protocol for extensions in a separate process.
8. The LLVM target with the Rust runtime, then WebAssembly.

## Open points

- A standard `Host` type and argument name for inventories.
- Whether the tool should run top-level groups by name.
- A source for the current time. The language has no function that reads the clock, because a function is pure. An engine could bind the start time of the run as a value.
- Case mapping outside ASCII. `lower` and `upper` change ASCII letters only, so that no implementation needs Unicode tables. Unicode case mapping would need a table shipped with the specification.
- Binary files: `readfile` returns text. Reading bytes needs a second operation or an argument.
- A YAML form for `collect` and for typed construction.
