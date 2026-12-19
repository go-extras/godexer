# Godexer Scenario Language (GDX)

## Language specification — Version 2, Draft 3

| Property | Value |
|---|---|
| Status | Proposed |
| Language | Godexer Scenario Language |
| Native source extension | `.gdx` |
| External template extension | `.gdxt` |
| Alternative representation | Strict YAML ([yaml.md](yaml.md)) |
| Execution models | Interpreted and compiled |
| Primary design goal | Human-readable, declarative, composable automation |
| Related proposal | [go-extras/godexer#105](https://github.com/go-extras/godexer/issues/105) |
| Supersedes | Version 2, Draft 2 |
| Companion documents | [README.md](README.md), [portability.md](portability.md), [operations.md](operations.md), [execution.md](execution.md), [dry-run.md](dry-run.md), [resume.md](resume.md), [secrets.md](secrets.md), [sessions.md](sessions.md), [contracts/](contracts/), [diagnostics.yaml](diagnostics.yaml), [command-line.md](command-line.md), [roadmap.md](roadmap.md), [network.md](network.md) |

> GDX describes automation through typed data, declarative operations, managed resources and reusable scenario components. Its semantics are independent of any particular implementation language.

## Changes in Draft 3

| Area | Change |
|---|---|
| Selection | Added `match`, as a step and as a value |
| Operations | `description` is a structural property of an operation and no longer a policy |
| Sessions | Added session interfaces, the interface `host` and the session type `local`; a session can have no settings |
| Secrets | Defined three classes of sinks and `expose` for process arguments |
| Standard library | Added regular expressions, `quote.sh`, `chunk` and `expose`; added the operations `fail` and `facts` |
| Expressions | Defined operand types, equality and ordering; added `duration / duration` |
| Type system | Defined the constraints, the typing of literals and how the checker tracks missing and null values |
| Values | Text forms, ranges, ordering and serialization are defined in `portability.md` |
| Functions | The contracts of all standard functions are in `contracts/functions.yaml` |
| Diagnostics | Defined the codes for checking, evaluation and external data |
| Grammar | Added `MatchStep`, `MatchValue`, `Describe` and `Sensitive`; `match` is a reserved word; the precedence table agrees with the grammar |
| Conformance | `README.md` says what is normative and which stages an implementation can provide |
| Checking | Defined assignability, expected and common types, narrowing, name spaces, and the order and independence of diagnostics |
| Operations | `operations.md` defines the primitive operations, the result record, the failure codes and the end of a run |
| Modules | Defined the files of a project, import cycles, what a module exports, and the result of a module invocation |
| Execution | `execution.md` defines repetition, groups, selection, policies, hooks, deadlines and cancellation |
| Resumed runs | `resume.md` defines how a run continues an earlier run from its record |
| Sensitive values | `secrets.md` defines the levels of sensitivity, the sinks, redaction, and where a tool gets secrets |
| Sessions | `sessions.md` defines the lifetime of a session, the session types `local`, `ssh` and `sudo`, the operations of `host` on another machine, and lost connections |
| Dry run | `dry-run.md` defines which steps a dry run performs, unknown values, the prediction of handlers and the report |
| Standard library | Added the state operations `directory`, `package` and `service`, with the calls of `host` that they make |
| YAML form | `yaml.md` defines the strict YAML form: which files are YAML scenarios, the GDX text that a YAML file denotes, positions, and the codes `GDX1301` to `GDX1307`; section 32 is a summary |
| Processes | A string literal in the place of the command of `exec` is a command line; added the operation `sh`, which runs a script with a shell |

## Changes in Draft 2

| Area | Change |
|---|---|
| Computed values | `values` blocks may appear between operations |
| Expressions | Added the pipeline operator `\|>` |
| Iteration | Added `each` directly to operations and module invocations |
| Concurrency | Added concurrency limits to repeated operations |
| Modules | Imported scenarios may be invoked as commands |
| Parameters | Added explicitly declared primary parameters |
| Invocation | Unified command and scenario argument binding |
| Extensions | Added explicit extension declarations and extension contracts |
| Functions | Added generic constraints |
| Type system | Added `datetime` and extension-defined scalar types |
| Standard library | Added collection and text processing functions |
| Grammar | Resolved contextual keyword and statement ambiguities |
| Debugging | Defined logical frames for command-style module invocation |

---

# 1. Design principles

## 1.1. Declarative by default

A scenario describes operations, required resources, inputs, conditions and desired outcomes.

```gdx
package "nginx":
    version: "1.26.0"
    state: "present"

systemd.service "nginx":
    state: "running"
    enabled: true
```

Operations may be ordered explicitly when required by the task.

```gdx
exec ["go", "test", "./..."]
exec ["go", "build", "./..."]
```

## 1.2. Human readability

Common operations require minimal syntax.

```gdx
message "Starting deployment"

sleep 5s

exec ["go", "version"] as version

message version.stdout
```

Indentation expresses structural relationships.

## 1.3. One expression language

A single expression language is used for:

- Parameter defaults.
- Computed values.
- Command arguments.
- Conditions.
- Execution policies.
- Templates.
- Data transformations.
- Output declarations.
- Debugger expressions.

All expression contexts share the same type system and pure function registry.

## 1.4. Explicit effects

Every interaction with an external system must be represented by an operation or a declared resource dependency.

Expressions are pure.

```gdx
http.get endpoint as response

values:
    version: response.body |> trim
```

The following is invalid.

```gdx
values:
    response: http.get(endpoint)
```

## 1.5. Immutable data

Parameters, computed values and published operation results are immutable.

There are no mutable global variables, imperative assignment statements or implicit result variables.

## 1.6. Composition

Reusable capabilities are expressed through:

- Scenario modules.
- Typed invocation contracts.
- Embedded scenarios and slots.
- Traits.
- Templates.
- Registered extensions.

## 1.7. Predictable execution

Given the same inputs and external observations, execution must have predictable observable behavior.

Collection ordering, configuration precedence, failure propagation and resource ownership are defined independently of implementation details.

## 1.8. Implementation independence

The specification defines language semantics and observable behavior.

It does not prescribe:

- A particular implementation language.
- Memory representation.
- Threading mechanisms.
- Networking libraries.
- Plugin transport mechanisms.
- A particular compilation target.

Details that two implementations could otherwise decide differently, such as the text form of a number or the order of map keys, are fixed in [portability.md](portability.md). [README.md](README.md) lists the normative files and the stages that an implementation can provide.

## 1.9. Explicit non-goals

The initial language excludes:

- Mutable variables.
- General-purpose user-defined functions.
- Classes and implementation inheritance.
- Runtime code evaluation.
- Unbounded loops.
- Dynamically generated executable scenarios.
- Dynamic inclusion paths.
- Commands inside expressions.
- User-defined operators.
- Implicit access to caller variables.

---

# 2. Language overview

## 2.1. Application configuration

```gdx
param application: string
param port: int = 8080
param environment: string = "production"

values:
    root: "/opt/$application"

writefile "$root/application.conf" as config:
    permissions: 0o644

    content: f|
        application.name=$application
        application.port=$port
        application.environment=$environment

systemd.service application:
    state: "running"
    enabled: true
    reloadOn: config.changed
```

## 2.2. Remote deployment

```gdx
import "./deploy.gdx" as deploy

param servers: list[string]
param release: string

secret deployKey: ssh.identity

group "Deployment":
    each: server in servers
    concurrency: 3

    sessions:
        remote: ssh
            host: server
            user: "deploy"
            identity: deployKey

    steps:
        deploy release:
            using:
                target: remote

        http.check "https://$server/health":
            expect: 200

            policy:
                attempts: 5
                delay: 3s
                recovery: "retry"
```

## 2.3. Fundamental constructs

| Construct | Purpose |
|---|---|
| `param` | Declare an incoming parameter |
| `primary param` | Declare the primary positional parameter |
| `secret` | Declare a protected dependency |
| `session` | Declare a required session |
| `type` | Define a data structure |
| `values` | Introduce immutable computed values |
| `resources` | Declare static assets |
| `sessions` | Declare managed external connections |
| `command` | Perform an operation |
| `as` | Bind an operation result |
| `when` | Declare applicability |
| `description` | Describe an operation for the person who watches the run |
| `match` | Choose one of several cases by a value |
| `each` | Apply an operation to multiple elements |
| `group` | Organize operations |
| `collect` | Construct a collection |
| `policy` | Configure operation execution |
| `defaults` | Declare inherited configuration |
| `import` | Import a GDX module |
| `extension` | Declare an external extension dependency |
| `include` | Explicitly invoke another scenario |
| `embed` | Invoke a scenario with supplied implementations |
| `slot` | Declare an extension point |
| `fill` | Supply an implementation |
| `trait` | Declare reusable configuration |
| `use` | Apply a trait |
| `template` | Declare a pure transformation |
| `handler` | Declare a deferred operation |
| `notify` | Schedule a handler following a change |
| `output` | Publish a single value |
| `outputs` | Publish named output values |

---

# 3. Source files and lexical conventions

## 3.1. Encoding

Source files use UTF-8.

LF and CRLF line endings are accepted. Textual source literals use LF internally.

Binary resources preserve their original bytes.

## 3.2. Indentation

Indentation defines blocks.

```gdx
group "Build":
    steps:
        exec ["go", "test", "./..."]
        exec ["go", "build", "./..."]
```

Rules:

- Structural indentation uses spaces.
- Tabs in structural indentation are prohibited.
- A nested block must be indented further than its parent.
- A dedent must return to a previously established indentation level.
- The canonical formatter uses four spaces per level.
- Empty structural blocks are prohibited.
- Blank lines and comment-only lines do not change structural indentation.

## 3.3. Identifiers

Identifiers are case-sensitive.

```gdx
application
applicationName
application_name
server01
_internal
```

Hyphens are prohibited in identifiers.

Quoted keys allow arbitrary names in external data structures.

```gdx
headers["Content-Type"]
```

## 3.4. Comments

```gdx
# Deploy application.

exec ["deploy"]    # Execute deployment
```

Documentation comments use `##`.

```gdx
## Number of releases to preserve.
param keep: int = 5
```

Documentation comments are available to CLI tools, documentation generators and editors.

A documentation comment belongs to the declaration on the line directly below it. Several `##` lines in a row form one comment.

The first documentation comment of a file documents the module if an empty line follows it. A tool shows it as the description of the scenario.

```gdx
## Removes old releases from a directory.

## The directory that holds the releases.
primary param dir: string
```

## 3.5. Line continuation

A newline normally terminates a declaration, property or operation.

Newlines inside parentheses and square brackets are insignificant.

```gdx
exec [
    "docker",
    "run",
    "--name", application,
    "--restart", "always",
    image,
]
```

```gdx
message "Deployment required":
    when: (
        enabled
        and not maintenance
        and currentVersion != release
    )
```

A more deeply indented line beginning with `|>` continues the preceding expression.

```gdx
values:
    files: output
        |> trim
        |> lines
        |> sort
```

Pipeline continuation indentation does not introduce a lexical scope.

Backslash-based continuation is unsupported.

---

# 4. Type system

GDX is statically typed with local type inference.

## 4.1. Primitive types

| Type | Examples |
|---|---|
| `string` | `"hello"`, `'literal'` |
| `bytes` | Binary resource data |
| `int` | `42`, `-1`, `0o644` |
| `float` | `3.14`, `0.5` |
| `bool` | `true`, `false` |
| `duration` | `500ms`, `5s`, `2m`, `1h30m` |
| `datetime` | A timestamp with a defined instant |
| `null` | `null` |
| `any` | Dynamically typed external data |

`int` represents signed 64-bit integers.

`float` represents IEEE 754 binary64 values. Non-finite values are rejected.

Arithmetic overflow, invalid conversion and division by zero produce errors.

`duration` represents a signed interval with nanosecond precision.

`datetime` values support comparison by instant and explicit textual parsing and formatting. A `datetime` is an instant: it keeps no offset and no time zone.

`null` is the type of the literal `null`. It cannot be written as a type; a nullable type `T?` is written instead.

A `string` is a sequence of Unicode scalar values. Its length, its order and its text functions count code points, never bytes or UTF-16 units.

The ranges, the rules of arithmetic and the text form of every type are in [portability.md](portability.md).

## 4.2. Composite types

```gdx
list[string]
list[int]
map[string]
map[list[string]]
list[map[string]]
string?
list[string]?
list[string?]
```

Map keys are strings.

`T?` represents a nullable value of type `T`.

| Type | Meaning |
|---|---|
| `list[string]` | A list of strings |
| `list[string]?` | A nullable list of strings |
| `list[string?]` | A list containing strings or nulls |
| `list[string?]?` | A nullable list containing strings or nulls |

## 4.3. Record types

```gdx
type Server:
    name: string
    host: string
    port: int = 22
    enabled: bool = true
    region?: string
    description?: string?
```

Records are closed by default.

Unknown fields are rejected during construction and decoding.

Record compatibility is structural. A source must satisfy the complete target schema, including presence requirements and field types.

Discarding undeclared fields requires explicit projection.

## 4.4. Typed construction

```gdx
values:
    primaryServer: Server
        name: "web01"
        host: "10.0.0.11"
```

Applicable field defaults are evaluated during construction.

The type before the block is a record type or a map type. Another type is the error `GDX2301`, at the type.

For a record type:

- Every key of the block names a field of the type. Another key is the error `GDX2002`, at the key.
- A key that occurs twice is the error `GDX2204`, at the second key.
- The value of a field has the type of the field as its expected type (section 4.11).
- A field that the block does not give takes its default. Without a default, an optional field stays missing, and a required field is the error `GDX2203`, at the type.
- `forward` gives the fields that the block does not give and that its source has (section 18.7).

For a map type the keys are free, and every value has the element type as its expected type.

## 4.5. Structural embedding

```gdx
type NetworkTarget:
    host: string
    port: int = 22

type ApplicationServer:
    embed NetworkTarget

    application: string
    environment: string
```

Embedded fields become direct members of the containing record.

Field collisions are compilation errors.

Structural embedding does not provide virtual methods or implementation inheritance.

The type after `embed` is a record type. Another type is the error `GDX2301`, at the type.

Two fields with the same name are the error `GDX2006`, whether they come from two embedded records or from an embedded record and the record itself. The position is the second of the two in the source: the name of the field, or the type after `embed`.

A record type cannot contain itself, neither through `embed` nor through the type of a field, also not inside a list, a map or a nullable type. Such a cycle is the error `GDX2008`, at the name of the first type declaration in the source that is part of the cycle.

## 4.6. Generic types

```gdx
type Response[T]:
    success: bool
    data: T
    requestId: string

type Page[T]:
    items: list[T]
    total: int
    next?: string?
```

Instantiation:

```gdx
Response[Server]
Response[list[Server]]
Page[Server]
Response[Page[Server]]
```

Generic types are resolved statically.

Recursive data types are excluded from the initial language version.

A generic type is written with all its type arguments. Too few, also none, is the error `GDX2305`, at the name of the type. Too many, or any for a type that has no type parameters, is `GDX2305` at the first one that is too many.

## 4.7. Partial records

`partial[T]` derives a record with every top-level field optional.

Given:

```gdx
type Settings:
    host: string
    port: int
    description: string?
```

`partial[Settings]` is equivalent to:

```gdx
type PartialSettings:
    host?: string
    port?: int
    description?: string?
```

Partial conversion preserves nullability and removes default application.

Conversion is shallow.

## 4.8. Generic constraints

Registered generic functions may constrain their type parameters.

The standard constraints are:

| Constraint | Types that satisfy it |
|---|---|
| `any` | Every data type |
| `scalar` | `string`, `int`, `float`, `bool`, `duration`, `datetime` and extension-defined scalar types |
| `numeric` | `int` and `float` |
| `comparable` | Every data type for which `==` is defined (section 8.8) |
| `ordered` | `int`, `float`, `string`, `duration`, `datetime`, and extension-defined scalar types that declare an order |
| `record` | Record types |
| `serializable` | Every data type that `json` can write (portability.md, section 12) |

A data type is a primitive type, a list, a map, a record, the nullable form of one of them, or `any`. Resource types (section 4.9) are not data types and satisfy no constraint.

A nullable type satisfies `comparable` and `serializable` if its base type does. It never satisfies `scalar`, `numeric` or `ordered`.

For example, `reverse[T]` accepts any list element type, while `sort[T]` requires an ordered element type.

## 4.9. Resource types

Resource contracts may include types such as:

```gdx
secret[string]
secret[bytes]
session[ssh]
session[http]
```

These types have additional propagation, visibility and lifetime restrictions.

`stream` is a resource type too: a reference to bytes outside the scenario, such as a file on a machine. Only an operation reads it. [network.md](network.md), section 10, defines it. Unlike a session, a stream can be a value of a `values` block and a choice of `if`, `??` and `match`; section 10.3 there gives every place that it can take.

## 4.10. Assignability

A place that requires the type `T` accepts an expression of the type `S` when `S` is assignable to `T`.

| `S` | `T` | Condition |
|---|---|---|
| Any type | The same type | |
| A data type | `any` | |
| `null` | `U?` | |
| `V` or `V?` | `U?` | `V` is assignable to `U` |
| `list[A]` | `list[B]` | `A` is assignable to `B` |
| `map[A]` | `map[B]` | `A` is assignable to `B` |
| A record type | A record type | See below |
| `session[A]` | `session[B]` | `A` is `B`, or `A` implements the interface `B` (section 25.8) |
| `stream`, `string` or `bytes` | `stream` | |

No other pair is assignable. An `int` is not assignable to a `float`. A value of the type `any` is assignable only to `any`. A record is not assignable to a map.

Record types are compared by structure. Their names do not matter, and an instance of a generic type is the record that results from it. A record type `S` is assignable to a record type `T` when:

- Every field of `S` is a field of `T`.
- Every field of `T` that is not optional is a field of `S` that is not optional.
- The type of every field of `S` is assignable to the type of that field in `T`.

Assignment applies no defaults. A field with a default is not optional: every value of the type has it.

An expression that does not fit its place has one of three errors, at the expression:

1. `GDX2301` if its type is not assignable to the required type when `?` is ignored on both sides.
2. Otherwise `GDX2303` if it is possibly missing and the place does not accept a missing value (section 5.7).
3. Otherwise `GDX2304` if it can be null and the required type is neither nullable nor `any`.

The literal `null` in a place that is not nullable is always `GDX2304`, at the literal: as a default, as an argument and as the operand of an operator.

A place for data does not accept a resource type. A parameter, a value, a field, an element or an output with a type such as `session[ssh]` is the error `GDX2402`, at the type or at the expression.

## 4.11. Expected types and common types

Many places know the type that they need: a parameter or a field with a declared type, an argument of a contract, an `output` with a type, the result of a data template. This type is the expected type of the expression that stands there.

The expected type passes down into an expression.

| Expression | Expected type of its parts |
|---|---|
| `(x)` | `x` gets the expected type |
| `x if c else y` | `x` and `y` get the expected type |
| `x ?? y` | `y` gets the expected type, `x` its nullable form |
| A list, in brackets or as a block | For an expected `list[E]`, every element gets `E`. For an expected `any`, every element gets `any` |
| A block of fields | Section 11.2 |
| `match` | The value of every case gets the expected type |
| `collect` | `item` gets the element type of the expected list or map |

Nothing else passes it on. An operator does not, with two exceptions. A call gives its arguments the types of its contract.

- For `a == b` and `a != b`, an operand whose own type is unknown, such as `[]` or `emptyMap()`, has the type of the other operand as its expected type. `servers == []` is valid. If both are unknown, the error is `GDX2307`, at the first.
- For `x in c` and `x not in c`, the element type of a list `c` is the expected type of `x`, and the type of `x` is the expected type of the elements of a list that is written in brackets. An integer literal on the left of a `list[float]` is therefore a `float`.

With an expected type, every part is checked against that type alone. The error of section 4.10 is reported at the innermost part that received an expected type and does not fit it. For a parameter of the type `list[int]` with the default `[80, "x"]`, the position is `"x"`.

Without an expected type, parts that must agree get a common type. These are the elements of a list, the values of the cases of a `match`, the two branches of `if ... else`, the operands of `??`, and several arguments that determine one type parameter.

The common type of the types `T` and `U`, in this order, is found by the first rule that applies:

1. If `U` is assignable to `T`, it is `T`.
2. If `T` is assignable to `U`, it is `U`.
3. If one of them is `null`, it is the nullable form of the other.
4. If one of them is nullable, it is the nullable form of the common type of the two types without `?`.
5. For `list[A]` and `list[B]` it is `list[C]`, where `C` is the common type of `A` and `B`. The same holds for two maps.
6. For two record types with the same field names, it is the record with the fields of `T` in their order. Each field has the common type of the two field types. It is optional if it is optional in `T` or in `U`.
7. Otherwise there is no common type.

For more than two parts the common type is formed from left to right: of the first two, then of the result and the third, and so on. A part that has no common type with the parts before it is the error `GDX2301`, at that part. A part that is a block has the position of its first key, or of its first `-`.

For `x ?? y`, the first type is the type of `x` without `?`.

An `int` and a `float` have no common type. Integer literals are the exception, as in section 8.5. If the other parts have a common type that is `float` or `float?`, every part that is an integer literal is a `float`. The literal must itself be the element, the case value, the branch or the argument. Parentheses around it do not matter.

| Expression | Type |
|---|---|
| `[1, 2.5]` | `list[float]` |
| `1 if c else 2.5` | `float` |
| `max(1, ratio)` for a float `ratio` | `float` |
| `[1, 2]` | `list[int]` |
| `[1, null]` | `list[int?]` |
| `[[1], [2.5]]` | None: `GDX2301` at `[2.5]` |
| `[1, "a"]` | None: `GDX2301` at `"a"` |

A type that is still unknown in the end is the error `GDX2307`. This holds for the empty list `[]` without an expected type, and for a call such as `emptyMap()` whose type parameter nothing determines. The position is the innermost expression whose own type is unknown: `[]` in `len([])` and in `first([])`, and `emptyMap` in `len(emptyMap())`.

---

# 5. Presence, nullability and missing values

Presence and nullability are independent concepts.

## 5.1. Record field declarations

```gdx
type Example:
    a: string
    b: string?
    c?: string
    d?: string?
```

| Declaration | Missing | Null | String |
|---|:---:|:---:|:---:|
| `a: string` | No | No | Yes |
| `b: string?` | No | Yes | Yes |
| `c?: string` | Yes | No | Yes |
| `d?: string?` | Yes | Yes | Yes |

## 5.2. Missing

Missing represents the absence of an attribute.

It is not a general-purpose value literal.

Missing may originate from:

- An omitted argument.
- An optional record field.
- An absent map key.
- An unavailable step output.
- An unimplemented optional slot.

Missing cannot be inserted into a list, interpolated into a string or serialized as a standalone value.

## 5.3. Null

`null` is an explicit value.

A supplied null blocks default application.

Assigning null to a non-nullable type produces an error.

## 5.4. Presence predicates

```gdx
when: description is missing
```

```gdx
when: description is present
```

```gdx
when: description is null
```

```gdx
when: description has value
```

| Value | `is missing` | `is present` | `is null` | `has value` |
|---|:---:|:---:|:---:|:---:|
| Missing | true | false | false | false |
| `null` | false | true | true | false |
| `""` | false | true | false | true |
| `false` | false | true | false | true |
| `0` | false | true | false | true |
| `[]` | false | true | false | true |

## 5.5. Defaulting

```gdx
default(value, fallback)
```

Uses the fallback when the value is missing.

```gdx
value ?? fallback
```

Uses the fallback when the value is missing or null.

| Input | `default(x, "D")` | `x ?? "D"` |
|---|---|---|
| Missing | `"D"` | `"D"` |
| `null` | `null` | `"D"` |
| `""` | `""` | `""` |
| `"value"` | `"value"` | `"value"` |

Both evaluate their fallback lazily.

Neither suppresses evaluation errors.

## 5.6. Propagation

Assigning a missing value to an optional named field omits that field.

```gdx
values:
    patch:
        description: user.description
```

Explicit null remains explicit null.

An optional value must be handled before being used in a context requiring a present value.

Unknown identifiers and undeclared record fields remain compilation errors, including inside presence tests and fallback expressions.

## 5.7. Presence and nullability in the checker

The checker gives every expression a type and a presence. The presence is either *present* or *possibly missing*.

The following expressions are possibly missing:

- A read of an optional record field, including a field of `args`.
- A map lookup `m[key]`.
- A call of a function whose contract says that it can return missing, such as `at`, `first` and `regex.find`.
- A result field that its contract marks as optional, and `output`, unless the checker can establish that the operation ran and succeeded. It can do so when the operation has no guard and does not allow failure, and the reader follows it in the same sequence.
- A field read or an index on a value of the type `any` (portability.md, section 11.2).
- `x ?? y` and `default(x, y)` when `y` is possibly missing; `a if c else b` when `a` or `b` is.
- A name that `values` binds to such an expression.

A possibly missing expression is accepted in these places only:

- As the left operand of `??`, the first argument of `default`, and the operand of `is missing`, `is present`, `is null`, `has value` and `is T`.
- As the value of an optional field in a record or in a typed construction. A missing value omits the field.
- As the value of a field with a default in a typed construction, and of an argument with a default in an invocation. A missing value leaves it unbound, and the default applies (section 18.7).
- As an argument of a function whose contract accepts a missing value.
- As the value of a `values` entry or of an entry of `outputs`. The field of the output record is then optional.
- As the value of the type `any` that a field read or an index is applied to.

A required field or argument without a default is not such a place, and neither is `output: x`. A possibly missing value there is the error `GDX2303`. An operation that succeeded therefore always has its output.

Every other use is the error `GDX2303`.

In the same way an expression of a nullable type `T?` is accepted where `T?` or `any` is expected, as an operand of `??`, `==`, `!=`, `is` and `has value`, and nowhere else. Every other use is the error `GDX2304`.

A test narrows both. After `x is present` the expression `x` is present. After `x has value` it is present and has the type `T`. Section 8.7 lists the tests and the places where their result holds.

---

# 6. Parameters and invocation contracts

## 6.1. Parameter declarations

```gdx
param application: string
param release: string
param servers: list[string]

param environment: string = "production"
param timeout: duration = 30s
param proxy: string? = null
```

Every accepted input must be declared.

A parameter without a default is required.

A parameter with a default may be omitted.

| Declaration | Required | Accepts null |
|---|:---:|:---:|
| `param x: string` | Yes | No |
| `param x: string?` | Yes | Yes |
| `param x: string = "abc"` | No | No |
| `param x: string? = null` | No | Yes |

Optional parameters without defaults are prohibited.

```gdx
param x?: string    # Invalid
```

Optional presence without a default remains available for record fields.

## 6.2. Parameter blocks

The following declarations are equivalent.

```gdx
param host: string
param port: int = 22
```

```gdx
params:
    host: string
    port: int = 22
```

The block form also permits structural embedding of imported invocation contracts.

`embed` in a parameter block takes a record type. Each field becomes a parameter with the name, the type and the default of the field. An optional field cannot become a parameter (section 6.1): a type that has one is the error `GDX2301`, at the type after `embed`.

The `Params` type of a module has no optional field, and it brings the defaults of the parameters of the module. Its `Args` type has optional fields and cannot be embedded.

A name that the block declares twice, directly or through `embed`, is the error `GDX2006`.

## 6.3. Computed defaults

```gdx
param application: string
param root: string = "/opt/$application"
param configDir: string = "$root/config"
param configFile: string = "$configDir/app.yaml"
```

Defaults may reference other declared parameters through pure expressions.

The checker builds a dependency graph.

Declaration order is insignificant. Cyclic dependencies are rejected.

Defaults are evaluated only for omitted arguments.

A default can read other parameters, `args` and static resources.

- `params.host` in a default means the parameter `host`.
- `params` as a whole depends on every parameter, also on the one that is being declared. It is always a cycle: `GDX2008`.
- `args` holds what the caller supplied and depends on no default. A field of `args` is possibly missing.
- A value of a `values` block, a result, a secret or a session in a default is the error `GDX2009`.

## 6.4. Arguments and parameters

Every invocation exposes two immutable records.

| Identifier | Meaning |
|---|---|
| `args` | Supplied arguments before defaults |
| `params` | Fully resolved parameter values |

Given:

```gdx
param application: string
param environment: string = "production"
param proxy: string? = null
```

and the supplied arguments:

```yaml
application: myapp
```

`args` contains:

```yaml
application: myapp
```

`params` contains:

```yaml
application: myapp
environment: production
proxy: null
```

A parameter name is shorthand for its corresponding field in `params`.

```gdx
message application
message params.application
```

These statements are equivalent.

## 6.5. Generated invocation types

Every scenario exposes three generated types.

| Type | Description |
|---|---|
| `Scenario.Args` | Accepted input before default application |
| `Scenario.Params` | Fully resolved input |
| `Scenario.Output` | Published result payload |

Given:

```gdx
primary param dir: string
param keep: int = 5
```

The generated input contract is equivalent to:

```gdx
type Args:
    dir: string
    keep?: int
```

The resolved parameter contract is equivalent to:

```gdx
type Params:
    dir: string
    keep: int
```

The primary designation is invocation metadata. It does not change the underlying data type.

Secret and session requirements belong to a separate resource contract.

## 6.6. Invocation validation

Before executing an invocation, the engine must:

1. Resolve the invocation target.
2. Resolve positional and named arguments.
3. Apply explicit forwarding.
4. Reject unknown arguments.
5. Check required arguments.
6. Evaluate applicable defaults.
7. Validate resulting types.
8. Verify required resource bindings.
9. Create the invocation scope.

All independently detectable input errors should be reported together.

No operation belonging to the invocation may execute before successful input validation.

---

# 7. Primary parameters

Primary parameters allow a scenario or command to identify its principal input.

## 7.1. Declaration

```gdx
primary param dir: string
param keep: int = 5
```

Equivalent block form:

```gdx
params:
    primary dir: string
    keep: int = 5
```

A scenario may declare zero or one primary parameter.

The designation is explicit.

Declaration order never determines which parameter is primary.

## 7.2. Invocation

Given:

```gdx
import "./retention.gdx" as retention
```

the following forms are equivalent.

### Positional invocation

```gdx
retention "/opt/releases":
    keep: 10

    using:
        h: remote
```

### Named invocation

```gdx
retention:
    dir: "/opt/releases"
    keep: 10

    using:
        h: remote
```

### Explicit scenario invocation

```gdx
include retention:
    dir: "/opt/releases"
    keep: 10

    using:
        h: remote
```

All three produce the same semantic invocation.

## 7.3. Optional primary parameter

A primary parameter may have a default.

```gdx
primary param environment: string = "production"
```

Both invocations are valid.

```gdx
deploy
```

```gdx
deploy "staging"
```

When omitted, the normal binding rules apply.

## 7.4. Nullable primary parameter

```gdx
primary param proxy: string? = null
```

```gdx
configureProxy null
```

Explicit null is distinguishable from omission through `args.proxy`.

## 7.5. Complex primary parameters

A primary parameter may have any permitted data type.

```gdx
primary param servers: list[Server]
```

```gdx
deploy inventory.output.servers
```

```gdx
primary param configuration: ApplicationConfig
```

```gdx
configure settings
```

Computed primary arguments are supported.

```gdx
retention (root + "/releases"):
    keep: 10

    using:
        h: remote
```

## 7.6. Restrictions

The following declarations are invalid.

```gdx
primary param dir: string
primary param keep: int
```

```gdx
primary session remote: ssh
```

```gdx
primary secret token: string
```

A primary parameter must be a directly declared data parameter.

Structural parameter embedding does not automatically promote primary designations into the importing scenario.

A wrapper may declare its own primary parameter.

```gdx
import "./retention.gdx" as retention

primary param directory: string
param count: int = 5

session target: ssh

retention directory:
    keep: count

    using:
        h: target
```

## 7.7. Duplicate bindings

A primary argument and a named argument participate in the same explicit binding set.

```gdx
retention "/opt/releases":
    dir: "/tmp/releases"
```

This is a compilation error.

The same applies when the arguments contain identical values.

```gdx
retention "/opt/releases":
    dir: "/opt/releases"
```

Explicit bindings take precedence over forwarded bindings.

## 7.8. Compatibility

The primary parameter is part of the public invocation contract.

The following changes may break consumers:

- Removing the primary designation.
- Moving it to another parameter.
- Changing its type incompatibly.
- Removing its default when callers depend on omission.

Adding a primary designation to an existing named parameter is backward-compatible with existing named invocations.

---

# 8. Values and expressions

## 8.1. Computed values

```gdx
param application: string
param release: string

values:
    root: "/opt/$application"
    image: "registry.example.com/$application:$release"
    config: "$root/config.yaml"
```

A `values` block introduces immutable computed values.

Values within one block may reference each other independent of declaration order.

Dependency cycles are prohibited.

## 8.2. Values between operations

A `values` block may appear at any point in an execution sequence.

```gdx
exec ["git", "rev-parse", "HEAD"] as git

values:
    revision: trim(git.stdout)
    image: "registry.example.com/application:$revision"

exec ["docker", "pull", image]
```

A value may reference:

- Parameters.
- Earlier value bindings.
- Other values within the same block.
- Previously available operation results.
- Static resources.
- Current iteration bindings.

It cannot reference future operations.

```gdx
values:
    revision: trim(git.stdout)

exec ["git", "rev-parse", "HEAD"] as git
```

The preceding program is invalid.

Every sequential `values` block is evaluated when execution reaches it. Its bindings are published atomically.

## 8.3. Operator precedence

Listed from highest to lowest.

| Operators | Meaning |
|---|---|
| `()` `[]` `.` | Function call, indexing and field access |
| Unary `-` | Numeric negation |
| `*` `/` `%` | Multiplicative operations |
| `+` `-` | Additive operations |
| `==` `!=` `<` `<=` `>` `>=` `in` `not in` `is` `has value` | Comparison, membership, type and presence tests |
| `not` | Logical negation |
| `and` | Logical conjunction |
| `or` | Logical disjunction |
| `??` | Null and missing coalescing |
| `if ... else` | Conditional expression |
| `\|>` | Pipeline |

Comparisons, membership and type or presence tests share one non-associative precedence level.

```gdx
values:
    enabled: environment == "production"
    replicas: 5 if enabled else 1
    region: override ?? "eu-west-1"
    permitted: role in ["admin", "operator"]
```

Chained comparisons are prohibited.

```gdx
port > 0 and port < 65536
```

## 8.4. Boolean semantics

Conditions must evaluate to `bool`.

There are no implicit truthiness conversions. A condition of another type, including `any`, is the error `GDX2301`.

```gdx
when: len(servers) > 0
```

Logical operators, fallback expressions and conditional expressions use short-circuit evaluation.

Operands and arguments are evaluated from left to right, each of them once. The first error ends the evaluation of the expression.

## 8.5. Arithmetic

- Integer division truncates toward zero.
- Floating-point division requires compatible numeric operands.
- `%` accepts integers.
- `+` concatenates strings.
- Durations support addition and subtraction with durations.
- Multiplication and division of a duration by an integer produce a duration.
- Dividing a duration by a duration produces an integer.
- Datetimes support addition and subtraction with durations.
- Subtracting two datetimes produces a duration.

Lossy numeric conversions must be explicit.

The operators are defined for these operand types and for no others.

| Expression | Left | Right | Result |
|---|---|---|---|
| `a + b` `a - b` `a * b` `a / b` `a % b` | `int` | `int` | `int` |
| `a + b` `a - b` `a * b` `a / b` | `float` | `float` | `float` |
| `a + b` | `string` | `string` | `string` |
| `a + b` `a - b` | `duration` | `duration` | `duration` |
| `a * b` | `duration` | `int` | `duration` |
| `a * b` | `int` | `duration` | `duration` |
| `a / b` | `duration` | `int` | `duration` |
| `a / b` | `duration` | `duration` | `int` |
| `a + b` | `datetime` | `duration` | `datetime` |
| `a + b` | `duration` | `datetime` | `datetime` |
| `a - b` | `datetime` | `duration` | `datetime` |
| `a - b` | `datetime` | `datetime` | `duration` |
| `-a` | `int`, `float` or `duration` | | The type of `a` |

An `int` and a `float` cannot be mixed. The author converts one of them:

```gdx
values:
    share: convert[float](done) / convert[float](total)
```

The only exception is an integer literal. Where the other operand, or the expected type, is `float`, a decimal integer literal such as `2` is a `float`. The same holds for a literal with a minus sign, for a comparison such as `ratio > 0`, and wherever a common type is formed (section 4.11). Parentheses do not matter: `(2)`, `(-2)` and `-(2)` are such literals too. An octal literal, and a literal inside another expression such as `1 + 1`, stays an `int`.

```gdx
values:
    doubled: ratio * 2
    half: 1 / 2.0
```

An operand of any other type, including `any`, is the error `GDX2306`. A value of the type `any` is converted first (section 17). A nullable operand is the error `GDX2304` (section 5.7).

An operator has at most one diagnostic of its own, by the first rule that applies:

1. `GDX2306`, at the operator, if the types of the operands are not a row of the table when `?` is ignored. The literal `null` fits every row.
2. `GDX2303`, at the first operand that is possibly missing.
3. `GDX2304`, at the first operand that can be null. `null + 1` has this error at `null`.

Overflow, division by zero and a result that is not a finite number are errors. Section 3 and section 4 of [portability.md](portability.md) define them exactly.

## 8.6. Function calls

```gdx
len(servers)
trim(result.stdout)
join(servers, ", ")
version.lt(current, required)
```

Functions may accept positional and named arguments.

```gdx
json.decode[Server](body, at: "/data")
```

Positional arguments must precede named arguments.

A call is checked against the contract of the function (section 30.6) in the steps below. The first step that finds an error gives the one diagnostic of the call, and the later steps do not run. Within a step, the first error in the order of the source counts.

1. The name. A name that is no function is `GDX2003`. The arguments are still checked as in step 2.
2. The arguments, from left to right, as far as this does not need their expected type. If an argument has an error inside it, the call has no type and reports nothing more.
3. The number of type arguments. The brackets hold either the explicit type parameters of the contract, in their order, or all its type parameters. Too few, also none where an explicit one is required, is `GDX2305` at the name of the function. Too many, or any for a function without type parameters, is `GDX2305` at the first one that is too many.
4. Positional arguments bind to the arguments of the contract in their order. If there are more, they bind to the variadic argument. An argument that cannot be bound, also one that the contract marks as named, is `GDX2201` at that argument.
5. A named argument binds to the argument of that name. An unknown name is `GDX2202`, at the name. An argument that is bound twice is `GDX2204`, at the second binding.
6. An argument that is not bound and has no default is `GDX2203`, at the name of the function.
7. Type parameters that are not written are inferred. Each argument whose contract type contains the parameter gives a type for it, and several of them give their common type (section 4.11). A parameter that no argument determines is taken from the expected type of the call. A parameter that is still unknown is `GDX2307`. A type that does not satisfy its constraint is `GDX2305`: at the type argument if it is written, and at the name of the function if it is inferred, as in `sort([true])`.
8. Every argument must fit the type that the contract requires, which is its expected type (section 4.10). A possibly missing value fits only an argument that the contract marks with `missing`. A default does not help here: `json(x, indent: n)` with a possibly missing `n` is `GDX2303`, and the author writes `n ?? 0`.
9. A constant argument is checked against `minimum`, `maximum` and `format` of the contract. A value outside them is `GDX4005`, at the name of the function, as it would be during the run. A constant pattern that is not valid is `GDX2310`, at the pattern.

In a pipeline the value on the left is the first positional argument. If it does not fit in step 8, the error is `GDX2302`, at the name of the function of the stage.

If a function has several signatures, the checker takes the first one that fits, in the order of the contract. A signature fits when steps 3 to 6 pass for it, and every argument can have the type that the signature requires for some choice of its type parameters. `?` and presence are ignored in this test, and an empty list fits every list type. Steps 7 to 9 then run for that signature alone and report their errors as usual.

If no signature fits, the error is `GDX2301` at the name of the function, or `GDX2302` for a pipeline stage.

| Call | Result |
|---|---|
| `len(1)` | No signature fits: `GDX2301` at `len` |
| `len([])` | The signature for a list fits. Its type parameter stays unknown: `GDX2307` at `[]` |
| `len(note)` for a possibly missing string `note` | The signature for a string fits: `GDX2303` at `note` |
| `max(1, "a")` | The signature for single values fits. Its arguments have no common type: `GDX2301` at `"a"` |

## 8.7. Flow-sensitive type checking

The checker narrows types using conditions.

```gdx
param description: string? = null

message "Description: $description":
    when: description has value
```

Inside the command arguments, `description` is known to be a non-null string.

Type narrowing applies to guards, short-circuit expressions, conditional branches, collection filters and result predicates.

A test tells the checker something about its operand. The operand must be a reference: a name, or a chain of field reads and constant indexes that starts at a name, such as `server.region`, `labels["region"]` or `reply.items[0]`. A test of another expression, such as a call, tells nothing.

| Test | If it is true | If it is false |
|---|---|---|
| `r is present` | `r` is present | |
| `r is missing` | | `r` is present |
| `r has value` | `r` is present and not null | |
| `r is null` | `r` is present | `r` is not null |
| `r == null` | | `r` is not null |
| `r != null` | `r` is not null | |
| `r is T` | `r` is present and has the type `T` | |
| `x.succeeded`, for a result `x` | The optional fields of `x` are present (section 16.9) | |
| `x.failed`, for a result `x` | `x.error` is not null | |
| `not t` | What `t` tells if it is false | What `t` tells if it is true |
| `a and b` | What `a` and `b` tell if they are true | |
| `a or b` | | What `a` and `b` tell if they are false |
| `(t)` | As `t` | As `t` |

Every other expression tells nothing. A comparison with a literal other than `null` does not narrow.

"Not null" changes the type of `r` from `T?` to `T`. It says nothing about presence: when `r is null` is false, a possibly missing `r` is still possibly missing.

The result of a test holds in these places.

| Test | Holds in |
|---|---|
| `a` of `a and b` | `b`, as true |
| `a` of `a or b` | `b`, as false |
| `c` of `x if c else y` | `x` as true, `y` as false |
| `when` of an operation or a group | The whole operation or group, as true: its description, arguments, policies, outputs, hooks and steps |
| `when` of `collect` and of a section | `key`, `item` and `text`, as true |

Bindings never change. What is known about a reference stays true everywhere inside that place.

## 8.8. Equality, ordering and membership

`a == b` and `a != b` require that both operands have the same type, or that one has the nullable form of the type of the other. The literal `null` can be compared with a value of any nullable type. Other combinations, such as an `int` with a `string` or with a `float`, are the error `GDX2306`.

| Type | Two values are equal when |
|---|---|
| `int`, `float`, `bool`, `duration` | They are the same number or truth value |
| `string` | They have the same code points; no normalization takes place |
| `datetime` | They are the same instant |
| `bytes` | They have the same octets |
| `null` | Always |
| `T?` | Both are null, or neither is and the values are equal |
| `list[T]` | They have the same length and equal elements at every index |
| `map[T]` | They have the same keys and equal values for every key |
| Record | Every field is missing in both, or present in both with equal values |
| `any` | They have the same dynamic type and are equal by the rule of that type |

Under `any`, the integer `1` and the float `1.0` are different values. A value of the type `any` can be compared with a value of any data type.

A possibly missing operand is an error (section 5.7). Inside a record a missing field equals a missing field and nothing else.

`<`, `<=`, `>` and `>=` require two operands of the same ordered type (section 4.8). Strings are ordered by code point. Lists, maps, records and `bool` have no order.

`x in c` and `x not in c` accept:

| Right operand | Left operand | True when |
|---|---|---|
| `list[T]` | `T` | An element equals `x` |
| `map[T]` | `string` | `x` is a key |

A substring test uses `contains`. For a list that is written in brackets, the type of `x` is the expected type of its elements.

`x is T` is true when `x` has the type `T`. It is useful for a value of the type `any` or of a nullable type, and it narrows the type of `x`. For `any` the test is dynamic and complete: `x is list[string]` checks every element.

`T` is a data type that the value could have: any data type if `x` has the type `any`, and otherwise a type that is assignable to the type of `x`. Another type is the error `GDX2306`, at the word `is`.

The test is false for a missing `x`. For a value of the type `any`:

| `T` | The test is true when the value |
|---|---|
| A scalar type or `bytes` | Has this type |
| `U?` | Is null, or `is U` |
| `list[E]` | Is a list and every element `is E` |
| `map[E]` | Is a map and every entry `is E` |
| A record type | Is a map, every key is a field of the type, every field that is not optional is a key, and every entry `is` the type of its field. A default does not stand in for a key |
| `any` | Always |

## 8.9. Choosing a value with match

`match` chooses one of several values by comparing a subject with constant patterns.

```gdx
param system: string

values:
    family: match system
        "debian", "ubuntu": "debian"
        "rhel", "rocky", "almalinux": "redhat"

    packages: match family
        "debian": ["apache2", "ca-certificates"]
        "redhat": ["httpd", "mod_ssl", "ca-certificates"]

    unit: match family
        "debian": "apache2.service"
        else: "httpd.service"
```

Rules:

- The subject has the type `string`, `int` or `bool`. It is evaluated once.
- A pattern is a literal of the type of the subject: a string without interpolation, an integer with an optional minus sign, `true` or `false`.
- A case can list several patterns. A pattern can occur only once in a `match` (`GDX2309`).
- The value of the `match` is the value of the case that has a pattern equal to the subject. Only that value is evaluated.
- `else` is the last case. It is chosen when no pattern is equal.
- Without `else`, a subject that equals no pattern is the evaluation error `GDX4010`. The error names the subject and its value.
- The values of all cases must have a common type, as the elements of a list do. It is the type of the `match`.

A case can hold any value, including a block and another `match`.

```gdx
values:
    modules: match family
        "debian": "/usr/lib/apache2/modules"
        "redhat": match machine
            "x86_64", "aarch64": "/usr/lib64/httpd/modules"
            else: "/usr/lib/httpd/modules"
```

The subject can be a number or a truth value.

```gdx
exec ["systemctl", "is-active", "--quiet", unit] as probe:
    readOnly: true
    okCodes: [0, 3, 4]

values:
    state: match probe.exitCode ?? -1
        0: "running"
        3: "stopped"
        4: "unknown"
        -1: "not started"

    action: match enabled
        true: 'enable'
        false: 'disable'
```

`match` is written on its own lines, like `collect`. A choice inside a line uses `if ... else`.

A `match` step chooses steps in the same way (section 14.9).

## 8.10. Constant expressions

A constant expression is a literal, or an operator, a standard function, a list or a record applied to constant expressions only. It contains no name of a parameter, value, result or resource, and no call of `render`.

The checker evaluates every constant expression that is not an operand or an argument of a larger constant expression. If the evaluation fails, the checker reports the evaluation error with its own code, for example `GDX4002` for `1 / 0`.

It does so wherever the expression stands, also in a branch or a case that no run may ever take. Inside a constant expression the rules of evaluation hold: `false and 1 / 0 == 0` is `false` and has no error.

The checker also checks a constant argument of a call that is not constant as a whole against the limits of its contract (section 8.6, step 9). `take(items, -1)` is the error `GDX4005` before the program runs.

The default of a record field must be a constant expression (`GDX2208`).

---

# 9. Pipelines

## 9.1. Basic syntax

A pipeline applies pure transformations from left to right.

```gdx
values:
    old: ls.stdout
        |> trim
        |> lines
        |> sort
        |> reverse
        |> drop(keep)
```

This expression is equivalent to:

```gdx
values:
    old: drop(reverse(sort(lines(trim(ls.stdout)))), keep)
```

## 9.2. Argument insertion

The result of the preceding expression becomes the first positional argument of the next function.

| Pipeline | Equivalent expression |
|---|---|
| `x \|> trim` | `trim(x)` |
| `x \|> trim()` | `trim(x)` |
| `x \|> drop(5)` | `drop(x, 5)` |
| `x \|> join(", ")` | `join(x, ", ")` |
| `x \|> json.decode[Server]` | `json.decode[Server](x)` |
| `x \|> json.decode[Server](at: "/data")` | `json.decode[Server](x, at: "/data")` |

Each stage is evaluated exactly once.

## 9.3. Generic functions

```gdx
values:
    servers: response.body
        |> json.decode[list[Server]]
        |> sortBy("name")
        |> take(10)
```

The type checker propagates the output type of each stage into the next stage.

For the retention example:

| Stage | Input | Output |
|---|---|---|
| `files.output` | — | `list[FileInfo]` |
| `sortBy("name")` | `list[FileInfo]` | `list[FileInfo]` |
| `reverse` | `list[FileInfo]` | `list[FileInfo]` |
| `drop(keep)` | `list[FileInfo]` | `list[FileInfo]` |

## 9.4. Pipeline precedence

The pipeline operator has the lowest precedence and associates to the left.

```gdx
values:
    title: primaryTitle ?? fallbackTitle |> trim
```

Equivalent to:

```gdx
values:
    title: trim(primaryTitle ?? fallbackTitle)
```

Use parentheses when applying further operators to a pipeline result.

```gdx
when: (response.body |> trim) == "OK"
```

```gdx
values:
    first: (servers |> sortBy("name"))[0]
```

## 9.5. Restrictions

Pipeline stages must resolve to pure functions.

The following is invalid.

```gdx
values:
    data: endpoint
        |> http.get
        |> json.decode[Inventory]
```

A pipeline cannot invoke commands, scenarios or session operations.

Pipeline syntax introduces no new runtime execution model.

---

# 10. Strings, escaping and multiline literals

## 10.1. String forms

| Syntax | Interpolation | Escaping | Purpose |
|---|---|---|---|
| `"..."` | Yes | Yes | Ordinary string |
| `'...'` | No | Doubled apostrophe | Literal string |
| `\|` | No | No | Multiline literal |
| `f\|` | Yes | Dollar escaping | Multiline template |
| `>` | No | No | Folded text |
| `f>` | Yes | Dollar escaping | Folded template |

## 10.2. Quoted strings

```gdx
message "Hello, $name!"
message "Line one\nLine two"
message "User: \"$name\""
```

| Sequence | Meaning |
|---|---|
| `\\` | Backslash |
| `\"` | Double quote |
| `\n` | Line feed |
| `\r` | Carriage return |
| `\t` | Tab |
| `\uXXXX` | Unicode escape |
| `$$` | Literal dollar sign |

Unknown escapes are compilation errors.

`\uXXXX` names a UTF-16 code unit. Two escapes that form a surrogate pair give one character. Half of a pair is an error.

## 10.3. Literal strings

```gdx
message 'Hello, $name'
message 'C:\Users\admin'
message '$(hostname)'
message 'It''s a literal string'
```

Backslashes and dollar signs have no special meaning.

## 10.4. Interpolation

Three forms are supported.

```gdx
$name
$(expression)
$[fragments]
```

Simple interpolation consumes one identifier.

```gdx
message "Configuration: $name.conf"
```

Field access requires expression interpolation.

```gdx
message "Version: $(check.stdout)"
message "Found $(len(servers)) servers"
message "Region: $(region ?? 'default')"
```

| Source | Result when `name = "John"` |
|---|---|
| `"$name"` | `John` |
| `"$$name"` | `$name` |
| `"$$(name)"` | `$(name)` |
| `"$$$name"` | `$John` |
| `'$name'` | `$name` |

Only non-null scalar values may be interpolated directly.

Records, lists, maps, bytes, missing values and null require explicit handling. So does a value of the type `any`.

An interpolated value has the text that `convert[string]` gives for it:

| Type | Text | Example |
|---|---|---|
| `string` | The string itself | `web01` |
| `int` | Decimal digits, with `-` for a negative number | `8080` |
| `float` | The shortest decimal number that gives the same float, always with a `.` or an exponent | `0.75`, `2.0`, `1e+21` |
| `bool` | `true` or `false` | `true` |
| `duration` | Whole numbers and units from `h` down to `ns`, without zero parts | `1h30m`, `1s500ms`, `0s` |
| `datetime` | RFC 3339 in UTC with `Z` | `2026-03-01T12:00:00Z` |

Section 9 of [portability.md](portability.md) defines these forms exactly.

Interpolation occurs exactly once.

In a command line and in a script, `$name` and `$(expression)` are insertions. The value does not become a part of a text there. It becomes a word of a command line, or a variable of a shell (sections 12.10 and 12.11).

## 10.5. Multiline raw literals

```gdx
writefile "/tmp/script.sh":
    permissions: 0o755

    content: |
        #!/bin/sh

        echo "Hello, $USER"
        echo "Directory: $(pwd)"
```

The contents of a raw block are opaque to the language.

Comments, keywords, interpolation markers, quotes and pipeline operators are preserved literally.

## 10.6. Embedding GDX inside GDX

```gdx
writefile "generated.gdx":
    content: |
        param name: string = "world"

        writefile "greeting.txt":
            content: f|-
                Hello, $name!
                Price: $$5
```

The outer scenario does not evaluate expressions belonging to the generated scenario.

Nested raw blocks may contain further GDX documents without requiring new delimiters.

## 10.7. Indentation and chomping

The content margin is four spaces beyond the indentation of the introducing property.

The scanner removes exactly this margin from content lines.

Additional indentation and trailing spaces are preserved.

| Marker | Behavior |
|---|---|
| `\|-` | Remove all trailing line feeds |
| `\|` | Keep one trailing line feed for a nonempty block |
| `\|+` | Preserve all trailing line feeds |

The same modifiers apply to `f|`, `>` and `f>`.

An empty block evaluates to an empty string.

## 10.8. Folded blocks

```gdx
message:
    text: f>-
        Version $release of $application has been
        successfully deployed to $(len(servers)) servers
        in the $environment environment.
```

Single line breaks between ordinary nonempty lines become spaces.

Blank lines separate paragraphs.

Additional indentation preserves line breaks.

## 10.9. Exact long strings

```gdx
values:
    endpoint: (
        "https://$host/api/v2"
        + "/applications/$application"
        + "/releases/$release"
    )
```

Adjacent string literals are never concatenated implicitly.

## 10.10. Processing order

1. Identify the source extent.
2. Remove the structural content margin.
3. Normalize source line endings.
4. Apply folding, where requested.
5. Apply chomping to source text.
6. Evaluate interpolation and fragment insertion.

Inserted values are never recursively evaluated.

---

# 11. Collections and data construction

## 11.1. Lists

```gdx
values:
    ports: [80, 443, 8080]

    servers:
        - "web01"
        - "web02"
        - "web03"
```

Lists preserve element order.

Elements must have a compatible common type.

An empty list requires an expected type.

```gdx
param servers: list[string] = []
```

Section 4.11 defines the common type and the expected type.

## 11.2. Maps and records

```gdx
values:
    environment:
        LOG_LEVEL: "info"
        APP_ENV: "production"
        "custom-key": "value"
```

A mapping literal is interpreted according to its expected type.

Without an expected type, a mapping with statically named fields produces an anonymous record.

Maps have a homogeneous value type.

| Expected type | The block is | Rules |
|---|---|---|
| A record type | A construction of that type | The rules of section 4.4. A required field that is not given is `GDX2203`, at the first key of the block |
| `map[E]` | A map | Every value has the expected type `E` |
| `T?` | As for `T` | |
| `any` | An anonymous record that is assigned to `any` | It becomes a map (portability.md, section 11.2) |
| None | An anonymous record | The fields have the types of their values, in the order of the source. A possibly missing value makes its field optional |
| Another type | | `GDX2301`, at the first key of the block |

A key that occurs twice in one block is the error `GDX2204`, at the second key.

A block cannot be empty, so an empty map has no literal. It is the call `emptyMap()`. Its value type comes from the expected type, as in `param ports: map[int] = emptyMap()`, or it is written: `emptyMap[int]()`.

## 11.3. Lists of records

```gdx
values:
    servers:
        - name: "web01"
          address: "10.0.0.11"

        - name: "web02"
          address: "10.0.0.12"
```

## 11.4. Indexing

```gdx
servers[0]
labels["region"]
```

An absent map key produces missing.

An invalid list index produces an error.

| Value | Index | Result |
|---|---|---|
| `list[T]` | `int` | The element. An index outside the list is the error `GDX4004` |
| `map[T]` | `string` | The entry, or a missing value |
| A record | A constant string | The field with this name, as `r.name` does. An unknown name is `GDX2002` |
| `any` | `int` or `string` | portability.md, section 11.2 |

An index of another type is `GDX2301`, at the index. An index on a record that is not constant is `GDX2208`. A value of another type cannot be indexed: `GDX2306`, at the opening bracket.

A field read `x.name` applies to a record, a result, a value of the type `any`, and an alias. On another value, and for a name that is not a field, it is the error `GDX2002`, at the name. The entry of a map is read with an index.

The `at` function provides optional access.

```gdx
values:
    first: at(servers, 0) ?? "localhost"
```

## 11.5. Declarative collection construction

```gdx
values:
    endpoints: collect
        each: server in servers
        item: "https://$server:8080"
```

Filtering:

```gdx
values:
    activeServers: collect
        each: server in servers
        when: server.enabled
        item: server.host
```

Record projection:

```gdx
values:
    targets: collect
        each: server in servers
        when: server.enabled

        item:
            name: server.name
            address: "$(server.host):$(server.port)"
```

## 11.6. Map construction

```gdx
values:
    addresses: collect
        each: server in servers
        key: server.name
        item: server.host
```

When `key` is present, the result is a map.

Computed keys must be strings. Duplicate keys produce errors.

## 11.7. Evaluation order

Every collection projection:

1. Evaluates its source once.
2. Binds an element and optional index or key.
3. Evaluates its guard.
4. Computes the projected value for applicable elements.
5. Publishes the resulting collection.

Lists are traversed in input order.

Maps are traversed in ascending Unicode code-point order of their keys.

`collect` requires exactly one `each` and one `item`.

---

# 12. Commands

## 12.1. General form

```gdx
command argument as name:
    property: value
```

The primary argument, result binding and property block are optional syntactic components.

The operation contract determines which inputs are required.

## 12.2. Anonymous commands

```gdx
message "Hello"

sleep 5s

exec ["go", "version"]
```

## 12.3. Named commands

```gdx
exec ["go", "version"] as version

message version.stdout
```

A named operation publishes an immutable structured result.

## 12.4. Named and primary arguments

```gdx
exec ["go", "build", "./..."] as build:
    workdir: "/opt/application"

    env:
        GOOS: "linux"
        CGO_ENABLED: "0"

    policy:
        timeout: 2m
```

Equivalent expanded form:

```gdx
exec as build:
    args:
        cmd: ["go", "build", "./..."]
        workdir: "/opt/application"

        env:
            GOOS: "linux"
            CGO_ENABLED: "0"

    policy:
        timeout: 2m
```

## 12.5. Structural properties

The following properties belong to the execution language.

```text
each
when
description
sensitive
concurrency
maxFailures
policy
notify
using
args
output
outputs
always
```

The following clauses also have structural meaning:

```text
use
forward
fill
on failure
```

An extension may declare an argument whose name conflicts with a structural property.

Such arguments must be supplied through `args`.

```gdx
custom.operation:
    args:
        when: "scheduled"
        policy: "external"

    when: enabled

    policy:
        timeout: 30s
```

The two `when` fields and the two `policy` fields have distinct, unambiguous meanings.

The same holds for a module. A module can declare a parameter with the name of a structural property, such as `description`. Inside the module it is an ordinary name. A caller supplies it through `args`, through `forward`, or on the command line. In the block of the invocation, `description:` is always the structural property.

## 12.6. Environment variables

Commands declaring `env` accept a map.

```gdx
exec ["deploy", release]:
    env:
        APP_ENV: environment
        LOG_LEVEL: "info"
```

The supplied environment extends the command's inherited environment by default.

Environment replacement requires an explicit command option.

## 12.7. Read-only operations

A command may expose a read-only declaration.

```gdx
h.exec ["ls", "-1", dir] as ls:
    readOnly: true
```

For arbitrary process execution, this declaration expresses the author's assertion.

A provider may independently classify specific operations as read-only.

A dry run performs a process that has `readOnly: true`, and leaves out every other process ([dry-run.md](dry-run.md), section 2). The author answers for the assertion: a process that is marked so and changes something changes it in a dry run too. An engine can offer a setting that does not trust the assertion. Such a process is then left out like the others.

A read-only operation cannot report a managed-state change.

## 12.8. Descriptions

An operation can say what it does in words for the person who watches the run.

```gdx
exec ["apt-get", "install", "--yes", name]:
    each: name in packages
    description: "Installing $name"

    policy:
        attempts: 3
        delay: 5s
```

`description` is a structural property of a command and of a module invocation, in every form: direct, `include` and `embed`. A group has its name instead.

Rules:

- The value is an expression of the type `string`.
- It is a public sink: a sensitive value is rejected (section 24.4).
- It can use the bindings that the arguments of the operation can use, including the iteration variable. It cannot use `result`.
- It is evaluated once for every execution of the operation, after the guard was found true and before the arguments are evaluated. Retries do not evaluate it again.
- When the guard is false, the description is not evaluated.
- If its evaluation fails, the operation fails and does not start.
- An operation has at most one description. A trait and `defaults` cannot set it.

The engine reports the description in the events of the operation. How a tool shows an operation that has no description is not defined by the language.

An argument of an extension that is named `description` is supplied through `args` (section 12.5).

## 12.9. Binding and checking an invocation

An invocation is bound to the contract of its target. Every argument is checked on its own, so one invocation can have several diagnostics (section 29.7).

| Situation | Code | Position |
|---|---|---|
| The head names no operation, module or session | `GDX2004` | See below |
| The invocation has a primary argument, and the target has no primary parameter | `GDX2201` | The primary argument |
| A name is no argument of the target | `GDX2202` | The name |
| A required argument is not bound | `GDX2203` | The first name of the head |
| An argument is bound twice: by two properties, by a property and in `args`, or by the primary argument and by its name | `GDX2204` | The second binding in the source |
| A value does not fit the type of its argument | Section 4.10 | The value, or its innermost part that does not fit |
| A value is possibly missing, and the argument is required and has no default | `GDX2303` | The value |
| A constant value is outside the limits of the contract | `GDX4005` | The value |

An argument with a default accepts a possibly missing value: the default then applies (section 18.7).

The rows do not exclude each other. An invocation with a primary argument that its target cannot take, and with a required argument that is not bound, has both `GDX2201` and `GDX2203`. The second stands at the head and is therefore the first diagnostic.

`args` holds arguments in the same way as the block itself. Inside `args`, the name of a structural property is the name of an argument.

A contract can limit an argument with `enum`, `minimum`, `maximum` and `minItems` (section 30.4). The checker tests a constant value against them. A computed value is tested when the operation is about to start; the operation then fails with the same code at the same position, and does not start.

The position of `GDX2004` is the first part of the head that cannot be resolved:

- If the first name is an alias or a session, the parts after it name an operation behind it. The position is the first part after it.
- Otherwise the head is compared with the names of the core operations, part by part. The position is the first part with which the head is no longer the beginning of such a name. This is `foo` in `foo.bar`, in `fs.foo` and in `exec.foo`.
- A head that is only the beginning of a name, such as `fs` alone, has the position of its first part.

## 12.10. Command lines

A program and its arguments can be written as one line of text.

```gdx
exec "curl -sS -T $archive ftp://backup.example.com/incoming/"
```

This is the same operation as the list:

```gdx
exec ["curl", "-sS", "-T", archive, "ftp://backup.example.com/incoming/"]
```

A command line is a string literal in the place of an argument whose contract allows one (`literal: command`, section 30.4). `cmd` of `exec` is such an argument. The checker splits the literal into words, and the words are the elements of the list. No shell reads the line, neither during the check nor during the run.

The literal can have every form of section 10.1. It is the whole value of the argument: the primary argument, or the value after the name of the argument. Every other expression of the type `string` is an ordinary value in this place, and it does not fit the type of the argument (`GDX2301`). That holds for a name, for a string in parentheses and for two strings that are joined with `+`.

```gdx
exec as backup:
    cmd: f>
        docker run --rm
        --volume $dataDir:/data
        $image backup
```

### Words

The rules work on the text of the literal, after its escapes (section 10.2). In a string in double quotes, `\"` is a quote of the command line, and `$$` is a dollar sign.

| In the text | Meaning |
|---|---|
| White space outside quotes (portability.md, section 2.3) | Ends a word. White space at the start, at the end, or after other white space gives no word |
| `'` or `"` outside quotes | Opens quotes. The next character of the same kind closes them. The text between them belongs to the word as it is, with its white space and with quotes of the other kind. The two quotes themselves do not belong to the word |
| `$name` or `$(expression)` | An insertion. The text of its value (section 10.4) belongs to the word |
| Every other character | Belongs to the word |

A word holds everything between two ends: characters, quoted parts and insertions, in any mix. `--label='release candidate'` is one word, and so is `$dir/app.log`. A pair of quotes with nothing between them and nothing next to it is an empty word.

### Insertions

The value of an insertion is never searched for white space or quotes. A value with spaces, with quotes or with a `;` is one argument of the program, or a part of one.

```gdx
param note: string = "Fix the build; see 'notes'"

exec "git commit --message $note"
```

The program `git` gets three arguments: `commit`, `--message` and the note.

- An insertion that is a word by itself gives a word also when its value is empty.
- An insertion works between quotes as it works outside.
- An insertion of the type `list[string]` gives one word for every element, in their order, and no word for an empty list. It must be a word by itself: outside quotes, with white space or an end of the literal on each side (`GDX2503`).
- `$[...]` has no meaning in a command line (`GDX2503`). The check reports it in a block literal. In a string in quotes it is an error of syntax, as in every such string (`GDX1005`).

```gdx
param packages: list[string]

exec "apt-get install --yes $packages"
```

### Characters of a shell

Some characters do something in a shell and nothing here. A line must not look as if it did more than it does, so these characters are errors in the places where a shell would act on them (`GDX2502`).

| Characters | Outside quotes | Between `"` | Between `'` |
|---|---|---|---|
| `\|` `&` `;` `<` `>` `(` `)` | Error | Plain | Plain |
| `$` `` ` `` `\` | Error | Error | Plain |

A pipeline, a redirection or a variable of the environment needs a shell: section 12.11. To give one of these characters to the program, write it between `'`.

```gdx
exec "grep --count '^root:' /etc/passwd"

exec "find /var/log -name '*.log' -exec gzip {} ';'"
```

A pattern such as `*.log` and a `~` are plain characters everywhere. Nothing expands them (operations.md, section 2).

### Diagnostics of a command line

| Situation | Code | Position |
|---|---|---|
| A quote is not closed | `GDX2501` | The quote |
| A character of a shell where the table above has an error | `GDX2502` | The character |
| A list that is not a word by itself; `$[...]` | `GDX2503` | The dollar sign of the insertion |
| An insertion whose type is neither a scalar nor `list[string]`, or whose value can be null or missing | As in every string (section 10.4) | The expression |
| A sensitive insertion without `expose` | `GDX2401` | The expression of the insertion |
| No word at all, or a first word that is empty | `GDX4005` | The literal |

A character that an escape gives has the position of the first character of the escape. The position of a literal is its opening quote, or its block marker.

The words follow the rules of the argument. For `cmd` there is at least one word, and the first word is not empty (operations.md, section 3.1). The checker tests the words that have no insertion. A word with an insertion is tested when the operation is about to start, like every computed value (section 12.9).

Every word is an element of the list. It is a sink of its own (section 24.4), and an event shows or redacts it on its own.

A plan holds the list. An engine never sees a command line.

### Grammar

The text of a command line has this form, in the notation of section 33.

```ebnf
CommandLine
    = Blank* (Word (Blank+ Word)*)? Blank*

Word
    = Piece+

Piece
    = Plain
    | Insertion
    | SQuote (Insertion | InSingle)* SQuote
    | DQuote (Insertion | InDouble)* DQuote
```

| Class | Definition |
|---|---|
| `Blank` | A character of white space |
| `Plain` | A character that is not white space, not a quote, and none of the ten characters of a shell |
| `InSingle` | A character other than `'` |
| `InDouble` | A character other than `"`, `$`, `` ` `` and `\` |
| `Insertion` | `$name` or `$(expression)` of the literal |
| `SQuote`, `DQuote` | `'` and `"` |

## 12.11. Scripts

The operation `sh` runs a script with a shell: pipelines, redirections, several commands.

```gdx
sh "pg_dump $database | gzip > $file"
```

A script is a string literal in the place of an argument whose contract allows one (`literal: script`, section 30.4). `script` of `sh` is such an argument. The checker makes two things of the literal: the text of the script, and variables for the shell.

- The text of the script is the text of the literal after its escapes, with a reference to a variable in the place of every insertion.
- Every insertion is a variable. The insertions of a literal are counted from 1 in the order of the source. Insertion `n` has the name `gdx_n`, and its value is the text of the inserted value (section 10.4).

The script above has two variables, `gdx_1` with the value of `database` and `gdx_2` with the value of `file`, and this text:

```text
pg_dump "${gdx_1}" | gzip > "${gdx_2}"
```

Three things follow.

- The text of the script is known before the run, and it is the same in every run. It is part of the plan. No value is ever a part of it.
- The shell gets a value as the content of a variable. It never reads a value as a script, whatever the value holds: a `;`, a quote, `$(...)`.
- The operation receives the variables in its argument `env`, after the entries that the invocation gives. A variable replaces an entry with the same name. The names `gdx_` with digits behind them belong to scripts.

[operations.md](operations.md), section 3.7, defines the operation `sh` and its shell. `sh` has the arguments `env`, `stdin`, `workdir`, `readOnly` and `okCodes` of `exec`, and its result.

### The reference

A shell splits the content of a variable into words, unless quotes around it forbid that. The checker therefore writes the reference to fit the quotes of the shell around the insertion.

It reads the text of the literal from its start and keeps a list of open contexts. The last one is the current context. At the start the list holds one context, `plain`.

| Current context | In the text | Effect |
|---|---|---|
| `plain` | `\` and the character after it | Both are passed over |
| `plain` | `'` | Opens `single` |
| `plain` | `"` | Opens `double` |
| `plain` | `#` at the start of a word | Opens `comment` |
| `plain` | `(` | Opens `plain` |
| `plain` | `)` | Closes the current context, unless it is the only one |
| `plain` | `<<` | A here-document follows: see below |
| `single` | `'` | Closes `single` |
| `double` | `\` and the character after it | Both are passed over |
| `double` | `"` | Closes `double` |
| `double` | `$(` | Opens `plain` |
| `comment` | A line feed | Closes `comment` |

Every other character changes nothing. `#` is at the start of a word when it is the first character of the text, or when the character before it is white space or one of `;`, `&`, `|`, `(`, `)`, `<` and `>`.

A character that is passed over has no effect of this table. It is not the `$` of `$(`, not a `<` of `<<`, and not the character before a `#`.

| Context of the insertion | Reference | The shell |
|---|---|---|
| `plain` | `"${gdx_n}"` | Takes the value as one word, or as a part of the word that the text around it forms |
| `double` | `${gdx_n}` | Takes the value as a part of the quoted text |
| `single` | `'"${gdx_n}"'` | The same: the quotes end before the value and begin again after it |
| `comment` | `${gdx_n}` | Reads nothing |

In the first three contexts the result is one and the same. The value becomes a part of the word of the shell in which the insertion stands, exactly as it is. The shell does not split it and expands no pattern in it.

```gdx
sh "tar -czf $archive --directory=$root 'data files' \"logs of $name\""
```

```text
tar -czf "${gdx_1}" --directory="${gdx_2}" 'data files' "logs of ${gdx_3}"
```

A dollar sign that the shell should read is written `$$`, as in every literal with insertions.

```gdx
sh "echo \"$$(date +%F): backup of $database done\" >> $$HOME/backup.log"
```

```text
echo "$(date +%F): backup of ${gdx_1} done" >> $HOME/backup.log
```

### The forms of the literal

| Literal | Insertions | Use |
|---|---|---|
| `"..."` | Yes | A script of one line |
| `f\|` | Yes | A script of several lines |
| `'...'`, `\|` | No | A script with many variables of its own. Values reach it through `env`, under names that the author chooses |
| `>`, `f>` | As `\|` and `f\|` | The lines are joined with spaces first (section 10.8). A script rarely wants that |

```gdx
sh as dump:
    script: f|
        cd $backupDir
        pg_dump $database | gzip > $database.sql.gz
        ls -l $database.sql.gz

    env:
        PGPASSWORD: databasePassword
```

```gdx
sh:
    script: |
        for f in "$DIR"/*.log; do
            gzip "$f"
        done

    env:
        DIR: logDir
```

The script is a string literal, or another constant expression (section 8.10). The value of a constant expression is the text of the script, and it has no variables. Every other expression is the error `GDX2208`: a script that is computed from values cannot be protected. A scenario that needs one writes the list, `exec ["sh", "-c", text]`, and answers for the text itself.

### What the rule does not follow

The rule knows the quotes, the backslash, the comments and the command substitution `$(...)` of a POSIX shell. It is not a parser of the shell.

- **Fragments.** `$[...]` has no meaning in a script. On a line of a block literal it is the error `GDX2503`. In a string in quotes it is an error of syntax, as in every such string (`GDX1005`).
- **Here-documents.** After the two characters `<<` in the context `plain`, the rule cannot tell the script from the text of the document. An insertion after them is the error `GDX2503`. A script with a here-document gets its values through `env`.
- **A backslash before an insertion.** In the contexts `plain` and `double` a backslash would take the first character of the reference. An insertion directly after a backslash is the error `GDX2503`.
- **Backticks.** A command substitution in backticks is not followed. An insertion inside it has the context around the backticks.
- **Arithmetic.** Inside `$((...))` an insertion is in the context `plain`, and a shell does not accept the quotes of the reference there. Give the value to a variable of the script first: `n=$count; echo $$((n + 1))`.
- **Other languages.** Text that the script hands to another interpreter is a script of that interpreter: an `awk` program, the argument of `eval`, a command for `ssh`. A value that is inserted there is one word for the shell and still text of the other language.

In every one of these cases the first two guarantees hold: the text of the script is fixed, and the shell does not read a value as a script.

### Sensitive values

An insertion of a script is an exposing sink (section 24.4): a sensitive value needs `expose`. The value reaches the shell privately, as a variable. But a script usually passes an inserted value on as an argument of a program, and there other users of the machine can see it.

A secret that a program reads from its environment or from its input needs no mark. It goes through `env` or `stdin`:

```gdx
secret token: string

sh "curl -sS --config - $url | jq -r .version":
    stdin: "header = \"Authorization: Bearer $token\""
```

### Diagnostics of a script

| Situation | Code | Position |
|---|---|---|
| An insertion directly after a backslash, in the contexts `plain` and `double` | `GDX2503` | The dollar sign of the insertion |
| An insertion after a here-document operator | `GDX2503` | The dollar sign of the insertion |
| `$[...]` | `GDX2503` | The dollar sign of the insertion |
| An insertion whose type is not a scalar, or whose value can be null or missing | As in every string (section 10.4) | The expression |
| A sensitive insertion without `expose` | `GDX2401` | The expression of the insertion |
| A script that is neither a string literal nor a constant expression | `GDX2208` | The first name or call that is not constant |

---

# 13. GDX modules as commands

## 13.1. Module identity

Every GDX source file defines a module.

A module may contain:

- Types.
- Traits.
- Templates.
- Static resources.
- A scenario entry point.
- Tests.

A module containing executable steps or a declared scenario output has an invocation entry point.

A definitions-only module cannot be invoked as a command.

## 13.2. Imports

```gdx
import "./lib/retention.gdx" as retention
import "./lib/deploy.gdx" as deploy
import "./lib/types.gdx" as types
```

Importing a module loads its declarations without executing its scenario.

An imported module alias may be used in two contexts.

| Context | Example |
|---|---|
| Module namespace | `retention.Args` |
| Scenario invocation | `retention "/opt/releases"` |

The syntactic context determines which interpretation applies.

A path that starts with `./` or `../` is relative to the directory of the file that contains it. Its parts are separated by `/` on every system. It cannot leave the root of the project. Two paths name the same module when they are equal after `.` and `..` were resolved; the comparison is exact and case-sensitive.

The same rules hold for the paths of `include`, `embed`, static resources and external templates.

A module resolver maps a path to source text. A command-line tool reads a directory, a program can hold the files inside itself, and a compiler can resolve them while it builds. The result is the same in all three: the path rules do not depend on where the files are stored.

More rules for paths:

- A path that does not start with `./` or `../` is the error `GDX2106`, at the path. So is a path with an empty part, and a path that leaves the root of the project.
- The name of a file is its path from the root of the project, with `/` between its parts. Diagnostics, events and conformance cases use this name. [command-line.md](command-line.md) says what the root is for a command-line tool.
- A file is found by its name alone. Two names that reach one file through a symbolic link are two modules.
- A symbolic link is followed. The file that is opened must lie inside the root of the project once the links of its path and those of the path of the root were followed. A link that leads out of the root is the error `GDX2106`, at the path.
- A file that cannot be found or read is the error `GDX2101`, at the path.
- A file that exceeds the size of a file of a project, or that makes all files of the project together exceed their size, is the error `GDX2107`, at the path ([portability.md](portability.md), section 18). A file that several names reach counts once in the sum.
- A module can be imported under several aliases and by several files. It is loaded once.
- The name of a file decides its form. A file whose name ends in `.yaml`, `.yml` or `.json` is read in the YAML form ([yaml.md](yaml.md)), every other file as GDX. A project can hold files of both forms.

The files of a project are the entry file and every file that it reaches through `import`, and through `include`, `embed` and `fill ... with` when they name a path. A file that nothing reaches is not checked.

These references cannot form a cycle. A file that reaches itself, directly or through other files, is the error `GDX2008`. Every reference that is part of the cycle has this error, at its path. A module therefore never invokes itself, also not through other modules.

The stages apply to the project as a whole. If one of its files has an error of syntax, no file gets a diagnostic of the check.

## 13.3. Direct invocation

```gdx
import "./retention.gdx" as retention

retention "/opt/releases":
    keep: 5

    using:
        h: remote
```

A direct invocation is valid when:

1. The target resolves to an imported scenario module.
2. The target has an executable entry point.
3. Its required inputs can be satisfied.
4. Its required resources can be supplied.
5. It has no unresolved mandatory slots.

## 13.4. Equivalence with include

The following:

```gdx
retention "/opt/releases" as cleanup:
    keep: 5

    using:
        h: remote
```

is semantically equivalent to:

```gdx
include retention as cleanup:
    dir: "/opt/releases"
    keep: 5

    using:
        h: remote
```

The designated primary parameter determines the positional binding.

The two forms have identical:

- Argument resolution.
- Default application.
- Resource bindings.
- Execution scope.
- Error propagation.
- Output validation.
- Debugger visibility.
- Handler ownership.

## 13.5. Invocation of modules without primary parameters

```gdx
import "./migrate.gdx" as migrate

migrate:
    database: "application"
    version: release

    using:
        connection: db
```

A positional argument is prohibited if the module declares no primary parameter.

## 13.6. Calling a module without arguments

```gdx
import "./health-check.gdx" as healthCheck

healthCheck
```

This is valid when every data parameter has a default and no additional resource bindings are required.

## 13.7. Module results

### `version.gdx`

```gdx
exec ["git", "rev-parse", "HEAD"] as git

output: trim(git.stdout)
```

### `main.gdx`

```gdx
import "./version.gdx" as version

version as current

message "Revision: $(current.output)"
```

The result of an invocation includes the common operation result and the module's declared output.

Internal operation results remain private.

## 13.8. Named output records

### `inspect.gdx`

```gdx
primary param directory: string

session target: ssh

target.list directory as listing:
    kind: "file"

outputs:
    count: len(listing.output)
    files: listing.output
```

### Invocation

```gdx
import "./inspect.gdx" as inspect

inspect "/opt/releases" as snapshot:
    using:
        target: remote

message "Found $(snapshot.output.count) files"
```

## 13.9. Definition-only modules

```gdx
import "./types.gdx" as types
```

```gdx
param server: types.Server
```

If `types.gdx` contains only declarations, the following is invalid.

```gdx
types
```

The compiler reports that the module has no scenario entry point.

## 13.10. Name resolution

An invocation head is parsed before the target kind is known.

```gdx
exec ["go", "version"]

retention "/opt/releases"

remote.exec ["uname", "-a"]

inventory.servers "production"
```

Resolution follows the declared symbol table.

| Invocation head | Resolution |
|---|---|
| `exec` | Registered unqualified operation |
| `retention` | Imported scenario entry point |
| `remote.exec` | Operation provided by the bound session |
| `remote.systemd.service` | Extension command that is applied to the bound session |
| `inventory.servers` | Registered extension operation |

The first name of the head decides. If it is a session, the rest of the head names an operation of the type of the session, or of an interface that the type implements, or a command whose receiver is that type or interface (section 25.8).

The compiler must reject conflicts between:

- Imported module aliases.
- Extension namespace aliases.
- Session bindings.
- Unqualified command names in scope.
- Reserved statement introducers.

Resolution never depends on registration order, the number of supplied arguments or inferred argument types.

Explicit aliases resolve otherwise conflicting names.

```gdx
import "./http.gdx" as deployHttp
extension "godexer/http" as http
```

## 13.11. Commands and functions

Command invocation and function invocation use separate syntax.

```gdx
retention directory
```

```gdx
trim(value)
```

A command head must be separated from its primary argument by whitespace.

```gdx
retention(dir)     # Invalid command invocation

retention (dir)    # Valid parenthesized primary argument
```

Scenario modules cannot be invoked inside expressions.

```gdx
values:
    result: retention(directory)
```

The preceding declaration is invalid.

## 13.12. Module invocation policies

A module invocation may declare an outer execution policy.

```gdx
retention directory:
    using:
        h: remote

    policy:
        timeout: 5m
        allowFail: true
```

The invocation policy governs the complete module call.

It does not implicitly modify the policies of individual internal operations.

Automatic replay of an entire scenario is prohibited unless the module explicitly supports safe replay or reconciliation.

A resumed run is not such a replay. A person asks for it, and the steps that the earlier run finished are taken from its record. A module starts again from its first step only where [resume.md](resume.md), section 5.2, says so.

## 13.13. What a module exports

Through its alias, an importing file can use these parts of a module.

| Export | Written as | Used |
|---|---|---|
| A declared type | `x.Server`, `x.Page[int]` | Where a type stands |
| A generated type | `x.Args`, `x.Params`, `x.Output` | Where a type stands |
| A template | `render(x.greeting, name)` | As the first argument of `render` |
| A trait | `use x.retry` | After `use` |
| The scenario | `x "/opt/releases"`, `include x` | As an invocation |

Nothing else is exported: no parameter, value, result, resource, handler, session or secret, and no alias that the module declares. `a.b.Server` does not reach a module `b` that `a` imports; it is the error `GDX2005`, at `b`.

Every declaration of these kinds at the top of a file is exported. There are no private declarations.

A module can be imported for its declarations alone. An import runs nothing, and an alias that is never used is not an error.

Inside a module, its generated types `Args` and `Params` have these names. A module cannot declare a type with the name `Args`, `Params` or `Output` (`GDX2006`).

- `Args` and `Params` can be used inside their module like other types. A use that makes a type contain itself, such as `param a: Args`, is the cycle of section 4.5: `GDX2008`, at the name of the first declaration in the source that is part of the cycle.
- `Output` cannot be used inside its own module, because its type is known only after the last step. The name there is the error `GDX2009`. Other modules write `x.Output`.
- `Output` exists only if the module declares an output. Without one, `x.Output` is the error `GDX2005`.

The alias of a module is not a value. An alias where a value is needed, as in `message retention` or in an expression that starts with `x.Args`, is the error `GDX2009`, at the alias.

The fields of `Args` and `Params` have the order in which the parameters are declared. A parameter with a default is an optional field of `Args`.

## 13.14. The result of a module invocation

The result of a module invocation is a record with the common fields of [operations.md](operations.md), section 1.1, and no others.

| Field | Value |
|---|---|
| `status` | `"success"` if every step of the module succeeded or was skipped, and its output could be evaluated. `"skipped"` if the guard of the invocation was false. `"failed"` otherwise |
| `outcome` | `"completed"` after a success. After a failure: `"notStarted"` if no operation in the module has another outcome than `"notStarted"`, `"unknown"` if the operation that failed has this outcome, `"completed"` otherwise |
| `changed` | The aggregate of section 16.3 over all operations that ran in the module, also in the modules that it invokes |
| `attempts` | 1 if the module was entered, 0 otherwise |
| `error` | The error of the step that failed, unchanged; null otherwise |
| `output` | The output of the module. The field exists only if the module declares an output, or the invocation does |

A module whose only step is an `exec` of a program that is not found therefore has the outcome `"notStarted"`: nothing happened on any machine. A module that fails before its first operation, or whose arguments cannot be bound, has it too.

A module is entered when the guard of the invocation is true and its arguments are bound. The steps of an invocation happen in this order:

1. The guard and then the description are evaluated, in the scope of the caller.
2. The arguments are evaluated in the order of the source, then the source of `forward`, in the scope of the caller.
3. The defaults of the parameters that are not bound are evaluated in the scope of the module: in the order of their declaration, each after the parameters that it reads.
4. The steps of the module run. The first failure ends the module.
5. The output of the module is evaluated, in the scope of the module.
6. `output` or `outputs` of the invocation is evaluated, in the scope of the caller.

| What fails | Result | Position of the error |
|---|---|---|
| The guard, the description or an argument | `failed`, `notStarted`, 0 attempts | The expression, in the file of the caller |
| A default | `failed`, `notStarted`, 0 attempts | The expression of the default, in the file of the module |
| A step of the module | `failed`, with the outcome of the table above | The place of that failure, in the file of the module |
| The output of the module, or of the invocation | `failed`, `completed` | The expression, in the file where it stands |

A failure inside a module is a failure of the invocation. Without a policy that says otherwise, it ends the run of the caller too. `fail` in a module fails the invocation with `GDX5001` and its text.

The error of a run names the file and the position where the failure happened. It also lists the invocations that led there, from the innermost to the entry file. The position of an invocation is its first word.

## 13.15. Properties of a module invocation

| Property | Meaning on a module invocation |
|---|---|
| `when` | Evaluated first. If it is false, the invocation is skipped: nothing of the module is evaluated, also no default |
| `description` | Describes the invocation as a whole (section 12.8). The steps inside the module have their own descriptions |
| `as` | Binds the result of section 13.14 in the scope of the caller |
| `output`, `outputs` | Evaluated after the module succeeded. `result` is the result of the invocation, and `result.output` is the output of the module. They replace the output of the result |
| Arguments | Bound by the rules of sections 12.9 and 18.7 |

`include x:` and the direct form `x:` are the same invocation (section 13.4). `include "./x.gdx":` invokes the module without giving it an alias.

A module invocation is a frame of its own in the events of a run. It has a start and an end, and the frames of its steps lie inside it.

---

# 14. Conditional execution and iteration

## 14.1. Conditional operations

```gdx
exec ["install-nginx"] as install:
    when: not installed
```

The guard is evaluated before operation arguments and resource acquisition.

When false:

- No operation is performed.
- Ordinary operation arguments are not evaluated.
- No retry is attempted.
- A named operation receives a skipped result.
- Notifications and failure hooks are suppressed.

All expressions remain subject to static checking.

## 14.2. Repeated commands

Any ordinary operation may declare `each`.

```gdx
message "Deploying to $server":
    each: server in servers
```

```gdx
h.file entry.path:
    each: entry in obsolete
    state: "absent"
```

The iteration variable is visible throughout the operation, including its primary argument.

The textual position of `each` does not affect visibility.

## 14.3. Repeated modules

```gdx
retention directory:
    each: directory in directories

    keep: 10

    using:
        h: remote
```

Repeated explicit includes are also supported.

```gdx
include "./deploy.gdx":
    each: server in servers

    host: server.host
    release: release
```

## 14.4. Filtering

```gdx
h.file entry.path:
    each: entry in files.output
    when: entry.kind == "file"
    state: "absent"
```

## 14.5. Iteration over pipelines

```gdx
h.file entry.path:
    each: entry in files.output
        |> sortBy("name")
        |> reverse
        |> drop(keep)

    state: "absent"
```

The collection expression is evaluated once.

## 14.6. Index and key bindings

```gdx
message "$(index + 1): $server":
    each: index, server in servers
```

```gdx
message "$key = $value":
    each: key, value in labels
```

The first binding represents a zero-based list index or map key.

The second binding represents the element.

A single binding represents the value.

## 14.7. Execution order

A repeated operation is evaluated in this order:

1. Resolve the operation declaration.
2. Evaluate the collection and scheduling limits in the enclosing scope.
3. Establish an independent iteration scope.
4. Bind the element and optional index.
5. Evaluate the iteration guard.
6. Resolve operation arguments, traits and resource bindings.
7. Execute the operation.
8. Publish the iteration result.
9. Aggregate results.

## 14.8. Repeated operation results

```gdx
h.file entry.path as removed:
    each: entry in obsolete
    state: "absent"

    outputs:
        path: entry.path
        changed: result.changed
```

```gdx
message "Processed $(len(removed.items)) files"
```

The alias belongs to the aggregate result and is visible after the repeated operation.

Each iteration's output is computed independently.

The aggregate exposes:

| Field | Meaning |
|---|---|
| `items` | Successful iteration payloads in input order |
| `iterations` | Ordered execution metadata for all iterations |
| `changed` | Aggregate change state |
| `failed` | Whether an unhandled iteration failed |
| `skipped` | Whether the complete operation was skipped |
| `duration` | Total elapsed execution time |

Skipped iterations do not contribute payloads to `items`.

An empty input collection produces a successful empty aggregate.

The number of published items must not be interpreted as the number of actual state changes.

[execution.md](execution.md), section 5, defines repetition exactly: the order of work, the scheduling, and every field of the result. The result of a repeated step has `items` and `iterations` in the place of `output` and of the result fields of the contract.

## 14.9. Choosing steps with match

A `match` step runs the steps of one case. The cases follow the rules of section 8.9.

```gdx
import "./install-debian.gdx" as installDebian
import "./install-redhat.gdx" as installRedhat

param release: string

session target: host

target.facts as machine

match machine.output.os.id as install:
    "debian", "ubuntu":
        installDebian release as done:
            using:
                target: target

        output: done.output

    "rhel", "rocky", "almalinux":
        installRedhat release as done:
            using:
                target: target

        output: done.output

message "Installed $(install.output)"
```

Every module is imported with a static path, and every case is checked, whichever case a run takes. No path is computed while the program runs.

Rules:

- The subject is evaluated once, when execution reaches the step.
- The steps of the chosen case run in order. The other cases do not run and publish nothing.
- Without `else`, a subject that equals no pattern fails the step with the error `GDX4010`. The outcome is `notStarted`.
- Every case has its own scope. The names that it binds are private. Two cases can bind the same name.
- A case can end with `output` or `outputs`. The outputs of all cases must have a common type.
- The result of the step has the common result fields. `changed` and `failed` follow the rules of a group. `output` is the output of the chosen case. It is possibly missing if a case has no output.
- A `match` step has no guard, no repetition, no policy and no hooks of its own. A group around it provides a guard, repetition and hooks.
- In a plan, a subject that is not yet known makes every case a possible continuation.

When no case should apply for some values, write a guard instead:

```gdx
exec ["setenforce", "0"]:
    when: family == "redhat"
    description: "Switching SELinux to permissive mode"
```

---

# 15. Groups and concurrency

## 15.1. Groups

A group contains an execution sequence.

```gdx
group "Install application":
    when: not installed

    steps:
        exec ["install-app", release]
        exec ["systemctl", "enable", "app"]
        exec ["systemctl", "start", "app"]
```

A group establishes a lexical scope.

## 15.2. Repeated groups

```gdx
group "Deploy servers":
    each: server in servers

    steps:
        message "Deploying to $server"

        include "./deploy.gdx":
            host: server
            release: release
```

Each iteration establishes its own bindings and owned resources.

## 15.3. Group-local values

```gdx
group "Deploy":
    each: server in servers

    values:
        endpoint: "https://$(server.host)/health"

    steps:
        http.check endpoint as health:
            expect: 200

        values:
            status: health.statusCode

        message "Received $status"
```

Group-level values are evaluated after iteration binding and successful guard evaluation.

Sequential values inside `steps` may reference earlier results.

## 15.4. Concurrency

```gdx
group "Deploy":
    each: server in servers
    concurrency: 5

    steps:
        include "./deploy.gdx":
            host: server
```

`concurrency` must be a positive integer.

The default is `1`.

The limit applies to complete iterations, including child calls, handlers and cleanup.

Repeated single operations use identical scheduling semantics.

```gdx
h.file entry.path:
    each: entry in obsolete
    concurrency: 5
    state: "absent"
```

For a single operation, `concurrency` requires `each`.

For a group without `each`, a concurrency limit greater than one permits independent child operations to run concurrently.

Sequential `values` blocks act as synchronization boundaries between concurrent operation batches.

Operations in the same concurrent batch cannot depend on one another's results.

[execution.md](execution.md), section 6, defines groups exactly, with the batches of a group whose steps run at the same time.

## 15.5. Failure limits

```gdx
group "Rolling deployment":
    each: server in servers
    concurrency: 3
    maxFailures: 1

    steps:
        include "./deploy.gdx":
            host: server
```

When the failure threshold is reached:

- No additional work is scheduled.
- Running work may finish unless cancellation is requested.
- The aggregate reports failure.
- Completed results remain available for diagnostics.

The default threshold is one unhandled failure.

`maxFailures` affects scheduling. It does not convert failed operations into successful ones.

## 15.6. Group outputs

```gdx
group "Check servers" as checks:
    each: server in servers
    concurrency: 10

    steps:
        http.check "https://$server/health" as health:
            expect: 200

            policy:
                allowFail: true

    outputs:
        host: server
        healthy: health.succeeded
```

A repeated group publishes its successful iteration outputs in input order.

`checks.items` is the resulting collection.

Iteration-local bindings remain private.

## 15.7. Semantic equivalence

The following operation:

```gdx
h.file entry.path:
    each: entry in obsolete
    concurrency: 3
    state: "absent"
```

is equivalent to a group containing one operation with the same iteration, scheduling and result semantics.

The implementation may normalize both constructs into a common execution representation.

## 15.8. Batches

`concurrency` is a sliding window: a new iteration starts as soon as one has finished. Work in batches, with a check after every batch, iterates over the batches that `chunk` makes.

```gdx
param servers: list[string]

group "Rolling update":
    each: batch in chunk(servers, 2)

    steps:
        group "Batch":
            each: server in batch
            concurrency: 2

            steps:
                include "./update.gdx":
                    host: server

        http.check "https://$(batch[0])/health":
            expect: 200
```

The outer group has the default concurrency of one, so the batches run one after another. A batch that fails stops the run before the next batch starts.

---

# 16. Results and output transformation

## 16.1. Common result fields

| Field | Type | Meaning |
|---|---|---|
| `status` | `Status` | `success`, `failed`, `skipped` |
| `outcome` | `Outcome` | `notStarted`, `completed`, `unknown` |
| `succeeded` | `bool` | Successful status |
| `failed` | `bool` | Failed status |
| `skipped` | `bool` | Skipped status |
| `changed` | `bool?` | Observed state change or unknown |
| `attempts` | `int` | Operation attempts performed |
| `duration` | `duration` | Elapsed execution time |
| `error` | `Error?` | Structured failure |
| `output` | Declared type | Published output, possibly missing |

The boolean status properties are derived from `status`.

[operations.md](operations.md), section 1, defines the result exactly: it is a record with these fields in this order, `Status` and `Outcome` are strings with the values above, and `Error` is a record with `code`, `name` and `message`.

## 16.2. Command-specific results

Process commands additionally expose optional fields.

| Field | Type |
|---|---|
| `stdout` | `string` |
| `stderr` | `string` |
| `exitCode` | `int?` |

HTTP commands may expose:

```gdx
response.statusCode
response.headers
response.body
```

Command-specific fields are defined by the registered schema.

A scenario invocation exposes its declared output and common result fields. Internal step results remain private.

## 16.3. Execution result semantics

| Situation | Status | Outcome | Exit code | Changed |
|---|---|---|---|---|
| Successful process | success | completed | `0` | Command-defined |
| Unaccepted exit code | failed | completed | Actual code | Command-defined |
| Process could not start | failed | notStarted | `null` | `false` |
| Connection lost after dispatch | failed | unknown | `null` | Unknown unless independently established |
| Guard false | skipped | notStarted | Missing | `false` |
| Output conversion failed | failed | completed | Preserved | Preserved |

For arbitrary process commands, `changed` defaults to unknown unless explicitly determined.

For read-only operations, `changed` is `false`.

Aggregate change status follows these rules:

1. `true` when any operation definitely changed state.
2. `null` when no definite change was observed and at least one effect is unknown.
3. `false` otherwise.

In a dry run, `changed` has one more state: the value that only a run can give ([dry-run.md](dry-run.md), section 5).

## 16.4. Accepted exit codes

```gdx
exec ["test", "-x", "/usr/sbin/nginx"] as check:
    okCodes: [0, 1]

exec ["install-nginx"]:
    when: check.exitCode == 1
```

Accepted exit codes apply only to confirmed process completion.

## 16.5. Single output

```gdx
exec ["nproc"] as cpu:
    output: parse[int](trim(result.stdout))
```

An optional type annotation may be supplied.

```gdx
exec ["nproc"] as cpu:
    output: int = parse[int](trim(result.stdout))
```

## 16.6. Multiple outputs

```gdx
exec ["git", "rev-parse", "HEAD"] as git:
    outputs:
        revision: trim(result.stdout)
        code: result.exitCode
```

`outputs` is syntactic sugar for a record-valued output.

`output` and `outputs` are mutually exclusive.

The value of `output` must be present: a possibly missing value is the error `GDX2303`. An entry of `outputs` can be possibly missing. Its field is then optional in the output record.

## 16.7. The result binding

`result` is available inside post-execution expressions and applicable hooks.

It refers to the current operation's original result.

```gdx
http.get endpoint as response:
    output: json.decode[ApplicationStatus](result.body)
```

The original operation-specific fields remain available.

```gdx
response.body
response.statusCode
response.output
```

## 16.8. Publication rules

Outputs are published atomically following successful evaluation and validation.

A failed or skipped operation has no published output.

Raw diagnostic fields may remain available after failure.

Access to optional results requires appropriate presence checks, fallback expressions or statically established execution guarantees.

## 16.9. Result fields in the checker

The result of an operation is a record. `output`, and the result fields that the contract marks as optional, are optional fields of it. All its other fields are always present.

The checker treats the optional fields of a result `x` as present in these places.

| Place | Present |
|---|---|
| A step that follows the operation in the same sequence, if the operation has no guard and does not allow failure | The optional fields of `x` |
| `output` and `outputs` of the operation itself | The optional fields of `result` |
| Where `x.succeeded` is known to be true (section 8.7) | The optional fields of `x` |

Everywhere else they are possibly missing. This holds after an operation with a guard: it may have been skipped.

A `values` block between two operations changes nothing. A step after it still follows the operation, and a value that the block binds to `x.stdout` is present if `x.stdout` is.

The types do not change with the presence. `exitCode` of a process stays an `int?`.

Where `x.failed` is known to be true, `x.error` is not null. No other test of a result narrows: `not x.failed`, `not x.skipped` and a comparison of `x.status` with a string tell nothing.

These two tests work on the name that `as` binds, and on `result`. A value that holds a copy of a result, as `y` after `values:` with `y: x`, is an ordinary record: `y.succeeded` narrows nothing, and `y.stdout is present` works as for every optional field.

A result has the field `output` only if its operation has an output (operations.md, section 1.1). Reading `output` of another result is the error `GDX2002`.

[execution.md](execution.md), section 9, extends these rules to groups, module invocations, `match` steps, repeated steps and hooks.

---

# 17. Type conversion and external data

## 17.1. Conversion operations

| Operation | Purpose |
|---|---|
| `parse[T](text)` | Parse textual representation |
| `convert[T](value)` | Convert compatible typed data |
| `bind[T](value)` | Validate and construct a typed record |
| `json.decode[T](value)` | Decode JSON |
| `yaml.decode[T](value)` | Decode YAML |
| `json(value)` | Serialize JSON |
| `yaml(value)` | Serialize YAML |

## 17.2. Text parsing

```gdx
values:
    port: parse[int]("8080")
    interval: parse[duration]("30s")
    enabled: parse[bool]("true")
    ratio: parse[float]("0.75")
```

Parsing is strict.

| Target | Accepted text | Examples |
|---|---|---|
| `int` | Decimal digits with an optional `-` | `8080`, `-1`, `007` |
| `float` | A decimal number with an optional `-`, fraction and exponent | `0.75`, `3`, `1e-3` |
| `bool` | `true` or `false` | `true` |
| `duration` | The form of a duration literal with an optional `-` | `30s`, `1h30m`, `-1.5s` |
| `datetime` | RFC 3339 with `T`, and with `Z` or a numeric offset | `2026-03-01T12:00:00+01:00` |
| `string` | Any text | |

Nothing else is accepted: no white space around the value, no `+`, no digit separators, no other spelling of a truth value. Text that does not fit is the error `GDX4006`. Section 10 of [portability.md](portability.md) gives the exact grammar for each type.

Whitespace normalization is explicit.

```gdx
exec ["appctl", "port"] as probe

values:
    port: probe.stdout
        |> trim
        |> parse[int]
```

## 17.3. Typed conversion

```gdx
convert[float](42)
convert[string](8080)
convert[int](42.0)
```

Lossy conversion is prohibited.

```gdx
convert[int](42.7)    # Error
```

`convert` never reads text as a number; that is the task of `parse`. These conversions exist:

| From | To | Condition |
|---|---|---|
| `int` | `float` | The float has exactly the value of the integer |
| `float` | `int` | The float has no fraction and is in the range of `int` |
| Any scalar type | `string` | Always; the text form of section 10.4 |
| `string` | `bytes` | Always; the UTF-8 encoding |
| `bytes` | `string` | The bytes are valid UTF-8 |
| `T?` | `T` | The value is not null |
| `any` | `T` | The value has the type `T`, or converts to it by a rule of this table |
| `list[A]`, `map[A]` | `list[B]`, `map[B]` | Every element converts from `A` to `B` |
| `T` | `T`, `T?` or `any` | Always |

A pair that is not in the table is the error `GDX2301`. A value that does not meet the condition is the error `GDX4006`.

`bind[T]` builds a value of a record type, or of a type that contains records, from data that is already decoded: a value of the type `any`, a map, or another record. It follows the rules of `json.decode[T]`: it applies the defaults of missing fields, and it rejects unknown fields, missing required fields and values of a wrong type with the error `GDX6103`.

## 17.4. External document decoding

```gdx
type Server:
    name: string
    address: string
    enabled: bool = true
```

```gdx
http.get inventoryUrl as inventory:
    expect: 200

    output: json.decode[list[Server]](
        result.body,
        at: "/data/servers",
    )
```

The optional `at` argument selects a subtree using JSON Pointer semantics.

The selected subtree is validated against the declared target type.

## 17.5. Binding external data to scenario contracts

```gdx
import "./deploy.gdx" as deploy

http.get configUrl as config:
    output: json.decode[deploy.Args](result.body)

deploy:
    forward config.output
```

The scenario input contract is also the schema of the decoded document.

## 17.6. Partial configuration

```gdx
http.get configUrl as config:
    output: json.decode[partial[deploy.Args]](result.body)
```

```gdx
deploy:
    forward config.output

    servers: servers
    release: release
```

The complete receiving contract is validated before invocation.

If required fields may be absent, the caller must supply them explicitly or construct and validate a complete record before invoking the scenario.

## 17.7. Conversion errors

Malformed data, incorrect field types and invalid conversions produce structured errors.

```gdx
parse[int]("invalid") ?? 8080
```

The preceding expression fails.

The fallback operator cannot hide conversion errors.

## 17.8. Extracting values from text

The output of a command is text. Regular expressions extract values from it.

```gdx
exec ["nginx", "-v"] as probe:
    readOnly: true

    policy:
        allowFail: true

values:
    found: regex.find(probe.stderr ?? "", 'nginx/([0-9]+\.[0-9]+\.[0-9]+)')
    installed: found[1] if found is present else ""
    outdated: installed == "" or version.lt(installed, "1.26.0")
```

| Function | Result |
|---|---|
| `regex.matches(text, pattern)` | Whether the pattern matches somewhere in the text |
| `regex.find(text, pattern)` | The first match as a list: the whole match, then one element for every group. Missing if there is no match |
| `regex.findAll(text, pattern)` | All matches, each as for `regex.find` |
| `regex.replace(text, pattern, replacement)` | The text with every match replaced; `$1` in the replacement inserts a group |
| `regex.split(text, pattern)` | The parts of the text between the matches |
| `regex.escape(text)` | A pattern that matches the text literally |

The syntax is a fixed subset of the RE2 syntax, with the same meaning in every implementation. It has no backreferences and no lookaround. `\d`, `\w`, `\s` and `\b` cover ASCII only. Section 14 of [portability.md](portability.md) defines the syntax and the matching rules.

A pattern is best written as a literal string in single quotes, where a backslash has no other meaning. The checker validates a pattern that is a constant (`GDX2310`). A pattern that is computed is validated when it is used (`GDX4011`).

A document in JSON or YAML is decoded, not matched (section 17.4).

---

# 18. Includes and argument forwarding

## 18.1. Isolated invocation

```gdx
include "./deploy.gdx" as deployment:
    host: "web01"
    release: release
```

The child receives explicitly bound arguments and resources.

It does not capture the caller's lexical scope.

## 18.2. Forwarding resolved parameters

```gdx
deploy:
    forward params
    host: "web01"
```

Matching declared parameter names are forwarded from the caller's resolved parameters.

Unrelated source fields are excluded.

## 18.3. Forwarding supplied arguments

```gdx
deploy:
    forward args
    host: "web01"
```

Only supplied values are forwarded.

The child applies its own defaults to omitted arguments.

## 18.4. Selective forwarding

```gdx
deploy:
    forward params only [
        release,
        environment,
        timeout,
    ]

    host: server
```

Exclusion is also supported.

```gdx
deploy:
    forward params except [timeout]

    host: server
```

Filter names are checked against the source contract.

## 18.5. Forwarding records

```gdx
database:
    forward configuration.database
```

The source must be a record with a known schema.

## 18.6. Passing a context as a nested object

```gdx
audit:
    deployment: params
    event: "started"
```

The child declares:

```gdx
param deployment: Deployment
param event: string
```

## 18.7. Binding precedence

For each receiving parameter:

1. Use its explicit positional or named binding when supplied.
2. Otherwise, select its forwarded value.
3. Apply the receiving default if the selected value is missing.
4. Report an error if a required value remains missing.
5. Validate its type.

An explicit null blocks default application.

An explicit binding evaluating to missing suppresses automatic forwarding of the same name.

Only one `forward` directive is permitted per binding operation.

Forwarding is shallow.

The checker applies these rules to `forward`, in an invocation and in a typed construction:

- The source is a record with a known type. Another source is the error `GDX2205`, at the source.
- A field of the source that the receiver does not declare is not forwarded. This is not an error.
- A name in `only` or `except` must be a field of the source (`GDX2205`, at the name). A name in `only` must also be a parameter or a field of the receiver (`GDX2202`, at the name).
- The type of a forwarded field must be assignable to the type of its receiver (`GDX2301`, at the source).
- A forwarded field that is possibly missing leaves its receiver unbound, and the default applies. If the receiver is required, has no default and has no explicit binding, this is the error `GDX2303`, at the source.
- An explicit value that is possibly missing follows the same rule: the default applies, and for a required receiver without a default it is `GDX2303`, at the value.

The source of a `forward` has one of these types.

| Source | Type |
|---|---|
| `args` | The type `Args` of the forwarding module. A parameter with a default is an optional field, so it is possibly missing |
| `params` | The type `Params` of the forwarding module. Every field is present |
| A result field such as `x.output`, or another name | Its record type. A source that is possibly missing is the error `GDX2303`, at the source |

Types are compared by structure (section 4.10), also between modules. A field is forwarded to a parameter when its type is assignable to the type of the parameter, wherever the two types are declared. Two record types of different modules are the same type when each is assignable to the other: they have the same field names, the same optional fields, and field types that are the same by this rule. Their names, their modules and the order of their fields do not matter.

## 18.8. Example

Parent:

```gdx
param release: string
param timeout: duration = 2m
```

Child:

```gdx
primary param release: string
param timeout: duration = 30s
```

When the external caller supplies only `release`:

| Invocation | Child timeout |
|---|---|
| `deploy release` | `30s` |
| `forward args` | `30s` |
| `forward params` | `2m` |
| `forward params` and `timeout: 5m` | `5m` |
| Explicit `timeout: args.timeout` | `30s` |

## 18.9. Embedding parameter contracts

```gdx
import "./database.gdx" as database

params:
    embed database.Params
    application: string

database:
    forward args
```

Embedding a generated parameter contract imports its field declarations, defaults and documentation.

An ordinary value of type `database.Params` represents an already resolved record.

---

# 19. Embedding and slots

## 19.1. Declaring a slot

### `rolling.gdx`

```gdx
param hosts: list[string]

group "Rollout":
    each: host in hosts
    concurrency: 2

    steps:
        slot install as app:
            host: host

            returns:
                healthUrl: string

        http.check app.output.healthUrl:
            expect: 200
```

A slot declares:

- Its name.
- Values provided to the implementation.
- Optional resource bindings.
- An expected output contract.
- An optional default implementation.

## 19.2. Filling a slot

```gdx
param servers: list[string]
param release: string

embed "./rolling.gdx":
    hosts: servers

    fill install as target:
        exec ["deploy-web", target.host, release]

        outputs:
            healthUrl: "https://$(target.host)/health"
```

The embedded scenario controls iteration, scheduling and verification.

The supplied implementation controls installation.

## 19.3. Slot scope

A slot implementation has access to:

- Its definition-site lexical context.
- Its explicitly supplied slot input.
- Its own local results.
- Explicitly authorized resources.

It cannot access private bindings belonging to the embedded scenario.

## 19.4. Default implementations

```gdx
slot verify:
    host: server

    default:
        http.check "https://$server/health":
            expect: 200
```

An explicitly supplied implementation replaces the default.

A default implementation executes in the lexical context of the slot declaration.

## 19.5. Optional slots

```gdx
slot beforeInstall:
    optional: true
    host: server
```

An unfilled optional slot produces a skipped result.

An optional slot cannot require unconditional outputs.

## 19.6. Binding an existing module

```gdx
import "./install.gdx" as install

embed "./rolling.gdx":
    hosts: servers

    fill install with install:
        release: release
```

The first `install` identifies the slot. The second identifies the imported module.

Slot input fields are matched against the selected module's declared parameters.

Additional arguments are supplied explicitly.

The selected module's output contract must satisfy the slot contract.

## 19.7. Validation

The checker rejects:

- Missing required implementations.
- Duplicate fills.
- Unknown slot names.
- Incompatible contracts.
- Private binding access.
- Cyclic expansion.
- Replacement of arbitrary internal operations.

## 19.8. Invocation model

`include`, `embed` and command-style module invocation share the same underlying invocation mechanism.

Their differences concern source-level argument syntax and slot binding.

Each invocation preserves its own logical execution frame.

---

# 20. Traits and defaults

## 20.1. Traits

Traits are reusable declarative configuration fragments.

```gdx
trait retry:
    policy:
        attempts: 3
        delay: 5s
```

```gdx
exec ["build"]:
    use retry
```

## 20.2. Target restrictions

```gdx
trait remote for ssh.exec:
    user: "deploy"
    port: 22
```

A trait may target multiple compatible command contracts.

```gdx
trait remote for ssh.exec, ssh.writefile:
    user: "deploy"
```

A session-bound operation is checked against its underlying declared operation type.

## 20.3. Parameterized traits

```gdx
trait retry:
    param count: int = 3
    param interval: duration = 5s

    policy:
        attempts: count
        delay: interval
```

```gdx
http.check endpoint:
    use retry:
        count: 10
        interval: 2s

    expect: 200
```

Trait arguments are evaluated at the application site.

Trait bodies resolve names at the definition site.

## 20.4. Composition

```gdx
trait longRunning:
    policy:
        timeout: 10m

trait reliable:
    use retry
    use longRunning
```

Trait dependency cycles are rejected.

## 20.5. Defaults

```gdx
defaults:
    timeout: 30s
    attempts: 3
```

Command-specific defaults may additionally contain command arguments.

```gdx
defaults for ssh.exec:
    user: "deploy"

    policy:
        timeout: 1m
```

Group defaults apply to descendant operations within the same scenario invocation.

Defaults stop at scenario invocation boundaries.

## 20.6. Precedence

Configuration is resolved in ascending priority.

1. Command schema defaults.
2. Scenario defaults.
3. Enclosing group defaults, from outermost to innermost.
4. Applied traits.
5. Explicit local properties.

Command-specific defaults take precedence over general defaults within a single scope.

## 20.7. Merge rules

| Situation | Result |
|---|---|
| Distinct record paths | Combined |
| Same property from two traits | Conflict |
| Explicit property over trait | Local property wins |
| Trait property over default | Trait property wins |
| Missing property | No contribution |
| Explicit null | Overrides lower-priority values |
| List | Entire value replaced |
| Computed map | Entire value replaced |
| Literal nested configuration | Merged by field path |

Trait application order does not resolve conflicts.

```gdx
http.get endpoint:
    use fast
    use reliable

    policy:
        timeout: 30s
```

A potentially missing local property cannot resolve a static conflict.

## 20.8. Restrictions

Traits cannot introduce executable operations, hidden resource acquisition, arbitrary control flow or new caller-visible bindings.

They cannot provide a primary argument implicitly when doing so would conflict with an explicit invocation.

A trait targeting an imported scenario is checked against its public argument contract.

---

# 21. Execution policies

```gdx
exec ["go", "test", "./..."] as tests:
    description: "Run application tests"

    policy:
        timeout: 5m
        attempts: 3
        delay: 5s
        backoff: "exponential"
        maxDelay: 30s
        recovery: "fail"
```

## 21.1. Standard policies

| Property | Type | Default |
|---|---|---|
| `timeout` | `duration?` | Inherited |
| `attempts` | `int` | `1` |
| `delay` | `duration` | `0s` |
| `backoff` | `string` | `"constant"` |
| `maxDelay` | `duration?` | No additional cap |
| `allowFail` | `bool` | `false` |
| `recovery` | `string` | `"fail"` |
| `retryOn` | `list[string]` | Eligible execution failures |
| `changedWhen` | `bool` | Command-defined |
| `failedWhen` | `bool` | Command-defined |

`attempts` includes the initial attempt.

Negative retry delays and non-positive attempt counts are invalid.

The description of an operation is not a policy. It is a property of the operation (section 12.8).

[execution.md](execution.md), section 3, defines the policies exactly: their limits, the tries and the waits between them, the categories of `retryOn`, the conditions, tolerated failure and the deadline. `policy` belongs to an operation and to a module invocation; a module invocation can have `timeout` and `allowFail` only.

## 21.2. Timeout

The effective deadline is the earliest applicable deadline from the root invocation, enclosing scopes and operation policy.

The deadline covers acquisition, execution, retry delays and output transformation.

## 21.3. Retries

Retry counters belong to individual executions.

A retry never modifies the loaded program.

Standard retry categories include:

- `connection`
- `execution`
- `timeout`
- `decode`

Input validation and configuration errors are never retryable.

Output conversion failure cannot automatically replay an external operation without an explicit compatible recovery policy.

## 21.4. Failure tolerance

```gdx
exec ["optional-check"] as check:
    policy:
        allowFail: true

message "Optional check failed":
    when: check.failed
```

The operation retains its actual failure status.

## 21.5. Post-execution conditions

```gdx
exec ["appctl", "update"] as update:
    policy:
        changedWhen: result.stdout == "updated"
        failedWhen: result.exitCode == 2
```

These expressions have access to `result`.

They cannot convert missing execution evidence or an unknown transport outcome into a confirmed success.

---

# 22. Declarative templates

Templates are pure, typed transformations producing text or structured data.

## 22.1. Text templates

```gdx
template greeting:
    param name: string

    text: f|
        Hello, $name!
        Welcome to the application.
```

```gdx
message render(greeting, "John")
```

Named arguments are supported.

```gdx
message render(greeting, name: "John")
```

The first argument of `render` is the name of a template, not a value: a name, or `alias.name` for a template of an imported module. It is looked up among the templates (section 28.8), so a value with the same name is not found there.

| Error | Code | Position |
|---|---|---|
| The call has no argument, or its first argument is a named one | `GDX2203` | The name `render` |
| The first argument is no name: a string, a call or another expression | `GDX2001` | The argument |
| The name cannot be resolved | `GDX2001` | The first part that cannot be resolved: the name if the file has no such template, the alias if it is not the alias of a module, the name after the dot if the module has no such template |
| `render` is a stage of a pipeline | `GDX2302` | The name `render` |
| `render` has type arguments | `GDX2305` | The first type argument |

An extension has no templates.

The other arguments bind to the parameters of the template, by position in the order of their declaration, or by name. The errors are those of every call: `GDX2201`, `GDX2202`, `GDX2203` and `GDX2204`. The result has the type of the template (section 22.5).

## 22.2. Fragment insertion

```gdx
template backend:
    param name: string
    param nodes: list[Node]

    values:
        members: collect
            each: node in nodes
            when: node.enabled
            item: "server $(node.name) $(node.address) check"

    text: f|
        backend $name
            balance roundrobin
            $[members]
```

Fragment insertion rules:

- The expression must produce `list[string]` or name a section (`GDX2301`).
- The insertion must occupy an entire logical line (`GDX1005`).
- The insertion's indentation is applied to every nonempty inserted line.
- An empty collection removes the insertion line.
- One terminal line feed per fragment is consumed before joining.
- The default fragment separator is one line feed.
- Inserted contents are never evaluated recursively.

The steps in their order: one line feed at the end of every text is removed, the texts are joined with the separator, the result is split into lines, and every line that is not empty gets the indentation. The line feed after the insertion stays. If the collection is empty, the insertion disappears together with the line feed after it, or with the line feed before it if it is the last line of the text.

An empty text in the collection is a text: it gives an empty line.

Only spaces can stand before an insertion on its line. They are its indentation. Spaces after it are allowed and give nothing. In a folded literal (`f>`) the line of an insertion is never joined with the line before it or after it.

## 22.3. Sections

```gdx
template backend:
    param name: string
    param nodes: list[Node]

    section members:
        each: node in nodes
        when: node.enabled
        text: "server $(node.name) $(node.address) check"

    text: f|
        backend $name
            balance roundrobin
            $[members]
```

A section without `each` produces zero or one fragment.

```gdx
section proxyConfig:
    when: proxy has value

    text: f|
        proxy.enabled=true
        proxy.url=$proxy
```

Sections are shorthand for text collection construction with insertion metadata.

`when` of a section sees the names of its `each`, and it narrows for `text` as a guard does (section 8.7).

The name of a section is a value of the type `list[string]` in the values, the other sections and the body of the template: `len(members)` is the number of its texts. A parameter, a value and a section of one template cannot have the same name (`GDX2006`).

The separator of a section is used only where `$[...]` holds nothing but the name of the section. Parentheses around the name change nothing. `$[sort(members)]` joins with a line feed.

## 22.4. Separators

```gdx
section hosts:
    each: server in servers
    separator: "\n\n"

    text: f|-
        Host $(server.name)
            HostName $(server.address)
            User deploy
```

`separator` is a `string`. It can read what the template can read, but not the names of `each`. It is evaluated once each time that its section is evaluated, after the texts, also if no insertion uses it.

## 22.5. Structured transformations

```gdx
type Target:
    host: string
    port: int
    enabled: bool = true

type InventoryServer:
    ip: string
    port: string
    active: bool
```

```gdx
template normalizeServer returns Target:
    param source: InventoryServer

    data:
        host: source.ip
        port: parse[int](source.port)
        enabled: source.active
```

```gdx
values:
    targets: collect
        each: server in inventory
        item: render(normalizeServer, server)
```

A template has exactly one of `text`, `data` or `source`.

| Body | `returns` | Type of the result |
|---|---|---|
| `text`, `source` | None, or `string` | `string`. Another type after `returns` is the error `GDX2301`, at that type |
| `data` | A type | That type. The data is its expected type (section 4.11) and must fit it (`GDX2301`) |
| `data` | None | The type of the data. The data must have a type of its own (`GDX2307`) and must be present (`GDX2303`) |

Structured templates preserve presence and nullability.

## 22.6. External templates

```gdx
template upstream:
    param name: string
    param servers: list[Server]

    section members:
        each: server in servers
        when: server.enabled
        text: "server $(server.address);"

    source: "./upstream.conf.gdxt"
```

External file:

```nginx
upstream $name {
    least_conn;

    $[members]

    keepalive 32;
}
```

External templates are statically resolved and checked with their declaring module.

The whole file is the text of the template, with the interpolations and insertions of an `f|` literal: `$$` is a dollar sign, and a backslash has no special meaning. An error in the file is reported at its place in this file.

- The file must be valid text, as a scenario must (`GDX1001`). A byte order mark at its start is the error `GDX1007`.
- Every line break becomes one line feed.
- No margin is removed, and nothing is added or removed at the end. A file that ends with a line feed gives a text that ends with one. A file that does not gives a text that does not.
- A file is read only if a template names it.

## 22.7. Restrictions

Templates may use pure functions, static resources, collections and other templates.

They cannot perform runtime I/O, execute scenarios, acquire sessions, retrieve new credentials or evaluate dynamically generated source.

Recursive template dependencies are prohibited (`GDX2008`).

A template is closed: its result depends on its arguments and on static resources only. This is why a template of an imported module can be rendered without an invocation of that module, and why a test needs nothing but an input.

| Name inside a template | Meaning |
|---|---|
| A parameter, a value or a section of the template | Visible |
| `resources` | The resources of the file that declares the template |
| A parameter, a value, a result, a secret or a session of the module; `args`, `params`, `result` | The error `GDX2009` |
| A type, a function, a template; the alias of an import before one of them | As everywhere in the file |

So a template can give a parameter the name that a parameter of the module has.

The default of a parameter of a template sees the other parameters of the template and `resources`. A value or a section of the template in a default is the error `GDX2009`, as in a module (section 6.3). Defaults that read each other in a cycle are the error `GDX2008`.

The values and the sections of a template can use each other in any order, but not in a cycle (`GDX2008`).

A template is evaluated each time that `render` is evaluated, in these steps:

1. The arguments, in the order of the source, in the scope of the caller.
2. The defaults of the parameters that were not given: in the order of their declaration, each after the parameters that it reads.
3. The values and the sections: in the order of the source, each after those that it reads. All of them are evaluated, also one that nothing reads. A section gives its texts and then its separator.
4. The body.

An error inside a template has its position in the template. The call of `render` is listed among the invocations that led there (section 13.14), with the position of the name `render`.

A call of `render` is not a constant expression (section 8.10). Its result has the highest level of its arguments ([secrets.md](secrets.md), section 2).

## 22.8. Template tests

```gdx
template greeting:
    param name: string
    text: "Hello, $name!"

test "Basic greeting":
    template: greeting

    input:
        name: "Ada"

    expect: "Hello, Ada!"
```

Template tests compare exact text or typed data.

`input` is a block with the parameters of the template by name. Another value is the error `GDX2301`, at the value. A parameter with a default can be left out, and so can `input` if every parameter has a default. A required parameter that is not given is the error `GDX2203`, at the name of the template. `expect` has the type of the result as its expected type. Both can use `resources`, and like a template they do not see the names of the module.

The result and the expected value are compared as `==` compares them. A test whose template or expected value cannot be evaluated has failed.

Two tests of one file cannot have the same name (`GDX2006`, at the second name).

The check of a module checks its tests, but does not run them. A run of the module does not run them either, and a compiled program does not contain them. A tool has its own command for tests ([command-line.md](command-line.md)).

---

# 23. Static resources

```gdx
resources:
    startupScript: text "./scripts/start.sh"
    application: bytes "./dist/application"
    certificate: bytes "./certificates/server.crt"
```

```gdx
writefile "/usr/local/bin/start":
    content: resources.startupScript
    permissions: 0o755
```

`resources` is a record with a field for every declared file: a `string` for `text`, `bytes` for `bytes`. A module sees its own resources only. Parameters, templates and steps can use them.

Resources are resolved during program loading or compilation. The path follows the rules of section 13.2. A file that cannot be read is the error `GDX2101`, at the path.

Text resources use UTF-8. The text is the content of the file with nothing changed: it keeps its line breaks as they are, and a byte order mark if the file has one. A file that is not valid UTF-8 is the error `GDX1001`, at the path.

Binary resources preserve the original byte sequence.

A resource is not a constant expression, so nothing that depends on its content is evaluated by the check.

Compiled artifacts may contain declared static resources.

Secret values must never be embedded automatically as static resources.

---

# 24. Secrets

## 24.1. Declarations

```gdx
secret registryToken: string
secret deployKey: ssh.identity
secret databasePassword: string
```

The execution environment supplies secret providers.

Example binding configuration:

```yaml
secrets:
  registryToken:
    env: REGISTRY_TOKEN

  deployKey:
    file: keys/deploy
```

[secrets.md](secrets.md) defines sensitive values exactly: the type of a secret, the level of every expression, the class of every sink, the position of `GDX2401`, redaction, and the sources from which a command-line tool takes secrets.

## 24.2. Sensitivity propagation

```gdx
http.get endpoint:
    headers:
        Authorization: "Bearer $registryToken"
```

The interpolated authorization header remains sensitive.

```gdx
message "Token: $registryToken"
```

The preceding operation is invalid because the destination is public.

Sensitivity propagates through expressions, pipeline stages, collections, templates and output transformations.

It does not propagate through an operation. The result of an operation is public unless its contract or the property `sensitive` says otherwise (secrets.md, section 3).

## 24.3. Sensitive results

```gdx
exec ["generate-token"] as generated:
    sensitive: ["stdout"]

    output: trim(result.stdout)
```

The derived output remains sensitive.

An entire operation may be marked sensitive.

```gdx
exec ["generate-credentials"] as credentials:
    sensitive: true

    output: json.decode[DatabaseCredentials](result.stdout)
```

`sensitive` is a structural property of a command and of a module invocation (section 12.5). It is not an argument of the operation.

- The value is `true`, `false`, or a list of strings that name fields of the result. It must be a constant (`GDX2208`). A value of another type is the error `GDX2301`.
- `true` marks every field of the result, including `output`.
- A name in the list that is not a field of the result is the error `GDX2002`, at the name.
- A marked field is sensitive wherever it is read, also through `result`.

An argument of an extension that is named `sensitive` is supplied through `args`.

## 24.4. Protected sinks

```gdx
exec ["registry-cli", "login", "--password-stdin"]:
    stdin: registryToken
```

Extensions identify arguments that support sensitive values.

Process command-line arguments and public diagnostic messages reject sensitive data by default.

Every place that receives a value is a sink of one of three classes.

| Class | A sensitive value is | Examples |
|---|---|---|
| Protected | Accepted. The engine uses the value and never shows it | `stdin`, the values of `env`, HTTP headers, the `content` of a file, the credentials of a session |
| Exposing | Accepted only when the author marked it with `expose` | The arguments of a process, the insertions of a script |
| Public | Rejected | `message`, `description`, the name of a group, a path, a data parameter of a module |

The contract of an operation gives the class of each argument (section 30.12). An argument without a class is public. A sensitive value in the wrong sink is the error `GDX2401`.

### Secrets in process arguments

Some programs accept a password only as an argument. Other users of the same machine can then read it in the process list. The author accepts this explicitly:

```gdx
secret registryToken: string

exec ["registry-cli", "login", "--username", "deploy", "--password", expose(registryToken)]:
    description: "Logging in to the registry"
```

`expose(value)` returns its argument. It adds a mark for the checker and changes nothing else:

- The value stays sensitive. The engine redacts it in every output, and a public sink rejects it.
- An exposing sink accepts a sensitive value only if it has the mark.
- A value that is computed from marked values and public values has the mark: `expose("--password=$registryToken")` and `"--password=$(expose(registryToken))"` are both accepted.
- A value that is computed from any sensitive value without the mark does not have it.
- The mark does not pass through `using`, a parameter or an output. A module that receives a secret calls `expose` itself.

Where a program can read the secret from its standard input, from the environment or from a file, that way is safer and needs no mark.

A word of a command line is an argument of a process, and the same rules hold for it (section 12.10). An insertion of a script is an exposing sink too (section 12.11): the value reaches the shell privately, but the script usually passes it on to a program as an argument.

```gdx
exec "registry-cli login --username deploy --password $(expose(registryToken))"
```

### Environment variables and files

The values of `env` are a protected sink. The names of the variables are public.

A session provider passes a sensitive environment value privately. It never puts the value into a process argument or into the text of a command line, also not on a remote machine. If it cannot do so, the operation fails before it starts.

The `content` of a file is a protected sink:

- The engine does not show sensitive content in a diff, a plan or an event. It reports only that the content changes.
- The file has its final permissions from the moment it holds the content. It is never readable more widely in between, and neither is a temporary copy.
- If the content is sensitive and no permissions are given, the file is created with the permissions `0o600`.

### Module boundaries

A data parameter is a public sink. A sensitive value reaches a module through a `secret` declaration and `using`:

```gdx
login:
    using:
        token: "Bearer $registryToken"
```

The output of a module can be sensitive. The caller then holds a sensitive value without a mark.

## 24.5. Lifecycle

Secret providers may implement lazy resolution, expiration, rotation, caching, renewal and audit events.

Required bindings must exist before invocation.

Retrieval failures cannot silently produce ordinary missing values.

## 24.6. Redaction

Sensitive values must remain protected in logs, errors, stack traces, debugger variables, execution history, dry-run output, configuration diffs and reports.

Public serialization of sensitive data is prohibited.

A sensitive value is redacted as a whole. No part of it is shown, also not the public text around an interpolated secret. Each element of a list is redacted on its own, so the other arguments of a process stay readable:

```text
registry-cli login --username deploy --password [redacted]
```

The text that stands for a redacted value in a message is not defined. In events and plans a redacted value has a form of its own (portability.md, section 16).

---

# 25. Sessions and resource management

## 25.1. Required sessions

```gdx
session target: ssh
session registry: http
```

```gdx
target.exec ["uname", "-a"]

registry.get "/releases"
```

A session exposes operations defined by its registered session type.

## 25.2. Managed sessions

```gdx
sessions:
    remote: ssh
        host: server
        user: "deploy"
        identity: deployKey

    api: http
        baseUrl: "https://api.example.com"
        bearer: apiToken
```

Managed sessions belong to their declaring execution scope.

Sessions are acquired lazily unless their provider requires eager initialization.

[sessions.md](sessions.md) defines sessions exactly: when the settings are evaluated, when a session is opened and closed, how it is bound in `using`, the settings of `ssh` and `sudo`, and the diagnostics.

## 25.3. Resource sharing

```gdx
prepare:
    using:
        target: remote

deploy release:
    using:
        target: remote

verify:
    using:
        target: remote
```

All three invocations use the same logical session.

A borrowed session cannot be closed by the borrowing scenario.

The borrower does not receive the original credentials.

Passing a session grants access to the operations exposed by that session.

## 25.4. Resource forwarding

Resources are transferred through `using`.

```gdx
deploy:
    forward params only [release]

    using:
        target: remote
        token: registryToken
```

Data forwarding never implicitly transfers resources.

## 25.5. Ownership

| Ownership | Created by | Released by |
|---|---|---|
| Managed | Declaring scope | Declaring scope |
| Borrowed | External caller or parent | Original owner |
| Shared | Registered resource manager | Resource manager |

A session cannot escape its owner's lifetime.

Sessions cannot be serialized or returned through ordinary data outputs.

## 25.6. Lifetime

A managed session remains available until:

- Its owner has finished scheduling work.
- Dependent operations have completed or been cancelled.
- Applicable handlers have executed.
- Cleanup has completed.

A group declaring sessions under `each` creates separate session instances for every iteration.

## 25.7. Concurrent use

Session providers declare their concurrency capabilities.

The execution engine must respect provider limits independently of group concurrency limits.

## 25.8. Session interfaces

A session interface is an abstract session type. It names operations with fixed contracts. Several session types can implement it.

The core library defines the interface `host`: a machine that runs processes and holds files. Its operations are `exec`, `sh`, `readfile`, `writefile`, `fs.stat`, `fs.list` and `fs.stream` (section 31.3).

| Session type | Provided by | The machine is |
|---|---|---|
| `local` | Core library | The machine that runs the engine |
| `sudo` | Core library | The machine of another session, as another user |
| `ssh` | `godexer/ssh` | A remote machine |
| A container type | An extension | A container |

A module that needs only the operations of `host` declares the interface.

```gdx
primary param unit: string

session target: host

target.exec ["systemctl", "restart", unit]:
    description: "Restarting $unit"
```

The caller binds a session of any type that implements `host`.

```gdx
import "./restart.gdx" as restart

param server: string

secret deployKey: ssh.identity

sessions:
    here: local

    remote: ssh
        host: server
        user: "deploy"
        identity: deployKey

restart "nginx.service":
    using:
        target: here

restart "nginx.service":
    using:
        target: remote
```

Rules:

- A session of the type `S` is accepted where `session[I]` is required if `S` implements the interface `I`. A session of the type `I` is not accepted where `S` is required.
- Through a name of the type `session[I]`, only the operations of `I` and the commands whose receiver is `I` are available.
- An operation of an interface has one contract. A session type cannot change its arguments or its result.
- An extension can declare a command whose receiver is an interface. The command works with every session type that implements the interface: `remote.systemd.service "nginx"`.
- A session type whose settings all have defaults is declared without a block, as `here: local` above.

An operation of `host`, and a command whose receiver is `host`, can also be written without a session. It then acts on the machine that runs the engine. `exec ["go", "version"]` is the same operation as `here.exec ["go", "version"]`.

## 25.9. Sessions that use another session

The settings of a session can include another session. The new session then works through the other one.

```gdx
sessions:
    remote: ssh
        host: server
        user: "deploy"
        identity: deployKey

    admin: sudo
        via: remote
        user: "root"

remote.exec ["id", "--user", "--name"]

admin.exec ["systemctl", "restart", "nginx.service"]
```

Both sessions implement `host`. An operation chooses its privileges by the session that it names. A module that declares `session target: host` receives the privileges that its caller decides to pass, and does not need to know about them.

A session cannot outlive a session that it uses. A cycle between sessions is rejected.

---

# 26. Connection recovery and operation safety

## 26.1. Reconnection

```gdx
sessions:
    remote: ssh
        host: server
        user: "deploy"
        identity: deployKey

        reconnect:
            attempts: 5
            delay: 2s
            backoff: "exponential"
            maxDelay: 30s
```

A logical session may survive replacement of its underlying connection.

Reconnection must preserve remote identity verification, authorization requirements and configuration.

Concurrent operations waiting for the same disconnected session share one recovery procedure.

## 26.2. Session states

```mermaid
stateDiagram-v2
    [*] --> Idle
    Idle --> Connecting
    Connecting --> Ready
    Connecting --> Failed
    Ready --> Disconnected
    Disconnected --> Reconnecting
    Reconnecting --> Ready
    Reconnecting --> Failed
    Ready --> Closed
    Failed --> Closed
    Disconnected --> Closed
```

## 26.3. Operation recovery

Connection recovery and operation repetition are evaluated independently.

| Strategy | Behavior after an unknown outcome |
|---|---|
| `"fail"` | Stop and report uncertainty |
| `"retry"` | Permit repetition within the operation's retry budget |
| `"reconcile"` | Inspect actual state and determine remaining work |

```gdx
target.exec ["appctl", "health"]:
    policy:
        attempts: 3
        recovery: "retry"
```

```gdx
target.exec ["appctl", "deploy", release]:
    policy:
        attempts: 3
        recovery: "fail"
```

```gdx
target.file path:
    state: "absent"

    policy:
        recovery: "reconcile"
```

The last example requires a file provider supporting reconciliation.

[sessions.md](sessions.md), section 6, defines the failures of a session with their codes, what happens when a connection is lost, and what `recovery` then decides.

[resume.md](resume.md), section 8, says what happens to an operation with an unknown outcome when a person continues the run that it ended.

## 26.4. Recovery decision table

| Situation | Required behavior |
|---|---|
| Connection lost between operations | Restore before next use |
| Operation definitely not dispatched | Restore and attempt execution within budget |
| Successful completion confirmed | Preserve success |
| Failure confirmed | Apply ordinary retry policy |
| Dispatch possible, result unknown | Apply recovery strategy |
| Credentials expired | Refresh if supported |
| Remote identity verification failed | Reject connection |
| Recovery unsupported | Report unavailable recovery |

An unknown outcome cannot be represented as a successful operation.

---

# 27. Handlers and error handling

## 27.1. Handlers

```gdx
handler reloadNginx:
    exec ["nginx", "-t"]
    exec ["systemctl", "reload", "nginx"]

writefile "/etc/nginx/nginx.conf":
    content: mainConfig
    notify: reloadNginx

writefile "/etc/nginx/conf.d/app.conf":
    content: appConfig
    notify: reloadNginx
```

A handler is declared at the top of a file or in a group. Its name is unique among the handlers of that scope (`GDX2006`, at the second name). Handlers have a name space of their own (section 28.8).

`notify` stands in an operation or a module invocation. It names one handler, or a list of them in brackets. A name is looked up among the handlers of the scope of the step and of the scopes around it in the same file. Another name is the error `GDX2001`, at the name. A module does not see the handlers of its caller, and the caller does not see those of the module.

A handler is scheduled when an execution of the notifying step succeeds and its `changed` is `true`. A step with `each` notifies for every iteration that changed something. `changed: false`, an unknown `changed` and a tolerated failure schedule nothing.

Notifications are deduplicated within the owning scope: a handler runs at most once for one execution of the scope that declares it. A group with `each` executes its scope once for every iteration, and a module once for every invocation.

A dry run predicts the handlers: one that a definite change notifies would run, and one whose notifying step has an unknown `changed` may run ([dry-run.md](dry-run.md), section 7).

## 27.2. Handler ordering

The scheduled handlers run at the end of their scope: after its last step, before its output is evaluated and before its sessions are closed. They run only if the steps of the scope succeeded. A failure or a cancellation before the end leaves them out.

Handlers execute in first-notification order, one after the other. A handler that a handler notifies is scheduled like any other and runs after those that are already scheduled. In a group whose iterations run at the same time, the order of notifications is the order in which the notifying executions end.

The steps of a handler see what the last step of its scope sees: the results of the steps are published, and a result that can be skipped can be missing. A result inside a handler is not visible outside it.

A failure of a step of a handler is the failure of the scope, with the position of that step. The effects of the handlers count for the result of the scope.

Handlers that notify each other in a cycle are the error `GDX2008`, at the name of the first handler in the source that is part of the cycle.

Handlers cannot retain resources beyond their declared lifetime.

## 27.3. Failure handling

```gdx
exec ["deploy", release] as deployment:
    policy:
        attempts: 3

    on failure:
        message "Deployment failed"

        exec ["rollback"]:
            when: result.outcome == "completed"

    always:
        exec ["cleanup"]
```

`on failure` executes after applicable retries and recovery have been exhausted.

`result` refers to the failed operation or group.

Successful recovery actions do not erase the original error.

The hooks are the means of recovery. There are no separate rescue blocks and no checkpoints:

| Need | In GDX |
|---|---|
| Rescue and always for several steps | A group with `on failure` and `always` |
| Rescue after which the run goes on | A module invocation with `allowFail` and `on failure` (a group has no policy) |
| The old version of a file for a rollback | `writefile` with `backup` ([operations.md](operations.md), section 4.2); the hook puts the copy back |
| Rollback in phases | One group or module for each phase, each with its own `on failure` |

```gdx
fs.stat "/etc/nginx/nginx.conf" as before

writefile "/etc/nginx/nginx.conf" as conf:
    content: config
    backup: "/etc/nginx/nginx.conf.bak"

exec ["systemctl", "restart", "nginx"]:
    on failure:
        exec ["mv", "/etc/nginx/nginx.conf.bak", "/etc/nginx/nginx.conf"]:
            when: conf.changed == true and before.output != null

        exec ["rm", "/etc/nginx/nginx.conf"]:
            when: conf.changed == true and before.output == null

        exec ["systemctl", "restart", "nginx"]
```

A backup is made only when a file that exists changes. The hook therefore puts the copy back only if the file was there before the run; a file that the run created is removed. An older copy that a run left behind is never used: when the file changes, its copy is written again first.

[execution.md](execution.md), section 4, defines when the hooks run, what `result` is in them, and what a failure inside a hook means for the run.

## 27.4. Lifecycle

```mermaid
flowchart TD
    Start["Evaluate condition"] --> Applicable{"Applicable?"}
    Applicable -->|No| Skip["Publish skipped result"]
    Applicable -->|Yes| Bind["Bind and validate inputs"]
    Bind --> Acquire["Acquire resources"]
    Acquire --> Execute["Execute operation"]
    Execute --> Result{"Outcome"}
    Result -->|Failed or unknown| Recover{"Retry permitted?"}
    Recover -->|Yes| Acquire
    Recover -->|No| Failure["Run failure handler"]
    Result -->|Completed| Transform["Transform outputs"]
    Transform --> Valid{"Valid outputs?"}
    Valid -->|No| Failure
    Valid -->|Yes| Notify["Schedule notifications"]
    Notify --> Cleanup["Run cleanup"]
    Failure --> Cleanup
    Cleanup --> Publish["Publish result"]
```

Binding and acquisition failures enter the failure path without executing the operation.

Eligible conversion failures may enter the recovery decision before final failure handling.

## 27.5. Cancellation

Cancellation stops scheduling new ordinary operations, propagates to active operations and permits bounded cleanup where possible.

Previously observed errors remain available.

A skipped operation does not execute cleanup hooks.

[execution.md](execution.md), section 8, defines cancellation: which operations get `GDX5004`, which hooks still run and for how long, and where the error of the run points.

## 27.6. The first failure

The first step that fails ends the run, unless its failure is tolerated by `allowFail`. No later step runs, and the error of the run is the error of that step. [operations.md](operations.md), section 6, gives the code and the position for every kind of failure. A hook does not let the run go on; it only runs before the end.

---

# 28. Execution contexts and debugging

## 28.1. Lexical scopes

The following constructs establish scopes:

- Scenario invocation.
- Group.
- Iteration.
- Slot implementation.
- Trait application.
- Template rendering.
- Handler execution.
- Collection projection.
- Sequential value bindings.

Nested lexical blocks may access enclosing bindings.

An invoked module has an independent invocation scope.

Duplicate names and shadowing of visible bindings are prohibited within the same value namespace.

Record field names and argument labels do not establish lexical variables.

## 28.2. Binding availability

| Binding | Availability |
|---|---|
| Parameters | Entire invocation |
| `args` | Entire invocation |
| `params` | Entire invocation |
| Computed values | Following operations in the declaring scope |
| Step results | Following operations in the same execution sequence |
| Iteration variables | Current iteration |
| `result` | Post-execution expressions and hooks |
| Slot arguments | Corresponding implementation |
| Resources | Declaring scope and explicitly authorized borrowers |

## 28.3. Logical execution frames

| Frame | Represents |
|---|---|
| Scenario | Root or invoked scenario |
| Invocation | Module or include call site |
| Embed | Customized scenario invocation |
| Group | Logical operation group |
| Case | Chosen case of a `match` step |
| Iteration | One collection element |
| Slot | Extension point |
| Fill | Supplied implementation |
| Handler | Deferred operation |
| Command | Executing operation |
| Template | Template evaluation |

Each frame retains:

- Its identity.
- Its caller.
- Its lexical scope.
- Its declaration location.
- Its invocation location.
- Its available bindings.
- Its iteration identity.
- Its current attempt.

Lexical visibility and execution ancestry are independent.

Compiler optimizations must preserve logical execution boundaries.

## 28.4. Command-style module debugging

Given:

```gdx
retention directory:
    each: directory in directories

    using:
        h: remote
```

An error inside the retention module may produce:

```text
error[ssh.file.failed] Failed to remove file

  Path: /opt/releases/app-001
  Operation: ssh.file

  at h.file                     retention.gdx:14
  at iteration [2]              retention.gdx:15
     entry.name = "app-001"

  at retention                  main.gdx:8
  at iteration [1]              main.gdx:9
     directory = "/opt/releases"

  at scenario entry             main.gdx:1
```

The failure in this example belongs to the extension, which names it. The codes of the language start with `GDX` and are listed in [diagnostics.yaml](diagnostics.yaml).

The debugger must preserve the original invocation spelling, including command-style module calls.

## 28.5. Pipeline debugging

Each pipeline stage retains its own source range and inferred input and output types.

The debugger may display intermediate values.

```text
old

  files.output          list[FileInfo]    12 items
  sortBy("name")        list[FileInfo]    12 items
  reverse               list[FileInfo]    12 items
  drop(keep)            list[FileInfo]     7 items
```

An implementation may evaluate a pipeline as one optimized expression while retaining equivalent diagnostic information.

## 28.6. Provenance

```text
keep = 5

Type
  int

Origin
  Parameter default

Declared at
  retention.gdx:2

Caller
  main.gdx:8

Reason
  Argument was omitted.
```

Provenance should also cover forwarding, defaults, trait configuration, conversion and template transformation.

## 28.7. Debugger features

A conforming debugger should support:

- Source breakpoints.
- Conditional breakpoints.
- Step into, over and out.
- Stack inspection.
- Variable inspection.
- Pipeline inspection.
- Pure expression evaluation.
- Parallel branch inspection.
- Session state inspection.
- Retry and recovery inspection.

Debugger evaluation must not introduce external effects.

The Debug Adapter Protocol is the recommended editor integration interface. [command-line.md](command-line.md), "Debugging", defines the debug adapter of a tool.

## 28.8. Name spaces

A name is looked up in the name space that its place in the source selects.

| Name space | Holds | Used |
|---|---|---|
| Values | Parameters, values, results, iteration variables, aliases of `fill`, secrets, sessions, aliases of modules and extensions, and the predeclared `args`, `params`, `resources` and `result` | In expressions and in `using`. An alias or a session can also start an invocation head or a qualified name |
| Types | Declared types, type parameters, and the built-in types `string`, `bytes`, `int`, `float`, `bool`, `duration`, `datetime`, `any`, `list`, `map`, `partial`, `secret`, `session` and `stream` | Where the grammar has `Type` |
| Functions | The standard functions and the functions of extensions | Before the parenthesis of a call, and as a pipeline stage |
| Operations | The core operations | As an invocation head |
| Templates | Declared templates | As the first argument of `render`, and in a test |
| Traits | Declared traits | After `use` |
| Handlers | Declared handlers | After `notify` |
| Slots | Declared slots | After `fill` |

Names in different name spaces do not collide. A value can be called `len`, and a handler can have the name of a value.

A qualified name starts with an alias: `types.Server` is a type, `inventory.parse(text)` is a function, and `inventory.servers` is an operation of the module or extension behind the alias.

Within one name space:

- A name that is declared twice in one scope is the error `GDX2006`, at the second declaration.
- A name that is declared in an inner scope and is visible from an outer scope is the error `GDX2007`, at the inner declaration.
- Two scopes that do not contain each other, such as two cases of a `match`, can declare the same name.

The predeclared names and the built-in types belong to the scope of the module. `param args: string` and `type list:` are `GDX2006`. An iteration variable `result` is `GDX2007`. The generated types `Args`, `Params` and `Output` belong to it as well (section 13.13).

A type parameter belongs to the scope of its type declaration. `type Page[string]:` is `GDX2007`, and so is `type Page[Server]:` if a type `Server` is declared. `type Page[T, T]:` is `GDX2006`.

One rule crosses two name spaces. The alias of a module or of an extension, and the name of a session, cannot be the name of a core operation (`GDX2006`), because each of them can start an invocation head (section 13.10).

---

# 29. Validation and compilation

## 29.1. Semantic pipeline

```mermaid
flowchart TD
    GDX["GDX source"] --> Parse["GDX parser"]
    YAML["Strict YAML"] --> Load["YAML loader"]

    Parse --> Model["Common source model"]
    Load --> Model

    Model --> Resolve["Resolve modules and extensions"]
    Resolve --> Types["Resolve types and contracts"]
    Types --> Bind["Resolve invocation targets"]
    Bind --> Compose["Resolve traits and slots"]
    Compose --> Check["Check expressions and effects"]
    Check --> Normalize["Normalize shorthand constructs"]
    Normalize --> IR["Typed execution plan"]

    IR --> Interpreter["Interpreter"]
    IR --> Compiler["Compiler"]
    IR --> Analyze["Analysis tools"]
```

## 29.2. Normalization

The following surface constructs are normalized before execution.

| Source construct | Semantic representation |
|---|---|
| Primary argument | Explicit named binding |
| Direct module call | Typed scenario invocation |
| Pipeline | Nested pure function applications |
| Repeated command | Repeated operation scope |
| Repeated include | Repeated invocation scope |
| `outputs` | Record-valued output |
| Section | Text collection projection |
| Applied trait | Resolved operation configuration |
| `fill ... with` | Slot-bound scenario invocation |

Normalization must retain source positions and original construct identities.

## 29.3. Static validation

The checker must detect every error that can be established without external execution.

This includes:

- Invalid syntax.
- Duplicate declarations.
- Unknown identifiers.
- Unknown commands and functions.
- Unknown module aliases.
- Malformed module invocations.
- Multiple primary parameters.
- Duplicate argument bindings.
- Missing required arguments.
- Unknown argument names.
- Unknown policies.
- Incompatible pipeline stages.
- Invalid optional-value access.
- Invalid forwarding.
- Incompatible resource bindings.
- Unknown handlers.
- Unsatisfied slots.
- Invalid template expressions.
- Trait conflicts.
- Dependency cycles.
- Illegal resource escape.
- Unsafe disclosure of protected values.
- Invalid concurrent result references.

Static checking covers all branches.

Validation does not execute external commands or retrieve dynamic secret values.

## 29.4. Diagnostics

Every diagnostic has a code. [diagnostics.yaml](diagnostics.yaml) lists the codes and says which position each of them has. The code and the position are part of the language. The text of a message is not: an implementation can word and translate it freely.

Example:

```text
error[GDX2204] Duplicate argument binding

  main.gdx:12:5
    dir: "/tmp/releases"

  The primary parameter "dir" was already supplied
  at main.gdx:11:11.

  Declared at
    retention.gdx:1
    primary param dir: string
```

Pipeline diagnostic:

```text
error[GDX2302] Incompatible pipeline stage

  retention.gdx:10:12
    |> lines

  Expected string
  Received list[FileInfo]

  Previous stage
    files.output
```

External-data diagnostic:

```text
error[GDX6103] Invalid external data

  inventory.gdx:12:13

  Path
    /data/servers/2/port

  Expected int
  Found string

  Declared at
    types.gdx:5
```

## 29.5. Compilation

Compilation operates on the validated execution plan.

A compiled artifact may contain:

- Executable scenario operations.
- Resolved invocation contracts.
- Compiled pure expressions and pipelines.
- Applied trait configurations.
- Bound slot implementations.
- Compiled templates.
- Static resources.
- Source-location metadata.

Compilation must preserve argument binding, ordering, presence semantics, error behavior, resource ownership, output types, cancellation and logical frames.

External secret values remain external.

## 29.6. Planning and dry run

A dry run goes through a scenario without changing a machine, and reports what a run would do. [dry-run.md](dry-run.md) defines it.

In a dry run an engine:

- Evaluates inputs.
- Performs the operations that only read.
- Calculates the intended changes of the operations that can compare, with the diffs of files.
- Leaves out every other operation and reports it as planned.
- Predicts the handlers.
- Names the steps that it cannot predict.

A value that only a run can produce is an unknown value. This state is distinct from missing and null. An expression that reads an unknown value is unknown.

A dry run never decides on a guess. A step whose guard is unknown is neither performed nor skipped.

## 29.7. Independent diagnostics

The rules of this specification say which diagnostics a source has. They do not say in which order a checker works. Two checkers that examine a file in different orders report the same diagnostics.

To make this true, an error never causes a second diagnostic:

- An expression with an error inside it has no type. A construct that needs its type reports nothing because of that.
- A declaration with an error in its type or in its value gives its name no type. A use of the name reports nothing because of that, wherever it stands.
- A name that is declared twice keeps the type of its first declaration.
- A call or an invocation whose target is unknown still has its arguments checked, each on its own.
- A module with an error gives no contract. An invocation of it reports nothing because of that.

A function call and an operator have at most one diagnostic of their own (sections 8.5 and 8.6). An invocation of an operation or of a module checks every argument on its own, so it can have several.

The diagnostics of a file are ordered by position. If two have the same position, the one with the smaller code comes first. The first diagnostic is normative (portability.md, section 17). In a project of several files, the files are ordered by their names (section 13.2), as strings. The first diagnostic of the first file that has one is normative.

A diagnostic stands in the file where its cause is. A module that cannot be found is reported at the path in the file that names it. An error inside a module is reported in the file of the module, and the files that use the module report nothing because of it.

---

# 30. Extensibility

Extensibility is a first-class architectural requirement.

The core grammar is independent of automation domains.

## 30.1. Extension categories

| Extension | Purpose |
|---|---|
| Command | Perform an operation |
| Session command | Perform an operation through a session |
| Pure function | Calculate a value |
| Data type | Define a value contract |
| Decoder | Convert external representations into typed values |
| Encoder | Serialize typed values |
| Session provider | Manage external connections |
| Secret provider | Resolve protected dependencies |
| Resource resolver | Load static assets |
| Module resolver | Resolve scenario modules |
| Policy | Provide additional execution semantics |
| Compiler target | Produce executable artifacts |
| Debug adapter | Integrate development tools |

## 30.2. Extension declarations

```gdx
extension "godexer/ssh" as ssh
extension "godexer/http" as http
extension "company/inventory" as inventory
```

An extension declaration binds an available extension to a namespace.

```gdx
inventory.servers "production" as servers
```

The execution environment may provide a statically configured prelude containing commonly available extensions.

Every prelude binding participates in ordinary name resolution and validation.

Extension declarations must never cause untrusted executable code to be downloaded and executed merely because a file was opened or validated.

## 30.3. Project manifest

A project may declare extension dependencies in `godexer.yaml`.

```yaml
language: 2

extensions:
  godexer/ssh: "^1.2"
  godexer/http: "^2.0"
  company/inventory: "^1.4"
```

A lock file records resolved versions and artifact identities.

```yaml
extensions:
  godexer/ssh:
    version: 1.2.3

  godexer/http:
    version: 2.1.0

  company/inventory:
    version: 1.4.2
```

Extension discovery, installation and execution authorization are separate operations.

## 30.4. Command contracts

An extension publishes a machine-readable description of its operations.

Illustrative manifest:

```yaml
name: ssh
version: 1.0.0
language: 2

commands:
  exec:
    receiver: ssh
    primary: cmd

    arguments:
      cmd:
        type: list[string]
        required: true
        sensitive: expose

      env:
        type: map[string]
        sensitive: accept

      workdir:
        type: string

      readOnly:
        type: bool
        default: false

      okCodes:
        type: list[int]
        default: [0]

    result:
      stdout:
        type: string
        optional: true

      stderr:
        type: string
        optional: true

      exitCode:
        type: int?
        optional: true

    capabilities:
      cancellation: true
      planning: conditional
      reconciliation: false
```

This contract permits the following operation.

```gdx
session h: ssh

h.exec ["ls", "-1", dir] as ls:
    readOnly: true
```

`receiver` identifies the required session type.

The operation's primary argument, named fields and result fields are checked without executing it.

The manifest above shows the form of a command contract. A session type that implements an interface does not declare the operations of the interface again (section 30.11): the real `exec` belongs to the interface `host`.

An argument of a command contract has these keys.

| Key | Meaning |
|---|---|
| `type` | The type of the argument |
| `required` | The argument must be bound |
| `default` | The value of an argument that is not bound, in the notation of portability.md, section 16 |
| `enum` | The strings that a `string` argument can have |
| `minimum`, `maximum` | Limits of an `int` or a `duration` argument |
| `minItems` | The smallest length of a list argument |
| `sensitive` | The sink class (section 30.12) |
| `literal` | How a string literal in the place of the argument is read: `command` as a command line (section 12.10), `script` as a script (section 12.11) |

A value outside `enum`, `minimum`, `maximum` or `minItems` is the error `GDX4005`, at the value (section 12.9).

`literal: command` belongs to an argument of the type `list[string]`. `literal: script` belongs to an argument of the type `string`. Its command has an argument `env` of the type `map[string]`, which receives the variables of the script.

## 30.5. File operation extension

```yaml
commands:
  file:
    receiver: ssh
    primary: path

    arguments:
      path:
        type: string
        required: true

      state:
        type: string
        required: true
        enum:
          - present
          - absent
          - directory

      permissions:
        type: int

    capabilities:
      inspection: true
      planning: true
      application: true
      reconciliation: true
      diff: true
```

The language can now express:

```gdx
h.file "/opt/application":
    state: "directory"
    permissions: 0o755
```

```gdx
h.file "/tmp/obsolete":
    state: "absent"
```

No parser modification is required.

## 30.6. Pure function contracts

```yaml
functions:
  lines:
    arguments:
      - name: text
        type: string

    returns: list[string]
    pure: true
    deterministic: true

  drop:
    typeParameters:
      - name: T

    arguments:
      - name: items
        type: list[T]

      - name: count
        type: int
        minimum: 0

    returns: list[T]
    pure: true
    deterministic: true

  sort:
    typeParameters:
      - name: T
        constraint: ordered

    arguments:
      - name: items
        type: list[T]

    returns: list[T]
    pure: true
    deterministic: true
```

A registered pure function is automatically available in pipeline syntax.

No separate pipeline registration is necessary.

A function contract has these keys.

| Key | Meaning |
|---|---|
| `typeParameters` | The type parameters, each with `name` and an optional `constraint` (section 4.8) |
| `typeParameters[].explicit` | The type argument is written in brackets at the call: `parse[int]` |
| `arguments` | The arguments in their order, each with `name` and `type` |
| `arguments[].default` | The value of an argument that the call omits, in the notation of portability.md, section 16. An argument without a default is required |
| `arguments[].named` | The argument is bound by name only |
| `arguments[].variadic` | The last positional argument; it takes zero or more further values |
| `arguments[].lazy` | The argument is evaluated only if the function needs it |
| `arguments[].missing` | The argument accepts a possibly missing value (section 5.7) |
| `arguments[].minimum`, `maximum` | Limits of an `int` argument |
| `arguments[].format` | The form of a `string` argument: `regex`, `json-pointer` or `version` |
| `returns` | The type of the result |
| `returnsMissing` | The result can be missing |
| `overloads` | Several signatures of one function, each with the keys above |
| `rule` | The name of a rule of this specification that the signature cannot express |
| `errors` | The evaluation errors of the function, each with `code` and `when` |
| `pure`, `deterministic` | Both are `true` when omitted |

A type in a contract is written in the grammar of section 33.2. The name of a type parameter stands for a type.

[contracts/functions.yaml](contracts/functions.yaml) holds the contracts of all standard functions. It is normative.

A function is always pure. A function that is not deterministic, such as one that makes a random value, says so with `deterministic: false`; it is not a constant expression, and a plan shows its result as unknown.

## 30.7. Session provider contracts

```yaml
sessions:
  ssh:
    arguments:
      host:
        type: string
        required: true

      port:
        type: int
        default: 22

      user:
        type: string
        required: true

      identity:
        type: secret[ssh.identity]

    capabilities:
      reconnect: true
      concurrentOperations: true
```

[contracts/ssh.yaml](contracts/ssh.yaml) is the complete contract of this session type.

A provider defines how session operations are acquired, executed, recovered and released.

The implementation mechanism remains outside the language specification.

## 30.8. Command capabilities

| Capability | Responsibility |
|---|---|
| Validation | Check domain-specific constraints |
| Inspection | Observe current external state |
| Planning | Describe intended changes |
| Application | Perform the operation |
| Verification | Check resulting state |
| Reconciliation | Recover after an uncertain outcome |
| Cancellation | Stop or interrupt an operation |
| Diff generation | Describe changes |
| Compilation | Support a compilation target |

Capability support must be explicit.

Unsupported policies are rejected during validation.

In a contract, the capabilities are the keys of `capabilities`. Two of them decide what a dry run does with an operation ([dry-run.md](dry-run.md), section 2).

| `planning` | `application` | In a dry run |
|---|---|---|
| `true` | Not `true` | The operation is performed. It changes nothing |
| `true` | `true` | The operation reads and compares, and leaves the change out |
| `conditional` | | The operation is performed if its argument `readOnly` is true |
| Not given | | The operation is left out |

## 30.9. Extension limits

Extensions cannot:

- Introduce new grammar productions.
- Modify lexical scoping.
- Inject undeclared variables.
- Override presence semantics.
- Bypass resource requirements.
- Redefine existing operators globally.
- Introduce implicit external effects through pure expression functions.

Custom policy names should be namespaced.

## 30.10. GDX-defined extensions

A reusable GDX module may provide a higher-level declarative operation by composing existing commands.

```gdx
import "./retention.gdx" as retention

retention directory:
    keep: 5

    using:
        h: remote
```

Consumers use the same invocation syntax for registered operations and GDX-defined operations.

Implementation ownership and execution boundaries remain visible through contract inspection and debugging.

An extension can also publish a GDX module as a command of its namespace. The command contract names the module instead of native code.

```yaml
name: service
version: 1.0.0
language: 2

commands:
  unit:
    receiver: host
    module: ./unit.gdx
    session: target
```

The parameters, the primary parameter and the output of the module are the arguments, the primary argument and the output of the command. `session` names the session declaration of the module that receives the receiver of the command.

Such a command needs nothing from an engine or a compilation target beyond the operations that its module uses. The higher operations of the standard library are written this way (section 31.3).

## 30.11. Session interfaces

An extension declares a session interface (section 25.8) with its operations.

```yaml
name: core
language: 2

interfaces:
  host:
    default: local

    commands:
      exec:
        primary: cmd

        arguments:
          cmd:
            type: list[string]
            required: true
            sensitive: expose

          stdin:
            type: string
            sensitive: accept

        result:
          stdout:
            type: string
            optional: true

sessions:
  local:
    implements: [host]

  sudo:
    implements: [host]

    arguments:
      via:
        type: session[host]
        required: true

      user:
        type: string
        default: root
```

| Key | Meaning |
|---|---|
| `interfaces.<name>.commands` | The operations of the interface. They have the form of a command contract without `receiver` |
| `interfaces.<name>.default` | The session type that an invocation without a session uses. It needs no settings |
| `sessions.<name>.implements` | The interfaces that the session type implements |

A command of any extension can name an interface as its `receiver`.

A session type named like its extension is written with the alias of the extension alone: `ssh`, not `ssh.ssh`. The names of the core library have no prefix.

## 30.12. Sinks in contracts

The key `sensitive` of an argument gives its sink class (section 24.4).

| Value | Class |
|---|---|
| `accept` | Protected |
| `expose` | Exposing |
| `reject` or no key | Public |

For a list or a map the class holds for every element. The keys of a map are always public.

A result field with `sensitive: true` is always sensitive. A result field whose `sensitive` names an argument of the command has the level of the value of that argument: it is sensitive if that value is not public. The output of `read` is an example: `sensitive: source`.

The result field `output` gives the type of the published output of an operation.

## 30.13. Types in contracts

An extension declares its record types under `types`, each with `fields`. A field has `type`, and optionally `optional` or `default`, with the meaning of section 4.3. It can also have the limits of an argument (section 30.4).

A type with `scalar: string` in the place of `fields` is a scalar type of the extension. Its values are text. It is assignable only to itself, and a secret or a setting of this type is given as a string.

A contract uses the types of this specification and the types that contracts declare. It names no type, package or symbol of a programming language. How a contract name maps to code is the business of an engine or of a compilation target.

## 30.14. Engines and compilation targets

A scenario is checked against contracts, never against code. The same contracts describe:

- An operation that is built into an engine.
- An operation of an extension that runs as a separate process.
- An operation in the runtime library of a compilation target.
- An operation that is a GDX module (section 30.10).

An engine and a compilation target each publish a profile: the extensions, session types, operations and optional capabilities that they provide. The checker receives the profile of the place where the scenario will run.

A scenario that uses something outside the profile is rejected by the checker with the error `GDX2104`, at the place of the use. It does not fail during the run.

A compiler generates code from the checked plan. It can target any programming language. A target provides the values, operators and standard functions of this specification, the execution rules, and the primitive operations of section 31.3. [README.md](README.md) says how a target shows that it conforms.

---

# 31. Standard library

## 31.1. Proposed function set

| Category | Functions |
|---|---|
| Presence | `default` |
| Strings | `trim`, `lower`, `upper`, `split`, `join`, `lines`, `replace`, `startsWith`, `endsWith`, `contains` |
| Regular expressions | `regex.matches`, `regex.find`, `regex.findAll`, `regex.replace`, `regex.split`, `regex.escape` |
| Collections | `len`, `at`, `first`, `last`, `flatten`, `unique`, `reverse`, `take`, `drop`, `chunk` |
| Maps | `keys`, `values`, `merge`, `pick`, `omit`, `emptyMap` |
| Ordering | `sort`, `sortBy` |
| Numeric | `min`, `max`, `floor`, `ceil`, `round` |
| Conversion | `parse[T]`, `convert[T]`, `bind[T]` |
| Serialization | `json`, `yaml` |
| Decoding | `json.decode[T]`, `yaml.decode[T]` |
| Templates | `render` |
| Escaping | `quote.gdx`, `quote.sh`, `escape.html`, `escape.xml`, `escape.url` |
| Versions | `version.lt`, `version.le`, `version.eq`, `version.ge`, `version.gt` |
| Secrets | `expose` |

The signature of every function, with its error cases, is in [contracts/functions.yaml](contracts/functions.yaml). Where a function works on text, numbers or documents, [portability.md](portability.md) defines the result exactly.

`quote.sh` quotes a value for a POSIX shell. A script of `sh` needs no quoting, because its values are variables (section 12.11). `quote.sh` is for the text of a shell that another program starts:

```gdx
exec ["docker", "exec", container, "sh", "-c", "umask 027 && touch $(quote.sh(path))"]:
    description: "Creating $path"
```

## 31.2. Collection function contracts

The functions required by the retention example have the following signatures.

```text
trim(text: string) -> string

lines(text: string) -> list[string]

reverse[T](items: list[T]) -> list[T]

sort[T: ordered](items: list[T]) -> list[T]

sortBy[T: record](
    items: list[T],
    field: string
) -> list[T]

take[T](
    items: list[T],
    count: int
) -> list[T]

drop[T](
    items: list[T],
    count: int
) -> list[T]
```

### `trim`

Removes leading and trailing whitespace: the characters U+0009, U+000A, U+000C, U+000D and U+0020.

### `lines`

Splits a string into lines, recognizing LF and CRLF.

A terminal line separator does not produce an additional empty element.

An empty string produces an empty list.

Internal empty lines are preserved.

### `reverse`

Returns a new list in reverse order.

### `sort`

Returns a newly sorted list in ascending order.

String comparison uses Unicode code-point order.

Sorting is stable.

### `sortBy`

Returns a newly sorted list based on a declared ordered field.

When a field name is statically known, the compiler validates that the field exists and is orderable.

Nullable and optional keys require an explicit ordering strategy or prior normalization.

### `take` and `drop`

| Expression | Result |
|---|---|
| `take([1, 2, 3], 0)` | `[]` |
| `take([1, 2, 3], 2)` | `[1, 2]` |
| `take([1, 2, 3], 5)` | `[1, 2, 3]` |
| `drop([1, 2, 3], 0)` | `[1, 2, 3]` |
| `drop([1, 2, 3], 2)` | `[3]` |
| `drop([1, 2, 3], 5)` | `[]` |
| `drop([1, 2, 3], -1)` | Error |

All collection-transforming functions preserve their input collections.

## 31.3. Core operations

| Operation | Primary argument | Purpose |
|---|---|---|
| `message` | `string` | Emit a public message |
| `sleep` | `duration` | Wait with cancellation support |
| `fail` | `string` | Fail with a message |
| `exec` | `list[string]` | Execute a local process |
| `sh` | `string` | Run a script with a shell |
| `readfile` | `string` | Read a runtime file |
| `writefile` | `string` | Manage file contents |
| `fs.stat` | `string` | Inspect filesystem state |
| `fs.list` | `string` | Return structured directory entries |
| `fs.stream` | `string` | Refer to a file as a stream, without reading it ([network.md](network.md), section 10.1) |
| `read` | `stream` | Read a stream into `bytes`, with a limit ([network.md](network.md), section 10.2) |
| `facts` | None | Describe the machine: operating system, version, architecture |
| `directory` | `string` | Make a directory exist |
| `package` | `list[string]` | Install or remove packages |
| `service` | `string` | Start or stop a service, and enable it |
| `password` | `string` | Obtain protected interactive input |

SSH, HTTP, inventory, databases and cloud integrations are supplied through extensions. [network.md](network.md) defines the extension `godexer/http`, whose contracts are in [contracts/http.yaml](contracts/http.yaml), and the type `stream`.

`exec`, `sh`, `readfile`, `writefile`, `fs.stat`, `fs.list` and `fs.stream` are the operations of the interface `host` (section 25.8). `facts`, `directory`, `package` and `service` are commands whose receiver is `host`. Without a session they act on the machine that runs the engine; with a session they act on its machine.

```gdx
session target: host

target.facts as machine

fail "The system $(machine.output.os.id) is not supported":
    when: machine.output.os.id not in ["debian", "ubuntu"]
```

`fail` always fails. Its result has the status `failed` and the outcome `completed`. Together with a guard it states a requirement of the scenario.

The operations fall into two layers.

| Layer | Operations | Implemented by |
|---|---|---|
| Primitive | `message`, `sleep`, `fail`, `password`, the operations of `host`, and every session type | An engine or the runtime library of a compilation target, in its own language |
| Composed | `facts`, and the state operations `directory`, `package` and `service` | GDX modules on top of `host` (section 30.10) |

An engine can implement a composed operation in its own language, if it makes the same calls of `host` and gives the same result.

The primitive layer is small on purpose. It is all that a new engine or a new compilation target has to write. Its profile (section 30.14) lists the session types that it has; `local` is always among them.

`sh` is `exec` in another form (section 12.11). An engine or a target that has `exec` has `sh`, and writes no code for it.

A composed operation is compiled or interpreted like any module. An engine can replace it with native code if the contract and the observable behavior stay the same.

A state operation gives one contract for every system. It finds the tool of the system itself:

```gdx
session target: host

handler reload:
    target.service "nginx":
        state: "reloaded"

target.package ["nginx"]:
    refresh: true

target.writefile "/etc/nginx/conf.d/site.conf":
    content: siteConfig
    notify: reload

target.service "nginx":
    state: "started"
    enabled: true
```

Each of them looks at the machine first and changes only what differs, so a scenario can run again without doing the work twice. [operations.md](operations.md), section 9, gives their arguments, the calls of `host` that they make, and what they do in a dry run.

[contracts/core.yaml](contracts/core.yaml) holds the contracts of the operations in this section. [operations.md](operations.md) defines what the operations do and how they fail.

---

# 32. YAML representation

A scenario can be written as a `.gdx` file or as a YAML file. Both are forms of one language. [yaml.md](yaml.md) defines the YAML form; this section is a summary of it.

A YAML scenario denotes a GDX text. Everything after the parse stage is defined once: names, types, values, the plan, the run and the diagnostics of the check have the same meaning in both forms. Diagnostics point into the file that was written.

## 32.1. Retention scenario

The module of appendix A in the YAML form:

```yaml
version: 2

description: Removes old releases from a directory.

params:
  dir:
    description: The directory that holds the releases.
    type: string
    primary: true
  keep:
    description: Number of releases to preserve.
    type: int
    default: 5

requiredSessions:
  h:
    type: host

steps:
  - h.fs.list: ${{ dir }}
    as: files

  - values:
      old: ${{ files.output |> sortBy("name") |> reverse |> drop(keep) }}

  - h.exec: [rm, -rf, --, "${{ entry.path }}"]
    each: entry in old
    description: Removing ${{ entry.name }}

outputs:
  removed: ${{ len(old) }}
```

## 32.2. Module invocation

```yaml
version: 2

imports:
  retention: ./retention.gdx

requiredSessions:
  remote:
    type: host

steps:
  - retention: /opt/application/releases
    args:
      keep: 5
    using:
      h: ${{ remote }}
```

The first key of a step says what the step does: an operation, a module, `values`, `group`, `include`, `embed`, `match` or `slot`. Its value is the primary argument. The named arguments stand in `args`, never next to the properties of the step.

## 32.3. YAML expression rules

A scalar of data is a literal, an expression in `${{ ... }}`, or a string with expressions in it.

```yaml
servers: ${{ hosts }}
port: ${{ port }}
url: "https://${{ host }}:${{ port }}"
```

A scalar that is one expression keeps its type. Every other scalar is a string.

`when`, `each` and the subject of `match` hold GDX source without `${{`.

```yaml
when: enabled and not maintenance
each: server in servers
```

The tag `!literal` keeps a text as it is.

```yaml
content: !literal |
  TOKEN: ${{ secrets.TOKEN }}
```

A command line and a script are YAML strings. `${{ }}` in them is an insertion (sections 12.10 and 12.11).

## 32.4. Representation rules

| GDX | YAML |
|---|---|
| `primary param name: T` | `params.name.primary: true` |
| `param name: T = value` | `params.name.type`, `params.name.default` |
| `secret name: T` | `secrets.name.type` |
| `session name: T` | `requiredSessions.name.type` |
| `values:` | A step with the first key `values` |
| `head argument as name:` | A step: the head is its first key, the argument its value, and `as` |
| Named arguments | `args` |
| `each: name in x` | `each: name in x` |
| `on failure:` | `onFailure` |
| `output: T = value` | `outputType` and `output` |
| `match` as a step | A step with the first key `match`, `cases` and `else` |
| `match` as a value | A mapping with the tag `!match`, with `match`, `cases` and `else` |
| `collect` | A mapping with the tag `!collect` |
| A typed construction | A mapping with the tag `!construct` |
| `trait`, `template`, `handler`, `test` | Entries of `traits`, `templates`, `handlers`, `tests` |

Appendix A of yaml.md has the complete table.

## 32.5. YAML validation

The YAML form is strict:

- A YAML file is a scenario of Version 2 if its document has the key `version`. Its value is `2`.
- Values are read by the rules of GDX literals, not by a YAML schema. `yes`, `no`, `on`, `off`, `y`, `n` and `~` are errors, and so is a plain scalar that looks like a number and is not one.
- A key that its mapping does not know, a duplicate key and an empty value are errors.
- Anchors, aliases, merge keys, other tags and several documents are errors.
- Every error has a code and a position in the YAML file.

---

# 33. Complete native grammar

The following grammar defines the native `.gdx` source syntax.

It uses EBNF notation with explicit contextual token classes.

| Notation | Meaning |
|---|---|
| `A B` | Sequence |
| `A \| B` | Alternative |
| `A?` | Optional |
| `A*` | Zero or more |
| `A+` | One or more |
| `(A)` | Grouping |
| `"text"` | Literal token |
| `NL` | Logical newline |
| `IN` | Indentation increase |
| `OUT` | Indentation decrease |
| `EOF` | End of file |

The grammar describes syntactic structure. Semantic checking determines whether a syntactically valid construct is permitted by its resolved contract.

## 33.1. Document structure

```ebnf
File
    = Link* Decl* Item* Output? EOF

Link
    = ("import" | "extension")
      Path "as" ID NL

Path
    = STR | RAW

QName
    = ID ("." ID)*

Decl
    = Input
    | Params
    | Need
    | Record
    | Resources
    | Sessions
    | Defaults
    | Handler
    | Trait
    | Template
    | TestDecl

Item
    = Values
    | Step

Step
    = Invoke
    | Include
    | Group
    | Slot
    | MatchStep

Suite
    = NL IN Item+ OUT
```

## 33.2. Parameters and types

```ebnf
Input
    = "primary"? Param

Param
    = "param" ID ":" Type Init? NL

Params
    = "params" ":" NL IN ParamEntry+ OUT

ParamEntry
    = "embed" QName NL
    | "primary"? ID ":" Type Init? NL

Init
    = "=" Expr

Need
    = ("secret" | "session") ID ":" Type NL

Record
    = "type" ID Formals? ":" Members

Formals
    = "[" Names "]"

Names
    = ID ("," ID)* ","?

Members
    = NL IN Member+ OUT

Member
    = "embed" Type NL
    | ID "?"? ":" Type Init? NL

Type
    = TID ("." ID)* TypeArgs? "?"?

TypeArgs
    = "[" Type ("," Type)* ","? "]"
```

## 33.3. Values and resources

```ebnf
Values
    = "values" ":" Fields

Resources
    = "resources" ":" NL IN Asset+ OUT

Asset
    = ID ":" ("text" | "bytes") Path NL

Sessions
    = "sessions" ":" NL IN SessionDef+ OUT

SessionDef
    = ID ":" QName (Fields | NL)

Defaults
    = "defaults" ("for" QName)? ":" Fields

Handler
    = "handler" ID ":" Suite
```

## 33.4. Traits

```ebnf
Trait
    = "trait" ID
      ("for" QName ("," QName)*)?
      ":" NL IN TraitPart+ OUT

TraitPart
    = Param
    | Use
    | Defaults
    | TraitKey ":" Value

Use
    = "use" QName
      (":" Fields | NL)
```

## 33.5. Templates

```ebnf
Template
    = "template" ID ("returns" Type)?
      ":" NL IN TemplatePart* Body OUT

TemplatePart
    = Param
    | Values
    | Section

Body
    = "source" ":" Path NL
    | ("text" | "data") ":" Value

Section
    = "section" ID ":" NL IN
      (Each | Guard | Separator)*
      "text" ":" Value
      OUT

Separator
    = "separator" ":" Expr NL

TestDecl
    = "test" Path ":" NL IN
      "template" ":" QName NL
      ( "input" ":" Value )?
      "expect" ":" Value
      OUT
```

## 33.6. Command and module invocation

```ebnf
Invoke
    = Head Expr? Alias? Tail

Head
    = ROOT ("." ID)*

Alias
    = "as" ID

Tail
    = NL
    | ":" NL IN Part+ OUT

Part
    = Each
    | Limit
    | Guard
    | Describe
    | Sensitive
    | Use
    | Forward
    | Using
    | Fill
    | Hook
    | Policy
    | Notify
    | ArgsBlock
    | Output
    | ArgKey ":" Value

ArgsBlock
    = "args" ":" Fields

Guard
    = "when" ":" Expr NL

Describe
    = "description" ":" Expr NL

Sensitive
    = "sensitive" ":" Expr NL

Each
    = "each" ":" ID
      ("," ID)?
      "in" Expr NL

Limit
    = ("concurrency" | "maxFailures")
      ":" Expr NL

Policy
    = "policy" ":" Fields

Notify
    = "notify" ":"
      (ID | "[" Names "]")
      NL

Hook
    = ("on" "failure" | "always")
      ":" Suite

Output
    = "output" ":" (Type "=")? Value
    | "outputs" ":" Fields
```

## 33.7. Groups

```ebnf
Group
    = "group" Path Alias?
      ":" NL IN GroupPart+ OUT

GroupPart
    = Each
    | Limit
    | Guard
    | Use
    | Defaults
    | Values
    | Sessions
    | Handler
    | Hook
    | Output
    | "steps" ":" Suite

MatchStep
    = "match" Expr Alias?
      ":" NL IN Case+ ElseCase? OUT

Case
    = Patterns ":" Impl

ElseCase
    = "else" ":" Impl

Patterns
    = Pattern ("," Pattern)*

Pattern
    = "-"? NUM
    | STR
    | RAW
    | "true"
    | "false"
```

## 33.8. Includes and embedding

```ebnf
Include
    = ("include" | "embed")
      Ref Alias? Tail

Ref
    = ID
    | Path

Forward
    = "forward" QName
      (("only" | "except")
      "[" Names "]")?
      NL

Using
    = "using" ":" Fields

Fill
    = "fill" ID
      ("with" Ref Tail
      | Alias? ":" Impl)

Impl
    = NL IN
      (Item+ Output? | Output)
      OUT

Slot
    = "slot" ID Alias?
      (NL | ":" NL IN SlotPart+ OUT)

SlotPart
    = Guard
    | Using
    | ArgsBlock
    | "returns" ":" Members
    | "default" ":" Impl
    | "optional" ":" "true" NL
    | SlotKey ":" Value
```

## 33.9. Values and collection construction

```ebnf
Fields
    = NL IN Field+ OUT

Field
    = Key ":" Value

Key
    = ID
    | STR
    | RAW

Value
    = BLOCK
    | Collect
    | MatchValue
    | Construct
    | Fields
    | Elements
    | Expr NL

Collect
    = "collect" NL IN CollectPart+ OUT

CollectPart
    = Each
    | Guard
    | "key" ":" Expr NL
    | "item" ":" Value

MatchValue
    = "match" Expr NL IN Arm+ ElseArm? OUT

Arm
    = Patterns ":" Value

ElseArm
    = "else" ":" Value

Construct
    = Type NL IN (Forward | Field)+ OUT

Elements
    = NL IN (DASH Value)+ OUT
```

## 33.10. Expressions and pipelines

```ebnf
Expr
    = Conditional ("|>" PipeCall)*

PipeCall
    = QName TypeArgs? CallArgs?

Conditional
    = Coalesce
      ("if" Coalesce "else" Conditional)?

Coalesce
    = Or ("??" Coalesce)?

Or
    = And ("or" And)*

And
    = Not ("and" Not)*

Not
    = "not" Not
    | Test

Test
    = Sum (
        Compare Sum
        | "is" ("missing" | "present" | "null" | Type)
        | "has" "value"
      )?

Compare
    = "=="
    | "!="
    | "<="
    | ">="
    | "<"
    | ">"
    | "in"
    | "not" "in"

Sum
    = Product (("+" | "-") Product)*

Product
    = Unary (("*" | "/" | "%") Unary)*

Unary
    = "-" Unary
    | Postfix

Postfix
    = Atom ("." ID | "[" Expr "]")*

Atom
    = Literal
    | Call
    | VAR
    | "(" Expr ")"
    | "[" ExprList? "]"

Literal
    = NUM
    | DUR
    | STR
    | RAW
    | "true"
    | "false"
    | "null"

Call
    = FName TypeArgs? CallArgs

FName
    = VAR ("." ID)*

CallArgs
    = "(" Args? ")"

Args
    = Arg ("," Arg)* ","?

Arg
    = (ID ":")? Expr

ExprList
    = Expr ("," Expr)* ","?
```

## 33.11. Lexical grammar

```ebnf
ID
    = Letter (Letter | Digit)*

Letter
    = "a"…"z"
    | "A"…"Z"
    | "_"

Digit
    = "0"…"9"

OctDigit
    = "0"…"7"

HexDigit
    = Digit
    | "a"…"f"
    | "A"…"F"

Integer
    = Digit+

Decimal
    = Integer ("." Integer)?

NUM
    = "0o" OctDigit+
    | Whole ("." Digit+)?

Whole
    = "0"
    | NonZero Digit*

NonZero
    = "1"…"9"

DUR
    = (Decimal DurationUnit)+

DurationUnit
    = "ns"
    | "us"
    | "ms"
    | "s"
    | "m"
    | "h"

STR
    = DQuote StringPart* DQuote

StringPart
    = Escape
    | Interpolation
    | StringCharacter

RAW
    = SQuote RawPart* SQuote

RawPart
    = SQuote SQuote
    | RawCharacter

Escape
    = Backslash (
        Backslash
        | DQuote
        | "n"
        | "r"
        | "t"
        | "u" HexDigit HexDigit HexDigit HexDigit
      )

Interpolation
    = "$$"
    | "$" ID
    | "$(" Expr ")"

FragmentInsertion
    = "$[" Expr "]"

BlockMarker
    = ("f|" | "f>" | "|" | ">")
      ("+" | "-")?

Comment
    = "#" NonNewline*

DQuote
    = U+0022

SQuote
    = U+0027

Backslash
    = U+005C

Space
    = U+0020

Newline
    = CR LF | LF

CR
    = U+000D

LF
    = U+000A
```

## 33.12. Contextual token classes

The following classes are subsets of `ID`. Exclusions apply in the indicated grammar position.

`ROOT` and `TID` also exclude every word that `VAR` excludes.

### `ROOT`

An invocation root excludes structural statement introducers.

```text
import
extension
primary
param
params
secret
session
type
values
resources
sessions
defaults
handler
trait
template
test
group
include
embed
slot
match
output
outputs
```

### `VAR`

An expression root excludes literal and operator keywords, and the word that starts a selection.

```text
true
false
null
as
not
and
or
if
else
is
has
in
missing
present
match
```

### `TID`

A type root excludes:

```text
collect
missing
present
null
```

`null` is represented through nullable types rather than as an ordinary declared type.

### `ArgKey`

An ordinary operation property excludes structural property names.

```text
each
concurrency
maxFailures
when
description
sensitive
using
always
policy
notify
args
output
outputs
```

### `TraitKey`

An ordinary trait property excludes:

```text
defaults
```

### `SlotKey`

An ordinary slot argument excludes:

```text
when
using
args
returns
default
optional
```

These restrictions are contextual. The same words may appear as ordinary record keys or explicitly named arguments inside `args`.

## 33.13. Scanner-generated tokens

| Token | Definition |
|---|---|
| `NL` | Logical newline |
| `IN` | Structural indentation increase |
| `OUT` | Structural indentation decrease |
| `DASH` | Sequence marker at an element boundary |
| `BLOCK` | Complete multiline scalar, including its introducing newline |
| `EOF` | End of source |
| `NonNewline` | Unicode scalar excluding CR and LF |
| `StringCharacter` | Non-newline scalar excluding `"`, `\` and `$` |
| `RawCharacter` | Non-newline scalar excluding `'` |

## 33.14. Lexical processing requirements

The scanner must:

1. Recognize multi-character operators before their prefixes.
2. Recognize durations before ordinary numeric tokens.
3. Reject numeric literals followed by unrecognized identifier characters.
4. Treat signs as unary operators.
5. Recognize block markers only in value position at the end of a logical line.
6. Consume block content as one `BLOCK` token.
7. Ignore structural newlines inside balanced parentheses and brackets.
8. Join indented pipeline continuation lines before emitting `NL`.
9. Require whitespace between an invocation head and its primary argument.
10. Emit an implicit final logical newline when required.
11. Emit remaining dedents before `EOF`.
12. Parse nested interpolation using the ordinary expression scanner.
13. Recognize fragment insertion only in interpolated multiline text.
14. Recognize sequence markers only at element boundaries followed by whitespace or the end of the line.
15. Normalize compact mapping elements in block lists into equivalent nested mapping token sequences.

For example:

```gdx
values:
    users:
        - name: "Alice"
          enabled: true
```

is structurally equivalent to:

```gdx
values:
    users:
        -
            name: "Alice"
            enabled: true
```

Further rules:

- A pipeline stage continues a line when it is indented more than the property name or the statement that it continues. Blank lines and comment lines may stand between stages. A line that starts with `|>` in any other position is an error.
- A decimal integer with a leading zero, such as `0644`, is an error. It means 420 in some languages and 644 in others. The octal form is `0o644`.
- An interpolation must be closed on the line where it starts, also inside a block literal. A value that needs several lines belongs in `values`.
- A comment on its own line belongs to the innermost block that it is indented for.
- A source file cannot contain a NUL character, or a carriage return that is not followed by a line feed.

## 33.15. Semantic cardinality constraints

| Construct | Constraint |
|---|---|
| Module | Imports and extension declarations precede declarations |
| Scenario | At most one primary parameter |
| Scenario | At most one final output declaration |
| Parameter | Optional invocation parameters require defaults |
| Record field | Optional marker and default cannot coexist |
| Invocation | At most one primary argument |
| Invocation | At most one guard, policy and output declaration |
| Operation, group, slot, section, collection | `each`, `when`, `description`, `sensitive`, `concurrency`, `maxFailures`, `policy`, `notify`, `using`, `args`, `key` and `separator` at most once each |
| Invocation | Every input is bound at most once explicitly |
| Call | Positional arguments precede named arguments |
| Match | A pattern is a string without interpolation, a number, `true` or `false` |
| Group | Exactly one `steps` block |
| Repeated operation | Exactly one `each` |
| Single operation | `concurrency` and `maxFailures` require `each` |
| Collection | Exactly one `each` and one `item` |
| Binding | At most one `forward` |
| Declared name | Not a word that `VAR` excludes |
| Path | No interpolation, except in the name of a group |
| Include and direct invocation | No explicit fills |
| Embed | At least one explicit fill |
| Slot | At most one default implementation |
| Slot | Optional and default implementations are mutually exclusive |
| Trait | Compatible targets and nonconflicting configuration |
| Template | Exactly one result body |
| Section | Exactly one text declaration |
| Handler | Unique name within its declaration scope |
| Hook | At most one hook of each kind per owner |

A syntactically recognized structural property cannot silently fall back to an ordinary command argument after validation fails.

## 33.16. Text inside a literal

The grammar above ends at the tokens `STR`, `RAW` and `BLOCK`. Two contracts give the text of such a token a structure of its own: a command line (section 12.10) and a script (section 12.11).

Their rules are applied by the check, after the literal is bound to an argument. They are not part of the syntax stage: in these places every string literal is valid syntax.

---

# 34. Grammar ambiguity review

The revised grammar was checked with a temporary chart-based parser that retains alternative parses. This allows ambiguity detection independently of ordered parser rule selection.

The following ambiguities were identified and resolved.

## 34.1. Module invocation versus registered command

```gdx
retention directory
```

Both use the same `Invoke` production.

The symbol resolver determines whether the target is an imported scenario, registered command or session operation.

Conflicting declarations are rejected before execution.

**Resolution:** one syntactic representation with static target resolution.

## 34.2. Invocation versus function call

```gdx
retention(dir)
```

```gdx
retention (dir)
```

The first is invalid in statement position.

The second is a command invocation with a parenthesized primary argument.

Inside expressions, function-call syntax resolves exclusively to pure functions.

**Resolution:** distinct expression and statement contexts with a mandatory argument separator.

## 34.3. Primary argument versus result alias

```gdx
retention as cleanup
```

Without a restriction, `as` could be consumed as an expression identifier.

The `VAR` token class excludes `as`.

**Resolution:** the invocation has no primary argument and binds its result to `cleanup`.

## 34.4. Repetition versus ordinary membership expression

```gdx
h.file entry.path:
    each: entry in old
    state: "absent"
```

The expression `entry in old` is independently valid as a membership test.

Without contextual restrictions, the parser could recognize `each` as an ordinary argument containing that expression.

The revised `ArgKey` excludes `each`.

**Resolution:** `each` in an operation body always introduces iteration.

A command-specific argument named `each` remains available through `args`.

## 34.5. Sequential values versus command invocation

```gdx
values:
    old: files.output
```

Without contextual restrictions, `values` could represent a command name.

The `ROOT` token class excludes `values`.

**Resolution:** `values` in statement position always introduces immutable bindings.

## 34.6. Output declaration versus command invocation

```gdx
outputs:
    version: release
```

The invocation grammar excludes both `output` and `outputs` as statement roots.

**Resolution:** an output declaration terminates the containing scenario or implementation sequence.

## 34.7. Collection projection versus typed construction

```gdx
values:
    active: collect
        each: server in servers
        item: server.host
```

Without a restriction, `collect` could be recognized as a user-defined record type followed by a record constructor.

The `TID` token class excludes `collect`.

**Resolution:** `collect` in this position exclusively denotes a collection projection.

## 34.8. Presence predicates versus type tests

```gdx
value is null
```

Without contextual type restrictions, the right-hand side could be parsed as a type named `null`.

The `TID` token class excludes `missing`, `present` and `null`.

**Resolution:** presence predicates and type tests have distinct syntax.

## 34.9. Generic calls versus indexing

```gdx
values:
    item: data[index]
    users: json.decode[list[User]](body)
```

A generic function call requires a complete type argument list followed by function arguments.

An indexing expression does not permit invocation of the resulting runtime value.

```gdx
values:
    result: data[index](argument)    # Invalid
```

Pipeline stages permit omitted empty call parentheses because the pipeline already supplies the first argument.

```gdx
values:
    users: body |> json.decode[list[User]]
```

## 34.10. Pipeline continuation versus literal block

```gdx
values:
    items: output
        |> trim
        |> lines
```

```gdx
values:
    text: |
        |> trim
        |> lines
```

The first is a pipeline.

The second is a literal containing two lines of text.

A block marker must occupy the remainder of a value's introducing line, apart from whitespace and an optional comment.

**Resolution:** the block scanner takes ownership of literal content before continuation processing.

## 34.11. Trait defaults versus trait properties

```gdx
trait production for group:
    defaults:
        timeout: 30s
```

The `TraitKey` token class excludes `defaults`.

**Resolution:** a defaults block cannot simultaneously represent an ordinary trait field.

## 34.12. Optional slot versus ordinary slot input

```gdx
slot cleanup:
    optional: true
```

The `SlotKey` token class excludes `optional`.

**Resolution:** the optional marker is recognized exclusively as a structural slot property.

## 34.13. Match versus invocation, construction and expression

```gdx
match family:
    "debian":
        exec ["apt-get", "update"]

    else:
        exec ["dnf", "makecache"]
```

Without a restriction, the first line could invoke a command named `match` with the primary argument `family`, and `else` could be one of its arguments.

```gdx
values:
    tool: match [family]
        "debian": "apt-get"
```

Here `match[family]` could be a generic type followed by a record constructor, and `match (family)` at the end of a line could be a function call.

The `VAR` token class excludes `match`, and so do `ROOT` and `TID`.

**Resolution:** `match` at the start of a statement or of a value always introduces a selection. No value, type or command can have this name. A field or a function in a namespace can: `regex.matches` and `result.match` are not affected.

## 34.14. Description versus ordinary argument

```gdx
exec ["make", "install"]:
    description: "Installing the application"
```

Without a restriction, `description` could be an argument of the command.

The `ArgKey` token class excludes `description`.

**Resolution:** `description` in the block of an operation is always the description of the operation. A command-specific argument with this name remains available through `args`.

## 34.15. Session without settings versus session with settings

```gdx
sessions:
    here: local

    remote: ssh
        host: server
```

A session definition ends at the end of its line, or continues with an indented block.

**Resolution:** the indentation of the next line decides. No token is shared between the two forms.

## 34.16. Sensitive versus ordinary argument

```gdx
exec ["generate-token"] as generated:
    sensitive: true
```

Without a restriction, `sensitive` could be an argument of the command.

The `ArgKey` token class excludes `sensitive`.

**Resolution:** `sensitive` in the block of an operation always marks its result. A command-specific argument with this name remains available through `args`.

## 34.17. String versus command line

```gdx
exec "ls -l /var/log"

message "ls -l /var/log"
```

Both primary arguments are the token `STR`. The grammar does not tell them apart.

The contract of the argument does: `cmd` reads a string literal as a command line, and `text` reads it as a string.

**Resolution:** one token, read by the contract after the invocation is bound (sections 12.10 and 12.11). Only a literal that is the whole value of the argument is read this way. A computed string in the same place stays a string.

---

# 35. Resolved design decisions and removed redundancy

## 35.1. Unified mechanisms

| Previously considered constructs | Consolidated design |
|---|---|
| `let` and `values` | Sequential immutable `values` blocks |
| Imperative `if` statements | `when` on operations and groups |
| `switch` statements and paths computed from values | `match` with static cases |
| One command per transport | Operations of the interface `host` |
| Imperative `for` statements | Declarative `each` |
| Separate `parallel` statement | Concurrency limits |
| `try/catch/finally` | `on failure` and `always` |
| `step name = command` | `command as name` |
| Separate command and module invocation models | Unified operation invocation |
| Separate mapping language | Typed data templates |
| Separate `source` and `fetch` statements | Typed scenario outputs |
| `repeatable` and recovery policies | Single `recovery` policy |
| Separate pipeline function registry | Ordinary pure function registry |
| Automatic result variables | Structured operation results |
| Dynamic template evaluation | Shared expression language |

## 35.2. Retained syntactic sugar

| Convenient syntax | Underlying mechanism |
|---|---|
| Primary argument | Explicit named binding |
| Direct module call | Scenario invocation |
| Pipeline | Nested pure function application |
| Repeated command | Repeated execution scope |
| Repeated module call | Repeated invocation scope |
| `param` | Parameter contract entry |
| Direct parameter identifier | `params.name` |
| `outputs` | Record-valued output |
| `$name` | Simple expression interpolation |
| `section` | Text collection projection |
| `embed` | Scenario invocation with supplied implementations |
| `fill ... with` | Slot-bound scenario invocation |
| `group.items` | Repeated group output collection |
| A command line | A list of words |
| `sh` with a script | `exec` of a shell, with the inserted values as variables |

## 35.3. Important semantic decisions

- Primary parameters are explicitly designated and never inferred from declaration order.
- Imported module invocation and command invocation share a common grammar.
- `values` may appear between operations.
- Pipeline stages are restricted to pure functions.
- Repetition binds iteration variables before evaluating the operation header.
- Optional record attributes may remain missing.
- Optional invocation parameters require defaults.
- `args` preserves original presence.
- `params` contains resolved values.
- Resource forwarding is always explicit.
- Traits contribute configuration without introducing hidden executable steps.
- Session recovery is independent of operation repetition.
- Unknown operation outcomes remain distinguishable from confirmed failures.
- Logical execution frames survive compile-time expansion.
- A selection has static cases; the path of a module is never computed.
- A module is written against the interface `host` and runs on any machine that a session reaches.
- Privileges are chosen by the session, not by a property of an operation.
- A secret reaches a process argument only through `expose`.
- A command line is split into words by the checker. No value is ever split, and no shell reads the line.
- A value reaches the script of a shell as a variable. It is never a part of the text of the script.
- An `int` and a `float` are never mixed without a conversion.
- The higher operations of the standard library are GDX modules, so every engine and every compilation target has them.

---

# 36. Compatibility and implementation roadmap

## 36.1. Version 1 compatibility

Existing unversioned YAML scenarios continue to use version 1 behavior.

Version 2 is selected by:

- The `.gdx` source format.
- The key `version` in the document of a YAML or JSON file. Its value must be `2` (yaml.md, section 2.2). A YAML or JSON file without the key is a scenario of version 1.

Version 1 expressions must never be silently reinterpreted as version 2 expressions.

Migration tooling may translate supported constructs and report cases requiring manual review.

## 36.2. Recommended implementation order

| Phase | Deliverables |
|---|---|
| 1 | Lexer, source locations, parser, formatter and diagnostics |
| 2 | Types, expressions, presence, defaults and pipelines |
| 3 | Command contracts, extension registry and invocation binding |
| 4 | Sequential execution, immutable values and structured results |
| 5 | Module imports, direct invocation and primary parameters |
| 6 | External data conversion and generated invocation types |
| 7 | Repetition, groups, concurrency and cancellation |
| 8 | Secret providers, sessions and recovery |
| 9 | Traits, defaults, embedding and slots |
| 10 | Typed templates, static resources and template tests |
| 11 | Handlers, planning, reconciliation and structured diffs |
| 12 | Strict YAML frontend and cross-representation conformance |
| 13 | Interactive debugging and editor integrations |
| 14 | Ahead-of-time compilation and artifact packaging |

Logical execution boundaries, source mapping and extension contracts must be represented from the earliest implementation phases.

---

# 37. Conformance requirements

A conforming implementation must provide automated tests for at least the following cases.

| Category | Expected behavior |
|---|---|
| Unknown identifier | Compilation error |
| Unknown command property | Compilation error |
| Invalid nested operation | Compilation error |
| Required parameter omitted | Invocation error before effects |
| Explicit null | Preserved through compatible bindings |
| Missing optional field | Preserved through compatible bindings |
| False, zero and empty string | Preserved as actual values |
| `forward args` | Caller defaults excluded |
| `forward params` | Caller defaults included |
| Duplicate primary parameter | Compilation error |
| Positional and named duplicate | Compilation error |
| Primary parameter default | Applied when omitted |
| Module without entry point | Invocation rejected |
| Ambiguous invocation target | Compilation error |
| Command-style module invocation | Equivalent to explicit inclusion |
| Pipeline input mismatch | Compilation error |
| Negative `drop` count | Validation or evaluation error |
| Empty retention input | No removal operations |
| Retention count exceeding input size | No removal operations |
| Retention count equal to zero | All selected entries become candidates |
| Conflicting traits | Compilation error |
| Missing required slot | Compilation error |
| Nested raw GDX | Preservation of textual content |
| Template generation | No repeated interpolation |
| Invalid external data | Typed diagnostic with data path |
| Failed output transformation | No partial publication |
| Skipped command | No argument evaluation or resource acquisition |
| Repeated command | Same semantics as equivalent repeated group |
| Concurrent collection | Deterministic output ordering |
| Session borrowing | No premature resource release |
| Connection loss before dispatch | Safe restoration |
| Connection loss after dispatch | Unknown outcome preserved |
| Sensitive values | Protected throughout diagnostics |
| Handler deduplication | Once per owning scope |
| Cancellation | No detached local operations |
| Match without a fitting case | Evaluation error; no case runs |
| Duplicate pattern in a match | Compilation error |
| Module written for `host` | Same events on a local and on a remote session |
| Secret in a process argument | Compilation error without `expose`; redacted with it |
| Value in a command line | One argument of the program, whatever the value holds |
| Value in a script | A variable of the shell; the text of the script does not depend on it |
| Mixed `int` and `float` operands | Compilation error |
| Operation outside the profile of the target | Compilation error |
| Dry run | No call that changes a machine; a step with an unknown guard is neither performed nor skipped |
| State operation on a machine that has the state | Probes only; `changed` is `false` |
| Compiled execution | Equivalent observable semantics |
| YAML representation | Equivalent semantic execution plan |
| Debugging | Reconstructable logical call stack |

---

# 38. Specification review status

The following checks were performed during preparation of Draft 2.

| Check | Result |
|---|---:|
| Handwritten positive syntax samples | 64 accepted |
| Generated invocation and expression combinations | 540 accepted |
| Negative syntax samples | 48 rejected |
| Multiple parses among accepted samples | 0 detected |
| Primary argument binding and retention behavior checks | 16 passed |

The ambiguity review used an independent temporary grammar recognizer capable of retaining multiple parses.

Relaxing individual contextual token restrictions reproduced ambiguities involving `each`, `values`, `outputs`, `collect`, `is null`, trait defaults and optional slots. Restoring those restrictions eliminated the competing parses in the tested cases.

These checks increase confidence in the grammar. They do not constitute a formal proof of global unambiguity or conformance of a production implementation.

Draft 3 adds `match`, `description` and sessions without settings to the grammar. The grammar of section 33 is now checked against the parser of the reference implementation on every example of this document and on mutations of the examples.

The remaining specification work includes:

- The format of the checked plan, the event stream and the protocol for extensions in a separate process ([README.md](README.md)).
- The GDX modules of the composed standard operations.
- A reference lexer covering all Unicode and interpolation edge cases.
- Complete machine-readable extension schemas.
- Exhaustive type-checking tests.
- Cross-backend execution equivalence.
- Resource recovery and cancellation tests.
- Filesystem race handling for destructive operations.
- Versioned extension compatibility rules.

The proposed module invocation syntax, primary parameter rules, pipeline operator and contextual keyword restrictions are consolidated design decisions for Draft 2.

---

## Final architectural principle

GDX has a small set of fundamental semantic mechanisms.

- **Values** describe data.
- **Expressions** transform data.
- **Operations** interact with external systems.
- **Contracts** define inputs, outputs and resource requirements.
- **Scopes** define visibility and ownership.
- **Composition** combines reusable behavior.
- **Policies** define execution and recovery.
- **Extensions** introduce domain-specific capabilities.

Everything else should build upon these mechanisms.

A file retention operation can begin as a seven-line scenario, evolve into a reusable GDX module and eventually become a native extension supporting inspection, planning, reconciliation and structured diffs.

Its callers can retain the same public syntax throughout that evolution, provided the operation contract remains compatible.

```gdx
retention "/opt/application/releases":
    keep: 5

    using:
        h: remote
```

**That is the intended extensibility model of GDX.**

---

# Appendix A. File retention

### `retention.gdx`

```gdx
primary param dir: string
param keep: int = 5

session h: ssh

h.list dir as files:
    kind: "file"

values:
    old: files.output
        |> sortBy("name")
        |> reverse
        |> drop(keep)

h.file entry.path:
    each: entry in old
    state: "absent"
```

### `main.gdx`

```gdx
import "./retention.gdx" as retention

session remote: ssh

retention "/opt/application/releases":
    keep: 5

    using:
        h: remote
```

### Applying the same module to multiple directories

```gdx
import "./retention.gdx" as retention

param directories: list[string]
session remote: ssh

retention dir:
    each: dir in directories
    concurrency: 3
    keep: 5

    using:
        h: remote
```

### Direct translation of the original scenario

The original scenario can also be expressed without introducing a specialized file-listing operation.

```gdx
primary param dir: string
param keep: int = 5

session h: ssh

h.exec ["ls", "-1", dir] as ls:
    readOnly: true

values:
    old: ls.stdout
        |> trim
        |> lines
        |> sort
        |> reverse
        |> drop(keep)

h.file "$dir/$name":
    each: name in old
    state: "absent"
```

I would recommend the first implementation. It preserves filenames as structured data and avoids parsing command output containing arbitrary whitespace or embedded line breaks.

The retention rule preserves the `keep` lexicographically greatest filenames, matching the ordering intended by the original expression. The first implementation deliberately restricts deletion to regular files. Retention by modification time requires `sortBy("modified")`.

The file provider should define its hidden-file and symbolic-link behavior explicitly. For this example, `h.list` is assumed to exclude hidden entries, list immediate children and return regular files without following symbolic links.

---

# Appendix B. One module for several systems and machines

The module below installs a web server. It runs on the local machine, over SSH and with other privileges, on two families of operating systems.

### `webserver.gdx`

```gdx
param domain: string

session target: host

secret adminPassword: string

target.facts as machine

values:
    family: match machine.output.os.id
        "debian", "ubuntu": "debian"
        "rhel", "rocky", "almalinux": "redhat"

    unit: match family
        "debian": "apache2.service"
        "redhat": "httpd.service"

    configDir: match family
        "debian": "/etc/apache2/conf-enabled"
        "redhat": "/etc/httpd/conf.d"

match family:
    "debian":
        target.exec ["apt-get", "install", "--yes", "apache2"]:
            description: "Installing the web server"

            env:
                DEBIAN_FRONTEND: "noninteractive"

            policy:
                attempts: 3
                delay: 5s

    "redhat":
        target.exec ["dnf", "install", "--assumeyes", "httpd"]:
            description: "Installing the web server"

target.writefile "$configDir/$domain.conf" as config:
    description: "Writing the configuration of $domain"
    permissions: 0o644

    content: f|
        ServerName $domain

target.exec ["htpasswd", "-b", "-c", "/etc/site.htpasswd", "admin", expose(adminPassword)]:
    description: "Setting the password of the administrator"

target.exec ["systemctl", "reload", unit]:
    description: "Reloading $unit"
    when: config.changed ?? true

target.exec ["apachectl", "-v"] as probe:
    readOnly: true

values:
    found: regex.find(probe.stdout, 'Apache/([0-9]+\.[0-9]+\.[0-9]+)')

outputs:
    family: family
    version: found[1] if found is present else ""
```

A system that is not in the list fails at the first `match`, before anything was changed.

### On many servers, as another user

```gdx
import "./webserver.gdx" as webserver

param servers: list[string]

secret deployKey: ssh.identity
secret adminPassword: string

group "Web servers" as sites:
    each: server in servers
    concurrency: 3

    sessions:
        remote: ssh
            host: server
            user: "deploy"
            identity: deployKey

        admin: sudo
            via: remote

    steps:
        webserver as site:
            description: "Setting up the web server on $server"
            domain: server

            using:
                target: admin
                adminPassword: adminPassword

    outputs:
        host: server
        version: site.output.version
```

### On the local machine

```gdx
import "./webserver.gdx" as webserver

secret adminPassword: string

sessions:
    here: local

webserver:
    domain: "localhost"

    using:
        target: here
        adminPassword: adminPassword
```

The module is the same in both cases. It names no transport and no user.
