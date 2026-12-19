# Sensitive values in GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

Section 24 of gdx.md introduces secrets, sinks and `expose`. This document makes them exact: which expressions are sensitive, which places accept them, where the checker reports a violation, what an engine redacts, and how a tool obtains the value of a secret.

The codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. Secrets

`secret name: T` declares a value that the scenario needs and that must not become visible.

- `T` is `string`, `bytes`, or a scalar type of an extension, such as `ssh.identity`. Another type is the error `GDX2301`, at the type.
- In an expression the name has the type `T`. It can be used like every value of that type.
- The name is sensitive (section 2).

The value comes from outside the scenario:

| Scenario | The value comes from |
|---|---|
| The entry scenario, run by a command-line tool | A provider (section 7) |
| The entry scenario, run by a program | The program |
| A module | The caller, through `using` (section 6) |

A scenario never contains the value of a secret. A static resource is never a secret.

---

# 2. Which expressions are sensitive

The checker gives every expression one of three levels. They are ordered: public is the lowest, sensitive the highest.

| Level | Meaning |
|---|---|
| Public | The value can be shown |
| Marked | The value is sensitive, and the author allowed it in an exposing sink with `expose` |
| Sensitive | The value must not be shown, and no exposing sink takes it |

The level is a fact about the source. It does not depend on the value at run time: `"$token"` is sensitive also when the token is empty.

| Expression | Level |
|---|---|
| A literal | Public |
| The name of a secret | Sensitive |
| The name of a parameter; `args`, `params`; a static resource | Public |
| A name that `values` binds | The level of its expression |
| A name of `each` | The level of the collection |
| A field of a result | Section 3 |
| `expose(x)` | Marked if `x` is marked or sensitive; public if `x` is public |
| Everything else | The highest level of its parts |

"Parts" are all expressions inside: the operands of an operator, the arguments of a call, the insertions of a string, the elements of a list, the values of a block, the value that a field is read from or that is indexed, and the index. The condition of `x if c else y`, the subject of a `match` value and the `when` of `collect` are parts too.

So a public value and a marked value give a marked value, and anything with a sensitive part is sensitive. `len(token)` and `token == ""` are sensitive.

A name has one level for its whole value. A record that holds one secret is sensitive as a whole, and so is each of its fields. The fields of a result are the exception.

The mark is kept by a name that `values` binds. It does not leave the module (section 6).

---

# 3. Results

An engine cannot know what an operation returns. The fields of a result are public unless something says otherwise.

| Field | Level |
|---|---|
| `status`, `outcome`, `succeeded`, `failed`, `skipped`, `changed`, `attempts`, `duration`, `error` | Always public |
| A result field of the contract | Sensitive if the contract marks it with `sensitive: true`, if the contract gives it the level of an argument whose value is not public (gdx.md, section 30.12), or if the property `sensitive` of the operation covers it. Otherwise public |
| `output` | Sensitive if `output` or `outputs` of the invocation is a sensitive expression, if the contract or the module makes it so, or if the property `sensitive` covers it. Otherwise public |
| `items` of a repeated step | The level of `output` |
| An element of `iterations` | The same fields with the same levels |

The property `sensitive` (gdx.md, section 24.3) covers every result field of the contract and `output` if it is `true`, and the fields that it names if it is a list. `false` covers nothing.

A result that is used as a whole value is sensitive if one of its fields is.

A field of a result is never marked. `expose` is applied where the value is used.

The author marks the results that carry a secret. A program that prints a secret that it received makes its output sensitive in fact, and only the author knows that.

The message of an `error` never contains a sensitive value (section 5), so `error` is public.

---

# 4. Sinks

A sink is a place that receives a value and can make it visible. Each sink has a class (gdx.md, section 24.4).

| Sink | Class |
|---|---|
| An argument of an operation, a setting of a session | The class that the contract gives it with `sensitive` (gdx.md, section 30.12). Without one: public |
| The elements of `cmd` of `exec` | Exposing |
| The words of a command line (gdx.md, section 12.10) | Exposing, each word on its own |
| The insertions of a script (gdx.md, section 12.11) | Exposing, each insertion on its own |
| `stdin`, the values of `env`, the `content` of `writefile` | Protected |
| An argument of a module invocation | Public |
| A secret of a module, bound with `using` | Protected |
| `description`; the name of a group; every policy; `concurrency`; `maxFailures` | Public |
| The keys of a map or of a block | Public |
| `output` and `outputs` of the entry scenario, if a command-line tool runs it | Public |

| Class | Accepts |
|---|---|
| Public | Public values |
| Exposing | Public and marked values |
| Protected | Every value |

These places are not sinks. A value of any level can stand there:

- A `values` entry, and `output` or `outputs` of an operation, a group or a module. They pass the level on.
- A guard, the subject of `match`, the collection of `each`, and the conditions `changedWhen` and `failedWhen`. A sensitive value can decide what runs. That a step ran or was skipped is visible, and the author accepts this by writing the condition.

---

# 5. What the checker reports

A value in a sink that does not accept its level is the error `GDX2401`.

| Value | Position |
|---|---|
| An expression | The expression that the sink receives |
| A list that is written in brackets or as a block, a block of fields | The first element or entry that the sink does not accept |
| A command line, a script | The expression of the first insertion that the sink does not accept |

```gdx
secret token: string

message "Token: $token"

exec ["tool", "--token", token]

exec ["tool", "--token", expose(token)]
```

The first operation has the error at the string, the second at the third element of the list. The third operation is valid.

A list or a block that is written in place is judged part by part. A name is judged as a whole:

```gdx
secret token: string

values:
    command: ["tool", "--token", expose(token)]

exec command
```

Here `command` is marked as a whole. The operation is valid, and all its arguments are redacted.

In a command line and in a script, every insertion is judged on its own:

```gdx
secret token: string

exec "tool --token $token"

exec "tool --token $(expose(token))"

sh "tool --token $(expose(token)) | tee /var/log/tool.log"

sh "tool | tee /var/log/tool.log":
    env:
        TOOL_TOKEN: token
```

The first operation has the error at the name `token` after the dollar sign. The others are valid. The last one needs no mark: the values of `env` are a protected sink.

---

# 6. Modules

A module receives a sensitive value through a secret.

```gdx
login:
    using:
        token: "Bearer $registryToken"
```

- The value of a binding in `using` is an expression of the type of the secret. Every level is accepted, also public.
- Inside the module the name is sensitive without a mark, whatever the caller bound. A module calls `expose` itself.
- A secret that is not bound is the error `GDX2206`, at the head of the invocation. A name in `using` that the module does not declare is `GDX2202`, at the name. A value of the wrong type is `GDX2301`.
- A data parameter is a public sink. A sensitive argument is `GDX2401`, at the value.
- The output of a module is sensitive if its expression is. The caller gets it without a mark.

---

# 7. Redaction

An engine never shows the value of an expression that is not public. In events, plans and conformance cases such a value has the form `{"$redacted": true}` (portability.md, section 16).

| Where | Rule |
|---|---|
| The arguments of an operation in an event | A value that is not public is redacted. A list or a block that is written in place is redacted part by part; the keys of a map stay |
| A command line | It is the list of its words. A word with an insertion that is not public is redacted as a whole word. If the line also inserts a list, the number of its words is known only during the run, and an engine may redact the whole list instead |
| A script | Its text is shown: it holds no value. A variable whose insertion is not public is redacted, like every such entry of `env`. If the `env` of the invocation is redacted as a whole, so is the `env` with the variables |
| The pieces of the output of a process | None are reported for a stream whose result field is sensitive |
| The message of an error | It never contains the value of an expression that is not public. An evaluation error that would quote such a value quotes nothing |
| The diff of a file in a dry run | None is reported if the new content is not public, or if the operation has `sensitive: true`. Only the fact of a change is reported (operations.md, section 4.5) |
| An unknown value in a dry run | It is redacted like a known one, if its expression is not public |
| The output of the scenario | A sensitive output is given to a program as it is. A command-line tool does not accept one (section 4) |
| The record of a run (command-line.md, "History") | A value that is not public is redacted, in the arguments and in the results. A resumed run does not get such a value back (resume.md, section 7.2) |
| The help of a tool | It names the secrets with their types and documentation comments. It shows no value and no length |

The text that a tool prints in the place of a redacted value is its own choice.

Redaction follows the level of the expression in the source, as the checker computes it. An engine does not search values for secrets.

---

# 8. Where a command-line tool gets secrets

A secret is never an option, a positional argument or part of the argument file (command-line.md). For every secret of the entry scenario, a tool uses the first source that applies.

1. An option of the command line: `--secret-env name=VARIABLE` or `--secret-file name=path`.
2. The entry for the name under `secrets` in `godexer.yaml`, the manifest of the project.
3. The environment variable `GDX_SECRET_` followed by the name, if it is set.
4. A prompt, if the tool runs on a terminal. The input is not shown.

An entry of the manifest has exactly one key.

```yaml
secrets:
  registryToken:
    env: REGISTRY_TOKEN
  deployKey:
    file: keys/deploy
  vaultToken:
    command: ["pass", "show", "infrastructure/vault"]
```

| Source | The value |
|---|---|
| `env` | The value of the environment variable. A variable that is not set is an error |
| `file` | The content of the file. A path in the manifest is relative to the root of the project; a path of an option is relative to the working directory |
| `command` | The standard output of the program, which runs on the machine of the tool with an empty input. An exit code other than 0 is an error. Its standard error is not shown |
| Prompt | The line that was typed, without its end |

- For the type `string` and for a scalar type of an extension, the value must be valid UTF-8. From a file and from a command, one line feed at the end is removed, with a carriage return before it.
- For the type `bytes`, a file and a command give their bytes unchanged. A variable and a prompt give the UTF-8 encoding of their text.
- An empty value is a value.

All secrets are obtained before the first step, in the order of their declarations. If one cannot be obtained, nothing runs, all such secrets are reported together, and the tool ends with the status 2.

Left out for now: sources that fetch a value when it is first needed, values that expire, and providers that are extensions.

---

# 9. Diagnostics

| Situation | Code | Position |
|---|---|---|
| A value in a sink that does not accept its level | `GDX2401` | Section 5 |
| A secret of another type than section 1 allows | `GDX2301` | The type |
| A secret of a module that is not bound | `GDX2206` | The head of the invocation |
| A name in `using` that the module does not declare | `GDX2202` | The name |
| A binding in `using` of the wrong type | `GDX2301` | The value |
| A name in `sensitive` that is no field of the result | `GDX2002` | The name |
| `sensitive` that is not a constant | `GDX2208` | The first name or call that is not constant |

---

# 10. Conformance cases

| Key | Meaning |
|---|---|
| `secrets` | The values of the secrets of the entry scenario, by name. A harness passes them to the engine as a program would |
| `args` of an entry of `world` | The values that reach the machine. They are the real values, also for secrets |
| `args` of an entry of `calls` | What the engine reports. A value that is not public is `{$redacted: true}` |
| `output` | `{$redacted: true}` for a sensitive output |

A case can thus check both that a secret reached the machine and that it was not reported.
