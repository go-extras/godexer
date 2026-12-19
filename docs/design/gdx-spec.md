# Godexer Scenario Language (GDX)

**Language specification — Version 2, Draft 1**

| Property | Value |
|---|---|
| Status | Proposed |
| Language | Godexer Scenario Language |
| File extension | `.gdx` |
| External template extension | `.gdxt` |
| Alternative representation | Strict YAML 2 |
| Execution models | Interpreted and ahead-of-time compiled |
| Primary design goal | Human-readable, declarative, composable automation |
| Related proposal | [go-extras/godexer#105](https://github.com/go-extras/godexer/issues/105) |

---

## Abstract

GDX is a declarative, statically checked language for describing automation scenarios.

It supports typed data, reusable scenarios, configuration composition, declarative templates, interaction with external systems, managed sessions, secret providers, parallel execution, recovery policies and structured debugging.

A scenario describes an ordered plan of operations. Operations may declare desired state, execution conditions, dependencies on external resources and recovery behavior.

The language is independent of its implementation language, execution environment and storage format.

Both interpreted and compiled scenarios follow the same execution semantics.

---

# Table of contents

1. [Design principles](#1-design-principles)
2. [Language overview](#2-language-overview)
3. [Source files and lexical conventions](#3-source-files-and-lexical-conventions)
4. [Type system](#4-type-system)
5. [Presence, nullability and missing values](#5-presence-nullability-and-missing-values)
6. [Parameters and invocation contracts](#6-parameters-and-invocation-contracts)
7. [Values and expressions](#7-values-and-expressions)
8. [Strings, escaping and multiline literals](#8-strings-escaping-and-multiline-literals)
9. [Collections and data construction](#9-collections-and-data-construction)
10. [Commands](#10-commands)
11. [Results and output transformation](#11-results-and-output-transformation)
12. [Type conversion and external data](#12-type-conversion-and-external-data)
13. [Groups and iteration](#13-groups-and-iteration)
14. [Execution policies](#14-execution-policies)
15. [Modules and imports](#15-modules-and-imports)
16. [Includes and argument forwarding](#16-includes-and-argument-forwarding)
17. [Embedding and slots](#17-embedding-and-slots)
18. [Traits and defaults](#18-traits-and-defaults)
19. [Declarative templates](#19-declarative-templates)
20. [Static resources](#20-static-resources)
21. [Secrets](#21-secrets)
22. [Sessions and resource management](#22-sessions-and-resource-management)
23. [Connection recovery and operation safety](#23-connection-recovery-and-operation-safety)
24. [Handlers and notifications](#24-handlers-and-notifications)
25. [Error handling](#25-error-handling)
26. [Scopes, execution contexts and debugging](#26-scopes-execution-contexts-and-debugging)
27. [Validation and compilation](#27-validation-and-compilation)
28. [Extensibility](#28-extensibility)
29. [Standard library](#29-standard-library)
30. [YAML representation](#30-yaml-representation)
31. [Complete grammar](#31-complete-grammar)
32. [Complete example](#32-complete-example)
33. [Resolved design decisions](#33-resolved-design-decisions)
34. [Compatibility and implementation roadmap](#34-compatibility-and-implementation-roadmap)

---

# 1. Design principles

## 1.1. Declarative by default

A scenario describes operations, their inputs, their applicability and their desired outcomes.

```gdx
package "nginx":
    version: "1.26.0"
    state: "present"

systemd.service "nginx":
    state: "running"
    enabled: true
```

The implementation determines how to satisfy these declarations.

The language also supports explicitly ordered operations when the underlying task requires them.

```gdx
exec ["go", "test", "./..."]
exec ["go", "build", "./..."]
```

## 1.2. Human readability

Common operations should require minimal syntax.

```gdx
message "Starting deployment"

sleep 5s

exec ["go", "version"] as version

message version.stdout
```

Indentation expresses structural relationships.

## 1.3. One expression language

The same expression language is used for:

- Parameter defaults.
- Computed values.
- Command arguments.
- Conditions.
- Execution policies.
- Templates.
- Output transformations.
- Debugger expressions.

All expression contexts share the same type system and function registry.

## 1.4. Explicit effects

Every interaction with an external system must be represented by an operation or a declared resource dependency.

Expressions are pure.

```gdx
values:
    application: "myapp"
    image: "registry.example.com/$application"
```

```gdx
http.get endpoint as response
```

The following is invalid.

```gdx
values:
    response: http.get(endpoint)
```

## 1.5. Immutable data

Parameters, computed values and published step results are immutable.

There are no mutable global variables or assignment statements.

## 1.6. Composition over procedural abstraction

Reusable behavior is expressed through:

- Includes.
- Embedded scenarios.
- Traits.
- Templates.
- Registered commands.
- Registered pure functions.

## 1.7. Predictable execution

Given the same inputs and external observations, execution must have predictable observable behavior.

Collection ordering, argument binding, failure propagation and merge rules must be defined independently of implementation details.

## 1.8. Implementation independence

The specification defines observable behavior, types and execution contracts.

It does not prescribe:

- A particular implementation language.
- A threading or concurrency model.
- Memory representation.
- Networking libraries.
- A particular compiler backend.

## 1.9. Explicit non-goals

The initial language excludes:

- Mutable variables.
- General-purpose user-defined functions.
- Classes and implementation inheritance.
- Arbitrary runtime code evaluation.
- Unbounded loops.
- Dynamically generated scenario source.
- Dynamic inclusion paths.
- Commands inside expressions.
- Implicit string-to-number or string-to-boolean conversion.
- Implicit access to caller variables.

---

# 2. Language overview

## 2.1. Hello world

```gdx
param name: string = "world"

message "Hello, $name!"
```

## 2.2. Application configuration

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

## 2.3. Remote deployment

```gdx
param servers: list[string]
param release: string

secret deployKey: ssh.identity

group "Deploy application":
    each: server in servers
    concurrency: 3

    sessions:
        remote: ssh
            host: server
            user: "deploy"
            identity: deployKey

            reconnect:
                attempts: 5
                delay: 2s

    steps:
        include "./deploy.gdx":
            release: release

            using:
                target: remote

        http.check "https://$server/health":
            expect: 200

            policy:
                attempts: 10
                delay: 3s
                recovery: "retry"
```

Command names such as `systemd.service`, `http.check` and `ssh` are examples of registered extensions. Their behavior is defined by their respective schemas.

## 2.4. Fundamental constructs

| Construct | Purpose |
|---|---|
| `param` | Declare an incoming data parameter |
| `secret` | Declare a protected dependency |
| `session` | Declare a required session |
| `type` | Define a data structure |
| `values` | Define immutable computed values |
| `resources` | Declare static assets |
| `sessions` | Declare managed external resources |
| `command` | Perform an operation |
| `as` | Bind an operation result |
| `when` | Declare applicability |
| `group` | Organize operations |
| `each` | Apply a declaration to a collection |
| `collect` | Construct a collection |
| `policy` | Configure execution behavior |
| `defaults` | Declare inherited configuration |
| `import` | Load reusable definitions |
| `include` | Invoke another scenario |
| `embed` | Invoke a scenario with supplied implementations |
| `slot` | Declare an extension point |
| `fill` | Supply an implementation |
| `trait` | Declare reusable configuration |
| `use` | Apply a trait |
| `template` | Declare a pure data or text transformation |
| `handler` | Declare a deferred operation |
| `notify` | Schedule a handler following a change |
| `output` | Publish a single value |
| `outputs` | Publish a record of named values |

---

# 3. Source files and lexical conventions

## 3.1. Encoding

Source files use UTF-8.

Both LF and CRLF line endings are accepted. Textual source literals use LF internally.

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

```gdx
my-step
```

This expression represents subtraction.

External field names containing hyphens remain accessible through quoted keys.

```gdx
headers["Content-Type"]
```

## 3.4. Comments

```gdx
# Deploy the application.

exec ["deploy"]    # Run deployment
```

Documentation comments use `##`.

```gdx
## Target servers for deployment.
param servers: list[string]

## Maximum concurrent deployments.
param concurrency: int = 3
```

Documentation comments are available to CLI tools, documentation generators and editor integrations.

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

Explicit backslash-based line continuation is unsupported.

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
| `null` | `null` |
| `any` | Dynamically typed external data |

`int` represents signed 64-bit integers.

`float` represents IEEE 754 binary64 values. Non-finite values are rejected by the core language.

Arithmetic overflow, invalid conversion and division by zero produce errors.

`duration` represents a signed interval with nanosecond precision.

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

The following types are distinct.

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

Record fields may declare:

- A required value.
- A default value.
- Optional presence.
- Nullability.

Records are closed by default. Unknown fields are rejected.

Record compatibility is structural. A source must satisfy the complete target schema, including presence requirements and field types.

Explicit projection is required when discarding undeclared fields.

## 4.4. Type construction

```gdx
values:
    primary: Server
        name: "web01"
        host: "10.0.0.11"
```

The resulting record contains the supplied values and applicable defaults.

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

`ApplicationServer` contains all fields from `NetworkTarget`.

Embedded field collisions are compilation errors.

Structural embedding does not provide inheritance, virtual methods or runtime dispatch.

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

Recursive type definitions are excluded from the initial language version.

## 4.7. Partial records

`partial[T]` derives a record with every top-level field optional.

```gdx
type Settings:
    host: string
    port: int
    description: string?
```

The following type:

```gdx
partial[Settings]
```

is equivalent to:

```gdx
type PartialSettings:
    host?: string
    port?: int
    description?: string?
```

Defaults are not applied when constructing a partial record. They are applied when binding the complete target type.

Partial conversion is shallow.

## 4.8. Dynamic data

`any` is intended for data whose shape cannot be determined statically.

Values of type `any` require explicit narrowing or conversion before use in a strongly typed context.

```gdx
message "Received a string":
    when: payload is string
```

The presence of `any` does not disable validation elsewhere in the program.

## 4.9. Protected and managed types

The language additionally supports:

```gdx
secret[string]
secret[bytes]
session[ssh]
session[http]
```

These types participate in static checking but have additional restrictions on propagation, lifetime and serialization.

---

# 5. Presence, nullability and missing values

Presence and nullability are independent concepts.

## 5.1. Field declarations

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
- An optional slot implementation.

Missing cannot be inserted into a list, interpolated into a string or serialized as a standalone value.

## 5.3. Null

`null` is an explicit value.

```gdx
values:
    description: null
```

A supplied null blocks default application.

Attempting to assign null to a non-nullable type produces an error.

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
|---|---|---|---|---|
| Missing | true | false | false | false |
| `null` | false | true | true | false |
| `""` | false | true | false | true |
| `false` | false | true | false | true |
| `0` | false | true | false | true |
| `[]` | false | true | false | true |

## 5.5. Defaulting

Two fallback operations are provided.

```gdx
default(value, fallback)
```

Uses the fallback only when the value is missing.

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

Both operations evaluate the fallback lazily.

Neither operation suppresses evaluation errors.

## 5.6. Propagation

When a missing value is assigned to an optional named field, that field is omitted.

```gdx
values:
    patch:
        description: user.description
```

If `user.description` is missing, `patch` has no `description` field.

If `user.description` is null, `patch` contains an explicit null.

This distinction is preserved through records, argument binding, output transformation and serialization.

## 5.7. Unknown identifiers

An unknown identifier is always an error.

```gdx
param version: string? = null

message "$(verison ?? 'latest')"
```

The compiler reports the unknown identifier `verison`.

Missing applies only to declared or structurally permitted attributes.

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

The following form is invalid.

```gdx
param x?: string
```

Optional presence without a default is supported by record fields. Scenario parameters must always resolve to a value before execution starts.

## 6.2. Computed defaults

```gdx
param application: string
param root: string = "/opt/$application"
param configDir: string = "$root/config"
param configFile: string = "$configDir/application.yaml"
```

Defaults may reference other declared parameters through pure expressions.

The checker builds a dependency graph. Declaration order is insignificant.

Cyclic dependencies are rejected.

Defaults are evaluated only for omitted arguments.

## 6.3. Parameter blocks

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

The block form also permits structural embedding of imported parameter contracts.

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

The two statements are equivalent.

## 6.5. Generated invocation types

Every scenario exposes three generated types.

| Type | Description |
|---|---|
| `Scenario.Args` | Accepted input before default application |
| `Scenario.Params` | Resolved input after default application |
| `Scenario.Output` | Published result payload |

Given:

```gdx
param release: string
param port: int = 8080
param note: string? = null
```

The generated input contract is equivalent to:

```gdx
type Args:
    release: string
    port?: int
    note?: string?
```

The generated resolved contract is equivalent to:

```gdx
type Params:
    release: string
    port: int
    note: string?
```

Secret and session requirements belong to a separate resource contract.

## 6.6. Invocation validation

Before executing an invocation, the engine must:

1. Resolve supplied argument names.
2. Reject unknown arguments.
3. Check required arguments.
4. Evaluate applicable defaults.
5. Check types and constraints.
6. Verify required resource bindings.
7. Create the invocation scope.

All independently detectable input errors should be reported together.

No operation belonging to the invocation may execute before successful input validation.

---

# 7. Values and expressions

## 7.1. Immutable values

```gdx
param application: string
param release: string

values:
    root: "/opt/$application"
    image: "registry.example.com/$application:$release"
    config: "$root/config.yaml"
```

A `values` block declares pure computed values.

Values within the same block may reference each other independent of declaration order.

Cycles are rejected.

```gdx
values:
    a: b
    b: a
```

Values may depend on parameters, static resources and bindings visible at the declaration site.

They cannot depend on future step results.

## 7.2. Expression operators

Listed from highest to lowest precedence.

| Operators | Meaning |
|---|---|
| `()` `[]` `.` | Function call, indexing, field access |
| Unary `-` | Numeric negation |
| `*` `/` `%` | Multiplicative operations |
| `+` `-` | Additive operations |
| `==` `!=` `<` `<=` `>` `>=` | Comparison |
| `in` `not in` | Membership |
| `is` `has value` | Type and presence tests |
| `not` | Logical negation |
| `and` | Logical conjunction |
| `or` | Logical disjunction |
| `??` | Null and missing coalescing |
| `if ... else` | Conditional expression |

Comparisons, membership and presence tests share one non-associative precedence level.

```gdx
values:
    enabled: environment == "production"
    replicas: 5 if enabled else 1
    region: override ?? "eu-west-1"
    permitted: role in ["admin", "operator"]
```

Chained comparisons are prohibited.

```gdx
0 < port < 65536
```

Use:

```gdx
port > 0 and port < 65536
```

## 7.3. Boolean semantics

Conditions must evaluate to `bool`.

There are no implicit truthiness conversions.

```gdx
when: len(servers) > 0
```

The following is invalid.

```gdx
when: servers
```

`and`, `or`, `??` and conditional expressions use short-circuit evaluation.

## 7.4. Arithmetic

Arithmetic requires compatible types.

- Integer division truncates toward zero.
- Floating-point division requires floating-point operands.
- `%` accepts integers.
- `+` concatenates strings of type `string`.
- Durations support addition and subtraction with durations.
- Multiplication and division of a duration by an integer produce a duration.

Numeric promotion follows explicit conversion rules.

## 7.5. Function calls

```gdx
len(servers)
trim(result.stdout)
join(servers, ", ")
version.lt(current, required)
```

Functions may accept positional and named arguments.

```gdx
formatDate(timestamp, layout: "2006-01-02")
```

Positional arguments must precede named arguments.

Argument names must be unique.

## 7.6. Flow-sensitive type checking

The checker narrows types using conditions.

```gdx
param description: string? = null

message "Description: $description":
    when: description has value
```

Inside the command arguments, `description` is known to be a non-null string.

Type narrowing applies to:

- `when` conditions.
- Short-circuit boolean expressions.
- Conditional expression branches.
- Collection filters.
- Step result predicates.
- Successful completion guarantees.

---

# 8. Strings, escaping and multiline literals

## 8.1. String forms

| Syntax | Interpolation | Escaping | Purpose |
|---|---|---|---|
| `"..."` | Yes | Yes | Ordinary string |
| `'...'` | No | Doubled apostrophe | Literal string |
| `\|` | No | No | Multiline literal |
| `f\|` | Yes | Dollar escaping | Multiline template |
| `>` | No | No | Folded text |
| `f>` | Yes | Dollar escaping | Folded template |

## 8.2. Quoted strings

```gdx
message "Hello, $name!"
message "Line one\nLine two"
message "User: \"$name\""
```

Supported escapes:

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

Unicode escapes must decode to valid Unicode scalar values. Valid surrogate pairs are combined.

## 8.3. Literal strings

```gdx
message 'Hello, $name'
message 'C:\Users\admin'
message '$(hostname)'
message 'It''s a literal string'
```

Backslashes and dollar signs have no special meaning.

## 8.4. Interpolation

Three interpolation forms are available.

```gdx
$name
$(expression)
$[fragments]
```

Simple interpolation consumes exactly one identifier.

```gdx
message "Configuration: $name.conf"
```

Field access requires expression interpolation.

```gdx
message "Version: $(check.stdout)"
message "Found $(len(servers)) servers"
message "Region: $(region ?? 'default')"
```

Escaping examples:

| Source | Result when `name = "John"` |
|---|---|
| `"$name"` | `John` |
| `"$$name"` | `$name` |
| `"$$(name)"` | `$(name)` |
| `"$$$name"` | `$John` |
| `'$name'` | `$name` |

Only non-null scalar values may be interpolated directly.

Records, lists, maps, bytes, missing values and null require explicit handling.

Interpolation occurs exactly once.

```gdx
values:
    name: "John"
    text: 'Hello, $name'

message "$text"
```

Result:

```text
Hello, $name
```

## 8.5. Multiline raw literals

```gdx
writefile "/tmp/script.sh":
    permissions: 0o755

    content: |
        #!/bin/sh

        echo "Hello, $USER"
        echo "Directory: $(pwd)"
```

The content of a raw block is opaque to the language.

Comments, keywords, interpolation markers, quotes and nested block markers are preserved.

## 8.6. Embedding GDX inside GDX

```gdx
writefile "generated.gdx":
    content: |
        param name: string = "world"

        writefile "greeting.txt":
            content: f|-
                Hello, $name!
                Price: $$5
```

The outer scenario produces a valid inner scenario without interpreting its expressions.

Nested raw blocks may contain further GDX documents without requiring new delimiters.

## 8.7. Block indentation

The canonical block content margin is four spaces beyond the indentation of the introducing property.

The scanner removes exactly this margin from each nonempty content line.

Additional indentation and trailing spaces are preserved.

```gdx
values:
    text: |
            first
        second
            third
```

Result:

```text
    first
second
    third
```

A nonempty line indented less than the content margin terminates the block.

Blank lines inside the block are retained until chomping is applied.

The formatter must preserve the decoded content of every literal.

## 8.8. Chomping

| Marker | Behavior |
|---|---|
| `\|-` | Remove all trailing line feeds |
| `\|` | Keep one trailing line feed for a nonempty block |
| `\|+` | Preserve all trailing line feeds |

The same modifiers apply to `f|`, `>` and `f>`.

An empty block evaluates to an empty string.

## 8.9. Folded blocks

```gdx
message:
    text: f>-
        Version $release of $application has been
        successfully deployed to $(len(servers)) servers
        in the $environment environment.
```

Single line breaks between ordinary nonempty lines become spaces.

Blank lines separate paragraphs. Additional indentation preserves line breaks.

## 8.10. Exact long strings

```gdx
values:
    endpoint: (
        "https://$host/api/v2"
        + "/applications/$application"
        + "/releases/$release"
    )
```

Adjacent string literals are never concatenated implicitly.

## 8.11. Block processing order

Block processing follows this order:

1. Identify the source extent.
2. Remove the structural content margin.
3. Normalize source line endings.
4. Apply folding, where requested.
5. Apply chomping to source text.
6. Evaluate interpolation and fragment insertion.

Inserted values are not reinterpreted, folded or independently trimmed.

---

# 9. Collections and data construction

## 9.1. Lists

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

An empty list requires an expected type or explicit construction.

```gdx
param servers: list[string] = []
```

## 9.2. Maps and records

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

```gdx
param labels: map[string] = emptyMap()
```

## 9.3. Lists of records

```gdx
values:
    servers:
        - name: "web01"
          address: "10.0.0.11"

        - name: "web02"
          address: "10.0.0.12"
```

The compact list-of-records notation is syntactic sugar for an indented mapping element.

## 9.4. Indexing

```gdx
servers[0]
labels["region"]
```

An absent map key produces missing.

An invalid list index produces an error.

The `at` function provides optional list access.

```gdx
values:
    first: at(servers, 0) ?? "localhost"
```

## 9.5. Declarative collection construction

`collect` produces a collection through a pure projection.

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

Record construction:

```gdx
values:
    targets: collect
        each: server in servers
        when: server.enabled

        item:
            name: server.name
            address: "$(server.host):$(server.port)"
            region: server.region
```

## 9.6. Map construction

```gdx
values:
    addresses: collect
        each: server in servers
        key: server.name
        item: server.host
```

When `key` is present, the result is a map.

Computed keys must be strings. Duplicate keys produce errors.

## 9.7. Nested collections

```gdx
values:
    inventory: collect
        each: region, hosts in regions

        item:
            region: region

            servers: collect
                each: host in hosts
                when: host.enabled

                item:
                    name: host.name
                    address: host.address
```

## 9.8. Collection evaluation

`collect` follows these rules:

1. Evaluate the input collection once.
2. Bind the current element and optional index or key.
3. Evaluate the optional `when` condition.
4. Evaluate the projected value for applicable elements.
5. Publish the resulting collection.

Lists are traversed in input order.

Maps are traversed in ascending Unicode code-point order of their keys.

A `collect` declaration requires exactly one `each` and one `item`.

---

# 10. Commands

## 10.1. General form

```gdx
command argument as name:
    property: value
```

The primary argument, result binding and property block are syntactically optional.

The command schema determines which arguments are required.

## 10.2. Anonymous commands

```gdx
message "Hello"

sleep 5s

exec ["go", "version"]
```

## 10.3. Named commands

```gdx
exec ["go", "version"] as version

message version.stdout
```

A named command publishes an immutable structured result.

## 10.4. Primary arguments

A command schema may declare one primary argument.

The following forms are equivalent.

```gdx
exec ["go", "version"]
```

```gdx
exec:
    cmd: ["go", "version"]
```

Supplying a primary argument twice is an error.

## 10.5. Named arguments

```gdx
exec ["go", "build", "./..."] as build:
    workdir: "/opt/application"

    env:
        GOOS: "linux"
        CGO_ENABLED: "0"

    policy:
        timeout: 2m
```

## 10.6. Explicit argument blocks

The `args` block provides an unambiguous representation of command arguments.

```gdx
exec as build:
    args:
        cmd: ["go", "build", "./..."]
        workdir: "/opt/application"

    policy:
        timeout: 2m
```

This form is required for command argument names that conflict with structural properties.

Primary arguments, ordinary argument fields and explicit argument blocks participate in one argument binder. Duplicate bindings are errors.

## 10.7. Namespaces

```gdx
http.get endpoint

ssh.exec ["uname", "-a"]

docker.image image

systemd.service "nginx"
```

Command names may be qualified.

The parser does not require command-specific grammar rules.

## 10.8. Environment variables

Commands declaring `env` accept a map.

```gdx
exec ["deploy", release]:
    env:
        APP_ENV: environment
        LOG_LEVEL: "info"
```

The supplied environment extends the command's inherited environment by default.

Environment replacement requires an explicit command option.

The same environment semantics apply to local and remote process commands where supported.

## 10.9. Conditional execution

```gdx
exec ["install-nginx"] as install:
    when: not installed
```

The guard is evaluated before resolving command arguments and acquiring command resources.

If false:

- No operation is performed.
- Arguments are not evaluated.
- No retry is attempted.
- A named step receives a skipped result.
- Notifications and failure hooks are not triggered.

The declaration remains subject to static checking.

---

# 11. Results and output transformation

## 11.1. Common result fields

Every operation has a structured result.

| Field | Type | Meaning |
|---|---|---|
| `status` | `Status` | `success`, `failed`, `skipped` |
| `outcome` | `Outcome` | `notStarted`, `completed`, `unknown` |
| `succeeded` | `bool` | Status is successful |
| `failed` | `bool` | Status is failed |
| `skipped` | `bool` | Status is skipped |
| `changed` | `bool?` | Observed state change or unknown |
| `attempts` | `int` | Operation attempts performed |
| `duration` | `duration` | Elapsed execution time |
| `error` | `Error?` | Structured failure |
| `output` | Declared type | Published output, possibly missing |

The boolean status properties are derived from `status`.

They cannot contradict one another.

## 11.2. Command-specific results

Process commands additionally expose:

| Field | Type |
|---|---|
| `stdout` | Optional `string` |
| `stderr` | Optional `string` |
| `exitCode` | Optional `int?` |

```gdx
exec ["go", "version"] as version

message version.stdout
```

HTTP commands may expose:

```gdx
response.statusCode
response.headers
response.body
```

The command schema defines all additional fields.

Accessing an undeclared field is a compilation error.

## 11.3. Execution result semantics

| Situation | Status | Outcome | Exit code | Changed |
|---|---|---|---|---|
| Successful process | success | completed | `0` | Command-defined |
| Unaccepted exit code | failed | completed | Actual code | Command-defined |
| Process could not start | failed | notStarted | `null` | `false` |
| Connection lost after dispatch | failed | unknown | `null` | `null` unless independently known |
| Guard evaluated to false | skipped | notStarted | Missing | `false` |
| Output conversion failed after successful execution | failed | completed | Preserved | Preserved |

Process success alone does not establish a state change.

For arbitrary process commands, `changed` defaults to unknown unless explicitly determined.

## 11.4. Accepted exit codes

```gdx
exec ["test", "-x", "/usr/sbin/nginx"] as check:
    okCodes: [0, 1]

exec ["install-nginx"]:
    when: check.exitCode == 1
```

`okCodes` declares accepted process completion codes.

It cannot turn a connection failure or failure to start into a successful operation.

## 11.5. Single output

```gdx
exec ["nproc"] as cpu:
    output: parse[int](trim(result.stdout))
```

```gdx
include "./configure.gdx":
    workers: cpu.output
```

An optional type annotation may be supplied.

```gdx
exec ["nproc"] as cpu:
    output: int = parse[int](trim(result.stdout))
```

## 11.6. Multiple outputs

```gdx
exec ["git", "rev-parse", "HEAD"] as git:
    outputs:
        revision: trim(result.stdout)
        code: result.exitCode
```

```gdx
message "Revision: $(git.output.revision)"
```

`outputs` is syntactic sugar for publishing a record.

`output` and `outputs` are mutually exclusive within one declaration.

## 11.7. The result binding

`result` is a contextual binding available in post-execution expressions.

It refers to the original operation result before user-defined output transformation.

```gdx
http.get endpoint as response:
    output: json.decode[ApplicationStatus](result.body)
```

The original command-specific fields remain available.

```gdx
response.body
response.statusCode
response.output
```

## 11.8. Publication rules

Outputs are published atomically after successful evaluation and validation.

A skipped or failed step has no published output.

Raw diagnostic fields may remain available after failure.

A skipped or failed step's declared output fields may be inspected for presence without evaluating unavailable payloads.

A subsequent operation may rely on a preceding operation's successful result when failure would otherwise have terminated execution and the preceding operation cannot be skipped.

---

# 12. Type conversion and external data

## 12.1. Conversion operations

| Operation | Purpose |
|---|---|
| `parse[T](text)` | Parse textual representation |
| `convert[T](value)` | Convert compatible typed data |
| `bind[T](value)` | Validate and construct a typed record |
| `json.decode[T](value)` | Decode JSON |
| `yaml.decode[T](value)` | Decode YAML |
| `json(value)` | Serialize JSON |
| `yaml(value)` | Serialize YAML |

## 12.2. Text parsing

```gdx
values:
    port: parse[int]("8080")
    interval: parse[duration]("30s")
    enabled: parse[bool]("true")
    ratio: parse[float]("0.75")
```

Parsing is strict.

| Expression | Result |
|---|---|
| `parse[int]("42")` | `42` |
| `parse[int]("42abc")` | Error |
| `parse[int]("3.14")` | Error |
| `parse[bool]("true")` | `true` |
| `parse[bool]("yes")` | Error |
| `parse[duration]("5m")` | Five minutes |

Whitespace normalization must be explicit.

```gdx
parse[int](trim(result.stdout))
```

## 12.3. Typed conversion

```gdx
convert[float](42)
convert[string](8080)
convert[int](42.0)
```

Lossy conversion is prohibited by default.

```gdx
convert[int](42.7)
```

The preceding expression produces a conversion error.

## 12.4. External document decoding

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

The same operation applies to command output.

```gdx
exec ["inventory-cli", "list", "--json"] as inventory:
    output: json.decode[list[Server]](
        result.stdout,
        at: "/data/servers",
    )
```

## 12.5. Record binding

```gdx
type Connection:
    host: string
    port: int = 5432
    database: string
```

```gdx
values:
    connection: bind[Connection](configuration)
```

Binding:

1. Validates available fields.
2. Rejects unknown fields.
3. Checks required fields.
4. Applies defaults.
5. Preserves explicit nulls.
6. Validates the resulting record.

`bind` does not implicitly parse strings as numbers.

## 12.6. Binding external data to a scenario contract

```gdx
import "./deploy.gdx" as deploy

http.get configUrl as config:
    output: json.decode[deploy.Args](result.body)

include deploy:
    forward config.output
```

The scenario's input contract is also the schema of the decoded document.

No duplicate schema declaration is required.

## 12.7. Conversion errors

Malformed data, incorrect field types and invalid conversions produce structured errors.

```gdx
parse[int]("invalid") ?? 8080
```

The preceding expression fails.

The fallback operator cannot hide conversion errors.

Extensions may provide explicit tolerant conversion functions, such as `parseOr[T]`, with clearly defined error handling.

---

# 13. Groups and iteration

## 13.1. Groups

A group contains an ordered collection of operations.

```gdx
group "Install application":
    when: not installed

    steps:
        exec ["install-app", release]
        exec ["systemctl", "enable", "app"]
        exec ["systemctl", "start", "app"]
```

A group declares its own lexical scope.

## 13.2. Repeated groups

```gdx
group "Deploy servers":
    each: server in servers

    steps:
        message "Deploying to $server"

        include "./deploy.gdx":
            host: server
            release: release
```

Each iteration creates an independent scope.

## 13.3. List indices

```gdx
group "Check servers":
    each: index, server in servers

    steps:
        message "$(index + 1)/$(len(servers)): $server"
```

## 13.4. Map iteration

```gdx
group "Configure labels":
    each: key, value in labels

    steps:
        message "$key = $value"
```

Map iteration follows deterministic key ordering.

## 13.5. Group conditions

For a repeated group, `when` is evaluated independently for each iteration after binding its iteration variables.

```gdx
group "Deploy active servers":
    each: server in servers
    when: server.enabled

    steps:
        message "Deploying to $(server.name)"
```

A non-repeated group's guard is evaluated once.

## 13.6. Concurrency

```gdx
group "Deploy servers":
    each: server in servers
    concurrency: 5

    steps:
        include "./deploy.gdx":
            host: server
```

`concurrency` must be a positive integer.

The default is `1`.

The limit applies to complete iterations, including their child calls, handlers and cleanup.

For a group without `each`, a concurrency greater than one permits independent child operations to execute concurrently. Such siblings cannot reference one another's results.

Data dependencies requiring ordered execution must be expressed through sequential groups.

## 13.7. Failure limits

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

- No additional iterations are scheduled.
- Running iterations are allowed to finish unless cancellation is requested.
- The group reports failure.
- Completed results remain available for diagnostics.

The default threshold is one unhandled failure.

## 13.8. Group results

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

```gdx
message "Checked $(len(checks.items)) servers"
```

A repeated group publishes its successful iteration outputs in input order.

`checks.items` is shorthand for the repeated group's output collection.

The complete set of iteration statuses, including skipped and failed iterations, is available through execution metadata.

A group cannot expose arbitrary iteration-local variables.

---

# 14. Execution policies

Execution policies describe behavior shared across operation types.

```gdx
exec ["go", "test", "./..."] as tests:
    policy:
        description: "Run application tests"
        timeout: 5m
        attempts: 3
        delay: 5s
        backoff: "exponential"
        maxDelay: 30s
        recovery: "fail"
```

## 14.1. Standard policies

| Property | Type | Default |
|---|---|---|
| `description` | `string` | Generated |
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

Negative durations and non-positive attempt counts are invalid.

## 14.2. Timeout

The effective operation deadline is the earliest applicable deadline from:

- The external invocation.
- Enclosing execution scopes.
- The operation policy.

The deadline covers acquisition, execution, retry delays and output transformation.

Cancellation must be propagated to active operations.

A provider must report whether cancellation is known to have stopped a remote operation.

## 14.3. Retries

```gdx
http.get endpoint:
    policy:
        attempts: 5
        delay: 2s
        backoff: "exponential"
        maxDelay: 15s
```

Retry counters belong to individual executions.

A retry must never modify the loaded scenario.

Standard retry categories include:

- `connection`
- `execution`
- `timeout`
- `decode`

Input validation and configuration errors are never retryable.

Output decoding failures do not trigger automatic repetition of an external operation unless the policy explicitly permits it and operation safety requirements are satisfied.

## 14.4. Failure tolerance

```gdx
exec ["optional-check"] as check:
    policy:
        allowFail: true

message "Optional check failed":
    when: check.failed
```

`allowFail` permits subsequent execution.

The operation retains its actual failure status.

## 14.5. Post-execution conditions

```gdx
exec ["appctl", "update"] as update:
    policy:
        changedWhen: result.stdout == "updated"
        failedWhen: result.exitCode == 2
```

These expressions have access to `result`.

They may refine a completed command's semantic result.

They cannot convert missing execution evidence, transport failures or invalid output into a confirmed success.

---

# 15. Modules and imports

## 15.1. Module identity

Every GDX file is a module.

A module may contain reusable definitions, an executable scenario or both.

## 15.2. Imports

```gdx
import "./lib/types.gdx" as types
import "./lib/policies.gdx" as policies
import "./lib/deploy.gdx" as deploy
```

An import loads declarations into a namespace.

Importing a module never executes its scenario.

```gdx
param server: types.Server
```

```gdx
http.check endpoint:
    use policies.readiness
```

```gdx
include deploy:
    host: host
```

## 15.3. Public declarations

The following declarations may be referenced through a module namespace:

- Types.
- Templates.
- Traits.
- The generated `Args`, `Params` and `Output` types.
- The module's scenario entry point.

Runtime parameters, local values, command results, handlers, secrets and sessions are private to their invocation.

## 15.4. Resolution

Module and resource paths:

- Must be statically known string literals.
- Are resolved relative to the declaring file.
- Must resolve consistently across interpretation and compilation.
- May be provided by a registered module resolver.

A dynamically computed string cannot serve as a module path.

Cyclic imports, scenario calls, trait applications, structural embeddings and template expansions are rejected.

Repeated references to the same module are permitted.

A module definition may be cached. Its invocation state must never be shared implicitly.

---

# 16. Includes and argument forwarding

## 16.1. Isolated invocation

```gdx
include "./deploy.gdx" as deployment:
    host: "web01"
    release: release
```

An included scenario receives only the explicitly bound data and resources.

It does not capture the caller's lexical scope.

## 16.2. Forwarding resolved parameters

```gdx
include "./deploy.gdx":
    forward params
    host: "web01"
```

Matching declared parameter names are forwarded from the caller's resolved parameters.

Unrelated source fields are excluded.

## 16.3. Forwarding supplied arguments

```gdx
include "./deploy.gdx":
    forward args
    host: "web01"
```

Only supplied values are forwarded.

The receiving scenario applies its own defaults to omitted arguments.

## 16.4. Selective forwarding

```gdx
include "./deploy.gdx":
    forward params only [
        release,
        environment,
        timeout,
    ]

    host: server
```

Exclusion is also supported.

```gdx
include "./deploy.gdx":
    forward params except [timeout]

    host: server
```

Named filters are validated against the source contract. Misspelled names are errors.

## 16.5. Forwarding records

```gdx
include "./database.gdx":
    forward configuration.database
```

The source must be a record with a known schema, or a record validated against a known schema.

## 16.6. Passing a context as a nested object

```gdx
include "./audit.gdx":
    deployment: params
    event: "started"
```

The child declares:

```gdx
param deployment: Deployment
param event: string
```

The contract may also accept a generated invocation type.

```gdx
import "./deploy.gdx" as deploy

param deployment: deploy.Params
```

## 16.7. Binding precedence

For each receiving parameter:

1. Use its explicit argument binding, if present.
2. Otherwise, select its forwarded value.
3. Apply the receiving default if the selected value is missing.
4. Report an error if the parameter remains missing.
5. Validate its type.

An explicitly supplied null blocks default application.

An explicit binding evaluating to missing suppresses automatic forwarding of the same name.

Only one `forward` directive is permitted per binding operation.

Forwarding is shallow. Nested records and maps are replaced as complete values unless an explicit merge expression is used.

## 16.8. Forwarding example

Parent:

```gdx
param release: string
param timeout: duration = 2m
```

Child:

```gdx
param release: string
param timeout: duration = 30s
```

When the external caller supplies only `release`:

| Invocation | Child timeout |
|---|---|
| Explicit `release` only | `30s` |
| `forward args` | `30s` |
| `forward params` | `2m` |
| `forward params` and `timeout: 5m` | `5m` |
| `timeout: args.timeout` | `30s` |

## 16.9. Embedding invocation contracts

```gdx
import "./database.gdx" as database

params:
    embed database.Params
    application: string

include database:
    forward args
```

Embedding a generated parameter contract imports its declarations, including their default expressions and documentation.

The defaults are evaluated in the receiving invocation under the imported contract's original binding rules.

An ordinary value of type `database.Params` represents the already resolved record.

---

# 17. Embedding and slots

Embedding provides reusable scenario structures with explicitly declared extension points.

## 17.1. Declaring a slot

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

## 17.2. Filling a slot

### `web.gdx`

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

## 17.3. Slot scope

A slot implementation has access to:

- Its definition-site lexical context.
- Its explicitly supplied slot input.
- Its own local step results.
- Explicitly supplied resources.

It cannot access private variables belonging to the embedded scenario.

The slot input is available through the optional `as` binding.

## 17.4. Default implementations

```gdx
slot verify:
    host: server

    default:
        http.check "https://$server/health":
            expect: 200
```

An explicitly supplied implementation replaces the default.

A default implementation executes in the lexical context of the slot declaration.

## 17.5. Optional slots

```gdx
slot beforeInstall:
    optional: true
    host: server
```

An unfilled optional slot produces a skipped result.

An optional slot cannot require unconditional outputs.

## 17.6. Binding an existing scenario

```gdx
embed "./rolling.gdx":
    hosts: servers

    fill install with "./install.gdx":
        version: release
```

The slot's named inputs are matched against the selected scenario's declared parameters.

Additional arguments are supplied explicitly.

The selected scenario's output contract must satisfy the slot's declared return type.

## 17.7. Validation

The checker rejects:

- Missing required implementations.
- Duplicate fills.
- Unknown slot names.
- Incompatible input or output types.
- Access to private embedded bindings.
- Cyclic expansion.
- Replacement of arbitrary internal operations.

## 17.8. Relationship between include and embed

Both constructs use one invocation model.

`include` invokes a complete scenario using its default slot implementations.

`embed` invokes the same kind of scenario with explicitly supplied slot implementations.

Both preserve invocation boundaries, type checking, resource isolation and debugger frames.

Physical inlining during compilation has no effect on their semantics.

---

# 18. Traits and defaults

## 18.1. Traits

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

## 18.2. Target restrictions

```gdx
trait remote for ssh.exec:
    user: "deploy"
    port: 22
```

```gdx
ssh.exec ["uname", "-a"]:
    use remote
    host: server
```

Applying a trait to an incompatible operation is a compilation error.

A trait may declare multiple compatible target kinds.

```gdx
trait remote for ssh.exec, ssh.writefile:
    user: "deploy"
```

## 18.3. Parameterized traits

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

## 18.4. Trait composition

```gdx
trait longRunning:
    policy:
        timeout: 10m

trait reliable:
    use retry
    use longRunning
```

```gdx
exec ["build"]:
    use reliable
```

Trait dependency cycles are rejected.

## 18.5. Defaults

```gdx
defaults:
    timeout: 30s
    attempts: 3
```

Defaults without a command target contain execution policy fields.

Command-specific defaults may additionally contain command arguments.

```gdx
defaults for ssh.exec:
    user: "deploy"

    policy:
        timeout: 1m
```

## 18.6. Group traits

```gdx
trait production for group:
    defaults:
        timeout: 30s

    defaults for http.check:
        expect: 200

        policy:
            attempts: 10
            delay: 3s
```

```gdx
group "Deploy":
    use production
    each: server in servers

    steps:
        http.check "https://$server/health"
```

Group defaults apply to descendant operations within the same scenario invocation.

They stop at invocation boundaries.

## 18.7. Precedence

Configuration is resolved in ascending priority.

1. Command schema defaults.
2. Scenario defaults.
3. Enclosing group defaults, from outermost to innermost.
4. Applied traits.
5. Explicit local properties.

Within a defaults scope, command-specific defaults take precedence over general policy defaults.

## 18.8. Merge rules

| Situation | Result |
|---|---|
| Distinct record paths | Combined |
| Same property from two traits | Conflict |
| Explicit local property over trait | Local property wins |
| Trait property over default | Trait property wins |
| Missing property | No contribution |
| Explicit null | Overrides lower-priority values |
| List | Entire value replaced |
| Computed map | Entire value replaced |
| Literal nested configuration | Merged by declared field path |

Trait application order does not resolve conflicts.

```gdx
trait fast:
    policy:
        timeout: 5s

trait reliable:
    policy:
        timeout: 1m
        attempts: 3
```

The following is ambiguous.

```gdx
http.get endpoint:
    use fast
    use reliable
```

Resolve explicitly.

```gdx
http.get endpoint:
    use fast
    use reliable

    policy:
        timeout: 30s
```

An optional local property that might be missing does not resolve a static conflict.

## 18.9. Restrictions

Traits cannot introduce:

- Executable operations.
- Failure handlers.
- Arbitrary control flow.
- Hidden resource acquisition.
- New caller-visible bindings.
- Undeclared secret or session requirements.

Reusable execution behavior belongs in scenarios and slots.

---

# 19. Declarative templates

Templates are pure, typed transformations producing text or structured data.

They share GDX expressions and type checking.

## 19.1. Text templates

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

## 19.2. Template-local values

```gdx
template applicationConfig:
    param name: string
    param port: int = 8080

    values:
        root: "/opt/$name"

    text: f|
        application.name=$name
        application.port=$port
        application.root=$root
```

Templates cannot implicitly capture invocation parameters or step results.

External data must be passed explicitly.

## 19.3. Fragment insertion

`$[expression]` inserts a collection of text fragments.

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

Given two enabled nodes, the result is:

```text
backend web
    balance roundrobin
    server web01 10.0.0.11:8080 check
    server web03 10.0.0.13:8080 check
```

Fragment insertion rules:

- The expression must produce `list[string]` or a text section.
- The insertion must occupy an entire logical line.
- The insertion's indentation is applied to every nonempty inserted line.
- An empty collection removes the insertion line.
- One terminal line feed per fragment is consumed before joining.
- The default fragment separator is one line feed.
- Inserted contents are never interpreted again.

Inline collection formatting uses `join`.

```gdx
message "Servers: $(join(servers, ', '))"
```

## 19.4. Sections

A section is a named text projection.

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
template settings:
    param proxy: string? = null

    section proxyConfig:
        when: proxy has value

        text: f|
            proxy.enabled=true
            proxy.url=$proxy

    text: f|
        application.enabled=true
        $[proxyConfig]
```

Sections are shorthand for text collection construction with insertion metadata.

## 19.5. Fragment separators

```gdx
section hosts:
    each: server in servers
    separator: "\n\n"

    text: f|-
        Host $(server.name)
            HostName $(server.address)
            User deploy
```

## 19.6. Template composition

```gdx
template serverLine:
    param node: Node

    text: "server $(node.name) $(node.address) check"
```

```gdx
template backend:
    param nodes: list[Node]

    section members:
        each: node in nodes
        when: node.enabled
        text: render(serverLine, node)

    text: f|
        backend application
            $[members]
```

Recursive template dependencies are prohibited.

## 19.7. Structured data templates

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

Usage:

```gdx
values:
    targets: collect
        each: server in inventory
        item: render(normalizeServer, server)
```

The return type is inferred when no explicit `returns` clause is supplied.

A template contains exactly one of `text`, `data` or `source`.

## 19.8. Structured serialization

```gdx
type UpdateUser:
    name?: string
    description?: string?
    enabled?: bool
```

```gdx
template userPatch returns UpdateUser:
    param source: UpdateUser

    data:
        name: source.name
        description: source.description
        enabled: source.enabled
```

```gdx
message json(render(userPatch, changes))
```

Missing fields are omitted. Nulls, booleans and numeric values retain their types.

Structured formats should generally be generated through typed data and dedicated serializers.

## 19.9. External templates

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

The external template contains:

```nginx
upstream $name {
    least_conn;

    $[members]

    keepalive 32;
}
```

External templates use interpolated block semantics without structural margin removal.

They are loaded and checked with their declaring module.

## 19.10. Template restrictions

Templates may use:

- Parameters.
- Immutable computed values.
- Pure functions.
- Collections.
- Sections.
- Static resources.
- Other templates.

Templates cannot execute commands, establish sessions, resolve new secret providers, inspect the current environment or perform runtime I/O.

## 19.11. Template testing

```gdx
template greeting:
    param name: string

    text: "Hello, $name!"
```

```gdx
test "Basic greeting":
    template: greeting

    input:
        name: "Ada"

    expect: "Hello, Ada!"
```

Template tests compare typed values or exact text, including whitespace and final line feeds.

---

# 20. Static resources

Resources declare immutable assets belonging to a scenario module.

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

```gdx
writefile "/opt/application/bin/app":
    content: resources.application
    permissions: 0o755
```

Resource paths must be static.

Text resources are decoded as UTF-8. Binary resources preserve their original byte sequence.

Resources are resolved during program loading or compilation.

Compiled artifacts may contain declared static resources.

Secret values must never be embedded automatically as static resources.

---

# 21. Secrets

## 21.1. Declarations

```gdx
secret registryToken: string
secret deployKey: ssh.identity
secret databasePassword: string
```

A secret declaration specifies a protected dependency.

Its provider is supplied by the execution environment.

## 21.2. Provider configuration

Example external binding configuration:

```yaml
secrets:
  registryToken:
    provider: env
    name: REGISTRY_TOKEN

  deployKey:
    provider: vault
    path: infrastructure/deployment
    field: ssh_identity

  databasePassword:
    provider: vault
    path: databases/production
    field: password
```

A different environment may bind the same dependencies to different providers.

```yaml
secrets:
  registryToken:
    provider: env
    name: DEVELOPMENT_TOKEN

  deployKey:
    provider: ssh-agent
    identity: development

  databasePassword:
    provider: prompt
    message: Database password
```

Provider configuration is separate from the scenario source.

## 21.3. Sensitive values

Secret sensitivity propagates through derived values.

```gdx
secret token: string

http.get endpoint:
    headers:
        Authorization: "Bearer $token"
```

The interpolated authorization header remains sensitive.

The following operation is invalid.

```gdx
message "Token: $token"
```

The checker rejects sensitive values passed to public sinks.

## 21.4. Sensitive command results

```gdx
exec ["generate-token"] as generated:
    sensitive: ["stdout"]

    output: trim(result.stdout)
```

`generated.output` is sensitive.

An entire operation may be marked sensitive.

```gdx
exec ["generate-credentials"] as credentials:
    sensitive: true

    output: json.decode[DatabaseCredentials](result.stdout)
```

## 21.5. Protected sinks

Command schemas identify arguments that may accept sensitive values.

```gdx
exec ["registry-cli", "login", "--password-stdin"]:
    stdin: registryToken
```

Process command-line arguments and public diagnostic messages reject sensitive data by default.

Secret-aware operations must define their disclosure behavior explicitly.

## 21.6. Secret lifecycle

Providers may support:

- Lazy resolution.
- Expiration.
- Rotation.
- Caching.
- Renewal.
- External authorization.
- Audit events.

A required provider binding must exist before invocation.

Actual retrieval may occur on first use.

Reconnection may request refreshed credentials.

A provider failure cannot silently produce an empty credential or ordinary missing argument.

## 21.7. Redaction

Sensitive values must remain protected in:

- Logs.
- Errors.
- Stack traces.
- Debugger variables.
- Execution history.
- Dry-run output.
- Configuration diffs.
- Generated reports.

Sensitivity must survive conversion, interpolation, forwarding and output transformation.

Public serialization of sensitive data is prohibited.

---

# 22. Sessions and resource management

## 22.1. Session requirements

```gdx
session target: ssh
session registry: http
```

These declarations require existing logical sessions from the caller or execution environment.

```gdx
target.exec ["uname", "-a"]

registry.get "/releases"
```

A session provides operations defined by its registered session type.

## 22.2. Managed sessions

```gdx
param server: string

secret deployKey: ssh.identity
secret apiToken: string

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

## 22.3. Session sharing

```gdx
include "./prepare.gdx":
    using:
        target: remote

include "./deploy.gdx":
    release: release

    using:
        target: remote

include "./verify.gdx":
    using:
        target: remote
```

All three invocations use the same logical session.

A borrowed session cannot be closed by the borrowing scenario.

The borrower does not receive the session's original credentials.

## 22.4. Resource forwarding

Resources are transferred through `using`.

```gdx
include "./deploy.gdx":
    forward params only [release]

    using:
        target: remote
        token: registryToken
```

`forward` never transfers secret or session dependencies implicitly.

Unknown, missing or incompatible resource bindings are errors.

## 22.5. Session ownership

| Ownership | Created by | Released by |
|---|---|---|
| Managed | Declaring scope | Declaring scope |
| Borrowed | External caller or parent | Original owner |
| Shared | Registered resource manager | Resource manager |

A session cannot escape its owner's lifetime.

Sessions cannot be serialized, returned through data outputs or inserted into ordinary data structures.

## 22.6. Session lifetime

A managed session remains available until:

- Its owner has finished scheduling work.
- All dependent operations have completed or been cancelled.
- Applicable handlers have executed.
- Cleanup has completed.

A group declaring sessions under `each` creates separate session instances for every iteration.

## 22.7. Concurrent sessions

The session provider declares whether concurrent operations are supported.

A provider may support:

- Concurrent independent operations.
- Serialized operations.
- A bounded number of concurrent operations.

The engine must respect these constraints independently of group concurrency limits.

---

# 23. Connection recovery and operation safety

## 23.1. Reconnection policy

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

The provider must ensure that reconnection preserves the intended remote identity, authorization requirements and configuration.

A recovery attempt may refresh credentials.

Authentication rejection, remote identity mismatch and invalid configuration require explicit provider-defined handling.

## 23.2. Session states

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

Concurrent operations waiting for the same disconnected session share one recovery procedure.

A failed operation associated with an older connection must not invalidate a successfully restored newer connection.

## 23.3. Recoverable state

Reconnection restores the declared logical access to an external system.

State belonging exclusively to a previous connection may be lost.

Examples include:

- Interactive shell state.
- Working directories established through previous commands.
- Uncommitted transactions.
- Open file positions.
- In-flight request results.

Providers must declare whether particular state can be restored.

## 23.4. Operation recovery

Connection recovery and operation repetition are evaluated independently.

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

Supported recovery strategies:

| Strategy | Behavior after an unknown outcome |
|---|---|
| `"fail"` | Stop and report uncertainty |
| `"retry"` | Permit repetition within the operation's retry budget |
| `"reconcile"` | Inspect actual state and determine the remaining work |

`"fail"` is the default for arbitrary effectful operations.

`"retry"` explicitly authorizes repeated execution when the previous outcome is uncertain.

`"reconcile"` requires provider support.

## 23.5. Recovery decision table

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

An unknown outcome cannot be represented as an ordinary successful operation.

---

# 24. Handlers and notifications

## 24.1. Handler declarations

```gdx
handler reloadNginx:
    exec ["nginx", "-t"]
    exec ["systemctl", "reload", "nginx"]
```

## 24.2. Notification

```gdx
writefile "/etc/nginx/nginx.conf":
    content: mainConfig
    notify: reloadNginx

writefile "/etc/nginx/conf.d/app.conf":
    content: appConfig
    notify: reloadNginx
```

A handler is scheduled when the notifying operation:

- Successfully completes.
- Reports `changed` equal to `true`.

Unknown changes do not silently trigger notifications.

## 24.3. Multiple handlers

```gdx
writefile "/etc/application.conf":
    content: configuration

    notify: [restartApplication, updateMonitoring]
```

## 24.4. Deduplication

A handler runs at most once per owning execution scope during a flush.

The deduplication identity includes the handler declaration and owning invocation or iteration.

Two different hosts do not share a handler queue merely because their handlers have the same name.

## 24.5. Execution order

Handlers execute in first-notification order.

For concurrent work, notification order is determined by logical input order and source order.

Handler dependency cycles are prohibited.

## 24.6. Flush and lifetime

Pending handlers execute before successful completion of the owning scope.

An unhandled failure suppresses its pending success notifications unless an explicit future policy specifies otherwise.

A handler cannot retain references to resources whose lifetime ends before handler execution.

Operations requiring guaranteed cleanup belong in `always`.

---

# 25. Error handling

## 25.1. Failure handlers

```gdx
exec ["deploy", release] as deploy:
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

## 25.2. Group recovery

```gdx
group "Deploy application":
    steps:
        exec ["prepare"]
        exec ["deploy"]
        exec ["verify"]

    on failure:
        message "Deployment failed"

    always:
        exec ["cleanup"]
```

## 25.3. Error preservation

Successful recovery actions do not erase the original error.

If a recovery or cleanup action also fails, all failures must remain available.

`allowFail` controls continuation after failure. It does not rewrite the result.

## 25.4. Execution order

An operation follows this lifecycle.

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

Binding and resource acquisition failures enter the failure path without executing the operation.

Output conversion failures enter the applicable recovery decision when explicitly configured for retry.

## 25.5. Cancellation

Cancellation:

- Stops scheduling new ordinary operations.
- Propagates to active operations.
- Preserves partial diagnostic information.
- Allows bounded cleanup where possible.
- Reports uncertain remote outcomes accurately.

A skipped operation does not execute `always`.

An operation whose execution lifecycle has already begun may require cleanup even when cancellation is requested.

---

# 26. Scopes, execution contexts and debugging

## 26.1. Lexical scopes

The following constructs establish scopes:

- Scenario invocation.
- Group.
- Group iteration.
- Slot implementation.
- Trait application.
- Template rendering.
- Handler execution.
- Collection projection.

Nested lexical blocks may access enclosing bindings.

An included scenario has an independent invocation scope.

Duplicate names and shadowing of visible bindings are prohibited within the same value namespace.

Record field names and argument labels do not declare lexical variables.

## 26.2. Binding availability

| Binding | Availability |
|---|---|
| Parameters | Entire invocation |
| `args` | Entire invocation |
| `params` | Entire invocation |
| Computed values | Declaring scope |
| Step results | Following operations in the same execution sequence |
| Iteration variables | Current iteration |
| `result` | Post-execution expressions and applicable hooks |
| Slot arguments | Corresponding implementation |
| Resources | Declaring scope and explicitly authorized borrowers |

An operation cannot reference a future result or a result from a concurrently executing sibling.

## 26.3. Execution frames

The debugger-visible execution model consists of logical frames.

| Frame | Represents |
|---|---|
| Scenario | Root or invoked scenario |
| Include | Scenario call site |
| Embed | Customized scenario call site |
| Group | Logical operation group |
| Iteration | One collection element |
| Slot | Extension point |
| Fill | Supplied implementation |
| Handler | Deferred operation |
| Command | Executing operation |
| Template | Template evaluation |

Each frame retains:

- Its logical identity.
- Its caller.
- Its lexical scope.
- Its declaration location.
- Its invocation location.
- Its available bindings.
- Its iteration identity, when applicable.
- Its current attempt, when applicable.

Lexical visibility and execution ancestry are independent.

This distinction is required for embedded scenarios and slot implementations.

## 26.4. Parallel execution

Parallel execution creates an execution tree.

```mermaid
flowchart TD
    Root["rollout.gdx"] --> Group["Rollout"]
    Group --> A["web01"]
    Group --> B["web02"]
    Group --> C["web03"]
    A --> DA["deploy.gdx"]
    B --> DB["deploy.gdx"]
    C --> DC["deploy.gdx"]
    DA --> VA["verify.gdx"]
    DB --> VB["verify.gdx"]
    DC --> VC["verify.gdx"]
```

Each active branch has an independently reconstructable stack.

A debugger may represent these branches as logical threads.

## 26.5. Stack traces

Example diagnostic:

```text
error[GDX5203] HTTP health check failed

  GET https://web02/health
  Expected 200, received 503
  Attempt 3 of 3

  at http.check                  verify.gdx:8
  at include "verify.gdx"        deploy.gdx:10
  at include "deploy.gdx"        rollout.gdx:10
  at iteration [1]               rollout.gdx:6
     host = "web02"
  at group "Rollout"             rollout.gdx:5
  at scenario entry              rollout.gdx:1
```

Stack traces must remain reconstructable after compilation and inlining.

## 26.6. Value provenance

The execution environment should retain sufficient metadata to explain the origin of a value.

```text
timeout = 30s

Type
  duration

Origin
  Parameter default

Declared at
  deploy.gdx:3

Caller
  rollout.gdx:10

Reason
  Argument was not supplied by forward args.
```

Configuration provenance should identify inherited defaults, traits, explicit overrides and conversions.

Secret values remain redacted throughout provenance inspection.

## 26.7. Debugging requirements

A conforming debugger should support:

- Breakpoints by source location.
- Conditional breakpoints.
- Step into.
- Step over.
- Step out.
- Stack inspection.
- Variable inspection.
- Pure expression evaluation.
- Parallel branch inspection.
- Session state inspection.
- Retry and recovery inspection.

Debugger expression evaluation cannot execute operations or acquire new resources.

The Debug Adapter Protocol is the recommended editor integration interface.

---

# 27. Validation and compilation

## 27.1. Semantic pipeline

```mermaid
flowchart TD
    GDX["GDX source"] --> Parse["GDX parser"]
    YAML["Strict YAML"] --> Load["YAML loader"]

    Parse --> Model["Common source model"]
    Load --> Model

    Model --> Resolve["Resolve modules and resources"]
    Resolve --> Types["Resolve types and contracts"]
    Types --> Compose["Resolve traits and slots"]
    Compose --> Check["Check expressions and effects"]
    Check --> IR["Typed execution plan"]

    IR --> Interpreter["Interpreter"]
    IR --> Compiler["Compiler"]
    IR --> Analyze["Analysis tools"]
```

## 27.2. Static validation

The checker must detect every error that can be established without external execution.

This includes:

- Invalid syntax.
- Duplicate declarations.
- Unknown identifiers.
- Unknown commands.
- Unknown argument names.
- Unknown policies.
- Invalid function calls.
- Incompatible types.
- Invalid optional-value access.
- Missing required arguments.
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

Static checking covers all branches, including branches whose conditions are statically false.

Validation does not execute external commands or retrieve dynamic secret values.

## 27.3. Diagnostics

Diagnostics contain:

- Stable diagnostic code.
- Severity.
- Source path.
- Source range.
- Human-readable explanation.
- Relevant declaration locations.
- Suggested corrections, where available.

Example:

```text
error[GDX2003] Incompatible argument type

  deploy.gdx:8:10

    cmd: "nginx -v"
         ^^^^^^^^^^

  Expected list[string]
  Found string

  Suggested replacement
    ["nginx", "-v"]
```

External-data diagnostics additionally identify the source operation and data path.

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

## 27.4. Compilation

Compilation operates on the validated execution plan.

A compiled artifact may contain:

- Executable scenario operations.
- Resolved invocation contracts.
- Compiled pure expressions.
- Applied trait configurations.
- Bound slot implementations.
- Compiled templates.
- Static resources.
- Source-location metadata.

A compiled artifact must not require the original scenario parser to execute a statically compiled scenario.

External secret bindings remain external.

Compilation must preserve:

- Argument-binding rules.
- Execution order.
- Presence semantics.
- Error behavior.
- Resource lifetimes.
- Logical stack boundaries.
- Output types.
- Cancellation behavior.

## 27.5. Dry-run and planning

Commands may expose planning capabilities.

A dry run may:

- Evaluate inputs.
- Inspect declared external state through explicitly permitted read-only operations.
- Calculate intended changes.
- Produce structured diffs.
- Predict affected handlers.
- Identify operations whose effects cannot be predicted.

An unavailable runtime value during planning is represented internally as an unknown planned value.

This state is distinct from both missing and null.

A dry run must not invent successful operation results to complete a plan.

---

# 28. Extensibility

Extensibility is part of the language architecture.

The core grammar is independent of individual automation domains.

## 28.1. Extension categories

| Extension | Purpose |
|---|---|
| Command | Perform an external operation |
| Pure function | Calculate a value |
| Data type | Define a value contract |
| Decoder | Convert external representations into typed values |
| Encoder | Serialize typed values |
| Session provider | Manage external connections |
| Secret provider | Resolve protected dependencies |
| Resource resolver | Load static assets |
| Module resolver | Resolve scenario modules |
| Policy | Provide reusable execution semantics |
| Compiler target | Produce executable artifacts |
| Debug adapter | Integrate development tools |

## 28.2. Command schemas

A command registration describes its public language contract.

Illustrative schema:

```yaml
name: exec

primary: cmd

arguments:
  cmd:
    type: list[string]
    required: true

  env:
    type: map[string]
    required: false

  workdir:
    type: string
    required: false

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
  planning: limited
  reconciliation: false
```

Schemas are used for:

- Static checking.
- Documentation.
- Editor completion.
- Invocation binding.
- Output validation.
- Compilation capability checks.

## 28.3. Command capabilities

Extensions may support the following capabilities.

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

A command that cannot reconcile must reject `recovery: "reconcile"` during validation.

## 28.4. Extension isolation

Extensions cannot:

- Introduce new grammar productions.
- Modify lexical scoping rules.
- Inject arbitrary caller-visible variables.
- Override core presence semantics.
- Bypass declared resource requirements.
- Redefine existing operators globally.

Custom policy names should be namespaced to avoid collisions.

## 28.5. Pure functions

Registered pure functions must declare:

- Argument types.
- Return type.
- Optional generic type parameters.
- Error behavior.
- Sensitivity propagation.
- Determinism guarantees.

Pure functions cannot perform observable external operations.

## 28.6. Extension versioning

An execution environment should be able to pin extension versions and schema identities.

A compiled artifact should record the extension contracts against which it was validated.

Incompatible declaration changes must be detected before execution.

---

# 29. Standard library

The following functions constitute the proposed initial standard library.

| Category | Functions |
|---|---|
| Presence | `default` |
| Strings | `trim`, `lower`, `upper`, `split`, `join`, `replace`, `startsWith`, `endsWith`, `contains` |
| Collections | `len`, `at`, `first`, `last`, `flatten`, `unique`, `reverse` |
| Maps | `keys`, `values`, `merge`, `pick`, `omit`, `emptyMap` |
| Ordering | `sort` |
| Numeric | `min`, `max`, `floor`, `ceil`, `round` |
| Conversion | `parse[T]`, `convert[T]`, `bind[T]` |
| Serialization | `json`, `yaml` |
| Decoding | `json.decode[T]`, `yaml.decode[T]` |
| Templates | `render` |
| Escaping | `quote.gdx`, `escape.html`, `escape.xml`, `escape.url` |
| Versions | `version.lt`, `version.le`, `version.eq`, `version.ge`, `version.gt` |

Function signatures and accepted types must be published as part of the standard library reference.

Operations involving files, processes, network access, environment discovery or current time are commands or declared resources.

## 29.1. Core operation set

| Operation | Primary argument | Purpose |
|---|---|---|
| `message` | `string` | Emit a public message |
| `sleep` | `duration` | Wait with cancellation support |
| `exec` | `list[string]` | Execute a local process |
| `readfile` | `string` | Read a runtime file |
| `writefile` | `string` | Manage file contents |
| `fs.stat` | `string` | Inspect filesystem state |
| `password` | `string` | Obtain protected interactive input |

SSH, HTTP, inventory, package management, databases and cloud integrations are provided through registered extensions.

---

# 30. YAML representation

GDX and strict YAML are alternative source representations of the same semantic language.

## 30.1. GDX example

```gdx
param hosts: list[string]

group "Probe":
    each: host in hosts

    steps:
        http.check "https://$host/health":
            expect: 200
```

## 30.2. Equivalent YAML

```yaml
version: 2

params:
  hosts:
    type: list[string]

commands:
  - group: Probe
    each:
      as: host
      in: ${{ hosts }}

    steps:
      - type: http.check
        args:
          url: "https://${{ host }}/health"
          expect: 200
```

Both forms produce equivalent semantic plans, excluding source locations and formatting metadata.

## 30.3. YAML expression rules

A complete expression preserves its type.

```yaml
servers: ${{ hosts }}
port: ${{ port }}
enabled: ${{ enabled }}
```

An interpolated string always produces a string.

```yaml
url: "https://${{ host }}:${{ port }}"
```

Condition fields accept expression source directly.

```yaml
when: enabled and not maintenance
```

Explicit literal content is available through the YAML-specific `!literal` tag.

```yaml
content: !literal |
  message "${{ preserved }}"
```

This permits embedding other template languages or YAML documents without accidental evaluation.

## 30.4. Canonical structural mapping

| GDX | YAML |
|---|---|
| `param name: T` | `params.name.type` |
| Parameter default | `params.name.default` |
| `secret name: T` | `secrets.name.type` |
| `session name: T` | `requiredSessions.name.type` |
| `values` | `values` |
| `resources` | `resources` |
| Managed `sessions` | `sessions` |
| `command x as y` | `type`, `id`, `args` |
| `when` | `when` |
| `policy` | `policy` |
| `group "Name"` | `group`, `steps` |
| `each` | `each.as`, `each.in`, optional `each.key` |
| `collect` | `collect` with `each`, `when`, `key`, `item` |
| `include` | `include`, `args`, `forward`, `using` |
| `embed` | `embed`, `args`, `fills` |
| `slot` | `slot`, `args`, `returns`, `default` |
| `fill` | Entry in `fills` |
| `trait` | Entry in `traits` |
| `use` | Entry in the ordered `use` list |
| `template` | Entry in `templates` |
| `section` | Entry in `sections` |
| `handler` | Entry in `handlers` |
| `notify` | `notify` |
| `on failure` | `onFailure` |
| `always` | `always` |
| `output` | `output` |
| `outputs` | `outputs` |

Structural nodes and data mappings are distinguished by their schema context. Special declaration forms inside ordinary value positions use explicit YAML tags such as `!collect` and `!construct`.

## 30.5. YAML validation

The YAML frontend requires:

- An explicit `version: 2`.
- YAML 1.2 scalar interpretation.
- Duplicate-key rejection.
- Unknown-field rejection.
- Explicit nulls.
- Ordered sequences for executable steps and repeatable declarations.
- The same presence and defaulting rules as GDX.

An empty YAML scalar is rejected when it would ambiguously represent an absent value.

YAML-native merge keys are excluded from the version 2 representation. Composition uses GDX traits and forwarding semantics.

---

# 31. Complete grammar

The following grammar defines the native `.gdx` source syntax.

The grammar uses a PEG-style notation with ordered alternatives.

| Notation | Meaning |
|---|---|
| `A B` | Sequence |
| `A / B` | Ordered choice |
| `A?` | Optional |
| `A*` | Zero or more |
| `A+` | One or more |
| `(A)` | Grouping |
| `!A` | Negative lookahead |
| `"text"` | Literal token |
| `NL` | Logical newline |
| `IN` | Indentation increase |
| `OUT` | Indentation decrease |
| `EOF` | End of file |

Grammar productions use one logical line per rule. Long productions are wrapped for presentation.

The grammar determines syntactic structure. Schema validation, cardinality requirements, visibility, type compatibility and execution restrictions are applied by the semantic checker.

## 31.1. Document and declarations

```ebnf
File
    = Import* Declaration* Step* Output? EOF

Import
    = "import" Path "as" ID NL

Declaration
    = Param
    / Params
    / Need
    / TypeDecl
    / Values
    / Resources
    / Sessions
    / Trait
    / Defaults
    / Template
    / Handler
    / TestDecl

Param
    = "param" ID ":" Type Init? NL

Params
    = "params" ":" NL IN ParamLine+ OUT

ParamLine
    = "embed" QName NL
    / ID ":" Type Init? NL

Init
    = "=" Expr

Need
    = ("secret" / "session") ID ":" Type NL

TypeDecl
    = "type" ID Formals? ":" NL IN Member+ OUT

Formals
    = "[" ID ("," ID)* ","? "]"

Member
    = "embed" Type NL
    / ID "?"? ":" Type Init? NL

Type
    = QName TypeArgs? "?"?

TypeArgs
    = "[" Type ("," Type)* ","? "]"

QName
    = ID ("." ID)*

Path
    = STR / RAW

Values
    = "values" ":" Fields

Resources
    = "resources" ":" NL IN Asset+ OUT

Asset
    = ID ":" ("text" / "bytes") Path NL

Sessions
    = "sessions" ":" NL IN SessionDef+ OUT

SessionDef
    = ID ":" QName Fields

Defaults
    = "defaults" ("for" QName)? ":" Fields

Handler
    = "handler" ID ":" Steps
```

## 31.2. Traits and templates

```ebnf
Trait
    = "trait" ID
      ("for" QName ("," QName)*)?
      ":" NL IN TraitPart+ OUT

TraitPart
    = Param
    / Use
    / Defaults
    / Field

Use
    = "use" QName (":" Fields / NL)

Template
    = "template" ID ("returns" Type)?
      ":" NL IN TemplatePart* Body OUT

TemplatePart
    = Param
    / Values
    / Section

Body
    = "source" ":" Path NL
    / ("text" / "data") ":" Value

Section
    = "section" ID ":" NL IN
      (Each / Guard / Separator)*
      "text" ":" Value
      OUT

Separator
    = "separator" ":" Expr NL

TestDecl
    = "test" Path ":" NL IN
      "template" ":" QName NL
      "input" ":" Value
      "expect" ":" Value
      OUT
```

## 31.3. Operations

```ebnf
Step
    = Group
    / Include
    / Slot
    / Command

Steps
    = NL IN Step+ OUT

Alias
    = "as" ID

Head
    = QName / Path

Command
    = !Special QName PrimaryArg? Alias?
      (":" NL IN CommandPart+ OUT / NL)

Special
    = "import"
    / "param"
    / "params"
    / "secret"
    / "session"
    / "type"
    / "values"
    / "resources"
    / "sessions"
    / "defaults"
    / "handler"
    / "trait"
    / "template"
    / "test"
    / "group"
    / "include"
    / "embed"
    / "slot"
    / "output"
    / "outputs"

PrimaryArg
    = !"as" Expr

CommandPart
    = Common
    / Output
    / Field

Common
    = Use
    / Guard
    / Policy
    / Notify
    / Hook
    / Arguments

Guard
    = "when" ":" Expr NL

Policy
    = "policy" ":" Fields

Notify
    = "notify" ":"
      (ID / "[" ID ("," ID)* ","? "]")
      NL

Hook
    = ("on" "failure" / "always") ":" Steps

Arguments
    = "args" ":" Fields

Output
    = "output" ":" (Type "=")? Value
    / "outputs" ":" Fields
```

## 31.4. Groups

```ebnf
Group
    = "group" Path Alias?
      ":" NL IN GroupPart+ OUT

GroupPart
    = Each
    / Guard
    / Use
    / Defaults
    / Values
    / Sessions
    / Handler
    / Hook
    / Output
    / Limit
    / "steps" ":" Steps

Limit
    = ("concurrency" / "maxFailures")
      ":" Expr NL

Each
    = "each" ":" ID
      ("," ID)?
      "in" Expr NL
```

## 31.5. Includes, embedding and slots

```ebnf
Include
    = ("include" / "embed")
      Head Alias? BindBody

BindBody
    = ":" NL IN BindPart+ OUT
    / NL

BindPart
    = Forward
    / Using
    / Fill
    / Guard
    / Policy
    / Notify
    / Hook
    / Arguments
    / Field

Using
    = "using" ":" Fields

Forward
    = "forward" QName
      (("only" / "except")
      "[" ID ("," ID)* ","? "]")?
      NL

Fill
    = "fill" ID
      ("with" Head BindBody
      / Alias? ":" Implementation)

Implementation
    = NL IN Step* Output? OUT

Slot
    = "slot" ID Alias?
      (":" NL IN SlotPart+ OUT / NL)

SlotPart
    = Guard
    / Using
    / Arguments
    / Returns
    / "default" ":" Implementation
    / "optional" ":" "true" NL
    / Field

Returns
    = "returns" ":" NL IN Member+ OUT
```

## 31.6. Values and collections

```ebnf
Fields
    = NL IN Field+ OUT

Field
    = Key ":" Value

Key
    = ID / STR / RAW

Value
    = Block
    / Collect
    / Construction
    / Nested
    / Expr NL

Block
    = BLOCK

Collect
    = "collect" NL IN CollectPart+ OUT

CollectPart
    = Each
    / Guard
    / "key" ":" Expr NL
    / "item" ":" Value

Construction
    = Type NL IN (Forward / Field)+ OUT

Nested
    = NL IN (Element+ / Field+) OUT

Element
    = DASH Value
```

## 31.7. Expressions

```ebnf
Expr
    = Coalesce ("if" Coalesce "else" Expr)?

Coalesce
    = Or ("??" Coalesce)?

Or
    = And ("or" And)*

And
    = Not ("and" Not)*

Not
    = "not" Not
    / Test

Test
    = Sum (
        Compare Sum
        / "is" ("missing" / "present" / "null" / Type)
        / "has" "value"
      )?

Compare
    = "=="
    / "!="
    / "<="
    / ">="
    / "<"
    / ">"
    / "in"
    / "not" "in"

Sum
    = Product (("+" / "-") Product)*

Product
    = Unary (("*" / "/" / "%") Unary)*

Unary
    = "-" Unary
    / Postfix

Postfix
    = Atom ("." ID / "[" Expr "]")*

Atom
    = Literal
    / Call
    / ID
    / "(" Expr ")"
    / "[" ExprList? "]"

Literal
    = NUM
    / DUR
    / STR
    / RAW
    / "true"
    / "false"
    / "null"

Call
    = QName TypeArgs? "(" Args? ")"

Args
    = Arg ("," Arg)* ","?

Arg
    = (ID ":")? Expr

ExprList
    = Expr ("," Expr)* ","?
```

## 31.8. Lexical grammar

The following productions operate on source characters.

```ebnf
ID
    = Letter (Letter / Digit)*

Letter
    = "a"…"z"
    / "A"…"Z"
    / "_"

Digit
    = "0"…"9"

OctDigit
    = "0"…"7"

HexDigit
    = Digit
    / "a"…"f"
    / "A"…"F"

Integer
    = Digit+

Decimal
    = Integer ("." Integer)?

NUM
    = "0o" OctDigit+
    / Decimal

DUR
    = (Decimal DurationUnit)+

DurationUnit
    = "ns"
    / "us"
    / "ms"
    / "s"
    / "m"
    / "h"

STR
    = DQuote StringPart* DQuote

StringPart
    = Escape
    / Interpolation
    / StringCharacter

RAW
    = SQuote RawPart* SQuote

RawPart
    = SQuote SQuote
    / RawCharacter

Escape
    = Backslash (
        Backslash
        / DQuote
        / "n"
        / "r"
        / "t"
        / "u" HexDigit HexDigit HexDigit HexDigit
      )

Interpolation
    = "$$"
    / "$" ID
    / "$(" Expr ")"

FragmentInsertion
    = "$[" Expr "]"

BlockMarker
    = ("f|"
      / "f>"
      / "|"
      / ">")
      ("+" / "-")?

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
    = CR LF / LF

CR
    = U+000D

LF
    = U+000A
```

Character classes:

| Production | Definition |
|---|---|
| `NonNewline` | Any Unicode scalar except CR and LF |
| `StringCharacter` | Any non-newline scalar except `"`, `\` and `$` |
| `RawCharacter` | Any non-newline scalar except `'` |
| `DASH` | Sequence marker at the beginning of a collection element |
| `BLOCK` | A complete block literal recognized by the block scanner |

## 31.9. Lexical processing rules

The lexical scanner must implement the following conventions.

1. Recognize multi-character operators before their prefixes.
2. Recognize durations before ordinary numeric tokens.
3. Reject numeric literals followed by unrecognized identifier characters.
4. Treat signs as unary operators.
5. Recognize a block marker only in a value position at the end of a logical line.
6. Consume the introducing newline and block contents as one `BLOCK` token.
7. Ignore structural newlines inside balanced parentheses and brackets.
8. Emit an implicit final logical newline when required.
9. Emit remaining dedents before `EOF`.
10. Parse nested interpolation using the ordinary expression scanner.
11. Recognize fragment insertion only in interpolated multiline text.
12. Recognize the sequence marker only at an element boundary followed by whitespace or the end of the line.
13. Normalize compact mapping elements in block lists into an equivalent nested mapping token stream.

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

Structural keywords are contextual.

Reserved declaration and step introducers take precedence in their respective positions. Structural command properties take precedence over ordinary argument fields.

`true`, `false`, `null`, `and`, `or`, `not`, `in`, `is`, `if`, `else` and `as` cannot be bound as value identifiers. They remain valid as field names, property names and argument names.

A decimal integer with a leading zero, such as `0644`, is an error. It means 420 in some languages and 644 in others. The octal form is `0o644`.

An interpolation must be closed on the line where it starts, also inside a block literal. A value that needs several lines belongs in `values`.

An own-line comment belongs to the innermost block that it is indented for.

## 31.10. Semantic cardinality constraints

Some requirements are intentionally enforced after parsing.

| Construct | Constraint |
|---|---|
| Module | Imports precede declarations and executable steps |
| Parameter | Optional invocation parameters require defaults |
| Record field | An optional marker and a default cannot coexist |
| Scenario | At most one public output declaration |
| Command | At most one primary argument |
| Command | At most one guard, policy and output declaration |
| Group | Exactly one `steps` block |
| Group | At most one `each` |
| Collection | Exactly one `each` and one `item` |
| Binding | At most one `forward` |
| Include | No explicit fills |
| Embed | At least one explicit fill |
| Slot | At most one default implementation |
| Slot | Optional and default implementations are mutually exclusive |
| Trait | Compatible targets and nonconflicting configuration |
| Template | Exactly one result body |
| Section | Exactly one text declaration |
| Handler | Unique name within its declaration scope |
| Hook | At most one hook of each kind per owner |

A structural keyword used incorrectly cannot silently fall back to an ordinary command argument. The explicit `args` block resolves property-name collisions.

---

# 32. Complete example

The following example demonstrates a reusable deployment library with typed external configuration, optional discovery, secret injection, managed sessions, traits, includes and parallel execution.

## 32.1. Project structure

```text
main.gdx
rollout.gdx
install.gdx
defaults.gdx
production.yaml
```

## 32.2. `defaults.gdx`

```gdx
trait readiness for http.check:
    param tries: int = 5

    expect: 200

    policy:
        attempts: tries
        delay: 3s
        timeout: 5s
        recovery: "retry"
```

## 32.3. `install.gdx`

```gdx
param release: string

session target: ssh

target.exec ["appctl", "deploy", release]:
    policy:
        timeout: 2m
        recovery: "fail"
```

## 32.4. `rollout.gdx`

```gdx
import "./defaults.gdx" as ops

param servers: list[string]
param release: string
param port: int = 8080

secret identity: ssh.identity

group "Rollout" as batch:
    each: host in servers
    concurrency: 3
    maxFailures: 1

    sessions:
        remote: ssh
            host: host
            user: "deploy"
            identity: identity

            reconnect:
                attempts: 3
                delay: 2s

    steps:
        include "./install.gdx":
            forward params only [release]

            using:
                target: remote

        http.check "https://$host:$port/health":
            use ops.readiness

    outputs:
        server: host
        version: release

outputs:
    hosts: batch.items
```

## 32.5. `main.gdx`

```gdx
import "./rollout.gdx" as rollout

param inventoryUrl: string
param detectPort: bool = true

secret deployKey: ssh.identity

http.get inventoryUrl as inventory:
    expect: 200

    output: json.decode[rollout.Args](
        result.body,
        at: "/data",
    )

exec ["appctl", "port"] as probe:
    when: detectPort and inventory.output.port is missing

    output: parse[int](trim(result.stdout))

include rollout as deployment:
    forward inventory.output

    port: inventory.output.port ?? probe.output

    using:
        identity: deployKey

outputs:
    hosts: deployment.output.hosts
```

## 32.6. External binding configuration

### `production.yaml`

```yaml
secrets:
  deployKey:
    provider: vault
    path: infrastructure/production
    field: deployment_identity
```

## 32.7. External inventory response

```json
{
    "data": {
        "servers": [
            "web01.example.com",
            "web02.example.com",
            "web03.example.com"
        ],
        "release": "1.4.0"
    }
}
```

## 32.8. Expected execution behavior

1. Validate the scenario graph and registered extension contracts.
2. Bind the root parameters and secret requirements.
3. Retrieve the inventory document.
4. Decode the selected document into `rollout.Args`.
5. Discover the application port if permitted and necessary.
6. Bind the complete rollout invocation.
7. Schedule up to three server iterations.
8. Acquire an SSH session for each server.
9. Pass the session to the installation scenario.
10. Verify the application independently of whether installation changed anything.
11. Release iteration-owned sessions.
12. Publish results in input order.

## 32.9. Example successful output

```yaml
hosts:
  - server: web01.example.com
    version: "1.4.0"

  - server: web02.example.com
    version: "1.4.0"

  - server: web03.example.com
    version: "1.4.0"
```

---

# 33. Resolved design decisions

The following decisions consolidate the competing or overlapping proposals considered during the design process.

## 33.1. Removed redundancy

| Earlier proposal | Consolidated design |
|---|---|
| `let` declarations | Immutable `values` blocks |
| Imperative `if` statements | `when` on operations and groups |
| Imperative `for` statements | Declarative `each` |
| Separate `parallel` statement | Group concurrency |
| `try/catch/finally` | `on failure` and `always` |
| `step name = command` | `command as name` |
| Separate mapping language | Typed data templates |
| Separate source and fetch constructs | Scenarios with typed outputs |
| `repeatable` and recovery policies | One `recovery` policy |
| Textual scenario inclusion | Typed scenario invocation |
| Dynamic execution of template expressions | Pure shared expression language |
| Separate template functions | Shared function registry |
| Automatic variables derived from step names | Structured step results |

## 33.2. Retained syntactic sugar

The following equivalent forms are intentionally retained.

| Convenient form | Underlying mechanism |
|---|---|
| Primary command argument | Named argument binding |
| `param` | Entry in the parameter contract |
| Direct parameter identifier | `params.name` |
| `outputs` | Record-valued output |
| `$name` | Simple expression interpolation |
| `section` | Text collection projection |
| `embed` | Scenario invocation with slot implementations |
| `fill ... with` | Slot implementation invoking a compatible scenario |
| `group.items` | Repeated group output collection |
| `secret name: T` | Protected resource requirement |
| `session name: T` | Managed-resource requirement |

## 33.3. Important semantic corrections

### Optional parameters and optional attributes

Optional record fields may remain absent.

Optional scenario parameters must declare defaults.

The original supplied state is preserved in `args`.

### Missing and null

Missing denotes absence. Null denotes an explicit value.

Neither represents an evaluation failure.

### Forwarding and merging

Argument forwarding is explicit and filtered through the receiving contract.

Configuration inheritance does not imply arbitrary lexical visibility.

### Traits and embedding

Traits provide reusable configuration.

Embedded scenarios provide reusable execution structures.

Traits cannot silently introduce additional executable operations.

### Reconnection and recovery

Restoring access to an external system does not establish whether an interrupted operation completed.

The `outcome` field preserves this distinction.

The `changed` field supports unknown state.

### Session ownership

A session belongs to its declaring scope or external owner.

Passing a session grants explicit operational access without implicitly disclosing its credentials.

### Output transformation

Output conversion occurs after execution.

Conversion failure preserves the original operation evidence.

Automatic repetition following conversion failure requires an explicitly compatible recovery policy.

### Templates

Templates use the same types, expressions and presence rules as scenarios.

A third-party scripting language is unnecessary for the core template model.

### Implementation independence

Language-level concepts are expressed through declarations, values, operations, resources, contracts and observable execution behavior.

No implementation-specific runtime abstraction forms part of the language contract.

---

# 34. Compatibility and implementation roadmap

## 34.1. Version 1 compatibility

Existing unversioned YAML scenarios continue to use version 1 behavior.

Version 2 is selected by:

- The `.gdx` source format.
- An explicit `version: 2` YAML declaration.

Version 1 and version 2 must not silently reinterpret one another's expressions.

Migration tooling may translate supported version 1 constructs and report cases requiring manual review.

## 34.2. Recommended implementation order

| Phase | Deliverables |
|---|---|
| 1 | Source locations, diagnostics, lexer, parser, formatter |
| 2 | Types, expressions, presence, defaults, argument binding |
| 3 | Command registry, immutable execution plan, interpreter |
| 4 | Structured results, external conversion, output transformation |
| 5 | Includes, imports, generated invocation contracts |
| 6 | Groups, iteration, concurrency, cancellation |
| 7 | Secrets, sessions, borrowing and recovery |
| 8 | Traits, defaults, embedding and slots |
| 9 | Collections, templates, static resources and template tests |
| 10 | Handlers, planning, reconciliation and structured diffs |
| 11 | Strict YAML frontend and cross-representation conformance |
| 12 | Interactive debugger and editor integration |
| 13 | Ahead-of-time compilation and artifact packaging |

Source mapping, logical frame boundaries and extension contracts must be represented from the first implementation phases, even if the corresponding tools arrive later.

## 34.3. Conformance requirements

A conforming implementation must provide automated tests for at least the following cases.

| Category | Required behavior |
|---|---|
| Unknown identifier | Compilation error |
| Unknown command property | Compilation error |
| Invalid nested operation | Compilation error |
| Required parameter omitted | Invocation error before effects |
| Explicit null | Preserved through compatible bindings |
| Missing optional field | Preserved through compatible bindings |
| Empty string, zero and false | Preserved as actual values |
| `forward args` | Caller defaults excluded |
| `forward params` | Caller defaults included |
| Conflicting traits | Compilation error |
| Missing slot implementation | Compilation error |
| Nested raw GDX | Exact preservation of textual content |
| Template generation | No repeated interpolation |
| Invalid external data | Typed diagnostic with data path |
| Failed output transformation | No partial publication |
| Skipped command | No argument evaluation or resource acquisition |
| Concurrent collection | Deterministic output ordering |
| Session borrowing | No premature resource release |
| Connection loss before dispatch | Safe restoration |
| Connection loss after dispatch | Unknown outcome preserved |
| Sensitive values | Redacted throughout diagnostics |
| Handler deduplication | Once per owning scope |
| Cancellation | No detached local operations |
| Compiled execution | Equivalent observable semantics |
| YAML representation | Equivalent semantic execution plan |
| Debugging | Reconstructable logical call stack |

---

## Specification review status

This draft consolidates the language design discussed so far into a single proposed specification.

I checked the structural grammar using a temporary recognizer against **38 positive and 20 negative syntax samples**, including nested scenarios, generic types, traits, slot implementations, interpolation, typed records, collections and multiline literals. I also checked the YAML example for syntactic validity.

The grammar checks exposed and resolved an omitted structural embedding production and an incorrect assumption about imported scenario aliases.

The following work remains necessary before declaring the specification stable:

- A complete reference lexer and parser implementation.
- Type-checking and execution conformance tests.
- A machine-readable schema for the YAML frontend and extension contracts.
- Precise standard library function signatures and conversion boundaries.
- Cross-backend execution and debugger tests.
- Resource recovery tests using actual external providers.

The design choices in section 33 are my proposed resolutions of the earlier alternatives. They have not yet been accepted as project decisions.

**The central design principle is that GDX gains expressive power through typed data transformation, declarative composition and extensible operations while keeping its execution model small, explicit and observable.**
