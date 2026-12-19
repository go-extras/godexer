# Moving from version 1 to GDX

Version 1 of godexer reads scenarios in YAML and JSON: a list of `commands` with Go templates in values and govaluate expressions in `requires`. GDX, version 2, is a language with its own syntax, types and a checker. Both run with the same `godexer` command, and version 1 scenarios keep working. This guide shows each construct of version 1 next to its GDX form, so that a scenario can be moved by hand.

[spec/gdx.md](../spec/gdx.md) is the reference of the language.

## The main differences

- **Mistakes stop the run before it starts.** A misspelled name, a wrong field, a value of the wrong type or a condition that does not parse is an error with a position, from `godexer validate` and before `godexer run` does anything. Version 1 ran such a scenario and printed `<no value>` or the raw template.
- **One expression language.** A value and a condition use the same expressions: `$name` or `$(expression)` in a string, and the expression itself elsewhere. There is no `{{ }}` and no separate list of condition functions.
- **Values have types.** A list stays a list and a number stays a number between steps.
- **A step has a result.** `x.stdout`, `x.stderr`, `x.exitCode`, `x.changed`, `x.skipped`, `x.failed` and `x.output` replace the variables that version 1 set by naming convention.
- **Parameters are declared.** A scenario says which inputs it takes, with their types and defaults. They become options of the command line.

## Commands

| Version 1 | GDX |
|---|---|
| `type: exec`, `cmd: [...]` | `exec [...]` |
| `variable: out` on `exec` | `exec [...] as out`, then `out.stdout`, or `output: trim(result.stdout)` and `out.output` |
| `<stepName>_exit_status` | `out.exitCode`; accepted codes with `okCodes` |
| `__step:<name>:skipped` | `out.skipped` |
| `allowFail: true` | `policy:` with `allowFail: true`; then `out.failed` and `out.error.code` |
| `attempts: 3`, `delay: 5` | `policy:` with `attempts: 3` and `delay: 5s` |
| `env: ["K=v"]` | `env:` as a map. The environment of godexer is kept, and `PATH` with it |
| `type: message`, `description: ...` | `message "text"`. A `description` of any step is shown as its progress line |
| `type: sleep`, `seconds: 1` | `sleep 1s` |
| `type: variable` | `values:` with one or more names |
| `type: writefile`, `file`, `contents`, `permissions: "0644"` | `writefile "path":` with `content` and `permissions: 0o644`. It writes only when the content differs, and reports `changed` |
| `type: foreach`, `iterable`, `keyVar`, `valueVar` | `each: x in list` or `each: k, v in map` on a step or a group. Maps are visited in the order of their keys |
| `parentVar`, `.parent.name` | Not needed: a step in a loop sees every name around it |
| `type: include`, `file`, `variables` | `import "./file.gdx" as name`, then `name` as an operation with arguments. Its parameters are checked |
| `requires: 'expr'` | `when: expr` |
| `callsAfter: hook` (a Go function) | `always:` or `on failure:` with steps, or `notify:` and a `handler` |
| `type: password` | No counterpart. Declare a `secret`, or generate a value with a program and mark the result sensitive |
| `type: ssh_exec`, `scp_writefile` with a Go client | A session in a `sessions:` block, `web: ssh` with `host`, `user` and `identity`, then `web.exec [...]` and `web.writefile` |
| `meta.experiments` | Nothing. The language has one expression evaluator |

## Values and conditions

| Version 1 | GDX |
|---|---|
| `'{{ index . "name" }}'`, `'{{ .name }}'` | `"$name"` |
| `'{{ .a }}-{{ .b }}'` | `"$a-$b"` or `"$(a)-$(b)"` |
| `strlen(go_version) > 0` | `len(goVersion) > 0` |
| `shell_escape(x)` | Not needed for `exec`: every element of the list is one argument. For a text that a shell reads, `quote.sh(x)` |
| A missing variable is `<no value>` | A missing name is an error of the check |
| `version_compare(...)` from the `version` package | The functions of [spec/contracts/functions.yaml](../spec/contracts/functions.yaml) |

## An example

Version 1:

```yaml
commands:
  - type: exec
    stepName: uname
    description: 'Capture the Go version'
    cmd: ["go", "version"]
    variable: go_version
  - type: message
    stepName: show
    description: 'Go version: {{ index . "go_version" }}'
    requires: 'strlen(go_version) > 0'
  - type: writefile
    description: 'Write the version'
    file: '{{ .dir }}/version.txt'
    contents: '{{ index . "go_version" }}'
    permissions: '0644'
```

GDX:

```gdx
primary param dir: string

exec ["go", "version"] as goVersion:
    description: "Capture the Go version"
    readOnly: true
    output: trim(result.stdout)

message "Go version: $(goVersion.output)":
    when: len(goVersion.output) > 0

writefile "$dir/version.txt":
    description: "Write the version"
    content: goVersion.output
    permissions: 0o644
```

`readOnly: true` tells godexer that the process changes nothing, so the step reports `changed: false` and a dry run performs it.

## Loops

Version 1:

```yaml
commands:
  - type: foreach
    iterable: servers
    valueVar: server
    commands:
      - type: exec
        cmd: ["ssh", "{{ .server }}", "uptime"]
```

GDX:

```gdx
param servers: list[string]

exec ["ssh", server, "uptime"]:
    each: server in servers
    readOnly: true
```

A group repeats several steps, and `concurrency` runs iterations at the same time:

```gdx
param servers: list[string]

group "Check":
    each: server in servers
    concurrency: 4

    steps:
        exec ["ssh", server, "uptime"]:
            readOnly: true
```

## Other machines

```gdx
param host: string

secret key: ssh.identity

sessions:
    web: ssh
        host: host
        user: "deploy"
        identity: key

    root: sudo
        via: web

web.exec ["uptime"]:
    readOnly: true

root.writefile "/etc/motd":
    content: "managed by godexer\n"
```

The key comes from `--secret-file key=./deploy.key` or from the environment as `GDX_SECRET_key`. No Go code opens the connection.

## Failures and retries

```gdx
exec ["curl", "-fsS", "http://localhost:8080/health"] as health:
    readOnly: true
    policy:
        attempts: 5
        delay: 2s
        allowFail: true

message "the service is down: $(health.error.code)":
    when: health.failed
```

## The command line

| Version 1 | GDX |
|---|---|
| `--var name=value` | `--name=value`, an option that the declared parameter gives. `godexer run scenario.gdx --help` lists them |
| `--var-file vars.yaml` | `--args-file vars.yaml`, checked against the types of the parameters |
| `--var-json '{...}'` | `--args-file` with a JSON file |
| `--var-from-env` | `GDX_SECRET_<name>` for a secret. Other parameters are options |
| `-q`, `-v`, `--log-level` | `-q` and `-v` |
| | `--dry-run`, `--history`, `godexer test`, `godexer compile` are new |

## What has no counterpart, and why

- **Hooks in Go (`callsAfter`).** A scenario describes all of its work, so that the checker, a dry run and a compiled program see it. Code in Go goes into an extension with a contract, or into the program that embeds the scenario.
- **Command types registered at run time.** An operation of GDX has a contract that the checker reads. A custom operation is an extension, or a GDX module.
- **Templates over the whole variable map.** A template in GDX is declared, with typed parameters, and called with `render`.
- **Random passwords.** A random value is not a property of a declarative scenario, which should give the same plan for the same inputs. Pass a secret, or make it with a program in a step.
