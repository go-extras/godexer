# godexer

[Declarative command/script executor for Go]

[![Tests](https://github.com/go-extras/godexer/actions/workflows/go-unit-tests.yml/badge.svg?branch=master)](https://github.com/go-extras/godexer/actions/workflows/go-unit-tests.yml)
[![Lint](https://github.com/go-extras/godexer/actions/workflows/go-lint.yml/badge.svg?branch=master)](https://github.com/go-extras/godexer/actions/workflows/go-lint.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/go-extras/godexer.svg)](https://pkg.go.dev/github.com/go-extras/godexer)
[![Go Report Card](https://goreportcard.com/badge/github.com/go-extras/godexer)](https://goreportcard.com/report/github.com/go-extras/godexer)
[![codecov](https://codecov.io/gh/go-extras/godexer/branch/master/graph/badge.svg)](https://codecov.io/gh/go-extras/godexer)
[![Go Version](https://img.shields.io/badge/go-%3E%3D1.26-00ADD8?logo=go)](https://go.dev/dl/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE.md)
[![Status: Alpha](https://img.shields.io/badge/status-alpha-orange.svg)](#project-status)

## Overview

godexer is a small, extensible library to execute declarative “scripts” (pipelines) defined in YAML or JSON. It provides:
- A registry of command types (exec, message, sleep, variable, writefile, foreach) and optional extras (include, SSH)
- Templating for values and descriptions (Go text/template) with helper functions
- Conditional execution via expressions (govaluate) and pluggable evaluator functions
- Simple composition (include, foreach) and hooks-after for post-step logic

Use it to automate local/remote setup tasks, provisioning steps, bootstrapping, CI bits, or any repeatable sequence you want to keep in config but extend in Go.

Target audience: developers, SRE/DevOps engineers, and tool authors who prefer declarative workflows but need programmatic extension points.

## Features
- YAML/JSON scenarios with Go templates for values and descriptions
- Built-ins: exec, message, sleep, variable, writefile, foreach
- Conditions with `requires:` using evaluator functions
  - Defaults: `file_exists`, `strlen`, `shell_escape`
  - Version helpers via subpackage: `version_lt/lte/gt/gte/eq`
- Variables: set and consume, capture command output
- Hooks-after: register named callbacks invoked after steps
- Extensible: register your own command types and value functions
- Optional SSH commands (exec, scp writefile) via `github.com/go-extras/godexer/ssh`

## Requirements
- Go 1.26+ (CI runs on 1.27.x)

## Installation
Add the library to your module:

```sh
go get github.com/go-extras/godexer@latest
# Optional extras
go get github.com/go-extras/godexer/ssh@latest
go get github.com/go-extras/godexer/version@latest
```

## Quick start
A minimal scenario using built-ins and default evaluator functions:

```go
ex, _ := godexer.NewWithScenario(`
commands:
  - type: message
    stepName: hello
    description: 'Hello, {{ index . "name" }}'
  - type: sleep
    stepName: wait
    description: 'Sleeping a moment'
    seconds: 1
`, godexer.WithDefaultEvaluatorFunctions())
_ = ex.Execute(map[string]any{"name": "world"})
```

Practical example with `exec` capturing output and a condition:

```yaml
commands:
  - type: exec
    stepName: uname
    description: 'Capture uname'
    cmd: ["go", "version"]
    variable: go_version
  - type: message
    stepName: show
    description: 'Go version: {{ index . "go_version" }}'
    requires: 'strlen(go_version) > 0'
```

Run the runnable example in this repo:

```sh
go run ./example/local
```

See also the SSH example at `example/ssh` (requires an SSH server and key; see the file header for flags).

## The GDX language (preview)
Version 2 of godexer has its own language with types, values and functions. [spec/](spec) defines it, and [spec/roadmap.md](spec/roadmap.md) says what comes next. The language can still change. YAML and JSON scenarios keep working as before; [docs/from-version-1.md](docs/from-version-1.md) shows how to move one to GDX.

```gdx
## The directory to write to.
primary param dir: string
param name: string = "world"

exec ["uname", "-s"] as system:
    description: "Looking at the system"
    output: trim(result.stdout)

writefile "$dir/hello.txt" as file:
    content: "Hello, $name, from $(system.output)\n"

message "Nothing to do":
    when: not (file.changed ?? true)

outputs:
    path: "$dir/hello.txt"
    changed: file.changed
```

```sh
godexer validate hello.gdx          # names, types and arguments, without running it
godexer run hello.gdx --help        # the parameters of the scenario
godexer run hello.gdx /tmp --name=Ann
```

Every parameter is an option after the path of the scenario. The output of the scenario goes to standard output as JSON; messages and progress go to standard error. The exit code is 1 if the scenario failed, 2 for invalid arguments, and 3 for errors in the scenario ([spec/command-line.md](spec/command-line.md)).

The progress shows the groups, the steps that have a description with their status, the text of `message` after `>`, and a summary:

```text
Prepare the server
  - Installing packages ... ok
  - Writing the configuration ... changed
  > configuration changed: true
- A check that may fail ... failed (GDX5101)
  stderr of exec:
  | boom
5 operations, 1 changed, 1 ok, 1 done, 1 skipped, 1 failed in 251ms
```

`done` is a step that ran and cannot say whether it changed something, such as `exec` without `readOnly`. `-v` adds the steps without a description and the output of every process; `-q` shows only what failed. `--events json` writes the events as JSON lines instead, for another program ([spec/events.md](spec/events.md)).

The same scenario can be written in YAML or JSON. A file whose document starts with `version: 2` is read in the strict YAML form of the language ([spec/yaml.md](spec/yaml.md)); a YAML or JSON file without the key `version` is a scenario of version 1 and works as before.

```yaml
version: 2

params:
  dir:
    description: The directory to write to.
    type: string
    primary: true
  name:
    type: string
    default: world

steps:
  - exec: [uname, -s]
    as: system
    description: Looking at the system
    output: ${{ trim(result.stdout) }}

  - writefile: ${{ dir }}/hello.txt
    as: file
    args:
      content: "Hello, ${{ name }}, from ${{ system.output }}\n"

outputs:
  path: ${{ dir }}/hello.txt
  changed: ${{ file.changed }}
```

An expression stands in `${{ ... }}`; `when`, `each` and the subject of `match` hold an expression without it. Values are read by the rules of the language, not by a YAML schema: `yes`, `on` and `n` are errors, and so are unknown and duplicate keys. Diagnostics point into the YAML file. `godexer validate`, `run`, `test` and `compile` take both forms; `godexer fmt` formats `.gdx` files only.

A scenario can run another scenario like an operation:

```gdx
import "./lib/retention.gdx" as retention

retention "/opt/releases":
    keep: 3
```

The nearest directory above the scenario with a file `godexer.yaml` is the root of the project, and imports cannot leave it. Without such a file, the root is the directory of the scenario. `--project-root` names another one.

A file of the project, such as a module or a resource `bytes "./dist/application"`, can have up to 256 MiB, and all files together up to 1 GiB. `--max-file-size 512MiB` and `--max-project-size 2GiB` change the limits for `run`, `validate`, `test` and `compile`, and so do the keys of `godexer.yaml`:

```yaml
limits:
  file: 512MiB
  project: 2GiB
```

The option wins over the file. [spec/command-line.md](spec/command-line.md) has the units of a size.

`exec` runs a program without a shell. Its command can be a list or one line of text, which the checker splits into words. An inserted value is always one word, whatever it holds, and `|`, `;`, `>` and the other characters of a shell are errors outside single quotes. `sh` runs a script with a shell, for pipelines and redirections. Each inserted value reaches the shell as a variable and never becomes part of the script:

```gdx
param archive: string
param database: string

exec "curl -sS -T $archive ftp://backup.example.com/incoming/"

sh "pg_dump $database | gzip > $archive"
```

The `sh` above runs `sh -e -c 'pg_dump "${gdx_1}" | gzip > "${gdx_2}"'` with `gdx_1` and `gdx_2` in its environment. [spec/gdx.md](spec/gdx.md), sections 12.10 and 12.11, has the rules.

Steps can be repeated, grouped and tried again, and hooks run after a failure or in any case:

```gdx
param servers: list[string]

group "Deploy" as deployed:
    each: server in servers
    concurrency: 5
    maxFailures: 2

    steps:
        exec ["ssh", server, "deploy-app"]:
            on failure:
                exec ["ssh", server, "rollback-app"]

        exec ["curl", "-fsS", "https://$server/health"]:
            policy:
                attempts: 10
                delay: 1s
                backoff: "exponential"
                timeout: 1m

    output: server

output: deployed.items
```

Templates make texts and data from typed parameters. `godexer test` runs the tests that stand next to them:

```gdx
template upstream:
    param name: string
    param servers: list[string]

    section members:
        each: server in servers
        text: "server $server;"

    text: f|
        upstream $name {
            least_conn;
            $[members]
        }

writefile "/etc/nginx/conf.d/app.conf":
    content: render(upstream, "app", ["10.0.0.1", "10.0.0.2"])
```

Sessions run operations on other machines over SSH, and as another user with sudo. Secrets never appear in logs or results, and a handler runs once at the end, after the steps that changed something:

```gdx
param servers: list[string]

secret deployKey: ssh.identity

group "Server":
    each: server in servers

    sessions:
        remote: ssh
            host: server
            user: "deploy"
            identity: deployKey

        admin: sudo
            via: remote

    handler reload:
        admin.exec ["systemctl", "reload", "nginx"]

    steps:
        admin.writefile "/etc/nginx/conf.d/app.conf":
            content: render(upstream, "app", servers)
            notify: reload
```

`fs.stream` refers to a file on a machine without reading it. `writefile` and the `stdin` of `exec` read such a stream, so a file of any size, binary or not, moves from one machine to another in pieces, and the engine never holds all of it:

```gdx
secret key: ssh.identity

sessions:
    build: ssh
        host: "build01"
        user: "ci"
        identity: key

    web: ssh
        host: "web01"
        user: "deploy"
        identity: key

build.fs.stream "/srv/out/app.tar.gz" as artifact

web.writefile "/opt/app/app.tar.gz":
    content: artifact.output
    permissions: 0o644
```

`writefile` writes only if the content differs, and a stream cannot be printed, compared or put into a value. [spec/network.md](spec/network.md), section 10, has the rules.

`godexer run` takes the secret from `--secret-file deployKey=./deploy.key`, from `--secret-env`, from the environment as `GDX_SECRET_deployKey`, from `godexer.yaml`, or asks for it on a terminal. [spec/sessions.md](spec/sessions.md) and [spec/secrets.md](spec/secrets.md) have the rules.

State operations make a machine have a state, on Debian, Ubuntu, the Red Hat family, SUSE and Alpine. They look first and change only what differs, so a scenario can run again and again:

```gdx
package ["nginx", "curl"] as pkg:
    refresh: true

directory "/srv/app":
    permissions: 0o750

service "nginx":
    state: "started"
    enabled: true
```

`package` installs or removes packages with apt, dnf, yum, zypper or apk, `service` starts, stops, restarts or reloads a service with systemd or OpenRC, and `directory` creates a directory and sets its permissions. On a machine that has the state already they report `changed: false`. They need a session with the rights for the change, such as a `sudo` session. [spec/operations.md](spec/operations.md), section 9, lists the exact commands.

A process cannot say what it changed, so `exec` runs every time, unless it names the file that it makes. With `creates` the step is skipped when the path exists, with `removes` when it does not:

```gdx
exec ["tar", "-xzf", "app.tgz", "-C", "/opt/app"]:
    creates: "/opt/app/bin/app"
```

`godexer run --dry-run scenario.gdx` changes nothing and reports what a run would do: the steps a run would perform, a diff of every file that would change, and the steps that depend on a value that only a run gives. Reads are performed, `writefile` compares, and the state operations look without changing. `--exit-code` makes the exit status 4 if a run would do something, and 0 if the machine has the state already. [spec/dry-run.md](spec/dry-run.md) has the rules.

A dry run trusts `readOnly: true`. An `exec` with it runs in a dry run too, so that later steps see its output. Mark only a program that really changes nothing: a dry run on a production machine runs it.

`godexer run --history runs/ scenario.gdx` keeps a record of the run in `runs/`: who ran which scenario, when, the steps with their status and whether they changed something, and the error. Secrets are never recorded. `godexer history runs/` lists the runs, and `godexer history runs/ --last` shows the last one.

`godexer run --history runs/ --resume last scenario.gdx` continues the last run after a failure. The steps that it finished are taken from its record and are not performed again, and the progress shows them as `taken`; the run goes on at the step that failed. The scenario files and the arguments must be the same as in that run. A step whose outcome is unknown, for example because the connection was lost, is performed again only if that is safe; otherwise the run stops and asks for `--resume-unknown=repeat` or `--resume-unknown=done`. A value that the record does not keep, such as a sensitive output, cannot be used by a resumed run. [spec/resume.md](spec/resume.md) has the rules.

An inventory of hosts is typed data: a list of records in a YAML or JSON file that `--args-file` passes, or the output of a program that `json.decode` reads. The scenario selects the hosts, for example by a group, and opens a session for each. [example/inventory](example/inventory) shows a static and a dynamic inventory.

`godexer compile` turns a scenario into Go code. By default the code has a function with a struct for the parameters and a Go type for the output:

```sh
godexer compile deploy.gdx -o deploy/deploy_gen.go
```

```go
out, err := deploy.Deploy(ctx, deploy.DeployParams{Hosts: hosts}, gdx.Options{
	Secrets: map[string]string{"deployKey": key},
	Log:     os.Stderr,
})
```

With `--main` it writes a program with the command line of the scenario, which `go build` turns into one binary that needs nothing else:

```sh
godexer compile deploy.gdx --main -o cmd/deploy/main.go
go build -o deploy ./cmd/deploy
./deploy --args-file hosts.yaml --secret-file deployKey=./deploy.key
```

The code holds the files of the scenario, which are checked again when it first runs. A program that only loads scenarios at run time uses the package [gdx](gdx) directly: `gdx.Load(os.DirFS("scenarios"), "deploy.gdx")`. [example/compiled](example/compiled) has a compiled scenario with its test.

A failure can be repaired in the hooks `on failure` and `always` of an operation, a group or a module invocation. `writefile` with `backup: "/etc/app.conf.bak"` keeps the old content before it changes, so a hook can put it back:

```gdx
fs.stat "/etc/app.conf" as before

writefile "/etc/app.conf" as conf:
    content: config
    backup: "/etc/app.conf.bak"

exec ["systemctl", "restart", "app"]:
    on failure:
        exec ["mv", "/etc/app.conf.bak", "/etc/app.conf"]:
            when: conf.changed == true and before.output != null

        exec ["rm", "/etc/app.conf"]:
            when: conf.changed == true and before.output == null
```

A backup is made only when an existing file changes, so the hooks restore the copy only if the file was there before, and remove a file that the run created.

The extension `godexer/http` talks to web services and moves files. Each operation runs on the machine of its session, so `target.http.check "http://localhost:8080/health"` asks the server from that machine:

```gdx
param version: string
param digest: string
secret apiToken: string
session target: host

target.http.download "https://releases.example.com/app-$version.tar.gz" as artifact:
    to: "/opt/app/app-$version.tar.gz"
    sha256: digest

target.sh "tar -xzf /opt/app/app-$version.tar.gz --directory /opt/app/current":
    when: artifact.changed ?? true

target.http.check "http://localhost:8080/health":
    expect: 200

    policy:
        attempts: 30
        delay: 2s

values:
    deployment:
        version: version

http.post "https://api.example.com/v1/deployments" as created:
    body: json(deployment)

    headers:
        Authorization: "Bearer $apiToken"
        "Content-Type": "application/json"
```

`http.download` fetches nothing if the file already has the digest, and replaces the file in one step only if the content differs. `http.check` tries once; the policy makes it wait. `http.get`, `http.post`, `http.put`, `http.patch` and `http.delete` return `statusCode`, `headers` and `body`, and `http.upload` sends a file over `http`, `https`, `ftp`, `ftps` or `sftp`. The machine needs `curl` 7.32.0 or later. The URL, the headers, the body and the password reach `curl` on its standard input, never on a command line. [spec/network.md](spec/network.md) has the details.

The `body` of a request can be a stream, so a large file goes to a service in pieces. A file of another machine passes through the engine, and the engine never holds all of it. `read` turns a stream into `bytes`, up to a limit:

```gdx
secret key: ssh.identity
secret apiToken: string

sessions:
    db: ssh
        host: "db01"
        user: "backup"
        identity: key

db.fs.stream "/var/backups/db.sql.gz" as dump

http.put "https://backup.example.com/v1/dumps/db.sql.gz":
    body: dump.output

    headers:
        Authorization: "Bearer $apiToken"

db.fs.stream "/var/backups/db.sql.gz.sha256" as sum

read sum.output as digest:
    limit: 128
```

A stream that is read on its own machine stays there: `db.http.put` with the same body sends the file from `db01` without the engine.

Ctrl-C cancels a run. The `always` and `on failure` hooks of the steps that were running still run, for at most 30 seconds; a second Ctrl-C ends them too. [spec/execution.md](spec/execution.md) has the exact rules.

What runs today: parameters, types, values and functions, modules, templates, static resources, secrets, sessions (`local`, `ssh`, `sudo`), handlers, `each`, groups, `match`, policies and hooks, dry runs, and the operations `exec` (with a list or a command line), `sh`, `readfile`, `writefile`, `fs.stat`, `fs.list`, `fs.stream`, `read`, `facts`, `directory`, `package`, `service`, `message`, `sleep` and `fail`, and the network operations `http.get`, `http.post`, `http.put`, `http.patch`, `http.delete`, `http.check`, `http.download` and `http.upload`, on the local machine and through sessions. A dry run performs `http.get` and `http.check`, compares the file of `http.download` with its digest, and leaves out every request that can change a server. Other parts of the language are reported as not supported yet (`GDX2104`).

### Debugging in an editor

`godexer debug` is a debug adapter: an editor starts it and speaks the Debug Adapter Protocol with it on standard input and output. It supports breakpoints with conditions, step over, into and out, pause, the stack of logical frames, the values in scope with sensitive values redacted, and the evaluation of expressions. [spec/command-line.md](spec/command-line.md), "Debugging", has the details.

VS Code starts a debug adapter that an extension declares. A minimal extension needs only a `package.json` with these entries:

```json
"contributes": {
  "languages": [{ "id": "gdx", "extensions": [".gdx"], "aliases": ["GDX"] }],
  "breakpoints": [{ "language": "gdx" }],
  "debuggers": [{ "type": "godexer", "label": "GDX", "program": "./bin/godexer", "args": ["debug"], "languages": ["gdx"] }]
}
```

The `languages` entry makes `.gdx` files the language `gdx`, so that breakpoints can be set in them. Leave it out if another extension already declares the language `gdx`. VS Code resolves `program` relative to the folder of the extension and does not search `PATH`, so copy the `godexer` binary to `bin/` in that folder, or give an absolute path.

`.vscode/launch.json` names the scenario and its command line:

```json
{
  "version": "0.2.0",
  "configurations": [
    {
      "type": "godexer",
      "request": "launch",
      "name": "Debug the scenario",
      "program": "${file}",
      "args": ["--name", "Ann"],
      "env": { "GDX_SECRET_deployKey": "..." },
      "stopOnEntry": false
    }
  ]
}
```

`env` holds variables in which the secrets are looked up before those of `godexer`. The processes of the scenario get the environment of `godexer`, as with `godexer run`.

## CLI logging
- `godexer run --log-level <trace|debug|info|warn|warning|error> scenario.yaml` selects the runtime log threshold.
- If `--log-level` is set, it overrides the legacy `-q` / `--quiet` and `-v` / `--verbose` flags.
- `warning` is accepted as an alias for `warn`.

## Validating scenarios
`godexer validate scenario.yaml` checks a scenario without running it: syntax, command types, `requires` expressions, nested commands, and included files. Files included by a templated name are skipped. In Go, use `Executor.Validate()`. Custom commands can implement `Validator` to add their own checks.

## API documentation
- Package reference: https://pkg.go.dev/github.com/go-extras/godexer
- Subpackages:
  - SSH commands: https://pkg.go.dev/github.com/go-extras/godexer/ssh
  - Version functions: https://pkg.go.dev/github.com/go-extras/godexer/version

## Concepts and built-ins
- Base fields (available on all commands): `type`, `stepName`, `description`, `requires`, `callsAfter`
- exec: run a process; supports env, retries (`attempts`, `delay`), `allowFail`, capture to `variable`
- message: prints description only
- sleep: pause for N seconds
- variable: set a variable from a literal or template
- writefile: write rendered contents to a file
- foreach: iterate over a slice/map; set `keyVar`/`valueVar` and run nested commands
- include (opt-in): register the `include` command by wiring a storage

Register `include` with a filesystem:

```go
cmds := godexer.GetRegisteredCommands()
cmds["include"] = godexer.NewIncludeCommandWithBasePath(os.DirFS("."), "./scripts")
ex, _ := godexer.NewWithScenario(scenario, godexer.WithCommandTypes(cmds))
```

Add version comparison helpers:

```go
ex, _ := godexer.NewWithScenario(scn, godexer.WithDefaultEvaluatorFunctions(), version.WithVersionFuncs())
```

Register a custom evaluator function without depending on `govaluate` types:

```go
ex, _ := godexer.NewWithScenario(scn,
	godexer.WithRegisteredEvaluatorFunction("custom_check", func(args ...any) (any, error) {
		return len(args) == 1, nil
	}),
)
```

SSH commands (exec, scp writefile):

```go
cmds := godexer.GetRegisteredCommands()
cmds["ssh_exec"] = sshexec.NewSSHExecCommand(client, os.Stdout, os.Stderr)
cmds["scp_writefile"] = sshexec.NewScpWriterFileCommand(client)
ex, _ := godexer.NewWithScenario(scn, godexer.WithCommandTypes(cmds))
```

## Contributing
Contributions are welcome! Please:
- Read CONTRIBUTING.md for details on workflow, code style, and testing
- Open issues with clear steps to reproduce
- For PRs: add/adjust tests, run `go test -race ./...`, keep `go mod tidy`, and address lint (`golangci-lint run`)

Links:
- Issues: https://github.com/go-extras/godexer/issues
- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md)

## Project status
Alpha. Expect rapid changes and occasional breaking updates while the API settles.

## License
MIT © 2025 Denis Voytyuk — see [LICENSE.md](LICENSE.md).
