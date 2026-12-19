# Dry runs in GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

A dry run goes through a scenario without changing a machine. It reads what is there, compares it with what the scenario wants, and reports what a run would do. Section 29.6 of gdx.md introduces it. This document defines which steps a dry run performs, what the other steps publish, how an expression behaves that reads a value that does not exist yet, how handlers are predicted, and what an engine reports.

[operations.md](operations.md), sections 4.5 and 9, defines what `writefile` and the state operations do in a dry run. [command-line.md](command-line.md) defines the options of a tool.

A dry run is not the check, and its report is not the checked plan of [README.md](README.md). The check reads source files only. A dry run comes after the check and works on the machines.

---

# 1. What a dry run is

A dry run is a run in which the engine leaves out everything that could change a machine. The rules of a run hold ([execution.md](execution.md)), except where this document says otherwise.

- The scenario is checked, the arguments are bound and the secrets are obtained as for a run.
- The steps are gone through in the same order, with the same scopes, the same repetition and the same concurrency.
- The engine never calls `writefile` of a machine. It calls `exec` only for a process that the scenario marks with `readOnly: true`, and for the probes of a composed operation (operations.md, sections 8 and 9).
- It sends a network request only if the request cannot change anything ([network.md](network.md), section 9.3).

A dry run answers one question: what does a run do, if every step that was left out succeeds? It follows this path only. It does not show what a run does after a step that was left out has failed.

Two rules keep the answer honest:

- A dry run never invents data. What only a run can produce is unknown (section 3).
- A dry run never decides on a guess. A step whose guard is unknown is neither performed nor skipped (section 4).

A scenario cannot ask whether it runs dry, and no expression tests for an unknown value.

Dry runs are optional for an engine and for a compilation target. One that has them passes the run cases with `dryRun: true` (section 10).

---

# 2. Which operations are performed

The contract of an operation says what a dry run does with it, with the capabilities `planning` and `application` (gdx.md, section 30.8).

| `planning` | `application` | In a dry run |
|---|---|---|
| `true` | Not `true` | The operation is performed as in a run. It changes nothing |
| `true` | `true` | The operation has a form for a dry run: it reads and compares, and leaves the change out. The specification of the operation defines the form |
| `conditional` | | The operation is performed if its argument `readOnly` is true. Otherwise it is left out |
| Not given | | The operation is left out |

For the core operations this gives:

| Operation | In a dry run |
|---|---|
| `message` | Performed |
| `sleep` | Performed, but it does not wait |
| `fail` | Performed. The dry run fails as a run does |
| `readfile`, `fs.stat`, `fs.list`, `fs.stream`, `read`, `facts` | Performed |
| `exec` with `readOnly: true` | Performed. The author answers for the assertion (gdx.md, section 12.7) |
| Every other `exec` | Left out. With `creates` or `removes`, the check of the path is made first, and the step is skipped if it says so (operations.md, section 3.6) |
| `writefile` | Compares, and writes nothing (operations.md, section 4.5) |
| `directory`, `package`, `service` | Make their probes and leave out their changes (operations.md, section 9) |

[network.md](network.md), section 9.3, says the same for the network operations: `http.get` and `http.check` are performed, a request with `readOnly: true` is performed and the others are left out, `http.upload` is left out, and `http.download` compares and fetches nothing.

A group, a module invocation and a `match` step are entered as in a run. Their steps follow these rules, each on its own.

An operation is also left out if the dry run does not know one of its arguments (section 3.3).

---

# 3. Unknown values

## 3.1. What is unknown

A value that only a run can produce is unknown in a dry run. Unknown is a state of its own. It is not missing and it is not null.

Unknown values come from two places only:

- The result of a step that was not performed (section 5).
- An expression that reads an unknown value.

The checker knows nothing about unknown values. Types, presence and sensitivity are those of a run.

## 3.2. Expressions

An expression is unknown if its evaluation reads an unknown value.

- The evaluation follows the usual order (gdx.md, section 8.4). The first read of an unknown value ends it, and the expression is unknown as a whole. An error that comes before that read is the error of the expression.
- An operand that is not evaluated is not read. `false and build.stdout == ""` is `false`, and `x if known else build.stdout` is `x` when `known` is true.
- To select a field of a record, or an element of a list or of a map, reads only what is selected. Every other use of a value reads all of it: a result with an unknown field that is compared, passed to a function or put into another value is unknown.
- No operator and no function makes a known value from an unknown one. `is present`, `is null` and `??` are no exceptions.

A name that `values` binds to an unknown expression is unknown. So is a parameter of a module that receives an unknown argument: the module is entered, and the name is unknown inside it.

## 3.3. Where a run needs the value

| Place | If the value is unknown |
|---|---|
| The guard of a step | The step is in the state unknown (section 4) |
| The collection of `each`; `concurrency` and `maxFailures`; the subject of a `match` step | The step is in the state unknown |
| An argument of an operation, or one of its policies other than `changedWhen` and `failedWhen` | The operation is left out, also one that a dry run would perform. Its event shows the value as unknown |
| A policy of a module invocation | The invocation goes on without the policy |
| The description of a step; the name of a group | The step goes on. Its event has no description |
| `changedWhen` | `changed` of the result is unknown |
| `failedWhen` of an operation that is performed | The judgment of the operation stands |
| `output` or `outputs` | The output is unknown |
| A setting of a session | The session is not opened. An operation that names it is left out |
| The `output` of the scenario | The dry run reports the output as unknown |

The limits of a contract are tested on the arguments that are known, as in a run (`GDX4005`).

---

# 4. The states of a step

Every step of a dry run ends in one of five states.

| State | Meaning | Its result |
|---|---|---|
| Performed | The step did all that a run does | As in a run |
| Skipped | The guard is false | As in a run |
| Planned | A run performs the step. The dry run left out all of it, or a part | Section 5 |
| Unknown | The dry run cannot say whether a run performs the step | Unknown as a whole |
| Failed | The step failed | As in a run |

- Nothing of a step in the state unknown is evaluated or performed: no description, no argument, no step inside it, no hook.
- A group, a module invocation, a `match` step or a repeated step that was entered is planned if one of its steps is planned or unknown, or if a handler of its scope is (section 7). Otherwise it is performed.
- An evaluation error fails a step as in a run.

A dry run has work left if at least one step is planned or unknown. This fact is part of its outcome (section 9).

---

# 5. Results

## 5.1. An operation that was left out

An operation that was left out publishes the result of a success, with unknown values where only the machine can give them.

| Field | Value |
|---|---|
| `status`, `outcome` | `"success"`, `"completed"` |
| `succeeded`, `failed`, `skipped` | `true`, `false`, `false` |
| `attempts` | 1 |
| `duration` | `0s` |
| `error` | null |
| `changed` | See below |
| The result fields of the contract | Unknown |
| `output` | `output` or `outputs` of the invocation, evaluated with this result. Without them, the output of the contract: unknown |

`changed` is the first of these that applies:

1. The value of `changedWhen`, evaluated with this result as `result`. It is unknown if the condition reads an unknown field.
2. `false` for an operation that a dry run would perform in full, because it changes nothing.
3. Null for `exec`, `http.post`, `http.put`, `http.patch`, `http.delete` and `http.upload`: that is what these operations give after every success.
4. Unknown.

`failedWhen` is not evaluated. The steps of `always` are gone through, with this result as `result`. The steps of `on failure` are not.

## 5.2. An operation with a form for a dry run

`writefile` and the state operations publish what their comparison found: a success, the `changed` that the comparison gives, and an output that says what a run would do. operations.md, sections 4.5 and 9.1, defines the values. Such an operation is planned if it left a change out, and performed if it found nothing to do.

## 5.3. Steps that hold other steps

The result of a group, a module invocation, a `match` step or a repeated step follows the rules of a run, computed from the results that its steps have in the dry run.

- A planned step counts as a success. A step in the state unknown counts as no failure.
- `output` is evaluated as in a run. It is unknown if it reads an unknown value.
- `changed` is the aggregate of gdx.md, section 16.3, with one more state. It is the first of these that applies:

| `changed` | When |
|---|---|
| `true` | A step has `changed: true` |
| Unknown | `changed` of a step is unknown; or a step is in the state unknown; or a handler may run (section 7) |
| Null | `changed` of a step is null |
| `false` | Otherwise |

For a repeated step:

- An element of `iterations` is the result of its iteration. The element of an iteration in the state unknown is unknown.
- `items` is unknown if the output of an iteration is unknown.
- If an iteration is in the state unknown, the fields `status`, `outcome`, `succeeded`, `skipped`, `attempts` and `items` of the repeated step are unknown: the iteration may be skipped or not.

---

# 6. What a later step sees

A dry run does not pretend that a change happened. An operation that reads sees the machine as it is, without the changes that were left out before it.

- A file that a left-out step would write has its old content, or does not exist.
- A program that a left-out step would install cannot be started.

Such an operation can fail in a dry run and succeed in a run. A dry run therefore tells two kinds of failures apart.

A step follows left-out work if a step in the state planned or unknown stands before it:

- earlier in its own sequence; or
- earlier in a sequence around it: that of the group, the module, the case, the hook or the handler that the step stands in, and so on outward.

The steps of a hook follow the execution that they belong to. The iterations of a repeated step do not follow each other, and neither do the steps of a batch that run at the same time (execution.md, section 6.1). The order of the source decides, not the clock, so the same scenario on the same machines gives the same answer.

| An operation that works on a machine fails | What happens |
|---|---|
| It does not follow left-out work | The failure is that of a run, which finds the same state. It ends the dry run, unless `allowFail` covers it |
| It follows left-out work | The dry run goes on. The operation is planned |

The second row holds for a failure of the operation in the sense of execution.md, section 2, except `GDX5004`. Such an operation is tried once, whatever its policy says: another try could only end the same way, and would only wait. It covers a session that cannot be opened, and a state operation that finds no tool (`GDX5007`). The operation then has the result of section 5.1; for an operation with a form for a dry run, `changed` and `output` are unknown. Its event carries the failure, for the person who reads the report. `allowFail` and `on failure` play no part.

An operation works on a machine if it has the receiver `host` or reads a stream: `read` works on the machine of its source. `fail` works on no machine. It fails the dry run wherever it stands.

What this rule does not cover:

- An operation that reads old state and succeeds. Its result is the old state. A guard or a value that is computed from it can differ in a run.
- An evaluation error in a guard, an argument or a `values` block. It fails the dry run, also when its cause is old state.

---

# 7. Handlers and hooks

A step notifies its handlers by its result in the dry run.

| The notifying step | The handler |
|---|---|
| Has `changed: true` | Is scheduled, as in a run |
| Has an unknown `changed`, or is in the state unknown | May run |
| Anything else | Is not notified |

At the end of a scope whose steps did not fail:

1. The scheduled handlers are gone through in the order of their first notification (gdx.md, section 27.2). Their steps are steps of a dry run like all others. They can schedule further handlers, or make them possible.
2. Then every handler that may run, and that was not gone through, is reported once as a step in the state unknown, in the order in which the handlers became possible. Its steps are not gone through.

A handler in the state unknown counts for the result of its scope like every step in that state.

The hooks follow section 5.1: `always` is gone through after a step that was left out, `on failure` only after a step that failed in the dry run. The hooks of a step in the state unknown are part of that step and are not gone through.

---

# 8. Sessions and secrets

- The secrets are obtained as for a run. The probes need them, for example to log in.
- A session is opened when an operation that the dry run performs needs it, in full or in its form for a dry run. An operation that is left out does not open its session.
- A session is closed as in a run.
- `sudo` and `ssh` work as in a run. A probe through a `sudo` session runs as the other user.
- A session that cannot be opened fails the operation that needed it. Section 6 says what follows.

---

# 9. What an engine reports

## 9.1. Events

A dry run reports the events of a run (README.md), with these additions to the end of a step.

| Field | Value |
|---|---|
| `state` | `"planned"` or `"unknown"`. A step in another state has no such field |
| `diff` | For `writefile`: the old and the new content (operations.md, section 4.5) |
| `failure` | For an operation that failed after left-out work (section 6): the failure, as an `Error` |

- An unknown value in the arguments or in the result has the form `{"$unknown": true}` (portability.md, section 16). A value that is not public is redacted, whether it is known or not.
- An operation that was left out in full names no machine: its session may not be open.
- A step in the state unknown has one event. It names the step as the source writes it and has the position of the step. It has no description and no arguments.
- A handler in the state unknown has one event with the name of the handler.

## 9.2. The outcome

A dry run ends like a run, with a status and an error (operations.md, section 6). In addition it says:

- whether work is left (section 4); and
- the output of the scenario, which can be unknown.

## 9.3. The report for a person

A tool that shows a dry run to a person reports at least:

- Every step in the state planned or unknown: its position, its operation, its description, its state, and its `changed`.
- The diff of every `writefile` that has one.
- Every failure that section 6 let pass, with its code.
- The handlers that would run, as their steps, and the handlers that may run.
- A last line that says how many operations are planned and how many steps are unknown.

The layout and the wording are the choice of the tool. It can show a diff in the unified format, and it can shorten a long one. A report never shows a value that is not public ([secrets.md](secrets.md), section 7).

---

# 10. Conformance cases

A run case with `dryRun: true` makes a dry run. Its keys are those of a run case (README.md), with these differences.

| Key | In a dry run case |
|---|---|
| `world` | Holds the calls that a dry run makes: the read-only operations, the calls of `writefile` in a dry run, and the probes. A call that changes something has no entry, so an engine that makes one fails the case |
| `calls` | Lists every operation that was performed or planned, and every step in the state unknown |
| `output` | `{$unknown: true}` if the output is unknown |

An entry of `calls` can have these keys in addition.

| Key | Meaning |
|---|---|
| `state` | `planned` or `unknown`. An entry of an operation without it expects that the operation was performed. The state of a module invocation that was entered is not compared |
| `changed` | `changed` of the result: `true`, `false`, `null` or `{$unknown: true}`. Not compared if absent |
| `diff` | For `writefile`: `before` and `after`. It is always compared: an entry of a `writefile` without it expects that the engine reports no diff |
| `failure` | `code` of the failure that section 6 let pass |
| `at` | The position of a step in the state unknown, as `line:column`. Such an entry has `operation` or `module` if the step is an operation or a module invocation, and no `args` |
| `handler` | In the place of `operation`: the name of a handler in the state unknown |

In a dry run, `args` of an entry can hold `{$unknown: true}` for an argument that is unknown. An entry of an operation that was left out in full has no `machine`.

---

# 11. Left out

- A simulation of the changes that were left out. A later read sees the old state (section 6).
- The paths of a run after a failure of a step that was left out.
- A way for a scenario to behave differently in a dry run.
- Diffs during a run, and diffs of anything but the content of a file.
- A format of the report for programs. The events carry everything that the report shows; their format is not fixed yet (README.md).
- A setting that does not trust `readOnly: true` (gdx.md, section 12.7).
