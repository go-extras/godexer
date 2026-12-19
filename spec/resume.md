# Resumed runs in GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

A resumed run continues a run that failed or was canceled. It takes the results of the steps that ended in that run from its record, and performs the steps that are left. This document defines when a record can be used, which steps are taken from it, what such a step publishes, what happens to a value that the record does not hold, and what happens to a step whose outcome is unknown.

[command-line.md](command-line.md) defines the record and the options of a tool. The codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. What a resumed run is

A run that failed can always be started again from the beginning. `writefile`, and every other operation that compares before it changes, then finds its work done. A second run from the beginning has three weak points:

- It performs every process again that the author did not guard.
- It does not know what the first run did. A file that the first run wrote is not written again, so `changed` is `false`: the handler is not notified, and a step with `when: conf.changed` is skipped.
- It performs a step again whose outcome nobody knows.

A resumed run has none of them.

| Term | Meaning |
|---|---|
| The earlier run | The run that is continued |
| The record | The record of the earlier run (command-line.md, "History") |
| To take a step | To publish the result that the record holds for it. Nothing is performed |
| To perform a step | To execute it as a run does |

A resumed run is a run. The rules of [execution.md](execution.md) hold, except where this document says otherwise. The run goes through the scenario from its first step, in the same order, with the same scopes, the same repetition and the same concurrency.

Three rules make it safe:

- A step that the earlier run finished is not performed again (section 4). There are two exceptions, and both come from hooks: the hooks of an operation that is performed again run again, and a group or a module invocation that failed and has hooks starts again as a whole (section 5).
- A step whose outcome is unknown is performed again only if that is safe, or if a person says so (section 8).
- A taken step publishes what it published in the earlier run. A value that the record does not hold is never replaced by a guess (section 7).

A person asks for a resumed run. An engine never resumes a run on its own (gdx.md, section 13.12).

Resumed runs are optional for an engine and for a compilation target. One that has them passes the run cases with `earlier` (section 12).

---

# 2. When a record can be used

The record is tested before the run starts.

| Test | The record is refused if |
|---|---|
| Format | It is not a record of version 2 |
| Status | Its `status` is not `"failed"`. A run that succeeded has nothing left. A run with the status `"running"` did not write down what it did |
| Continuation | Another record names it in `resumes`. The run goes on from the newest record |
| Program | `program` differs from the program of this run: the entry file, the set of files, or the content of a file |
| Functions | The program calls a function that is not deterministic (gdx.md, section 30.6) |
| Arguments | `args` is not equal to the arguments of this run (portability.md, section 16) |
| Sessions | A required session of the entry scenario is bound to another machine than `sessions` says |

A record that is refused is not used in part. Nothing runs.

With these tests, every expression that the resumed run evaluates again gives the value that it had in the earlier run: the program, the arguments and the taken results are the same, and no function can answer differently. The secrets are the one input that the engine cannot test.

Not compared:

- The secrets. They are obtained again, as for every run (secrets.md, section 8). A record holds no secret, so nothing can compare one. The person gives the secrets that the earlier run had. If a secret has another value, the taken steps keep what they did with the old value. If such a secret decides what runs, in a guard, in a collection of `each` or in the subject of `match`, a taken result can go to another execution than the one that produced it. The engine cannot see this.
- The settings of the managed sessions. They come from the program and from the arguments, which are the same.
- The manifest of the project. A person can repair the source of a secret between the two runs.
- The user and the machine that run the tool.

A record of another program or of other arguments cannot be accepted, and no option changes that. A step is found in the record by its place in the source (section 3). After an edit, the same place can hold another step.

The test for a continuation needs the other records. A tool that keeps them in a directory makes it there (command-line.md).

---

# 3. The place of an execution

Every execution of a step has a place. An execution of the resumed run and an entry of the record belong together if their places are equal.

| Part | Value |
|---|---|
| `at` | The position of the head of the step: the name of its file, the line and the column |
| `index`, `key` | For an iteration of a repeated step: the index of the element in the order of the collection, and the key if the collection is a map |
| `in` | The executions around it, from the outermost to the innermost, each with its own `at`, `index` and `key` |

Around an execution are:

- The groups and the module invocations that it stands in. For a step of a module, these are the invocation and everything that is around the invocation.
- For a step of a hook: the execution that the hook belongs to.
- For a step of a handler: what is around the steps of the scope that declares the handler.
- For a step of a slot implementation (gdx.md, section 19): the slot in the embedded module, and everything that is around the slot.

Two places are equal if all their parts are equal.

The program and the arguments of the two runs are the same. The same execution therefore has the same place in both.

---

# 4. Which steps are taken

For every execution, the resumed run first looks for its place in the record.

| The record holds the execution as | The resumed run |
|---|---|
| Skipped | Takes it. The execution is skipped again |
| An operation that succeeded | Takes it |
| An operation that failed, and the failure was tolerated | Takes it |
| A module invocation that failed, and the failure was tolerated | Takes it as a whole. The module is not entered |
| An operation that failed, and the failure was not tolerated | Performs it. Section 8 holds if its outcome is `"unknown"` |
| A group or a module invocation in any other state | Enters it as a run does. Section 5 holds if it failed and has hooks |
| Nothing | Executes it as a run does |

A failure was tolerated if `allowFail` covered it. The record marks such an entry with `tolerated`. What the hooks of the step did afterwards does not matter here.

A repeated step is entered: its collection and its limits are evaluated, and every iteration is an execution with a place of its own. A `match` step and a slot are entered in the same way: the steps of the chosen case, or of the implementation, have their own places.

Section 5 names the executions for which the record is not used in this way: the steps of the hooks of a performed operation, and everything in a group or an invocation that starts again. They are executed as a run executes them.

**A taken execution**

- Nothing of it is evaluated: no guard, no description, no policy, no argument, no condition and no output.
- It needs no session, it has no deadline, and it takes no time.
- Its result is the one that the record holds (section 7). It is published under the name after `as`.
- Its hooks are gone through (section 5), and it notifies its handlers (section 6).

**An execution that is performed or entered**

Everything happens as in a run (execution.md, section 2). The policies hold anew: a performed operation has all its tries. Two things come from the record:

- The guard. If the record holds the execution with one attempt or more, its guard was true, and it is not evaluated again. This does not hold in a group or an invocation that starts again: the steps before the guard are performed anew there.
- The change. If the record holds an operation that the resumed run performs, the earlier execution counts like an earlier try (execution.md, section 3.2). `changed` of the new result is the aggregate of gdx.md, section 16.3, over the `changed` of the record and that of the new execution. An earlier execution with the outcome `"unknown"` counts as unknown.

The second rule keeps what the earlier run did. A `writefile` that wrote the file in the earlier run, and is performed again, finds the file equal. Its result still says `changed: true`. This holds wherever an operation is performed again, also in a group or an invocation that starts again.

**Why the place is enough**

A taken step never depends on a step that the resumed run performs. The earlier run ended a sequence at its first failure that was not tolerated, so no later step of that sequence, or of a sequence around it, has an entry. Steps that ran at the same time cannot read the results of each other, and no batch follows a batch in which a step failed (execution.md, sections 5 and 6.1). Everything that a taken step read is therefore taken as well, and has the value that it had.

**Machines**

A session is opened when an operation that is performed needs it (sessions.md, section 2.2). A machine whose steps are all taken is not contacted.

```gdx
group "Server":
    each: server in servers
    maxFailures: 3

    sessions:
        remote: ssh
            host: server
            user: "deploy"
            identity: deployKey

    steps:
        remote.exec ["install", release]
        remote.exec ["restart"]
```

If `restart` failed on one server, the resumed run opens a session to this server only, and performs `restart` there. `install` is not performed again on any server.

---

# 5. Hooks, and steps that start again

## 5.1. Hooks

| The execution | Its hooks in the resumed run |
|---|---|
| Is taken as skipped | They do not run, as in a run |
| Is taken otherwise | They are gone through: `on failure` if its status is `"failed"`, then `always`. `result` is the taken result. Every step of a hook is an execution with a place of its own, and section 4 holds for it |
| Counts as done (section 8.3) | They are gone through like those of a taken success: `always` only |
| Is a group or a module invocation that is entered | They run after its steps, as in a run. Section 4 holds for every step of a hook |
| Is performed, or starts again (section 5.2) | They run as in a run. Nothing in them is taken |

A hook that came to its end in the earlier run does nothing in the resumed run: all its steps are taken. A hook step that failed there, and so ended the run (execution.md, section 4), is performed.

The hooks of a performed execution belong to the new execution. A rollback that ran after the first failure runs again after a second one, although the record holds it as a success.

## 5.2. Groups and invocations that start again

A group or a module invocation starts again if both of these hold:

- The record holds it as a failure that was not tolerated.
- It has a hook of its own: `on failure` or `always`.

Nothing inside it is taken then: no step and no step of a hook, at any depth. It is executed as a run executes it, and its hooks run as in a run.

With `each`, every iteration is judged on its own. An iteration that failed starts again. The steps of the other iterations are taken.

The reason: the hooks of the group ran when it failed. A hook is there to clean up or to undo, and the engine cannot see what it did. It must assume that the work of the steps is gone.

```gdx
group "Build":
    steps:
        exec ["mktemp", "-d"] as dir:
            output: trim(result.stdout)

        exec ["make", "-C", dir.output]

    always:
        exec ["cleanup-build-dirs"]
```

If `make` failed, the hook removed the directory. A resumed run that took `mktemp` from the record would build in a directory that no longer exists. The group starts again instead.

A group or an invocation that failed and has no hook does not start again. The run goes on inside it, at the step that failed.

What the steps changed in the earlier run is not forgotten: `changed` of a step that is performed again includes what the record says (section 4). A handler that the earlier run still owed is notified again.

If the record holds an operation with an unknown outcome inside the group or the invocation, section 8 decides whether it can start again.

For an author this means:

- Steps that are undone together belong in a group or a module that has the hook. They then start again together.
- A hook of an operation should clean up after its own operation only. If it removes what an earlier step of its sequence made, a resumed run takes that step and does not make the thing again.

---

# 6. Handlers

Handlers follow the rules of a run (gdx.md, section 27), with the results that the steps have in the resumed run.

- A taken execution notifies its handlers if it succeeded and its `changed` is `true`, as it did in the earlier run.
- An execution that is performed notifies them by its new result, whose `changed` includes that of the record (section 4).
- The scheduled handlers run at the end of their scope. The steps of a handler are executions with places of their own, and section 4 holds for them.

| In the earlier run, the handler | In the resumed run |
|---|---|
| Was notified and did not run, because its scope did not come to its end | It is scheduled again, and runs |
| Ran to its end | It is scheduled, and all its steps are taken |
| Failed at a step | It is scheduled. The steps before that step are taken, and the step is performed |
| Belongs to a group or an invocation that starts again | It is scheduled by the steps that are performed again, and runs as in a run |

```gdx
handler reload:
    exec ["systemctl", "reload", "nginx"]

writefile "/etc/nginx/nginx.conf":
    content: config
    notify: reload

exec ["nginx", "-t"]
```

If `nginx -t` failed, the earlier run wrote the file and did not reload. The resumed run takes `writefile` with `changed: true`, performs `nginx -t`, and reloads. A run from the beginning finds the file written, reports `changed: false`, and never reloads.

---

# 7. The result of a taken step

## 7.1. What is published

The record holds the result of every operation as it was published (command-line.md, "History"). A taken operation publishes it again.

| Field | Value |
|---|---|
| `status`, `outcome`, `changed`, `attempts`, `duration`, `error` | Those of the record. `succeeded`, `failed` and `skipped` follow from `status` |
| The result fields of the contract, and `output` | Those of `result` in the record. A field that `result` does not have is missing. A field that is redacted there is not kept (section 7.2) |

- An execution that is taken as skipped publishes the result of a skipped execution (operations.md, section 1.3).
- A module invocation that is taken as a whole publishes the common fields of the record. It has no output, because it failed.
- The result of a group, of a module invocation that is entered, of a `match` step and of a repeated step is not taken. It is computed by the rules of a run from the results of its steps, taken or performed.

## 7.2. Values that are not kept

A record never holds a value that is not public (secrets.md, section 7). A taken step therefore has no value for a sensitive field of its result. Such a field is not kept. So are the fields that only the machine can give, for a step that counts as done (section 8.3).

Not kept is a state of a value in a resumed run. It is not missing and it is not null. The checker knows nothing about it: types, presence and sensitivity are those of a run. A resumed run never asks a machine for the value again, and never puts another value in its place.

A stream is not kept either: the record holds its marker, not a way to read it ([network.md](network.md), section 10.5). An operation whose output is a stream, such as `fs.stream`, is therefore performed again instead of being taken, also if it succeeded. It has no effect.

A list, a map or a record can hold a value that is not kept: the result of a taken step, `items` and `iterations` of a repeated step with a taken iteration.

**Reading**

An expression that reads a value that is not kept fails with `GDX4013`.

- To select a field, or an element with an index, reads only what is selected. `pw.succeeded` can be read when `pw.stdout` is not kept.
- Every other use of a value reads all of it: to compare it, to pass it to a function, to insert it into a string, to put it into another value. `len(tokens.items)` fails if one element is not kept.
- The evaluation follows the usual order (gdx.md, section 8.4). An operand that is not evaluated is not read.
- No operator and no function gets around the error. `is present`, `is null` and `??` read the value too.

The position is that of the last selection that leads to the value: the name of the field, or the opening bracket of the index. If nothing is selected, it is the name.

| Expression | `GDX4013` at |
|---|---|
| `pw.stdout`, when `stdout` is not kept | `stdout` |
| `json(pw)`, when a field of `pw` is not kept | `pw` |
| `join(tokens.items, ",")`, when an element is not kept | `items` |
| `tokens.items[0]`, when this element is not kept | The opening bracket |
| `config`, a name of `values` whose value is not kept | `config` |

**Where the error waits**

Where an expression only gives a name its value, the error waits:

| Place | If the expression reads a value that is not kept |
|---|---|
| An entry of `values` | The name is bound. Its value is not kept |
| An argument of a module invocation, the default of a parameter, a binding of `using` to a secret | The parameter or the secret is bound, and the module is entered. Its value is not kept |
| `output` or `outputs` of a step; the output of a module that is invoked | The output is not kept, as a whole |
| A setting of a managed session | The session is declared. The first operation that needs it fails with the error, as a failure of its binding (execution.md, section 2). A session that no performed operation needs causes no error |

Everywhere else the error strikes: in a guard, in the collection of `each`, in the subject of `match`, in an argument of an operation, in a policy, in a description, and in the `output` of the entry scenario.

**The failure**

A failure with `GDX4013` is never tolerated and never tried again. No `allowFail` covers it: not that of the step, and not that of a module invocation around it. In every other respect it is a failure like the one that execution.md defines for its place. The run therefore ends with the status `failed`.

A resumed run that needs a value that is not kept cannot go on. The scenario is then run from the beginning. A secret that many steps need is better declared with `secret`: it is obtained again for every run.

```gdx
exec ["openssl", "rand", "-hex", "16"] as pw:
    sensitive: ["stdout"]

values:
    config: "password=$(trim(pw.stdout))\n"

writefile "/etc/app/db.conf":
    content: config

exec ["app", "migrate"]

exec ["app", "set-password"]:
    stdin: pw.stdout
```

If `migrate` failed, the resumed run takes `openssl` and `writefile`. `config` is bound without a value, and nothing reads it, because `writefile` is taken. `migrate` is performed. `set-password` then fails with `GDX4013` at `stdout`: the password of the earlier run was never written down, and a new one would not be the one in the file.

---

# 8. A step with an unknown outcome

## 8.1. The question

An operation can end with the outcome `"unknown"`: a deadline ended it (`GDX5003`), the run was canceled (`GDX5004`), it lost its connection (`GDX5304`), or its machine could not say what happened (`GDX5006`). The engine does not know whether it did its work.

The record marks an operation that is safe to perform again with `repeatable` (section 8.2). The question arises for an operation that the record holds with the outcome `"unknown"` and without this mark. The resumed run asks it in two places:

| Place | The question is asked |
|---|---|
| The operation | When the resumed run is about to perform it: it failed and was not tolerated (section 4), or it is a step of a hook of a performed operation (section 5.1) |
| A group or a module invocation that starts again (section 5.2) | Before its first step, if the record holds such an operation inside it, at any depth |

The answer is the decision of the person (section 8.5). It is applied before anything of the execution is evaluated.

| Place | Decision | The resumed run |
|---|---|---|
| The operation | `repeat` | Performs it |
| The operation | `done` | Does not perform it. It counts as done (section 8.3) |
| The operation | None | Does not perform it. It fails with `GDX5401` (section 8.4) |
| A group or an invocation that starts again | `repeat` | Starts it again. Every operation in it is performed |
| A group or an invocation that starts again | `done`, or none | Does not start it. It fails with `GDX5401` (section 8.4) |

`done` does not fit a group or an invocation that starts again. Its hooks ran after the failure, so the work of its steps counts as gone (section 5.2).

No question arises in these cases:

- The operation is repeatable. It is performed like every other operation that failed.
- The failure was tolerated, and the operation is taken (section 4). The earlier run went on after it, and the resumed run goes the same way.

## 8.2. Safe to perform again

An operation is safe to perform again if one of these holds:

- Its contract has the capability `reconciliation`. Of the core operations these are `readfile`, `writefile`, `fs.stat` and `fs.list`.
- It changes no machine, whatever its arguments are: `message`, `sleep`, `fail`, `password` and `facts`.
- Its argument `readOnly` is true. The author states that the process changes nothing (gdx.md, section 12.7).
- It is an `exec` with `creates` or `removes`. The author states that the process is done when the path exists or is gone, and the check before the process skips it then (operations.md, section 3.6).
- Its policy `recovery` is `"retry"` or `"reconcile"`. The author or the contract states that repeating it does no harm (sessions.md, section 6.2).

`readOnly` and `recovery` are values of one execution. The engine therefore judges an operation when it ends, and writes the answer into the record.

`recovery` decides whether an operation is tried again inside a run after an unknown outcome (execution.md, section 3.2). A resumed run asks the same question later, and accepts the same answers.

## 8.3. A step that counts as done

With the decision `done`, the person states that the operation did its work. The engine cannot check this. It never turns an unknown outcome into a success on its own (gdx.md, section 26.4).

| Field of the result | Value |
|---|---|
| `status`, `outcome` | `"success"`, `"completed"` |
| `changed` | Null. A handler is not notified |
| `attempts`, `duration` | Those of the record |
| `error` | Null |
| The result fields of the contract, and `output` | Not kept (section 7.2) |

- Nothing of the execution is evaluated: no guard, no argument, no condition and no output.
- Its hooks are gone through like those of a taken success (section 5.1). The steps of `always` that ended in the earlier run are taken, and the others are performed. The steps of `on failure` are not gone through. If they undid something in the earlier run, the person who says `done` answers for that.
- The record of the resumed run marks the step with `done`, and holds its fields that are not kept as redacted. A later resumed run takes it like every success.

## 8.4. No decision

Without a decision that fits, the execution fails with `GDX5401`. The position is the operation, or the group or the invocation that cannot start again.

- Nothing of it is evaluated or performed, and no hook of it runs.
- The result has the status `"failed"`, the outcome `"unknown"`, 0 attempts, `changed` null and this error.
- The failure is never tolerated and never tried again. No `allowFail` covers it: not that of the step, and not that of a module invocation around it. The run therefore ends with the status `failed`.
- The entries of the earlier record stay as they are and go into the record of the resumed run (section 10). A later resumed run asks again.

Other steps of the resumed run are not held back. An iteration for another machine goes on within `maxFailures`.

## 8.5. Where the decision comes from

There is one decision for a run: `repeat`, `done` or none. It holds for every question of section 8.1 that the run comes to.

A command-line tool takes it from the option `--resume-unknown` (command-line.md). A program passes it to the engine with the record.

---

# 9. What a resumed run does not see

A resumed run trusts the record. It does not look at a machine again to learn whether the work of a taken step is still there.

A second look would mislead. A probe that is performed again sees the machine after the changes of the earlier run. The steps after it would follow the path of a run that finds nothing to do, and would leave out what the earlier run still owed: a notification, a restart, a step that is guarded by `changed`.

| Between the two runs | The resumed run |
|---|---|
| Somebody changed a machine | Does not see it in the taken steps. A step that is performed finds the machine as it is |
| A machine was replaced, or restored to an older state | Does not see it |
| A hook of an operation removed what an earlier step of its sequence made | Does not see it (section 5.2) |

A person who wants every state compared again runs the scenario from the beginning. That is always possible.

---

# 10. The record of a resumed run

A resumed run gets a record of its own. The record of the earlier run is not changed.

- `resumes` holds the id of the record that was used.
- `steps` holds every execution of the resumed run, taken or performed. A taken step has the content of its entry in the earlier record, and `taken: true`. Nothing is evaluated for it, so its description and its arguments are those of that entry.
- `steps` then holds the entries of the earlier record that the resumed run did not come to, unchanged and with `taken: true`. A resumed run can end before it reaches a step that the earlier run finished: it fails again, or it is canceled. Such a step must not be lost. A step that failed with `GDX5401` counts as one that the run did not come to.
- The record is complete. A later resumed run needs this record only, and not the one before it.

One kind of entry is not copied in this way: an entry that lies inside an execution that the resumed run performed or started again. These are the steps of the hooks of a performed operation, and the steps of a group or an invocation that started again. Their work was done anew, or has to be. An entry of an operation with the outcome `"unknown"` is copied all the same, so that the question of section 8 is not lost.

```gdx
exec ["deploy", server]:
    each: server in servers
    maxFailures: 2
```

The earlier run failed for the first and the third server. The resumed run is canceled while it works on the first one. Its record holds the first server with an unknown outcome, and the entries of the second and the third as they were. The next resumed run asks about the first server, takes the second, and performs the third.

A record that was continued cannot be used again (section 2). Two runs that continue the same record would both perform the steps that were left. A tool therefore writes the record of a resumed run before the first step, so that the earlier record counts as continued from that moment (command-line.md). If the tool is ended before the run is over, this record keeps the status `"running"`. It cannot be continued, and neither can the record before it.

---

# 11. Engines and programs

The record is an input of the stage "Run" ([README.md](README.md)), next to the arguments, the secrets and the sessions. The decision of section 8 is another one.

- A program that embeds an engine passes the record as the JSON object of command-line.md, and the decision as `repeat`, `done` or nothing.
- The engine makes the tests of section 2, except the test for a continuation. It refuses the record with an error before the first step.
- The events of a resumed run say for every step whether it was taken. A program can write the record of the resumed run from them.

A compiled program has no `--history` and so no `--resume` for now (section 14).

---

# 12. Conformance cases

A run case with the key `earlier` makes two runs of the same scenario. The harness makes the earlier run first, keeps its record, and gives the record to the run of the case.

| Key of the case | Meaning |
|---|---|
| `earlier` | The earlier run, as a mapping with the keys below |
| `unknown` | The decision of section 8: `repeat` or `done`. Without the key there is none |
| `status` | `refused` if the record must be refused (section 2). The run of the case then performs nothing |

| Key of `earlier` | Meaning |
|---|---|
| `world` | The script of the earlier run |
| `cancelAt` | The time on the clock of the earlier run at which it is canceled |
| `error` | The error that the earlier run must end with. Without the key it is not compared |
| `args` | The arguments of the earlier run, if they are not those of the case |
| `earlier`, `unknown` | The earlier run is a resumed run itself |

- The earlier run must end with the status `failed`.
- `source`, `files`, `args`, `secrets`, `machines` and `sessions` of the case hold for both runs. The list `open` of a machine is used by the earlier run first.
- Each run has a clock of its own, which starts at zero.
- `world`, `calls`, `status`, `output` and `error` of the case are those of the resumed run. An operation that is taken is not listed in `calls`, like one that is skipped. A module invocation that is entered again is listed.

A case does not fix the bytes of a record. It tests what an engine does with a record that it wrote itself.

---

# 13. Diagnostics

| Situation | Code | Position |
|---|---|---|
| An expression reads a value that is not kept | `GDX4013` | The name of the field, the opening bracket of the index, or the name (section 7.2) |
| An operation with an unknown outcome would be performed again, it is not repeatable, and no decision fits | `GDX5401` | The operation; or the group or the module invocation that cannot start again |

Neither failure is ever tolerated or tried again.

A record that is refused has no code. The run does not start, and a tool says which test failed.

---

# 14. Left out

- **A changed scenario or changed arguments.** The record is refused. To continue after an edit, the engine would have to find a step again that moved in the file.
- **The steps of a run that did not end.** The steps are written when the run ends. A tool that is killed leaves a record with the status `"running"` and without steps, and the scenario runs from the beginning.
- **Sensitive values.** They are not written, also not encrypted, and they are not fetched again. A resumed run that needs one fails with `GDX4013`.
- **A test of the secrets.** The engine cannot tell whether a secret has the value that it had in the earlier run.
- **Functions that are not deterministic.** A program that calls one cannot be resumed. The record would have to keep what the function returned.
- **One decision for each step.** `repeat` or `done` holds for every question of a run. A question on a terminal for each step can be added.
- **To count a step as done that failed with a known outcome, and to start at another step.** A step that failed is performed again.
- **Hooks that undo nothing.** A group with a hook that only reports starts again like every other one.
- **The compiled program.** It has no record yet. Its program is fixed when it is built, so the test of the program is simple there.
- **The version of the tool and of the extensions.** It is not compared.
- **A limit for the size of a kept value.** The record holds the output of every process as a whole.
