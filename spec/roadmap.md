# GDX roadmap

This document is not normative. It records where the design is heading and why, so that today's decisions do not close a way that is wanted later.

## The goal

GDX is a language for automating system operations, on one machine and on many. A scenario can be run by an installed executor, embedded in a program, or compiled into a program that stands alone.

For work on many hosts, GDX and godexer should be a light alternative to Ansible. Light means few concepts and a quick start. It does not mean fewer safety checks.

Three ways of use have the same weight:

- **Executor.** An installed `godexer` command runs scenario files from a directory or a repository, on the local machine or on many hosts, with no build step.
- **Embedded.** A program written in Go contains its scenarios, loaded through an API or compiled into Go source.
- **Standalone.** A scenario is compiled into a native program that needs nothing installed. It can be given to a user, or copied to a host and run there.

A feature of Ansible is not copied because Ansible has it. Each item below is measured by the tasks that it serves.

The largest risk is a specification that runs ahead of the implementation. The next step after the checker is a small slice that runs: a few primitive operations, one session type, one composed operation. The language gets no new features until that slice exists.

## Where each need is covered

"Language" means gdx.md. "Contract" means a standard operation, a function or a session type with a contract in `contracts/`. "Tool" means the command-line tool or the API of an engine.

| Need | Language | Contract | Tool | Left out |
|---|---|---|---|---|
| Inventory | Typed data, `each`, sessions per iteration | A dynamic source is an operation | Reads argument files | A separate inventory language |
| Privilege elevation | Sessions that use sessions | Session type `sudo` | | A `become` property |
| Facts | `match` on the result | Operation `facts` | | Implicit gathering |
| State operations | `changed`, `readOnly`, `notify` | `directory`, `package`, `service`; more to come | | |
| Dry run and diffs | Unknown values | Capabilities `planning`, `application` | `--dry-run` | A simulation of the changes that were left out |
| Handlers | `handler`, `notify` | | | |
| Batches, rolling runs, failure limits | `each`, `concurrency`, `maxFailures` | Function `chunk` | | A `serial` keyword |
| Unreachable hosts | Failed iteration, `outcome` | | Report | A separate host state |
| Running a part | Parameters, `when`, small modules | | Runs any module file | Tags |
| Continuing after a failure | Results, `changed`, `recovery` | Capability `reconciliation` | `--history`, `--resume` | A start step by name, a file of failed hosts |
| Secrets at rest | `secret` declarations only | | Secret providers | Encrypted text in scenarios |
| Sharing modules | `extension`, `import` | Extensions made of GDX modules | Fetching, vendoring, lock file | Fetching during a run |
| Requirements on the target | | Session types | | An agent, an interpreter |
| Calling services, moving files | The type `stream` | Extension `godexer/http` | | Protocols written in GDX |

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

`example/inventory` in the repository shows a static inventory in a YAML file, a dynamic one from a program, groups and a selection by group.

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

The operations for files, directories, packages, repositories, services, users and scheduled jobs are composed operations: GDX modules on top of `host`, published as commands (gdx.md, section 30.10).

The first three are specified: `directory`, `package` and `service` (operations.md, section 9). The specification fixes the calls of `host` that each of them makes. An engine can therefore write them in its own language first and replace them with GDX modules later, and a conformance case can script them. Still to do: the owner of files and directories, users and groups, repositories, scheduled jobs, and versions of packages.

The language already has what they need:

- `changed` has three states (gdx.md, section 16.3): `true` when the operation observed that it altered the state, `false` when it found the desired state or only read, and null when it cannot tell. An arbitrary process is null unless `changedWhen` says more.
- The usual shape is: a probe with `readOnly: true`, a guard on its result, and the action with `changedWhen`. The result of the module aggregates its steps.
- `notify` runs a handler only after a definite change.

A composed operation that only wraps one command for one package manager is easy. The value is in the contract: one `package` operation with the same arguments on every system. It finds the tool from `/etc/os-release`, the file that `facts` reads.

`package` and `service` read that file on every use, unless the scenario names the tool. Remembering the answer for a session would save a round trip, at the price of calls that depend on what ran before. It can be added later without a change to the contracts.

### Dry run and diffs

dry-run.md defines the dry run. The design is small on purpose:

- The probes run, because they only read. `writefile`, `http.download` and the state operations compare and report what they would change. `http.get` and `http.check` run; a request that can change a server, and every other operation, is left out.
- A dry run describes one path: the run in which every step that was left out succeeds.
- A value that only a run can produce is unknown. An expression that reads it is unknown as a whole, and a step whose guard is unknown is neither performed nor skipped.
- Nothing simulates a change. A later read sees the old state, and a read that fails after left-out work does not fail the dry run.

The option is `--dry-run` and not a command of its own, so that a compiled program, which has no commands, gets it the same way.

Open: a setting for how far a tool trusts `readOnly: true` on a process (gdx.md, section 12.7), diffs during a run, and a report for programs once the format of events is fixed.

### Handlers, batches and rolling runs

Handlers exist (gdx.md, section 27). A run over hosts is a group with `each`, `concurrency` and `maxFailures` (section 15).

`concurrency: 2` is a sliding window: a third host starts when one of two has finished. A rolling update in batches, with a check between the batches, uses the function `chunk` (gdx.md, section 15.8). No `serial` keyword is needed.

A host that cannot be reached fails its iteration. The steps for this host stop, the other hosts continue within `maxFailures`, and the aggregate result lists every iteration with its error. A later group that should skip the failed hosts iterates over the outputs of the first group, which hold the hosts that succeeded.

### Running a part of a scenario

Left out as a language feature. A tag in Ansible is an untyped switch that every task has to carry. GDX has two typed tools for the same need:

- A parameter and a guard on a group.
- Small modules. Every file is a module, and the executor can run any of them directly.

Open point: if this proves too heavy in practice, the tool could accept the names of top-level groups to run. That needs no change of the language.

### Continuing after a failure

The first answer is the one that Ansible gives: run the scenario again. `writefile` and the operations that describe a state compare before they change, and a process can have a guard. This always works, and it needs no record.

For a long run Ansible adds three aids. A retry file lists the hosts that failed, for `--limit`. `--start-at-task` begins at a task that the person names. `--step` asks before every task. None of them keeps what the first run learned: a registered variable of a task that is left out is not defined, a handler that was notified and did not run is lost, and a task that changed something in the first run reports no change in the second.

GDX keeps a record of every run with `--history`, and `--resume` continues a failed run from it ([resume.md](resume.md)). One option does the work of the three aids:

- The run goes on at the step that failed. Nobody has to name it.
- The results of the steps before it come from the record. A later step reads the values of the first run, `changed` is what it was, and a handler that the first run still owed runs.
- An iteration that came to its end is not performed again, and a machine whose steps are all done is not contacted. No list of hosts is needed.
- A step whose outcome is unknown is performed again only if that is safe, or if the person says so.

The design is small on purpose:

- A record is used only with the same program and the same arguments. After an edit the scenario runs from the beginning, as it does today.
- The resumed run trusts the record and looks at no machine twice. A second look would see the changes of the first run and take the path of a run that has nothing to do.
- A group or a module invocation with hooks starts again as a whole, because its hooks cleaned up after the failure.
- A sensitive value is never written. A resumed run that needs one stops.

Open: to continue after an edit of the scenario; a record that is written while the run goes on, for a tool that is killed; a question on a terminal for each step with an unknown outcome; and a path that a process creates or removes, as one more reason to call the process safe to perform again.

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

The requirement stays the same when parts of a scenario are compiled and run on the host itself. That is a direction of its own; see "Compiled parts on the target host" below.

### Network operations and byte streams

[network.md](network.md) is the design, and it is implemented in full, dry runs included. It has two parts:

- The extension `godexer/http`: requests with a typed answer, a check of a service, and the transfer of a file from or to a URL. An operation runs on the machine of its session.
- The type `stream`: a reference to bytes, such as a file on a machine, that operations pass on without holding them. It makes it possible to copy a large or a binary file from one machine to another, or to send it to a service. `read` turns a stream into `bytes` with a limit.

The first implementation runs `curl` on the machine of the session, so a target host needs nothing new but that program. The contracts do not name `curl`, and a later engine can open the connection itself.

The last section of network.md lists the steps of the implementation.

## The executor without a build step

- **Project root.** The directory that holds `godexer.yaml`, found from the entry file upward. Without a manifest, the directory of the entry file.
- **Modules and resources.** Relative paths inside the root (gdx.md, section 13.2).
- **Arguments.** Options and an argument file, derived from the declarations of the scenario ([command-line.md](command-line.md)). A compiled program accepts the same arguments.
- **Extensions.** Those built into the command, GDX packages in the project directory, and separate processes that the lock file names. The protocol for separate processes is the precondition for any extension that is neither built in nor written in GDX.
- **Checking.** Every run starts with the full check. The result is the same plan that a build step would produce.

## Compilation targets

A scenario can be compiled into code of any language. The input of every generator is the checked plan (README.md).

The division into primitive and composed operations keeps a new target small: it writes the values and functions, the rules of execution, and the primitive operations. Everything above is GDX and is compiled like the scenario.

The two targets have different purposes:

- **LLVM** is the main way to make a program that is distributed on its own: native, small, with nothing to install.
- **Go** is the way to put scenarios into a program that is written in Go.

Go comes first in the order of work. It tests the format of the plan at low cost, with a runtime that already exists.

### Go

The plan becomes Go source that uses a runtime package. The scenario is then a part of a Go program.

The first version, `godexer compile` ([command-line.md](command-line.md), "Go code"), takes a shorter way: the Go code holds the checked source files and the package `gdx` checks them again and runs them with the engine of the executor. The parameters and the output have Go types, and `--main` makes a program with the command line of the scenario. Code generated from the plan, with expressions and control flow as Go code, is the next step; the research in issue #14 describes it.

### LLVM

The plan becomes LLVM IR, and LLVM produces machine code. No Go is in the chain.

Decided: the runtime library of this target is written in Rust.

Why it is the main target for standalone programs:

- One generator gives native code for every platform that LLVM supports, and WebAssembly.
- The programs are small. In a trial, a scenario with one process, a pipeline, an interpolation and a condition gave a 35 KB binary with a minimal runtime in C; the same program in Go has 1.8 MB.
- A runtime that is not written in Go is the real test of the claim that the language does not depend on Go. It must pass the same evaluation and run cases as the Go runtime.

What it costs:

- The runtime library: text, JSON and YAML, files, processes, SSH, TLS, concurrency, cancellation and cleanup. SSH and TLS will dominate its size.
- Debug information that maps machine code to positions in `.gdx` files.

How the pieces fit:

- Generated IR calls the runtime through a C ABI. The representation of text, bytes, lists, maps and records, of missing and null, the ownership of memory, and the way an error and a cancellation come back are described by the target, not by the language.
- The Rust runtime can be shipped as LLVM bitcode and merged with the generated IR. Its functions then become internal and are optimized together with the scenario. A trial gave 320 KB for the runtime with the Rust standard library merged, and 377 KB as a static library. These numbers come from trials, not from a complete runtime.
- Bitcode is specific to a platform, so it is shipped for each one. The LLVM that compiles a scenario must not be older than the LLVM of the Rust compiler that made the bitcode.
- To compile a scenario, a user needs the LLVM code generator and a linker. No Rust toolchain is needed.

What this target requires from the plan is already a requirement in README.md: explicit order of evaluation, explicit cleanup and failure paths, and no operation that is described as a call into a library.

### Compiled parts on the target host

A scenario over SSH pays one round trip for every operation. The alternative: compile the part of the scenario that concerns one host into a small program, copy it to the host, and run it there. The controller keeps the rest: the inventory, the order between hosts, the batches.

This is a direction of its own, not a late optimization, because it decides what the plan must say. It builds on the LLVM target.

The language needs no change. The unit that moves is the invocation of a module:

- A module has its own scope and reads nothing of its caller except its arguments (gdx.md, section 18.1).
- A module that is written against `host` runs unchanged with the session type `local`, which is what it has on the target.

What the plan must say:

- **Which invocations can move.** An invocation can move when its module, and every module that it invokes, uses one `host` session and nothing else from the controller: no other session, no prompt, no operation outside the profile of the compiled part. The checker can decide this, and the plan marks it.
- **What crosses to the host.** The arguments, in the notation of portability.md, section 16, and the secrets that the invocation binds. Secrets travel inside the SSH channel, on the standard input of the program. They are never arguments and never files.
- **What comes back.** The events of the part, as the same JSON objects that an engine reports, and the output of the module. The controller places the events under the frame of the invocation, so a run looks the same whether a part moved or not. Sensitive values are already redacted when they leave the host.
- **Cancellation and loss of the connection.** The controller can cancel the part, and the part then runs its cleanup within a limit. If the connection is lost, the outcome of the whole invocation is unknown, and the recovery policy of the invocation decides (gdx.md, section 26.3). An invocation is replayed only if its module allows it.

What the tool must solve: building for the machine type of the host, which `facts` reports; a cache of built parts by digest; a place on the host where a program can be stored and started; removal after the run.

A run with moved parts must pass the same run cases as a run without them. That is the test that the boundary is right.

### WebAssembly

WebAssembly could have three roles.

1. **A target for a scenario.** It follows from the LLVM target. A module cannot start a process or open a connection itself, so the host must provide the primitive operations.
2. **A form for extensions.** A module can be loaded by an engine in any language and runs in a sandbox. This fits pure functions, encoders and decoders well: they need nothing from the host. An operation that needs sockets or processes needs imports from the host, or the protocol for separate processes.
3. **The parser and the checker in an editor or a browser.** This already works: the current Go code builds for WASI without changes, and formatting runs. Running a scenario fails there, as expected, because no process can be started.

The primitive operations are the natural interface between a module and its host: the same list serves compiled scenarios and extensions. The contracts are free of any implementation language, so an interface description for WebAssembly can be generated from them when it is needed.

Assessment: do role 3 when an editor integration wants it. Specify the protocol for separate processes first, because it works for every language today. Consider WebAssembly for functions after that. Do not fix an interface format now; the component model is still moving.

### Other languages

Python or TypeScript as targets are possible through the same plan. Nothing is planned. Nothing in the plan or in the contracts stands in the way.

## Ansible playbooks

Existing playbooks are an asset of every team that would move. The way to take them along is a converter from playbooks to GDX source. It is a tool of its own, after the composed operations exist, because it needs something to convert to.

It is not a second front end that turns playbooks into plans. Reasons:

- The result of a converter can be read, reviewed and edited. A plan cannot.
- A plan has one source and one meaning. A front end for playbooks would bring the rules of another language into the plan: templates that are evaluated late, variables with many levels of precedence, modules that need an interpreter on the host.
- A converter can say what it could not convert and leave that part to a person. A front end would have to run everything or nothing.

The converter maps what has a counterpart: tasks to operations, `when` to guards, loops to `each`, `register` to results, handlers to handlers, privilege elevation to a `sudo` session, the common modules to composed operations. Running a playbook unchanged is not a goal.

## Suggested order of work

1. The checker: names, types, presence, with `contracts/functions.yaml`. Evaluation cases.
2. A small slice that runs: `exec` and `writefile` on `local`, one composed operation, events on a terminal.
3. The formats of the plan and of events. Run cases with a scripted world.
4. The engine with the primitive operations: `local`, `ssh`, `sudo`.
5. The composed operations in GDX with their contracts: `facts`, files and directories, packages, services, users.
6. The executor: `run`, `check`, the dry run, the command line of a scenario, secret providers, packages in the project directory.
7. The Go target.
8. The protocol for extensions in a separate process.
9. The LLVM target with the Rust runtime.
10. Compiled parts on the target host. The converter for Ansible playbooks. WebAssembly.

## Open points

- A standard `Host` type and argument name for inventories.
- Whether the tool should run top-level groups by name.
- A source for the current time. The language has no function that reads the clock, because a function is pure. An engine could bind the start time of the run as a value.
- Case mapping outside ASCII. `lower` and `upper` change ASCII letters only, so that no implementation needs Unicode tables. Unicode case mapping would need a table shipped with the specification.
- Functions on `bytes`. `read` gives the bytes of a stream (network.md, section 10.2), but a scenario can only compare them, measure them, and pass them on. Decoding them as text, or as base64, needs functions that the language does not have yet.
- A YAML form for `collect` and for typed construction.
- A script of `sh` from a text resource. Today a script is a literal or a constant, so that no value can be a part of it (gdx.md, section 12.11). A resource is as fixed as a literal, and could be allowed.
- Insertions in a here-document of a script. The rule for references does not follow here-documents and rejects an insertion after one. It can learn them without a change to scripts that are valid today.
