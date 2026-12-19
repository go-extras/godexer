# The core operations of GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

It defines what the primitive operations do, what their results hold and how they fail: `message`, `sleep`, `fail`, and the operations of the interface `host`, which are `exec`, `sh`, `readfile`, `writefile`, `fs.stat` and `fs.list`. It also defines the composed operations of the core library: `facts`, and the state operations `directory`, `package` and `service`. [contracts/core.yaml](contracts/core.yaml) holds their contracts.

The rules for `host` describe the session type `local` on a POSIX system. Another session type gives the same results for the same state of its machine. Where a rule names the engine, such as its working directory or its environment, another session type names its own.

The codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. The result of an operation

## 1.1. Fields

The result of an operation is a record. Its fields have this order.

| Field | Type | Value |
|---|---|---|
| `status` | `string` | `"success"`, `"failed"` or `"skipped"` |
| `outcome` | `string` | `"notStarted"`, `"completed"` or `"unknown"` |
| `succeeded` | `bool` | `status` is `"success"` |
| `failed` | `bool` | `status` is `"failed"` |
| `skipped` | `bool` | `status` is `"skipped"` |
| `changed` | `bool?` | Whether the operation changed the state of its machine; null if it cannot tell |
| `attempts` | `int` | How often the engine tried to perform the operation |
| `duration` | `duration` | The time from the start of the operation to its end |
| `error` | `Error?` | The failure; null unless `status` is `"failed"` |
| `output` | The type of the output | The published output. An optional field. The record has it only if the operation has an output |
| The result fields of the contract | As the contract says | In the order of the contract |

`Status` and `Outcome` in gdx.md, section 16.1, are names for the type `string` with the values above. A comparison such as `result.outcome == "completed"` is an ordinary comparison of strings. The checker does not test the string on the other side.

An operation has an output if its contract declares the result field `output`, or if the invocation declares `output` or `outputs`. A declaration in the invocation replaces the output of the contract. Inside `output` and `outputs`, `result.output` is the output of the contract.

A result is a value like any other record. It can be read field by field. It can also be an argument of `json`, an element of a list or an argument of a module.

## 1.2. The type Error

| Field | Type | Value |
|---|---|---|
| `code` | `string` | The code of the failure, such as `"GDX5101"`. A failure of an extension has the code that the extension gives it |
| `name` | `string` | The name of the code in diagnostics.yaml, such as `"UnacceptedExitCode"` |
| `message` | `string` | A text for people. It is not normative, except for `fail`, where it is the text of the operation |

A scenario tells failures apart by `code` or by `name`, never by the message.

## 1.3. Values

| Situation | `status` | `outcome` | `attempts` | `error` | Optional fields | `output` |
|---|---|---|---|---|---|---|
| The guard is false | `skipped` | `notStarted` | 0 | null | Missing | Missing |
| The guard, the description or an argument cannot be evaluated, or an argument is outside its limits | `failed` | `notStarted` | 0 | The error | Missing | Missing |
| The operation succeeded | `success` | `completed` | 1 | null | Present | Present |
| The operation failed | `failed` | See section 7 | 1 | The failure | As the operation says | Missing |
| The operation succeeded, and `output` or `outputs` cannot be evaluated | `failed` | `completed` | 1 | The evaluation error | Present | Missing |

`changed` is `false` in the first two rows. In the last row it keeps the value that the operation gave it.

`duration` is not compared by tests.

---

# 2. Arguments

Section 12.9 of gdx.md says how the arguments of an invocation are bound and checked.

A contract can limit the value of an argument: `enum` lists the allowed strings, `minimum` and `maximum` bound a number or a duration, and `minItems` bounds the length of a list. A value outside the limits is the error `GDX4005`, at the value of the argument. The checker reports it for a constant value. For a computed value the operation fails before it starts.

These rules hold for every argument that is text:

- It is passed to the operation as it is. Nothing expands `~`, a variable or a pattern such as `*`.
- A path, an element of `cmd`, and a name or a value of `env` cannot contain U+0000. A path cannot be empty. Such a value is the error `GDX4005`.

A relative path is relative to the working directory of the engine. This holds for `workdir` too.

---

# 3. exec

`exec` runs a program and waits for it. No shell is involved.

`cmd` is written as a list, or as a command line that the checker splits into the same list (gdx.md, section 12.10). The operation receives the list in both cases.

## 3.1. The program

`cmd` has at least one element, and the first one is not empty (`GDX4005`). The elements are the arguments of the process, the first one included, exactly as they are written.

The program is found as follows:

- If the first element contains `/`, it is a path. A relative path is relative to the working directory of the process.
- Otherwise it is searched in the directories of `PATH`, in their order. `PATH` is that of the environment that the process gets, after `env` was applied. An entry that is empty or not an absolute path is skipped. The first directory that holds a regular file with this name that the engine may execute gives the program.

No program found is the failure `GDX5102`. A program that was found and cannot be started is `GDX5103`. So is a working directory that does not exist or is not a directory.

> Several runtimes search `PATH` of their own environment and not that of the new process. An implementation does the search itself where needed.

## 3.2. Environment, working directory and input

- The process gets the environment of the engine, with the entries of `env` added. An entry of `env` replaces a variable with the same name. A name is not empty and contains no `=` (`GDX4005`).
- The working directory of the process is `workdir`. Without it, it is the working directory of the engine.
- The standard input of the process is `stdin`, encoded as UTF-8, and then the end of the input. `stdin` can also be `bytes`, given as they are, or a stream, which is read once in every try ([network.md](network.md), section 10.4). Without `stdin` the input is empty: the process reads the end of the input at once. It never reads from the terminal of the engine.
- A process that ends without reading all of its input is not a failure for that reason.

## 3.3. Output

The standard output and the standard error of the process are collected separately and completely. Each is decoded as UTF-8, and bytes that are not valid are replaced by U+FFFD by the rule of portability.md, section 2.6. Nothing else changes: line ends, white space at the end and a byte order mark stay as they are.

The operation ends when the process has ended and both outputs were read to their end.

An engine can also report the output while the process runs, as events (README.md). The events are an addition. The result fields always hold the complete text.

## 3.4. Result

| The process | `status` | `outcome` | `exitCode` | `stdout`, `stderr` | `changed` | `error` |
|---|---|---|---|---|---|---|
| Ended with a code in `okCodes` | `success` | `completed` | The code | Present | null, or `false` with `readOnly` | null |
| Ended with another code | `failed` | `completed` | The code | Present | null, or `false` with `readOnly` | `GDX5101` |
| Was ended by a signal | `failed` | `completed` | null | Present | null, or `false` with `readOnly` | `GDX5104` |
| Could not be found or started | `failed` | `notStarted` | null | Missing | `false` | `GDX5102` or `GDX5103` |

`okCodes` is `[0]` unless it is given. `changed` is null because the engine cannot know what a program did; the author's `readOnly: true` makes it `false`.

## 3.5. Cancellation and deadline

If the run is canceled, or the deadline of the operation passes, while the process runs, the engine ends the process. The operation then fails with `GDX5004` or `GDX5003`, whatever the process does after that. A process that still ends with an accepted code does not make the operation a success.

| Field | Value |
|---|---|
| `status`, `outcome` | `failed`, `unknown` |
| `stdout`, `stderr` | Present, with what was read until the process ended |
| `exitCode` | The code, if the process ended with one; null otherwise |
| `changed` | null, or `false` with `readOnly` |

## 3.6. creates and removes

A process often makes a file, and is done when the file exists. `creates` and `removes` say so, and the step is skipped when there is nothing to do:

```gdx
exec ["tar", "-xzf", archive, "-C", "/opt/app"]:
    creates: "/opt/app/bin/app"
```

| Argument | The process is skipped if |
|---|---|
| `creates` | Something has this path |
| `removes` | Nothing has this path |

- Before the process starts, the engine calls `fs.stat` on the path, on the machine of the operation. A link is not followed: a link to nothing is something. With both arguments, `creates` is tested first, and the process is skipped if either says so.
- The check is part of the operation. It is no operation of its own: it has no event, and the `calls` of a conformance case do not list it. A skipped process has no start either, as a step whose guard is false; the end of the step is reported.
- A failure of the check is a failure of the operation, with its code, and the process does not start. The outcome is `notStarted` and `changed` is `false`.
- A skipped process gives the result of a step whose guard is false: `status` is `skipped`, `outcome` is `notStarted`, `changed` is `false`, and the result has no `stdout`, `stderr`, `exitCode` and no output. Its hooks do not run and it notifies no handler.
- The checker treats an `exec` with either argument as a step with a guard: a later read of `stdout`, `stderr`, `exitCode` or `output` must allow for a missing value (gdx.md, section 16).
- The check is made on every try. Policies such as `timeout` cover it.
- In a dry run the check is made, because it only reads. If it skips the process, the step is skipped as in a run. Otherwise the rules of [dry-run.md](dry-run.md) decide about the process.

The check looks at the path only. It does not look at what the file holds, and a process that failed half-way and left the file behind is skipped next time.

## 3.7. sh

`sh` runs a script with a shell and waits for it. Section 12.11 of gdx.md says how a script is written, and how the values that are inserted into it become variables.

`sh` is `exec` in another form. An invocation of `sh` is performed as the `exec` with these arguments.

| Argument of `exec` | Value |
|---|---|
| `cmd` | `[shell, "-e", "-c", script]`: the value of `shell`, the two options, and the text of the script |
| `env` | The entries of `env` of the invocation, and then the variables of the script. A variable replaces an entry with the same name |
| `stdin`, `workdir`, `readOnly`, `okCodes` | Those of the invocation |

- `shell` is `"sh"` unless it is given. The program is found like every program (section 3.1), so the shell is that of the machine of the session. It must read the syntax of the POSIX shell, as `bash`, `dash`, `ksh` and `zsh` do: the references of a script need that. An empty `shell` is the error `GDX4005`.
- With `-e` the shell ends the script at the first command that fails, with the exit code of that command. A script turns this off with `set +e`. Of a pipeline only the last command counts, unless the script says otherwise, for example with `set -o pipefail` in a shell that has it.
- The script is an argument of the shell, not its input. `stdin` is the input of the script.
- Sections 3.1 to 3.5 define everything else: the environment, the working directory, the output, the result with its fields, cancellation and the deadline.

The plan holds the `exec`, and an engine performs nothing else. The events and the result are those of the `exec`. An engine or a compilation target that has `exec` therefore has `sh`.

| What happened | Result |
|---|---|
| The script ended with a code in `okCodes` | `success` |
| The script ended with another code, also because one of its commands failed | `GDX5101`, with the code |
| A command of the script was not found | `GDX5101`. The shell ends with the code 127 |
| The shell itself was not found | `GDX5102` |

In a dry run ([dry-run.md](dry-run.md)) a command line and `sh` count as the `exec` that they are.

---

# 4. Files

## 4.1. readfile

`readfile` returns the whole content of a file as text. Its output is a `string`.

- A symbolic link is followed.
- The path names a regular file. A directory, a named pipe, a device or another kind of entry is `GDX5203`, and the engine does not read from it: a read from a pipe or a device can wait for ever.
- The content must be valid UTF-8. It is returned as it is: no byte order mark is removed and no line end is changed. Content that is not valid UTF-8 is the failure `GDX5205`.
- `changed` is `false`.

## 4.2. writefile

`writefile` makes a file have the given content. It writes only if something differs.

1. If the path is a symbolic link, the file that the link points to is the target, and the link stays. A link to nothing is treated as a new file at the place it points to.
2. The directory of the target must exist. `writefile` creates no directories (`GDX5201`).
3. If the target exists, it must be a regular file. A directory or another kind is `GDX5203`.
4. The content is `content`, encoded as UTF-8. Nothing is added or changed, also no line end. `content` can also be `bytes`, written as they are, or a stream, which is read once in every try ([network.md](network.md), section 10.4).
5. The permissions are `permissions` if given. Otherwise they are those of the existing file. A new file gets `0o644`, or `0o600` if its content is sensitive (gdx.md, section 24.4). They do not depend on the file mode mask of the engine.
6. If the target exists with this content and these permissions, nothing is written. `changed` is `false`.
7. If only the permissions differ, they are set. `changed` is `true`.
8. Otherwise the content is written to a new file in the same directory, which then takes the place of the target in one step. A reader sees the old file or the new one, never a part. `changed` is `true`.

More rules:

- `permissions` is from 0 to `0o7777` (`GDX4005`).
- The new file has its final permissions before it has its content.
- A file that replaces another keeps its owner and its group. If the engine cannot keep them, the operation fails with `GDX5202` and the old file stays.
- Other attributes of the old file, such as extended attributes and hard links, are not kept.
- After a failure the target is as it was before, and no temporary file is left.

With `backup`, the old content is kept before it is replaced. This is for a rollback: a hook can put the copy back if a later step fails (gdx.md, section 27.3).

1. `backup` must not be `path` (`GDX4005`).
2. The engine calls `fs.stat` on `path`. If nothing is there, or it is not a regular file or a symbolic link, no copy is made, and rules 1 to 8 above decide.
3. Otherwise the engine calls `readfile` on `path`. A link to nothing gives no copy. A content that is not text fails the operation with the error of `readfile`.
4. If the content is the content to write, no copy is made. A stream is not compared: it is read only once, by the write.
5. Otherwise the engine calls `fs.stat` on `backup`. If something is there that is not a regular file, a symbolic link included, the operation fails with `GDX5203`. A copy is never written through a link, because the link could lead to `path` itself, and then no old copy would remain.
6. Then the engine calls `writefile` with `backup` as the path, the old content, and the permissions of the old file; for a symbolic link `0o600`. A copy of sensitive content is sensitive. Then it writes `path`.
7. A failure in rules 2 to 6 fails the operation before `path` is written, and `changed` is `false`, whatever the failure is.

The copy is replaced every time the content changes, so it holds the content before the last change. The engine does not remove it.

A dry run writes no copy. `writefile` compares as section 4.5 says, and `backup` adds no call.

Replacing a file needs the right to write its directory. The permissions of the old file do not protect it from being replaced. The engine reads the old file to compare it, whatever its size is; if it may not read the file, the operation fails with `GDX5202`.

## 4.3. fs.stat

`fs.stat` describes what a path names. Its output is a `FileInfo`, or null if nothing has this path. A path that passes through something that is not a directory also gives null. That is not a failure.

A symbolic link at the end of the path is not followed: the output describes the link.

| Field of `FileInfo` | Value |
|---|---|
| `name` | The last part of the path |
| `path` | The path as it was given |
| `kind` | `"file"`, `"directory"`, `"link"` or `"other"` |
| `size` | The size of a file in bytes; 0 for every other kind |
| `modified` | The time of the last change of the content |
| `permissions` | The permission bits, from 0 to `0o7777` |

`changed` is `false`.

## 4.4. fs.list

`fs.list` returns the entries of a directory as a list of `FileInfo`.

- The path names a directory, possibly through symbolic links. Something else is `GDX5203`.
- The list holds every entry of the directory itself, also those whose names start with a dot. It does not hold `.` and `..`, and it does not go into subdirectories.
- An entry that is a symbolic link has the kind `"link"`. It is not followed.
- `kind`, if given, keeps the entries of this kind only.
- `path` of an entry is the path of the directory, `/`, and the name. No second `/` is added after a path that ends with one.
- The list is in ascending order of `name` (portability.md, section 2.2).
- A name that is not valid UTF-8 fails the operation with `GDX5205`. The operation never returns a name that it had to change.

`changed` is `false`.

## 4.5. writefile in a dry run

In a dry run ([dry-run.md](dry-run.md)) `writefile` reads and compares. It writes nothing. It makes these calls of `host` and no others:

1. `fs.stat` of the path.
2. `readfile` of the path, if the first call found a file or a link. `readfile` follows a link.

| What the calls find | Result |
|---|---|
| Nothing has the path; or the path is a link to nothing, so that `readfile` fails with `GDX5201` | A run creates the file. `changed` is `true` |
| A directory, or an entry of another kind | The failure `GDX5203`, as in a run |
| A file with other content | `changed` is `true` |
| A file that is not text, so that `readfile` fails with `GDX5205` | `changed` is `true` |
| A file with this content. `permissions` is not given, or the file has these permissions | `changed` is `false` |
| A file with this content and with other permissions than `permissions` | `changed` is `true` |
| A link to a file with this content, and `permissions` is given | `changed` is unknown: `fs.stat` describes the link, not the file behind it |
| `fs.stat` fails, or `readfile` fails in another way | That failure, as in a run |

- Where the table gives `changed`, the operation is a success with one try. It is planned unless `changed` is `false` (dry-run.md, section 4).
- The comparison does not look at the directory of the path, at the owner, or at the right to write. A run can still fail there. A directory that is missing is no failure in a dry run, because a step that was left out may create it.
- If an argument is unknown, the operation is left out and makes no call (dry-run.md, section 5.1).

**The diff.** The event of the end of the operation has the field `diff` when the content changes and both sides can be shown.

| Field of `diff` | Value |
|---|---|
| `before` | The content of the file; null if a run creates the file |
| `after` | The new content |

There is no diff in these cases:

- Only the permissions change.
- The old content is not text.
- The new content is not text: `bytes` that are not valid UTF-8, or a stream. In a dry run a stream is not read, and `changed` is unknown ([network.md](network.md), section 10.4).
- The value of `content` is not public, or the operation has `sensitive: true`. The event then says only that the file changes ([secrets.md](secrets.md), section 7).

An engine cannot know whether the old content of a file is a secret. An author who knows it marks the operation with `sensitive: true`.

A tool shows a diff to a person as it likes, for example in the unified format. The two texts are normative, the form of the difference is not.

---

# 5. message, sleep and fail

| Operation | What it does | Result |
|---|---|---|
| `message` | Reports its text as an event. A tool shows it (command-line.md) | Always `success`. `changed` is `false` |
| `sleep` | Waits for the duration. A duration of `0s` returns at once. A negative duration is `GDX4005` | `success`, or the failure `GDX5004` if the run is canceled while it waits. `changed` is `false` |
| `fail` | Fails | `failed`, `completed`, `GDX5001`. The message of the error is the text. `changed` is `false` |

None of them has an output.

---

# 6. The end of a run

The steps of a scenario run in their order. The first failure ends the run:

- No later step runs.
- The run has the status `failed`, and its error is the error of the step that failed.
- A step with a false guard is skipped. That is not a failure.

A run without a failure has the status `success`. Its output is the `output` of the scenario, if the scenario declares one.

The error of a run has a code, a position and a message.

| What failed | Code | Position |
|---|---|---|
| The guard, the description, an argument, `output` or `outputs` of an operation; an entry of `values`; the `output` of the scenario | The code of the evaluation error | The position that diagnostics.yaml gives for that code, inside the expression |
| An argument outside its limits | `GDX4005` | The value of the argument |
| The operation itself | The code of section 7 | The operation: the first name of its head |

An operation whose own work succeeded still fails if its `output` cannot be evaluated. The error is reported at the expression, not at the operation.

`allowFail` lets a run go on after a failure of an operation. [execution.md](execution.md) defines it, with the other policies, the hooks, repetition and groups.

---

# 7. Failures

| Code | Name | When | `outcome` |
|---|---|---|---|
| `GDX5001` | ExplicitFailure | `fail` ran | `completed` |
| `GDX5003` | Timeout | The operation did not end before its deadline | `unknown` |
| `GDX5004` | Canceled | The run was canceled while the operation ran | `unknown` |
| `GDX5005` | ConditionFailed | `failedWhen` was true after the operation did its work (execution.md, section 3.3) | `completed` |
| `GDX5006` | OperationFailed | The machine failed in a way that has no code of its own | `unknown`, unless the machine knows that nothing started |
| `GDX5007` | UnsupportedSystem | A state operation has no tool for the operating system of the machine (section 9.2) | `completed` |
| `GDX5101` | UnacceptedExitCode | A process ended with a code that is not in `okCodes` | `completed` |
| `GDX5102` | ProgramNotFound | No program has the name or the path of `cmd` | `notStarted` |
| `GDX5103` | StartFailed | The program or its working directory cannot be used | `notStarted` |
| `GDX5104` | EndedBySignal | A process was ended by a signal that the engine did not send | `completed` |
| `GDX5201` | FileNotFound | The path, or a directory on the way to it, does not exist | `completed` |
| `GDX5202` | PermissionDenied | The system does not allow the operation on this path | `completed` |
| `GDX5203` | WrongFileKind | The path names a directory where a file is needed, a file where a directory is needed, or another kind of entry | `completed` |
| `GDX5204` | FileError | Any other failure of the file system | `completed` |
| `GDX5205` | NotText | The content of a file, or a file name, is not valid UTF-8 | `completed` |

The position of each of them is the operation.

Every failure has a code. A machine reports `GDX5006` for a failure that fits no other row, such as a process whose output could not be read to its end.

`readfile` on a path that does not exist is `GDX5201`, and on a path that it may not read `GDX5202`. A scenario can tell the two apart:

```gdx
fs.stat "/etc/app.conf" as found

readfile "/etc/app.conf" as config:
    when: found.output != null

values:
    text: config.output ?? ""
```

A timeout and a cancellation leave the outcome unknown, because the engine cannot say how far the operation got.

---

# 8. facts

`facts` describes the machine of its session, or the machine that runs the engine. It has no arguments and changes nothing: `changed` is `false`. Its output has the type `HostFacts` ([contracts/core.yaml](contracts/core.yaml)).

It is a composed operation (gdx.md, section 30.10). It makes two calls of `host`, in this order:

1. `exec ["uname", "-s", "-n", "-r", "-m"]`. The output is four fields separated by white space: the name of the kernel, the name of the node, the release of the kernel and the type of the machine.
2. `readfile "/etc/os-release"`. A file that does not exist (`GDX5201`) is no failure.

| Field | Value |
|---|---|
| `kernel` | The name of the kernel, for example `Linux` |
| `hostname` | The name of the node |
| `machine` | The type of the machine, for example `x86_64` |
| `os.id` | `ID` of the file; `linux` if the file has no `ID`. Without the file, the name of the kernel in lower case |
| `os.like` | `ID_LIKE` of the file, split at white space; an empty list without it |
| `os.version` | `VERSION_ID` of the file, or `""`. Without the file, the release of the kernel |
| `os.codename` | `VERSION_CODENAME` of the file; missing without it |

The values of the file follow os-release(5): a line is `KEY=value`, a line that starts with `#` is a comment, and quotes around a value are removed. Inside double quotes a backslash before `"`, `\`, `$` or `` ` `` escapes it.

| Failure | Code |
|---|---|
| `uname` fails, or ends with a code other than 0 | That of the failure of `exec`; `GDX5101` for the code |
| The output of `uname` does not have four fields | `GDX5006` |
| `readfile` fails other than with `GDX5201` | That of the failure |

---

# 9. State operations

`directory`, `package` and `service` make a machine have a state: a directory exists, packages are installed, a service runs. They are composed operations (gdx.md, sections 30.10 and 31.3). Each works through calls of `host`, on the machine of its session or on the machine that runs the engine.

## 9.1. Rules for all of them

**Calls.** The section of an operation lists its calls of `host`, with their arguments and their order. The operation makes these calls and no others. An engine can implement it as a GDX module or in its own language; the calls are the same.

- An `exec` call has the `cmd` that the section gives, and an `env` only where the section gives one. It has no `stdin` and no `workdir`.
- A call is a probe if it only reads: `readfile`, `fs.stat`, and an `exec` that the section calls a probe. Every other call is a change.
- The operation is one operation in the events of a run. Its calls are not operations of their own: they have no events, and the `calls` of a conformance case do not list them. This holds for `facts` too.

**Probe, compare, change.** The operation looks at the machine first and changes only what differs. On a machine that already has the wanted state it makes its probes and nothing else.

Performed again on a machine that nothing else has changed, a state operation therefore changes nothing and reports `changed: false`. The states `restarted` and `reloaded` of `service` are the exception: they are actions, and they act every time.

**changed.**

| The operation | `changed` |
|---|---|
| Made no change | `false` |
| Made at least one change, and no call failed | `true` |
| Failed after a change that succeeded | `true` |
| Failed in a change that started, and no change succeeded before | Null |
| Failed in another way | `false` |

**Failures.**

- A call that fails fails the operation with the failure of the call. Its position is the operation. No further call is made, and the result has no output.
- An `exec` call that ends with an exit code that the section does not accept is the failure `GDX5101`. A change accepts the code 0 only.
- The outcome follows the rule for a module (gdx.md, section 13.14) over the calls: `notStarted` if no call has another outcome, `unknown` if the call that failed has it, `completed` otherwise.

**Arguments.** A name of a package or of a service is not empty and does not start with `-` (`GDX4005`, at the value of the argument). A tool would read such a name as an option.

**Policies.** The policies hold for the operation as a whole, and a new try starts with the first call. A deadline or a cancellation ends the call that is running (section 3.5). All three operations have the capability `reconciliation`: to perform them again after an unknown outcome is safe.

**Privileges.** The calls run as the user of the session. An operation that changes the system needs a session with the rights for that, for example a `sudo` session.

**In a dry run** ([dry-run.md](dry-run.md)) the operation makes its probes and leaves out its changes. No probe of these operations depends on a change of the same operation.

| Field | Value |
|---|---|
| `status` | `"success"`, with one try |
| `changed` | `true` if a change was left out; `false` otherwise |
| `output` | What a run does: the value that a run publishes after it made the changes that were left out |

The operation is planned if a change was left out, and performed otherwise (dry-run.md, section 4). A probe that fails is a failure of the operation; dry-run.md, section 6, says when it fails the dry run.

## 9.2. The system of a machine

`package` and `service` choose their tool by the operating system of the machine, unless the argument `manager` names the tool.

Without `manager`, the first call of the operation is `readfile "/etc/os-release"`. The operation takes `os.id`, `os.like` and `os.version` from the file by the rules of section 8. It does not call `uname`.

The identifiers of the system are `os.id` and then the elements of `os.like`, in their order. The first identifier that the table has gives the family.

| Identifier | Family |
|---|---|
| `debian`, `ubuntu` | `debian` |
| `rhel`, `centos`, `fedora` | `redhat` |
| `suse`, `opensuse` | `suse` |
| `alpine` | `alpine` |

| Family | Tool for packages | Tool for services |
|---|---|---|
| `debian` | `apt` | `systemd` |
| `redhat` | `yum` if the major version is below 8, `dnf` otherwise | `systemd` |
| `suse` | `zypper` | `systemd` |
| `alpine` | `apk` | `openrc` |

The major version is the number that the decimal digits at the start of `os.version` form. A version that does not start with a digit gives `dnf`.

| Situation | Failure |
|---|---|
| The file does not exist (`GDX5201`), or no identifier is in the table | `GDX5007` |
| `readfile` fails in another way | That failure |

With `manager`, the operation does not read the file, and the tool is used whatever the system is.

Nothing is remembered between operations. Every operation without `manager` reads the file.

## 9.3. directory

`directory` makes a directory exist.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `path` | `string` | Required. The primary argument | The path of the directory |
| `permissions` | `int` | See below | The permission bits, from 0 to `0o777` (`GDX4005`) |

It has no output.

The calls, in this order:

1. `fs.stat` of the path.
2. If nothing has the path: `exec ["mkdir", "-p", "-m", mode, "--", path]`. `mode` is `permissions`, or `0o755` without it, written as four octal digits: `0755`.
3. If the path is a directory, `permissions` is given, and the lowest nine permission bits of the directory differ from it: `exec ["chmod", mode, "--", path]`.

- Directories on the way that do not exist are created too. They get the permissions that `mkdir -p` gives them on the machine.
- Without `permissions`, a directory that exists keeps its permissions.
- The bits above `0o777` of a directory are not compared and not set.
- If the path is a file, a link or another kind of entry, the operation fails with `GDX5203`. A link is not followed, also if it points to a directory.

## 9.4. package

`package` installs or removes packages with the package manager of the system.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `names` | `list[string]` | Required. The primary argument | The names of the packages; at least one |
| `state` | `string` | `"present"` | `"present"`: the packages are installed. `"absent"`: they are not |
| `refresh` | `bool` | `false` | Refresh the index of the package manager before an installation |
| `manager` | `string` | Chosen by section 9.2 | `"apt"`, `"dnf"`, `"yum"`, `"zypper"` or `"apk"` |

The output is a `PackageChanges` record.

| Field | Type | Value |
|---|---|---|
| `installed` | `list[string]` | The names that the operation installed, in the order of `names` |
| `removed` | `list[string]` | The names that the operation removed, in the order of `names` |

A name is the name of a package as the package manager knows it, without a version. A name that stands twice in `names` counts once, at its first place.

The calls, in this order:

1. `readfile "/etc/os-release"`, if `manager` is not given (section 9.2).
2. One probe for each name, in the order of `names`.
3. For `"present"`: the names that are not installed are installed with one call. If `refresh` is true, the refresh call comes before it. If every name is installed, there is no further call, also no refresh.
4. For `"absent"`: the names that are installed are removed with one call. `refresh` plays no part.

A probe is an `exec` call that accepts the exit codes 0 and 1.

| Tool | `cmd` of the probe | The package is installed if |
|---|---|---|
| `apt` | `dpkg-query` `--show` `--showformat=${db:Status-Status}\n` *name* | The exit code is 0 and a line of the standard output is `installed` |
| `dnf`, `yum`, `zypper` | `rpm` `--query` `--quiet` `--whatprovides` *name* | The exit code is 0 |
| `apk` | `apk` `info` `--installed` *name* | The exit code is 0 |

In the format of `dpkg-query`, `\n` stands for two characters, a backslash and the letter `n`. It is not a line feed.

| Tool | Refresh | Install | Remove |
|---|---|---|---|
| `apt` | `apt-get` `update` | `apt-get` `install` `--yes` `-o` `Dpkg::Options::=--force-confdef` `-o` `Dpkg::Options::=--force-confold` *names* | `apt-get` `remove` `--yes` *names* |
| `dnf` | `dnf` `makecache` | `dnf` `install` `--assumeyes` *names* | `dnf` `remove` `--assumeyes` *names* |
| `yum` | `yum` `makecache` | `yum` `install` `--assumeyes` *names* | `yum` `remove` `--assumeyes` *names* |
| `zypper` | `zypper` `--non-interactive` `refresh` | `zypper` `--non-interactive` `install` *names* | `zypper` `--non-interactive` `remove` *names* |
| `apk` | `apk` `update` | `apk` `add` *names* | `apk` `del` *names* |

- Every word of a cell is one element of `cmd`. *names* stands for the names that differ from the wanted state, in the order of `names`, each as one element.
- The three calls of `apt-get` have the `env` entry `DEBIAN_FRONTEND` with the value `noninteractive`. No other call has an `env`.
- With these options `apt-get` keeps a configuration file that exists on the machine when a package brings its own.
- The refresh call is a change, but it does not count for `changed` (section 9.1): only an installation or a removal does.

The operation trusts the exit code of the package manager. It does not probe again after a change.

## 9.5. service

`service` starts or stops a service, and says whether the service starts when the machine starts.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `name` | `string` | Required. The primary argument | The name of the service, as its manager knows it |
| `state` | `string` | The service is left as it is | `"started"`, `"stopped"`, `"restarted"` or `"reloaded"` |
| `enabled` | `bool` | The setting is left as it is | Whether the service starts when the machine starts |
| `manager` | `string` | Chosen by section 9.2 | `"systemd"` or `"openrc"` |

- At least one of `state` and `enabled` is given. Otherwise the operation fails with `GDX4005` before it starts, at the operation. This is tested when the operation is about to start; the checker does not report it.
- A name contains no `/` (`GDX4005`), in addition to the rule of section 9.1.

The output is a `ServiceChanges` record.

| Field | Type | Value |
|---|---|---|
| `actions` | `list[string]` | What the operation did, in its order: `"enable"`, `"disable"`, `"start"`, `"stop"`, `"restart"`, `"reload"` |

The calls, in this order:

1. `readfile "/etc/os-release"`, if `manager` is not given (section 9.2).
2. If `enabled` is given: the probe "enabled". If its answer differs from `enabled`: the change `enable` or `disable`.
3. If `state` is given, by this table.

| `state` | Calls |
|---|---|
| `"started"` | The probe "active". If the service is not active: `start` |
| `"stopped"` | The probe "active". If the service is active: `stop` |
| `"restarted"` | `restart`, without a probe |
| `"reloaded"` | The probe "active". If the service is active: `reload`. Otherwise: `start` |

| | `systemd` | `openrc` |
|---|---|---|
| Probe "active" | `systemctl` `is-active` `--quiet` *name* | `rc-service` *name* `status` |
| Probe "enabled" | `systemctl` `is-enabled` `--quiet` *name* | `fs.stat` of the path `/etc/runlevels/default/` followed by *name* |
| `enable` | `systemctl` `enable` *name* | `rc-update` `add` *name* `default` |
| `disable` | `systemctl` `disable` *name* | `rc-update` `del` *name* `default` |
| `start`, `stop`, `restart`, `reload` | `systemctl` *action* *name* | `rc-service` *name* *action* |

- A probe that is an `exec` call accepts every exit code. The answer is yes if the code is 0, and no otherwise. A service that the machine does not know is therefore neither active nor enabled, and the change that follows fails in a run.
- The probe of `openrc` for "enabled" answers yes if the output of `fs.stat` is not null.
- `systemd` counts a unit as enabled if `is-enabled` ends with 0. That includes a unit that cannot be enabled or disabled, such as a static one.

`restarted` and `reloaded` are for handlers: they act every time, and `changed` is `true` whenever they succeed.

## 9.6. Left out

- A version of a package, and the state "newest version".
- Repositories and their keys, and the removal of configuration files.
- Other package managers and service managers.
- The owner and the group of a directory, the removal of a directory, and permissions of everything below it.
- Users, groups and scheduled jobs.
- Reloading the configuration of the service manager itself, masked units, and units of a user.
- A check after a change that the machine has the wanted state.
