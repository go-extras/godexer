# The core operations of GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

It defines what the primitive operations do, what their results hold and how they fail: `message`, `sleep`, `fail`, and the operations of the interface `host`, which are `exec`, `readfile`, `writefile`, `fs.stat` and `fs.list`. [contracts/core.yaml](contracts/core.yaml) holds their contracts.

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
- The standard input of the process is `stdin`, encoded as UTF-8, and then the end of the input. Without `stdin` the input is empty: the process reads the end of the input at once. It never reads from the terminal of the engine.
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

---

# 4. Files

## 4.1. readfile

`readfile` returns the whole content of a file as text. Its output is a `string`.

- A symbolic link is followed.
- The content must be valid UTF-8. It is returned as it is: no byte order mark is removed and no line end is changed. Content that is not valid UTF-8 is the failure `GDX5205`.
- `changed` is `false`.

## 4.2. writefile

`writefile` makes a file have the given content. It writes only if something differs.

1. If the path is a symbolic link, the file that the link points to is the target, and the link stays. A link to nothing is treated as a new file at the place it points to.
2. The directory of the target must exist. `writefile` creates no directories (`GDX5201`).
3. If the target exists, it must be a regular file. A directory or another kind is `GDX5203`.
4. The content is `content`, encoded as UTF-8. Nothing is added or changed, also no line end.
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
