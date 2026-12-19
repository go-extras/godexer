# The command line of a scenario

This document is normative for tools. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

A scenario declares its parameters with a name, a type, an optional default and a documentation comment. That is all a command line needs. A tool that runs a scenario from a command line derives the options from these declarations, so that the executor and a compiled program accept the same arguments and print the same help, with no extra work by the author.

A tool does not have to offer a command line. If it does, it follows these rules.

## Form

```text
godexer run [options of the tool] scenario.gdx [arguments of the scenario]
godexer run --dry-run [options of the tool] scenario.gdx [arguments of the scenario]
program [arguments of the scenario]
```

Everything after the path of the scenario belongs to the scenario. A compiled program accepts the same arguments that the executor accepts after the path.

`scenario.gdx` stands for a scenario in either form: a `.gdx` file, or a YAML or JSON file with the key `version` ([yaml.md](yaml.md), section 2.2). Every command of this document handles both forms in the same way. A YAML or JSON file without the key is a scenario of version 1, which this document does not cover.

With `--dry-run` the tool changes nothing and reports what a run would do (see "Dry run" below).

## The project

The root of the project limits what a scenario can import and read (gdx.md, section 13.2). A command-line tool finds it by the first rule that applies:

1. `--project-root=dir` names it.
2. It is the nearest directory, from the directory of the entry file upward, that holds a file with the name `godexer.yaml`.
3. It is the directory of the entry file.

The entry file must lie inside the root.

A scenario that imports files from a directory above its own therefore needs a `godexer.yaml` in a directory that contains them all, or the option. The working directory plays no part: the same command line finds the same root from every directory.

The name of a file is its path from the root. Conformance cases and events use the name. In a diagnostic for a person, a tool can show the path as it is seen from the working directory instead, so that an editor can open it.

### Limits of size

A project has limits for the size of one file and for the size of all its files together (gdx.md, section 13.2). A file above a limit is the error `GDX2107` at its path, and the exit status is 3. An entry file above the limit cannot be read, like a missing one, and the exit status is 2. By default the limits are 256 MiB for one file and 1 GiB for the project ([portability.md](portability.md), section 18). A tool finds each limit by the first rule that applies:

1. `--max-file-size=size` and `--max-project-size=size` on the command line.
2. The keys `file` and `project` under `limits` in the `godexer.yaml` at the root of the project.
3. The default.

```yaml
limits:
  file: 512MiB
  project: 2GiB
```

A size is digits with an optional unit: `B`, `KiB` (1024 bytes), `MiB`, `GiB` or `TiB`, as in `512MiB`, `2GiB` or `1000000`. The units are binary and case-sensitive, and there is no space before the unit. In `godexer.yaml` a size can also be a number of bytes. A size is greater than zero. Any other value, and a key under `limits` other than `file` and `project`, is an error of the command line: the exit status is 2 and nothing is checked.

The options belong to every command that loads a scenario: `run`, `validate`, `test` and `compile`, and to `debug` as arguments of `launch`.

## Options

Every parameter of the entry scenario is an option. Its name is `--` and the name of the parameter exactly as it is declared, with the same upper and lower case. No other spelling is accepted: the parameter `configDir` is `--configDir`.

| Form | Meaning |
|---|---|
| `--name=value` | The value |
| `--name value` | The same. Not for a `bool` parameter |
| `--name` | `true`, for a `bool` parameter |
| `--name=true`, `--name=false` | A `bool` value |
| `--` | Ends the options. What follows is positional |

The primary parameter can also be given as the positional argument. It can be given by its option instead, but not both ways. A scenario without a primary parameter accepts no positional argument.

An option that needs a value takes the next argument as its value, whatever it looks like: `--keep -3` gives -3. A positional argument that starts with a hyphen must stand after `--`. A single `-` is an ordinary value.

There are no short options for parameters.

## Values

The text of a value is read with the rules of `parse[T]` (portability.md, section 10.1). No other text forms exist.

| Type of the parameter | On the command line |
|---|---|
| `string` | The text as it is |
| `int`, `float`, `bool`, `duration`, `datetime` | The text that `parse[T]` accepts |
| `T?` | As for `T`. Null cannot be given as an option |
| `list[T]` for one of the types above | The option once for every element, in order. As the primary parameter: every positional argument is one element |
| `map[T]` for one of the types above | The option once for every entry, as `--name key=value`. The text is split at the first `=` |
| Every other type | Not on the command line. It goes through the argument file |

An empty list, an empty map, null, a record, a nested list and a value of the type `any` are given through the argument file.

An option that is given twice is an error, except for a list or a map.

## Argument file

`--args-file=path` names a file with arguments. It is YAML, or JSON if its name ends in `.json`. The file is decoded against the input contract of the scenario (gdx.md, section 17.5), with the rules of portability.md, sections 12 and 13. An error names the place in the file.

The option can be given once. A file that is empty gives no arguments.

An option or a positional argument wins over the file for the same parameter. It replaces the value as a whole: a list or a map from the command line is not merged with the one in the file.

After that, the rules of gdx.md, section 6.6, apply: defaults, required parameters, types. All errors are reported together, a required parameter that is missing among them, and nothing runs.

## Secrets and sessions

A secret is never an option, never a positional argument and never part of the argument file. An argument is visible in the process list and in the history of a shell.

A tool takes the value of a secret from the first source that applies ([secrets.md](secrets.md), section 8):

1. `--secret-env name=VARIABLE` or `--secret-file name=path` on the command line.
2. The entry for the secret in `godexer.yaml`.
3. The environment variable `GDX_SECRET_` followed by the name of the secret.
4. A prompt, if the tool runs on a terminal.

A secret that no source gives is reported with the other errors of the arguments, and nothing runs.

The sessions that the entry scenario requires are bound by the tool as well. They are not options. A tool binds a required session to the machine that it runs on, if the declared type accepts the session type `local` ([sessions.md](sessions.md), section 3). A scenario that works on other machines declares its sessions itself.

## Names of the tool

`--help` and `-h` belong to the tool. Every other option of the tool itself has a hyphen in its name, as `--args-file` has. The name of a parameter has no hyphen, so no option of the tool can hide a parameter.

A parameter with the name `help` is given through the argument file.

## Help

`--help` prints what the declarations say, and nothing that the author did not write:

- For every parameter: its option, its type, whether it is required, its default as the source writes it, and its documentation comment.
- The primary parameter, marked as the positional argument.
- The secrets and the sessions that the scenario requires, with their names and types.

The layout of the help text is the choice of the tool.

## What the tool writes

A tool keeps the result of a scenario apart from what it tells a person.

| What | Where |
|---|---|
| The `output` of the entry scenario | Standard output |
| The text of `message` | Standard error |
| Progress: the groups, the steps with a description and their status, and a summary at the end | Standard error |
| The error of a run that failed | Standard error |
| The output of processes | Nowhere, unless the tool is asked to show it |

- After a run that succeeded, the output of the scenario is written as the text of `json(output)` (portability.md, section 12.1) and a line feed. Nothing else is ever written to standard output, so the output can be piped into another program. A scenario without an output writes nothing there.
- The text of `message` is written with a line feed after it, in the order of the run.
- The error of a failed run names its code and its position as `file:line:column`. The rest of that line, and the form of the progress, are the choice of the tool.
- A tool can show the standard output and the standard error of processes on its own standard error: of every operation, or of the one that failed. It shows nothing of a result that is marked as sensitive.
- `--events json` writes the events of the run to standard error as a stream ([events.md](events.md)), in place of the progress. The text of `message` is then in the stream, and the error of a failed run is its last event; no text follows it. An error before the run, such as an invalid argument, is text as without the option. `--events text`, the default, is the progress for a person.
- For a command-line tool the output of the entry scenario is a public sink. A sensitive output is the error `GDX2401` at the check.

## Dry run

`--dry-run` makes a dry run ([dry-run.md](dry-run.md)): the tool goes through the scenario, performs what only reads, and leaves out everything that would change a machine.

- It is an option of the tool. For the executor it stands before the path of the scenario. A compiled program accepts it among its arguments, if its target has dry runs.
- The rest of the command line is that of a run: the arguments, the argument file and the secrets. The check, the binding of the arguments and their errors are the same.
- Sessions are opened, because the probes need the machines.

| What | Where |
|---|---|
| The report of the dry run (dry-run.md, section 9.3) | Standard output |
| The text of `message`, and progress | Standard error |
| The error of a dry run that failed | Standard error |

- The report names every step that a run would perform and the dry run left out, every step that depends on a value that is not known before the run, the diffs of the files that would change, and the handlers.
- The output of the scenario is not written as in a run. The report can show it.
- No part of the report shows a value that is not public. A file with sensitive content has no diff.

`--exit-code` makes the exit status say whether work is left. It is valid only together with `--dry-run`; without it, it is an error of the command line.

A diff during a run, without `--dry-run`, is left out for now.

## Exit status

| Status | Meaning |
|---|---|
| 0 | The run succeeded, or help was printed. A dry run came to its end |
| 1 | The scenario ran and failed, or the run was canceled. The same for a dry run: an operation that it performed failed, or it was canceled |
| 2 | The command line or the arguments are not valid, or the record of `--resume` cannot be used. Nothing ran |
| 3 | The scenario has errors of syntax or of the check. Nothing ran |
| 4 | A dry run with `--exit-code` came to its end, and work is left: at least one step is planned or unknown (dry-run.md, section 4) |

A compiled program was checked when it was built, so it does not end with 3.

A dry run without `--exit-code` ends with 0 also when work is left. With the option, 0 means that a run would change nothing: the machines have the state that the scenario describes.

## Tests

```text
godexer test scenario.gdx...
```

The command evaluates every `test` that the given files declare (gdx.md, section 22.8). It performs no operation and needs no arguments for the parameters of a scenario. The tests of imported modules are not run.

A test has failed if its result differs from the expected value, or if its evaluation ends with an error. For every test that failed, the tool names the file, the position and the name of the test on standard error. The rest of its report is its own choice.

The exit status is 0 if all tests passed, 1 if one failed, 2 for an invalid command line, and 3 if a file has errors.

## History

```text
godexer run --history directory scenario.gdx [arguments]
godexer history directory [id | --last] [--json]
```

With `--history`, the executor keeps a record of every run in the directory: who ran which scenario, when, on which machines, with which result, and what changed. A run is recorded when it has started, that is after the arguments and the secrets were accepted. A run that did not start is not recorded, and neither is a dry run.

The directory is created if it does not exist, readable by its owner only. Each run is a file `<id>.json` that only its owner can read. The id begins with the time of the start in UTC, `YYYYMMDDTHHMMSSZ`, so that the names sort by time.

A tool writes the record twice: when the run starts, with the status `"running"` and without steps, and when the run ends, complete. Each time it writes the file in one step, so that a reader never sees half of it. A record that keeps the status `"running"` belongs to a run that still goes on, or to a tool that was ended before the run was over. If the record cannot be written, the tool says so on standard error, and the exit status stays that of the run.

A record is a JSON object:

| Field | Value |
|---|---|
| `version` | `2` |
| `id`, `scenario` | The id, and the path of the scenario as it was given |
| `user`, `host` | The user and the machine that ran the tool |
| `started`, `ended` | Times in RFC 3339, UTC. A run that goes on has no `ended` |
| `status` | `"running"`, `"success"` or `"failed"` |
| `error` | For a failed run: `code`, `message` and `at` (`file:line:column`) |
| `resumes` | For a resumed run: the id of the record that it continued ([resume.md](resume.md)) |
| `program` | `entry`, the name of the entry file, and `files`: for every file of the program, by its name, the SHA-256 of its bytes in lower-case hexadecimal |
| `args` | The arguments of the entry scenario, by name |
| `sessions` | The required sessions of the entry scenario, by name, each with the name of its machine |
| `steps` | Every execution of an operation, a module invocation or a group that ended or was skipped, in the order in which they ended |

The files of the program are the entry file, every module that it imports, directly or through another module, and every external template and static resource that these files name. The name of a file is its path from the root of the project.

`args` holds the arguments that were given, after they were decoded against the input contract of the scenario (gdx.md, section 17.5). A parameter that got its default is not listed. An argument is never a secret, so `args` is complete.

A step is a JSON object:

| Field | Value |
|---|---|
| `operation` | The name of the operation; the head of the invocation, for a module; `group`, for a group |
| `module`, `group` | The file of the module, for a module invocation; `true`, for a group |
| `at` | The position of the head of the step, as `file:line:column` with the name of the file |
| `index`, `key` | For an iteration of a repeated step: the index of the element, and the key if the collection is a map |
| `in` | The executions around the step, from the outermost to the innermost (resume.md, section 3). Each is an object with `at`, and with `index` and `key` for an iteration. Left out if nothing is around the step |
| `machine` | For an operation of `host`: the name of its machine |
| `description`, `args` | The description and the arguments of the execution |
| `status`, `outcome` | Those of the result (operations.md, section 1.1) |
| `changed` | That of the result; `null` if it is not known |
| `attempts`, `duration` | Those of the result. The duration is a duration literal |
| `error` | For a failed step: `code`, `name` and `message` |
| `tolerated` | `true` if the step failed and `allowFail` covered the failure |
| `repeatable` | For an operation: `true` if it is safe to perform again (resume.md, section 8.2) |
| `result` | For an operation: the result fields of its contract and `output`, as they were published. A field that is missing is left out |
| `taken` | `true` in the record of a resumed run, for a step whose result came from the earlier record |
| `done` | `true` in the record of a resumed run, for a step with an unknown outcome that counts as done because a person said so (resume.md, section 8.3) |

The values of `args` and `result` use the notation of [portability.md](portability.md), section 16. A value that is not public is `{"$redacted": true}`, as in every event (secrets.md, section 7). A record holds no secret. In `result`, a value that a resumed run did not keep is written in the same way (resume.md, section 7.2).

A record holds the results of the operations, the output of every process among them. A result that carries a secret must be marked as sensitive (secrets.md, section 3). A value that is not marked is written.

The name of a machine follows from the public settings of its session:

| Session type | Name |
|---|---|
| `local` | `local` |
| `ssh` | `user@host:port`, as in `deploy@web01:22` |
| `sudo` | The user, ` on `, and the name of the machine of `via`, as in `root on deploy@web01:22` |
| Another type | A text that the type forms from its public settings |

An entry of `steps`, for a step of a module that is invoked in the third iteration of a group:

```json
{
  "operation": "exec",
  "at": "deploy.gdx:7:5",
  "in": [{"at": "main.gdx:12:1", "index": 2}, {"at": "main.gdx:21:9"}],
  "machine": "deploy@web03:22",
  "args": {"cmd": ["systemctl", "is-active", "app"], "readOnly": true},
  "status": "success",
  "outcome": "completed",
  "changed": false,
  "attempts": 1,
  "duration": "120ms",
  "result": {"exitCode": 0, "stdout": "active\n", "stderr": ""}
}
```

A record of version 1 has no `program`, `args` and `sessions`, and its steps have no `in`, `outcome`, `tolerated`, `repeatable` and `result`. It was written once, when its run ended. A tool lists and shows such a record. It cannot be continued.

`godexer history directory` lists the runs, the oldest first: the id, the time, the user, the status, the number of operations that changed something, and the scenario. A step that was taken is not counted. With an id or `--last` it shows the steps of one run, and for a resumed run the id of the record that it continued. `--json` prints the records instead. The exit status is 2 if the run does not exist.

## Resume

```text
godexer run --history directory --resume id scenario.gdx [arguments]
godexer run --history directory --resume last scenario.gdx [arguments]
```

`--resume` continues a run that failed or was canceled, from its record in the directory ([resume.md](resume.md)). The steps that the earlier run finished are not performed again, and their results come from the record. The run goes on at the step that ended the earlier run.

- `--resume` and `--resume-unknown` are options of the tool. They stand before the path of the scenario.
- The id is that of the record. `last` names the newest record of the directory.
- The scenario and its arguments are given again, as for the earlier run. The secrets are obtained again.
- `--resume` cannot be given together with `--dry-run`; that is an error of the command line. A dry run is not recorded, so it cannot continue a run either.
- `--resume` needs `--history`. The resumed run gets a record of its own in the same directory. If the tool cannot write this record when the run starts, it does not start the run: the record marks the earlier one as continued.
- The standard output, the standard error and the exit status are those of a run. The progress shows the steps that are performed. How a tool reports the steps that it took is its own choice.

The tool refuses a record that does not exist, and a record that resume.md, section 2, refuses: a record of version 1, of a run that succeeded or did not end, of another program or of other arguments, of a program with a function that is not deterministic, and a record that a later run already continued. The tool says which test failed. Nothing runs, and the exit status is 2.

The tool finds a later run by looking for the id in `resumes` of the other records of the directory. It looks a second time after it wrote its own record. If another record names the same earlier record then, two tools started at the same moment: the tool removes its own record and refuses.

`--resume-unknown=repeat` and `--resume-unknown=done` decide about a step whose outcome in the earlier run is unknown, and that is not safe to perform again (resume.md, section 8).

| Option | Such a step |
|---|---|
| None | Is not performed. It fails with `GDX5401`, and the run ends with the status `failed` |
| `--resume-unknown=repeat` | Is performed again |
| `--resume-unknown=done` | Is not performed, and counts as done |

The option holds for every such step of the run. A group or a module invocation that has to start again with such a step inside starts only with `repeat` (resume.md, section 8.1). Without `--resume` the option is an error of the command line.

After a run in which a step failed with `GDX5401`, the tool names every such step and the choices, also if the error of the run is another one.

A person who wants to start from the beginning leaves `--resume` out. That is always possible.

## Debugging

```text
godexer debug
```

The command is a debug adapter: it speaks the Debug Adapter Protocol on standard input and output ([gdx.md](gdx.md), section 28.7). An editor starts it and sends a `launch` request with these arguments:

| Argument | Value |
|---|---|
| `program` | The path of a `.gdx` scenario |
| `args` | The rest of the command line of a run: the options of the parameters, the argument file and the options of the secrets |
| `projectRoot` | The root of the project, as `--project-root` gives it |
| `maxFileSize`, `maxProjectSize` | The limits of size, as `--max-file-size` and `--max-project-size` give them |
| `env` | Environment variables in which the secrets are looked up, before those of the tool: `GDX_SECRET_` variables and the variables that `env` sources of `godexer.yaml` and of the options name. The processes of the scenario and the commands that give secrets get the environment of the tool, as with `godexer run` |
| `stopOnEntry` | `true` to pause before the first step |

The scenario runs on the machine of the tool, as with `godexer run`, after the same checks of the scenario, the arguments and the secrets. An error in them is the error of the `launch` request. The editor can end the session while the launch prepares; a command that gives a secret is then stopped. A secret is never asked for on a terminal, because standard input belongs to the protocol. The progress of the run, its output and its error go to the debug console.

- The run pauses only before a step: an operation, a module invocation, a group, a `match` step or a block of values. A step with `each` pauses before each of its iterations, in the scope of the iteration, and not at all when its collection is empty. Step over goes from one iteration to the next.
- A breakpoint is on a line where a step starts. A breakpoint on another line is not verified and is never hit. Its condition is a boolean expression, checked and evaluated in the scope of the step. A condition that cannot be evaluated pauses the run, and the debug console says why.
- Step over pauses before the next step of the same frame or of an outer one. Step into pauses before the next step, which can be the first step of a group, a module, a case, a handler or a hook. Step out pauses before the next step of an outer frame.
- The stack has the logical frames of gdx.md, section 28.3: the scenario, module invocations, groups, iterations, the chosen case of a `match` step, handlers and hooks. Each frame shows the step where it is.
- The variables of a frame are the values that are visible at its step: the parameters, `args`, `params`, computed values, step results, iteration variables, and `result` in a hook. A sensitive value is shown as `[redacted]` (gdx.md, section 24.4). In a step result with sensitive fields, these fields and `iterations` are.
- An expression to evaluate is checked in the scope of the frame, as an expression of the scenario at that place, and evaluated without an operation, so it has no external effect. The result of a sensitive expression is `[redacted]`.
- All steps share one thread. Steps that run at the same time pause one after the other.

The `exited` event has the exit code 0 for a run that succeeded and 1 for a run that failed or was terminated. Not implemented yet: the inspection of pipelines, of parallel branches and of the state of sessions, and attaching to a run that has started.

## Go code

```text
godexer compile [--main] [--package name] [-o file.go] [--check] scenario.gdx
```

The command checks a scenario and writes a Go file that contains it with every file that it uses: modules, templates and static resources. The exit status is 3 if the scenario has errors or cannot be compiled, 2 for an invalid command line, and 1 if the file cannot be written.

- By default the file has a function named after the entry file (`deploy.gdx` gives `Deploy`). Its arguments are a struct with a field for each parameter and the settings of the run, which include the values of the secrets. It returns the output of the scenario as a Go type. A parameter with a default is a pointer, and `nil` takes the default.
- With `--main` the file is a program. It accepts the same arguments as `godexer run` after the path of the scenario, takes secrets from `--secret-env`, `--secret-file` and the environment, and has the same exit status, except 3. It has no project directory, so it reads no `godexer.yaml`. The files that it contains passed the limits of size when it was compiled, and it does not check them again.
- `--check` writes nothing and ends with 1 if the file is not what the command would write. The output is deterministic, so a build can check that generated code is up to date.

A scenario that takes a session from its caller cannot be compiled yet.

## Cancellation

The first interrupt or termination signal (`SIGINT`, `SIGTERM`) cancels the run. So does a hang-up signal (`SIGHUP`), unless the tool was started with this signal ignored: a run whose terminal went away ends in order, and its record is written. The hooks then have a limited time to clean up ([execution.md](execution.md), section 8). A second signal ends the cleanup at once. A time limit that the tool puts on the whole run cancels it in the same way.
