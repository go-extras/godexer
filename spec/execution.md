# How a GDX scenario runs

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

[operations.md](operations.md) defines one operation and its result. This document defines what happens around it: repetition, groups, selection, policies, hooks, deadlines and cancellation. The examples of gdx.md, sections 14, 15, 21 and 27, show the syntax.

[dry-run.md](dry-run.md) says what is different in a dry run.
[resume.md](resume.md) says what is different in a run that continues an earlier run from its record.

The codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. Sequences

A sequence is a list of steps: the steps of a scenario, of a group, of a case of `match`, of a hook, of a module.

- The steps run in their order. A `values` block is evaluated when the run reaches it.
- A name that a step binds with `as`, or that a `values` block binds, is visible in the later steps of the same sequence, and in everything that is nested in those steps.
- A sequence has its own scope. A name that is bound inside a group, a case or a hook is private to it. A use of such a name outside is the error `GDX2009`, at the name.
- A step that fails ends its sequence, unless its failure is tolerated (section 3.4). The thing that owns the sequence then fails with the error of that step.

Section 6 of operations.md says what this means for a whole run.

---

# 2. One execution

An operation or a module invocation without `each` is executed once. With `each` it is executed once for every element (section 5). An execution has these steps.

1. The guard is evaluated. If it is false, the execution is skipped and nothing else happens.
2. The description is evaluated.
3. The policies are evaluated, in the order of the source, except `changedWhen` and `failedWhen`.
4. The arguments are evaluated and bound (gdx.md, sections 12.9 and 13.14).
5. The operation is tried, once or several times (section 3.2). After every try that did its work, `failedWhen` is evaluated.
6. After a try that succeeded, `changedWhen` is evaluated, and then `output` or `outputs`.
7. If the execution failed, the steps of `on failure` run.
8. The steps of `always` run.
9. The result is published under the name after `as`.

Steps 2 to 4 are evaluated once. A retry uses the same description, policies and arguments.

An execution can fail in three ways. They are treated differently.

| Failure | What it is | Tolerated by `allowFail` | Retried | Hooks run |
|---|---|---|---|---|
| Of the guard | The guard cannot be evaluated | No | No | No |
| Of the binding | The description, a policy or an argument cannot be evaluated, or a value is outside its limits (`GDX4005`) | No | No | Yes |
| Of the operation | A try failed, or `failedWhen`, `changedWhen`, `output` or `outputs` cannot be evaluated | Yes | By section 3.2 | Yes |

The first two are errors in the scenario. The third is the operation doing what operations sometimes do.

For a module invocation, a failure inside the module is a failure of the operation. A failure of its own arguments or defaults is a failure of the binding.

---

# 3. Policies

## 3.1. The standard policies

| Policy | Type | Without it | Limits |
|---|---|---|---|
| `timeout` | `duration?` | No deadline | Above `0s` |
| `attempts` | `int` | 1 | At least 1 |
| `delay` | `duration` | `0s` | Not negative |
| `backoff` | `string` | `"constant"` | `"constant"` or `"exponential"` |
| `maxDelay` | `duration?` | No cap | Not negative |
| `allowFail` | `bool` | `false` | |
| `recovery` | `string` | `"fail"` | `"fail"`, `"retry"` or `"reconcile"` |
| `retryOn` | `list[string]` | `["connection", "execution", "timeout"]` | Each element is one of the categories of section 3.2 |
| `changedWhen` | `bool` | The operation decides | |
| `failedWhen` | `bool` | The operation decides | |

A value outside its limits is the error `GDX4005`, at the value. A name that is no policy is `GDX2202`, at the name.

`changedWhen` and `failedWhen` can read `result`. The other policies cannot (`GDX2009`).

`policy` is a property of an operation and of a module invocation. A group and a `match` step have none.

| Policy | Operation | Module invocation |
|---|---|---|
| `timeout`, `allowFail` | Yes | Yes |
| All others | Yes | No: `GDX2105`, at the name of the policy |

A module is never run again by the engine, and nothing judges its result from outside (gdx.md, section 13.12). A resumed run does not change this: a person asks for it, and [resume.md](resume.md) says which steps of a module it performs.

`recovery: "reconcile"` needs an operation whose contract has the capability `reconciliation`. On another operation it is the error `GDX2105`, at the word `recovery`. For an operation that has the capability, to reconcile is to perform the operation again: the contract promises that this is safe.

`recovery` decides about the tries of one run. If the run ends with an operation whose outcome is unknown, a resumed run asks the same question again, and accepts the same answers (resume.md, section 8).

With `each`, a policy holds for each iteration on its own: every iteration has its own deadline, its own tries and its own tolerance.

## 3.2. Tries

`attempts` is the largest number of tries. After a try that failed, the operation is tried again if all of this holds:

- Fewer than `attempts` tries were made.
- The failure is a failure of the operation, and its category is in `retryOn`.
- The outcome of the try is `notStarted` or `completed`; or it is `unknown` and `recovery` is `"retry"` or `"reconcile"`.
- For the category `decode`: `recovery` is `"retry"` or `"reconcile"`.
- The deadline has not passed, and the run is not canceled.

| Category | Failures |
|---|---|
| `execution` | `GDX5005`, `GDX5006`, `GDX5101` to `GDX5104`, `GDX5201` to `GDX5205`, and a failure of an extension that the extension puts into no other category |
| `connection` | A session cannot reach its machine, or loses it: `GDX5301` and `GDX5304` (sessions.md, section 6). The session type `local` has no such failure |
| `timeout` | `GDX5003` that an operation or a session reports by itself. The deadline of a policy is not in this category |
| `decode` | `failedWhen`, `changedWhen`, `output` or `outputs` cannot be evaluated |

Never tried again: a failure of the guard or of the binding, `GDX5001`, `GDX5002`, `GDX5003` from the deadline of a policy, `GDX5004`, `GDX5007`, and the failures of a session that have no category: `GDX5302`, `GDX5303` and `GDX5305`.

Before the next try the engine waits. After `k` tries the wait is:

| `backoff` | Wait |
|---|---|
| `"constant"` | `delay` |
| `"exponential"` | `delay` multiplied by 2 to the power `k - 1` |

If `maxDelay` is given and the wait is longer, the wait is `maxDelay`. A product that is outside the range of `duration` counts as the longest duration. Nothing is random: the same policies give the same waits.

| `delay` | `backoff` | `maxDelay` | Waits before tries 2, 3, 4, 5 |
|---|---|---|---|
| `5s` | `"constant"` | | `5s`, `5s`, `5s`, `5s` |
| `5s` | `"exponential"` | | `5s`, `10s`, `20s`, `40s` |
| `5s` | `"exponential"` | `15s` | `5s`, `10s`, `15s`, `15s` |

In the result, `attempts` is the number of tries that were made. `duration` covers all tries and the waits between them. `changed` is the aggregate of gdx.md, section 16.3, over the tries; a try with the outcome `unknown` counts as unknown. The other fields are those of the last try.

## 3.3. Conditions after a try

`failedWhen` replaces the judgment of the operation. It is evaluated after a try in which the operation did its work: the try succeeded, or it is an `exec` that failed with `GDX5101`, because its exit code is not accepted.

- If it is true, the try failed, with the code `GDX5005`.
- If it is false, the try succeeded.

After every other failure, such as a program that was not found, `failedWhen` is not evaluated and the failure stands. A condition cannot turn missing evidence into a success.

`changedWhen` is evaluated after a try that succeeded, also by `failedWhen`. Its value becomes `changed` of the result. An operation with `readOnly: true` has `changed: false` whatever the condition says.

In both, `result` is the result of the try, and its optional fields are present.

## 3.4. Tolerated failure

With `allowFail: true`, a failure of the operation does not end the sequence. The next step runs.

- The result keeps what happened: `status` is `"failed"`, `error` holds the failure, and `output` is missing.
- The hooks run as for every failure.
- The failure does not count for `maxFailures`, and it does not make a repeated operation fail (section 5).

`allowFail` does not cover a failure of the guard or of the binding, and it does not cover `GDX5004`. In a resumed run it does not cover `GDX4013` and `GDX5401` either, also not on a module invocation around the step that failed (resume.md, sections 7.2 and 8.4).

After an operation that allows failure, the checker treats its optional result fields as possibly missing (gdx.md, section 16.9). The step that reads them tests `x.succeeded` first.

## 3.5. Deadline

`timeout` gives the execution a deadline: the moment when its guard was found true, plus the duration. The deadline covers steps 2 to 6 of section 2, with all tries and waits. It does not cover the hooks.

When the deadline passes:

- A try that is running is ended (operations.md, section 3.5). A wait is cut short.
- The execution fails with `GDX5003`. Its outcome is `unknown` if a try was running, and the outcome of the last try otherwise.
- No further try is made.

This failure is a failure of the operation. `allowFail` covers it.

The deadline of a module invocation holds for everything inside the module. When it passes, every operation that is running inside is ended with `GDX5003`. Inside the module this failure is not tolerated and not tried again, whatever the policies of those operations say. The steps that did not start do not run. The invocation fails with that error, and its own `allowFail` can cover it.

An operation has the earliest deadline of its own policy and of the invocations around it.

---

# 4. Hooks

`on failure` and `always` hold steps that run after an execution.

| Hook | Runs |
|---|---|
| `on failure` | After an execution that failed, tolerated or not, when all tries are over |
| `always` | After every execution that was not skipped, after `on failure` |

Neither runs for a skipped execution, nor when the guard could not be evaluated.

- The steps of a hook are a sequence with its own scope. They are ordinary steps, with their own guards, policies and results.
- `result` is the result of the execution, as it will be published. In `on failure` its `status` is `"failed"`. In both hooks its optional fields are possibly missing.
- A hook does not change the result. A hook that succeeds does not undo the failure.
- With `each`, the hooks run for every iteration, with the result of that iteration.
- A hook on a group has the result of the group, or of its iteration.

A step of a hook can fail like any step. It ends its hook; `always` still runs after a failed `on failure`. For the run this means:

| The execution | A hook step failed | The run |
|---|---|---|
| Failed, not tolerated | Yes or no | Ends with the error of the execution |
| Succeeded, or failed and tolerated | No | Goes on |
| Succeeded, or failed and tolerated | Yes | Ends with the error of the hook step |

---

# 5. Repetition

## 5.1. Order of work

An operation, a module invocation or a group with `each` is a repeated step.

1. The collection is evaluated once, in the scope around the step. Then `concurrency` and `maxFailures` are evaluated, if present.
2. For every element, a scope is made that binds the names of `each`.
3. In that scope the step is executed as section 2 says, starting with the guard.

| Collection | One name | Two names |
|---|---|---|
| `list[T]` | The element | The index, an `int` that starts at 0, and the element |
| `map[T]` | The value | The key, a `string`, and the value |

A list is gone through in its order, a map in ascending order of its keys. Another type is the error `GDX2301`, at the collection.

The guard is evaluated for every element and can read the names of `each`. An element whose guard is false is skipped. The others are not affected.

The collection and the limits belong to the step as a whole. If one of them cannot be evaluated, the step fails before its first iteration, with the outcome `notStarted`. `concurrency` and `maxFailures` are integers of at least 1 (`GDX4005`).

## 5.2. Scheduling

- The iterations start in the order of the collection.
- At most `concurrency` iterations run at the same time. Without it, one runs after the other.
- An iteration covers everything of its execution: tries, waits, hooks, and for a group all its steps.
- When `maxFailures` iterations have failed without being tolerated, no further iteration starts. The iterations that are running go on to their end. Without `maxFailures` the limit is 1.

The iterations that were reached are therefore always the first ones of the collection.

## 5.3. The result

The result of a repeated step is a record with the common fields of operations.md, section 1.1, and two more.

| Field | Type | Value |
|---|---|---|
| `status` | `string` | `"failed"` if an iteration failed and was not tolerated, or if the collection or a limit could not be evaluated. Otherwise `"skipped"` if the collection is not empty and every iteration was skipped. Otherwise `"success"` |
| `outcome` | `string` | `"completed"` after a success, `"notStarted"` after a skip. After a failure: `"notStarted"` if no iteration has another outcome, `"unknown"` if a failed iteration that was not tolerated has this outcome, `"completed"` otherwise |
| `changed` | `bool?` | The aggregate of gdx.md, section 16.3, over the iterations |
| `attempts` | `int` | The sum over the iterations |
| `duration` | `duration` | The time from the evaluation of the collection to the end of the last iteration |
| `error` | `Error?` | The error of the first iteration, in the order of the collection, that failed and was not tolerated; or the error of the collection or of a limit |
| `items` | `list[T]` | The outputs of the iterations that succeeded, in the order of the collection. `T` is the type of the output of one iteration. The field exists only if the step has an output |
| `iterations` | A list of results | The result of every iteration that was reached, in the order of the collection. An element is the result that the step has without `each` |

There is no field `output`, and there are no result fields of the contract: they are in the elements of `iterations`.

`items` and `iterations` are always present, also after a failure. An empty collection gives a success with two empty lists.

An iteration that was skipped, or that failed, has no entry in `items`. The number of entries says nothing about what changed.

Inside the step, `result` is the result of the current iteration, in `output`, `outputs`, `changedWhen`, `failedWhen` and the hooks.

A hook step that fails in an iteration whose execution succeeded, or failed and was tolerated, does not change the result of that iteration (section 4). For the repeated step it counts as a failed iteration: it counts for `maxFailures`, the step has the status `"failed"`, and `error` is the error of the hook step if no earlier iteration gave one. `allowFail` does not cover it.

---

# 6. Groups

A group runs a sequence as one step.

1. The guard is evaluated. If it is false, the group is skipped. Then the name of the group is evaluated, and for a group without `each` `concurrency` and `maxFailures`.
2. The `values` blocks of the group are evaluated, in their order.
3. The steps run.
4. `output` or `outputs` of the group is evaluated. It can read every name of the group.
5. The hooks of the group run, and its result is published.

With `each`, all of this happens for every element (section 5).

| Field of the result | Value |
|---|---|
| `status` | `"skipped"` if the guard was false. `"failed"` if the guard, a value, a step or the output failed, and the failure of the step was not tolerated. `"success"` otherwise |
| `outcome`, `changed`, `attempts`, `error` | As for a module invocation (gdx.md, section 13.14) |
| `output` | The output of the group. The field exists only if the group declares one |

A group has no policy. Its failure cannot be tolerated as a whole, and it has no deadline of its own. A step inside it can allow its own failure; the group then goes on and can succeed. Steps that should fail together and be tolerated together belong into a module, which is invoked with `allowFail`.

Groups can be nested. An inner group is a step of the outer one.

## 6.1. Steps of a group at the same time

In a group without `each`, `concurrency` above 1 lets the steps of the group run at the same time. With `concurrency` 1 they run one after the other, the first failure ends the group, and `maxFailures` has no effect.

- The `values` blocks among the steps divide them into batches. A batch is the steps between two blocks, or between a block and an end of the list.
- The steps of a batch start in their order, at most `concurrency` at a time. The next batch starts when the batch before it has ended and the block between them was evaluated.
- A step cannot read the result of another step of its own batch (`GDX2009`, at the name).
- When `maxFailures` steps of a batch have failed without being tolerated, no further step starts. The group then fails with the error of the first of them in the order of the source.
- A batch in which a step failed without being tolerated is the last one. The group fails after it, also if fewer than `maxFailures` steps failed, with the error of the first of them in the order of the source.

The checker applies the rule about results whenever a group without `each` has `concurrency`, unless its value is the constant 1.

With `each`, `concurrency` is about the iterations, and the steps of one iteration run one after the other.

---

# 7. Selection

A `match` step runs the steps of one case (gdx.md, section 14.9).

- The subject is evaluated once. If that fails, or no case fits and there is no `else`, the step fails with the outcome `notStarted`. No case runs.
- The case is a sequence with its own scope. A later step of the scenario cannot read the results of its steps (`GDX2009`). It can read the result of the `match` step itself.
- The result has the common fields, by the rules of a group, and `output` if a case declares one.
- A `match` step has no guard, no `each`, no policy and no hooks. Around it, a group gives it a guard, repetition and hooks.

---

# 8. Cancellation

A run can be canceled from outside, for example by a signal to the tool. From that moment:

- No step, no iteration and no try starts.
- Every operation that is running is ended and fails with `GDX5004` (operations.md, section 3.5). A wait between two tries ends with the same failure.
- An operation that had already done its work when the request came keeps its result. The run ends at the next step.
- `GDX5004` is never tolerated and never tried again.
- The hooks of the executions that were ended, and of the groups and invocations around them, still run. This is the cleanup.
- The run ends with the status `failed` and the error `GDX5004`.

The position of that error is the operation that was ended. If several were running, it is the one that comes first: by the order of the collection for iterations, by the order of the source for steps of a batch. If none was running, it is the step that would have started next.

Steps that never started have no result. They are not in `iterations`, and they are not skipped.

The cleanup has a time limit. It is a setting of the engine, and 30 seconds without one. When it passes, the hook step that is running is ended with `GDX5004` and no further hook step starts. A second request to cancel ends the cleanup at once.

The same limit holds for hooks that run after the deadline of an invocation around them has passed.

---

# 9. What the checker knows about results

Section 16.9 of gdx.md gives the rules for an operation. They extend as follows.

| Result of | Field | Present |
|---|---|---|
| A group or a module invocation, without `each` | `output` | After the step, if it has no guard and, for a module, does not allow failure. Also where `x.succeeded` is known to be true |
| A `match` step | `output` | After the step, if every case declares an output. Otherwise it is possibly missing, and `x.succeeded` does not change that |
| A repeated step | `items`, `iterations` | Always |
| An element of `iterations` | Its optional fields | Possibly missing. `is present` and `??` work as for every optional field |
| `result` in a hook | Its optional fields | Possibly missing, until `result.succeeded` is known to be true |

A name that is bound in a sequence can be read in the later steps of that sequence, also inside groups, cases and hooks that are nested there. The presence that the name has after its step holds there too.

---

# 10. Diagnostics of the check

| Situation | Code | Position |
|---|---|---|
| The collection of `each` is not a list or a map | `GDX2301` | The collection |
| A name of `each` hides a visible name | `GDX2007` | The name |
| The two names of `each` are the same | `GDX2006` | The second name |
| `concurrency` or `maxFailures` is not an `int` | `GDX2301` | The value |
| A constant `concurrency` or `maxFailures` below 1 | `GDX4005` | The value |
| `output`, or a result field of the contract, read on the result of a repeated step | `GDX2002` | The name of the field |
| `items` read on a repeated step that has no output | `GDX2002` | The name `items` |
| A result of a step of the same batch | `GDX2009` | The name |
| A name of a group, a case or a hook used outside | `GDX2009` | The name |
| A name that is no policy | `GDX2202` | The name |
| A policy value of the wrong type | `GDX2301` | The value |
| A constant policy value outside its limits | `GDX4005` | The value |
| `result` in a policy other than `changedWhen` and `failedWhen` | `GDX2009` | The word `result` |
| A policy that a module invocation cannot have | `GDX2105` | The name of the policy |
| `recovery: "reconcile"` without the capability | `GDX2105` | The word `recovery` |
| The subject of `match` is not a `string`, an `int` or a `bool` | `GDX2301` | The subject |
| A pattern that does not have the type of the subject | `GDX2301` | The pattern |
| The outputs of the cases have no common type | `GDX2301` | The output of the first case that does not fit |

`concurrency` and `maxFailures` on an operation without `each`, and a `policy` in a group, are errors of syntax (gdx.md, section 33).
