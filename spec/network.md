# Network operations and byte streams in GDX

**Status: normative.** Every step of section 13 is implemented. Section 12 lists what is left out and the open points.

This document is the design that issue #126 asks for. It belongs to [gdx.md](gdx.md), Version 2, Draft 3. [contracts/http.yaml](contracts/http.yaml) holds the contracts of the network operations, and [conformance/run/http.yaml](conformance/run/http.yaml) their cases. The type `stream` and `fs.stream` are in [contracts/core.yaml](contracts/core.yaml), and the conformance cases `check/streams.yaml` and `run/streams.yaml` cover them.

Each part of this document became normative when it was implemented together with its conformance cases. Section 13 lists the steps.

---

# 1. Overview

A scenario reaches the network today only through `exec` of `curl` or a similar program, and every piece of data that it reads is a value in memory. This design adds two things.

| Part | What it adds | Sections |
|---|---|---|
| The extension `godexer/http` | Requests with a typed answer: `http.get`, `http.post`, `http.put`, `http.patch` and `http.delete`. A check of a service: `http.check`. Transfers of a file: `http.download` and `http.upload` | 2 to 9 |
| The type `stream` | A reference to bytes that an operation passes on without holding them | 10 and 11 |

The examples of gdx.md already use `http.get` and `http.check`. This design keeps their names, their argument `expect` and their result fields.

```gdx
param version: string
param digest: string

secret apiToken: string
secret backupPassword: string

session target: host

target.http.download "https://releases.example.com/app-$version.tar.gz" as artifact:
    to: "/opt/app/releases/app-$version.tar.gz"
    sha256: digest

target.sh "tar -xzf /opt/app/releases/app-$version.tar.gz --directory /opt/app/current":
    when: artifact.changed ?? true

target.http.check "http://localhost:8080/health":
    description: "Waiting for the application"
    expect: 200

    policy:
        attempts: 30
        delay: 2s

values:
    deployment:
        version: version
        state: "running"

http.post "https://api.example.com/v1/deployments" as created:
    body: json(deployment)

    headers:
        Authorization: "Bearer $apiToken"
        "Content-Type": "application/json"

message "The API answered with the status $(created.statusCode)"

target.http.upload "/var/backups/db.sql.gz":
    to: "ftp://backup.example.com/incoming/"
    user: "backup"
    password: backupPassword
```

The design follows four rules.

- No protocol is written in GDX. The operations are built into an engine or into the runtime library of a compilation target (README.md, "Contracts and profiles").
- A network operation belongs to a machine, as a process does. It runs where its session is.
- A contract says what an operation does. It does not say which program or which library does it.
- A stream is a reference and not an open connection. Nothing stays open between two operations.

---

# 2. The extension

The operations belong to the extension `godexer/http`. A profile that has the extension binds it to the name `http` without a declaration, as it does for `ssh` (sessions.md, section 1).

Each of them is a command whose receiver is the interface `host` (gdx.md, section 25.8). Written without a session, it acts on the machine that runs the engine. Written after a session, it acts on the machine of that session.

```gdx
http.check "https://example.com/health"

remote.http.check "http://localhost:8080/health"
```

A module that declares `session target: host` uses them through `target`, and runs unchanged on `local`, `ssh` and `sudo`.

---

# 3. Where an operation runs

A network operation runs on the machine of its session.

- The connection starts from that machine. Names are resolved there, its routes and its firewall apply, and `localhost` is that machine.
- The settings of that machine apply: the certificates that it trusts, and the proxy that its environment names with `https_proxy`, `http_proxy` and `no_proxy`.
- Under `sudo` the operation works as the user that `sudo` changes to. That user owns a downloaded file and must be able to read an uploaded one.
- The data of `http.download` and of `http.upload` moves between the machine and the server. It does not pass through the engine.

| Session type | The machine has |
|---|---|
| `local` | Nothing, if the engine has a client of its own. Otherwise the program `curl` |
| `ssh`, `sudo` | The program `curl`. For `sha256` also one of `sha256sum`, `shasum` and `openssl` |

A machine that lacks a program fails the operation with `GDX5103`, as for the tools of sessions.md, section 5.3. The same code reports a URL scheme that the program of the machine was built without.

> One way to meet these rules on every session type: run `curl` through the `exec` of the session. Its options, with the URL, the headers and the credentials, go into a configuration that `curl` reads from its input or from a pipe, never into its arguments and never into a file: a process that is killed must leave no secret on the machine. The engine reads the status and the headers that `curl` writes. This needs no new code in a session type.
>
> Another way, for later: the session type opens the connection itself, as SSH does with port forwarding, and a client inside the engine uses it. The machine then needs no program. The contracts allow both, because they do not say how a machine performs a request.

The Go engine takes the first way on every session type, `local` included. It runs a short script with `sh` through the `exec` of the session. The script reads the configuration of `curl` from its standard input into a variable of the shell, and gives it to `curl` through a named pipe in a new directory that only the user of the session can read. The configuration is never written to a file, so a script that is killed leaves no secret behind. The script removes the directory at its end. The body of a request follows the configuration on the same input, and `curl` reads it in pieces. A body from a file of the same machine is read by `curl` from that file. Only public values are arguments of the script: a path, a digest, the permissions and the certificates of `ca`.

| The machine has | For |
|---|---|
| `sh`, `curl` 7.32.0 or later, `mktemp`, `wc`, `tr`, `cat`, `rm` | Every operation |
| `stat`, `readlink`, `chmod`, `chown`, `mv`, `cmp` | `http.download` |
| `awk`, and one of `sha256sum`, `shasum` and `openssl` | `sha256` of `http.download` |

`http.download` writes the content into a file in a new directory next to the target. Only the user of the session can enter that directory. The file gets its owner and its permissions there, and then takes the place of the target in one step.

---

# 4. Common arguments

## 4.1. URLs

| Operation | Schemes |
|---|---|
| The requests, `http.check` | `http`, `https` |
| `http.download`, `http.upload` | `http`, `https`, `ftp`, `ftps`, `sftp` |

- Another scheme is the error `GDX4005`, at the URL.
- A URL is a protected sink (section 9.4). It often holds a token, and a URL that was signed is a secret as a whole.
- A URL can hold a user name and a password. The arguments `user` and `password` are the better place for them.

The transfers carry the name of the extension and also speak `ftp` and `sftp`: for a file, a URL is a URL.

## 4.2. Arguments that several operations have

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `headers` | `map[string]` | None | Headers of the request, for `http` and `https`. The names are public; the values are a protected sink |
| `expect` | `int` | Every status from 200 to 299 | The one status that is a success, from 100 to 599 |
| `user` | `string` | None | The user name for the server: Basic authentication for `http` and `https`, the login for `ftp`, `ftps` and `sftp` |
| `password` | `secret[string]` | None | The password of that user |
| `ca` | `string` | The certificates that the machine trusts | Certificates as PEM text. The server is trusted only if one of them signed its certificate |
| `connectTimeout` | `duration` | `30s` | Above `0s`. The limit for reaching the server |

- A header name is a token of HTTP: letters, digits and ``!#$%&'*+-.^_`|~``. A header value has no line break and no U+0000. A user name has no colon, because Basic authentication separates the user from the password with it. Another value is `GDX4005`, at the argument.
- A scenario that accepts several statuses uses `failedWhen`, which replaces the judgment of the operation: `failedWhen: result.statusCode not in [200, 404]` (execution.md, section 3.3). It is evaluated after every try that got an answer, as it is after an `exec` that got an exit code.
- The certificate of a server is always verified. No argument turns this off, as none does for the key of an SSH server (sessions.md, section 4.2). A server with a certificate of its own authority gets `ca`.
- For `sftp` the key of the server must be in the file of known hosts of the user on the machine.

---

# 5. Requests

`http.get`, `http.post`, `http.put`, `http.patch` and `http.delete` each send one HTTP request with the method of their name, and return the answer as typed values.

| Operation | `body` | `changed` | Capability `reconciliation` |
|---|---|---|---|
| `http.get` | No | `false` | Yes: it only reads |
| `http.post` | Yes | null | No |
| `http.put` | Yes | null | Yes: HTTP defines that sending it twice has the effect of sending it once |
| `http.patch` | Yes | null | No |
| `http.delete` | No | null | Yes, for the same reason |

The method is part of the name, so the contract knows before the run whether an operation only reads and whether it can be repeated.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `url` | `string` | Required, primary | The URL |
| `body` | `stream` | No body | The bytes to send (section 10): a `string` as UTF-8, `bytes`, or a file of a machine. No header is added for it but its length; the author sets `Content-Type` |
| `maxBody` | `int` | 1048576 | Not negative. The largest answer in bytes that the result can hold |
| `redirects` | `int` | 10 | Not negative. How many redirections `http.get` follows. The other requests follow none: a redirection is their answer |
| `readOnly` | `bool` | `false` | For the requests other than `http.get`: the author states that the request changes nothing. `changed` is then `false` |

They also have `headers`, `expect`, `user`, `password`, `ca` and `connectTimeout`.

The length of a body is known before the request starts if the body is a value or a file of the machine of the request. Such a body has the header `Content-Length`. A body from a file of another machine passes through the engine (section 10.4), and its length is known only at its end: HTTP/1.1 sends it in chunks (`Transfer-Encoding: chunked`). A header `Content-Length` or `Transfer-Encoding` of the author replaces the choice of the engine.

| Result field | Type | Value |
|---|---|---|
| `statusCode` | `int` | The status of the answer |
| `headers` | `map[string]` | The headers of the answer. The names are in lower case. Several headers with one name are joined with `, ` in their order |
| `body` | `string` | The body of the answer, decoded like the output of a process (portability.md, section 2.6) |

All three are optional fields of the result (gdx.md, section 16.9). After redirections they describe the last answer.

| What happened | `status` | `outcome` | Result fields | `error` |
|---|---|---|---|---|
| An answer with an accepted status | `success` | `completed` | Present | null |
| An answer with another status | `failed` | `completed` | Present | `GDX5503` |
| An answer whose body is larger than `maxBody` | `failed` | `completed` | `statusCode` and `headers` | `GDX5008` |
| The server was not reached, or is not trusted | `failed` | `notStarted` | Missing | `GDX5501`, `GDX5502` |
| The connection ended before the answer was complete | `failed` | `unknown` | Missing | `GDX5505` |

Where `changed` is null, the engine cannot know what a server did. `changedWhen` says more.

An answer that does not fit into `maxBody` belongs in a file: `http.download`.

```gdx
http.get "https://api.example.com/v1/status" as status:
    output: json.decode[map[string]](result.body)

    policy:
        attempts: 3
        delay: 2s
```

---

# 6. http.check

`http.check` tests once whether a service answers. It keeps nothing of the answer but the status.

It has the arguments `url`, which is primary, `headers`, `expect`, `user`, `password`, `ca` and `connectTimeout`.

- It sends a `GET`. The check succeeds when the status is accepted. A redirection is not followed: it is an answer like every other.
- The result field `statusCode` is the status. It is an optional field, like those of a request.
- `changed` is `false`, and the operation has the capability `reconciliation`.
- A check is one try. To wait for a service, give the operation a policy: `attempts` and `delay`. With the default `retryOn`, a server that cannot be reached and a status that is not accepted are both tried again.

---

# 7. http.download

`http.download` makes a file on the machine have the content that a URL gives.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `url` | `string` | Required, primary | Where the content comes from |
| `to` | `string` | Required | The path of the file on the machine. It names the file, not a directory |
| `sha256` | `string` | No check | The SHA-256 digest that the content must have: 64 hexadecimal digits (`GDX4005`) |
| `permissions` | `int` | As for `writefile` | The permissions of the file |
| `redirects` | `int` | 10 | Not negative. How many redirections are followed |

It also has `headers`, `user`, `password`, `ca` and `connectTimeout`.

It works like `writefile` (operations.md, section 4.2), with the content coming from the server:

1. The rules for a symbolic link, for the directory of the target and for the kind of the target are those of `writefile`.
2. With `sha256`: if the target exists and has this digest, nothing is requested.
3. Otherwise the content is fetched into a new file in the directory of the target.
4. With `sha256`: if the fetched content has another digest, the operation fails with `GDX5506`.
5. If the target exists with the same content and the same permissions, the new file is removed and `changed` is `false`. If only the permissions differ, they are set and `changed` is `true`. Otherwise the new file takes the place of the target in one step and `changed` is `true`.
6. The permissions and the owner follow the rules of `writefile`.
7. After a failure the target is as it was before, and no temporary file is left.

- For `http` and `https` a status outside 200 to 299, after the redirections, is `GDX5503`.
- The operation has no result field of its own.
- It has the capability `reconciliation`: to perform it again does no harm.
- No failure leaves a changed target. A transfer that was interrupted (`GDX5505`) therefore has the outcome `completed` here, not `unknown`. Only a lost session (`GDX5304`) leaves the outcome unknown.

---

# 8. http.upload

`http.upload` sends a file of the machine to a URL.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `path` | `string` | Required, primary | The file on the machine. It is a regular file (`GDX5201`, `GDX5202`, `GDX5203`) |
| `to` | `string` | Required | The URL. If its path ends with `/`, the name of the file is added to it |
| `method` | `string` | `"PUT"` | For `http` and `https`: `PUT` or `POST` |

It also has `headers`, `expect`, `user`, `password`, `ca` and `connectTimeout`.

- For `http` and `https` the content of the file is the body of the request. For `ftp`, `ftps` and `sftp` the file is stored under the name that the URL gives, and replaces a file with that name.
- The result field `statusCode` is an `int?`. It is null for a scheme without a status.
- `changed` is null: the engine cannot know what the server kept. `changedWhen` says more.
- It does not have the capability `reconciliation`. After an unknown outcome the author decides with `recovery: "retry"`.

---

# 9. Rules for all operations

## 9.1. Failures

diagnostics.yaml lists these codes.

| Code | Name | When | `outcome` | Category |
|---|---|---|---|---|
| `GDX5501` | ServerUnreachable | The name of the server cannot be resolved, the server refuses the connection, or it does not answer within `connectTimeout` | `notStarted` | `connection` |
| `GDX5502` | ServerNotTrusted | The certificate or the key of the server is not trusted | `notStarted` | None |
| `GDX5503` | UnacceptedStatus | The server answered with a status that is not accepted | `completed` | `execution` |
| `GDX5504` | RequestRefused | The server refused in a way that is no HTTP status: a login that it does not accept, or a file that it does not have, for `ftp`, `ftps` and `sftp` | `completed` | `execution` |
| `GDX5505` | TransferInterrupted | The connection ended before the answer or the data was complete | `unknown`; `completed` for `http.download` | `connection` |
| `GDX5506` | DigestMismatch | The fetched content does not have the digest of `sha256` | `completed` | None |
| `GDX5008` | DataTooLarge | Data is larger than the limit that the operation has for holding it in memory: `maxBody`, or `limit` of `read` | `completed` | None |

The position of each of them is the operation. A failure of the file on the machine has its code of operations.md, section 7. A failure of the session has its code of sessions.md, section 6.

## 9.2. Retries and time limits

The policies of execution.md, section 3, work as for every operation. Nothing is special for the network.

- A failure with a category is tried again when the policy has tries left and `retryOn` holds the category. A failure without a category is never tried again: a certificate, a digest and a size do not get better.
- A try with the outcome `unknown` is tried again only with `recovery`. The operations with the capability `reconciliation` accept `"reconcile"`: `http.get`, `http.put`, `http.delete`, `http.check` and `http.download`. For `http.post`, `http.patch` and `http.upload` the author states with `"retry"` that the request can be sent again.
- `connectTimeout` limits the time to reach the server. The whole operation has the deadline of `timeout`. When it passes, the operation is ended and fails with `GDX5003` (execution.md, section 3.5).
- A cancellation ends the operation as it ends a process (operations.md, section 3.5).

## 9.3. Dry runs

A dry run ([dry-run.md](dry-run.md)) never changes a server or a file. It performs a network operation only if the operation cannot change anything, and it never sends a request that can.

| Operation | In a dry run |
|---|---|
| `http.get`, `http.check` | Performed. `changed` is `false` |
| `http.post`, `http.put`, `http.patch`, `http.delete` with `readOnly: true` | Performed. The author answers for the assertion, as for `exec` (gdx.md, section 12.7). A body from a stream is read |
| `http.post`, `http.put`, `http.patch`, `http.delete` without it | Left out. `changed` is null and the result fields are unknown (dry-run.md, section 5.1) |
| `http.upload` | Left out. `changed` is null |
| `http.download` | Compares, and fetches nothing |
| `read` | Performed. `changed` is `false` |

The capabilities in contracts/http.yaml say the same: `planning: true` for `http.get` and `http.check`, `planning: conditional` for the four requests, `planning: true` with `application: true` for `http.download`, and no `planning` for `http.upload`.

`http.download` in a dry run sends no request and makes no file, also no temporary one. It applies the rules of a run to the target (section 7, rule 1), and fails as a run fails when a program is missing (section 3). Then it compares:

| The target | `sha256` | `changed` | State |
|---|---|---|---|
| Does not exist | Any | `true` | Planned |
| Has the digest and the permissions | Given | `false` | Performed |
| Has the digest, and other permissions | Given | `true` | Planned |
| Has another digest | Given | `true` | Planned |
| Exists | Not given | Unknown: only the content of the URL can tell | Planned |

These are the values that a run gives if the transfer succeeds. A digest that the content of the URL does not have is found only by a run (`GDX5506`).

A network operation that fails after left-out work does not fail the dry run (dry-run.md, section 6). This is common: a check of a service that a left-out step would start. Such an operation is tried once, whatever its policy says, so a dry run does not wait for a service that is not there.

## 9.4. Sensitive values

| Place | Class of the sink |
|---|---|
| `url` of every operation, `to` of `http.upload` | Protected |
| The values of `headers` | Protected. The names are public |
| `body` | Protected |
| `password` | Protected |
| `user`, `path`, `to` of `http.download`, and every other argument | Public |

- A value that is not public never becomes part of a command line, on no machine. A session type that cannot guarantee this fails the operation with `GDX5002` before it starts (sessions.md, section 5.1).
- An event redacts such a value, as secrets.md, section 7, says. A public URL is shown as it is.
- The result fields are public, as for every operation (secrets.md, section 3). An answer that carries a secret is marked by the author: `sensitive: ["body"]`.
- The message of an error never holds a URL, a header or a part of a body that is not public.

---

# 10. Byte streams

## 10.1. The type

A value of the type `stream` is a reference to a sequence of bytes that lies outside the scenario. It says where the bytes are. It holds none of them.

| Source | How a scenario gets it | What a read does |
|---|---|---|
| A file on a machine | The output of the operation `fs.stream`, on the session of that machine | Reads the file through that session, from its first byte to its last |
| A value | A `bytes` or a `string` value in a place of the type `stream` | Gives the bytes of the value; a `string` as UTF-8 |

`fs.stream` is an operation of `host`. Its primary argument is a path, and its output is the stream. It does not touch the machine: it reads nothing, it does not look whether the file exists, and it does not open the session. `changed` is `false`. A relative path is relative to the working directory of the machine when the stream is read, as for `readfile`.

```gdx
fs.stream "./dist/app.tar.gz" as artifact

remote.writefile "/opt/app/releases/app.tar.gz":
    content: artifact.output
    permissions: 0o644

remote.exec "tar -tzf -" as listing:
    stdin: artifact.output
    readOnly: true
```

## 10.2. Places that take a stream

| Operation | Argument | Today |
|---|---|---|
| `writefile` | `content` | `string` before step 6 |
| `exec`, `sh` | `stdin` | `string` before step 6 |
| `http.post`, `http.put`, `http.patch` | `body` | `string` before step 9 |
| `read` | `source` | New in step 9 |

A `string` in these places means what it means today: the text itself, never the name of a file. A `bytes` value is new there. With it, `writefile` writes a binary file from a static resource.

`read` is the way from a stream to a value. Its primary argument is `source`, and its output is `bytes`.

| Argument | Type | Without it | Meaning |
|---|---|---|---|
| `source` | `stream` | Required, primary | What to read |
| `limit` | `int` | 1048576 | Not negative. The largest number of bytes that the output can hold |

- `read` has no receiver. It reads the stream where its bytes are: a file through the session of that file, which is opened if it is not open (section 10.4).
- A source with more bytes than `limit` fails the operation with `GDX5008`, and the operation has no output. The engine holds at most `limit` bytes and one more.
- A source that fails fails the operation with the code of that failure (section 10.4).
- `changed` is `false`. It has the capability `reconciliation`, and a dry run performs it.
- The output is sensitive if the source is not public. The contract says so with `sensitive: source` on the output (gdx.md, section 30.12).

```gdx
resources:
    wanted: bytes "./VERSION"

remote.fs.stream "/opt/app/VERSION" as file

read file.output as current:
    limit: 64

remote.sh "systemctl restart app":
    when: current.output != resources.wanted
```

## 10.3. What a scenario can do with a stream

`stream` is a resource type (gdx.md, section 4.9), not a data type.

- A `stream`, a `bytes` and a `string` are assignable to `stream`. A `stream` is assignable to nothing else.
- A stream can be the output of `fs.stream`, a value of a `values` block, a choice of `if` and `else`, of `??` or of a `match` value, and an argument of the type `stream`.
- It cannot be an element of a list, a value of a map or a field of a record. No operator and no function takes it. It cannot be inserted into a string.
- It cannot be a parameter of a scenario or of a module. It cannot be an `output` or an entry of `outputs`; the output of `fs.stream`, which its contract declares, is the one exception.
- An operation that has `each` cannot publish a stream, because its result would be a list of streams. The error is at the head of the operation.
- `stream` is not a name that a scenario can declare as a type.

A use against these rules is the error `GDX2402`, at the expression or at the type. A `stream` in a place of another type, such as `string`, is `GDX2402` too. A value of another type in a place of the type `stream`, such as an `int`, is `GDX2301`.

The last rule keeps a stream inside the sequence that made it. The session of its file is visible in that sequence, so a stream never outlives its session, and the checker needs no rule about lifetimes. A module that moves a file takes a path and two sessions, and makes the stream itself.

## 10.4. Reading

1. Only an operation reads a stream. An expression reads nothing: not the content, and not the length. A scenario gets facts about a file from `fs.stat`, and content as a value from `readfile` or `read`.
2. An operation that takes a stream reads it once in every try, from the start to the end. A retry reads it again from the start.
3. A stream can be given to any number of operations, one after the other or at the same time. Every read is on its own. Nothing is shared, and nothing stays open between two operations.
4. Two reads of one stream can give different bytes, as two reads of a file can. A stream is not a copy of a moment.
5. A stream has no limit of size. An implementation moves the bytes in pieces of a bounded size, and its use of memory does not grow with the stream. The limits of portability.md, section 18, are limits of values.
6. If the source fails during a read, the operation that reads fails with the code of that failure, such as `GDX5201` or `GDX5304`, at its own position. It leaves no half result: `writefile` leaves its target as it was, with the outcome `completed` and `changed` `false`, and a process that got a part of its input, or a request that got a part of its body, is ended, with the outcome `unknown`. If the source fails before the process or the request starts, the outcome is `notStarted`. A source session that is lost (`GDX5304`) is lost for the rest of the run as well (sessions.md, section 2.3).

| Source and reader | The bytes move |
|---|---|
| Both on the same session, or both on the machine of the engine | On the machine. They do not pass through the engine |
| On two sessions | Through the engine, piece by piece |
| A value | From the engine to the reader |

The session of a file source is needed when a read begins (sessions.md, section 2.2). It is opened then if it is not open.

`writefile` keeps its rule: it writes only if something differs, and `changed` says whether it wrote. How a machine compares without holding the content is its own business. It can, for example, write the new file first and compare the two files before one replaces the other.

Three rules of `writefile` change when `content` is a stream:

- **Dry run.** The stream is not read. `changed` is unknown, and there is no diff (operations.md, section 4.5).
- **`backup`.** The old content is not compared with the stream before the copy (operations.md, section 4.2, the rule 4 of `backup`), because the stream is read once. A copy is made whenever the target exists.
- **The diff.** Content that is not text, a stream or `bytes` that are not valid UTF-8, has no diff.

**Resumed runs.** The record of a run keeps a stream as its marker (section 10.5), never its bytes, and a stream is not a value that the record holds (resume.md). An operation whose output is a stream and that succeeded in the earlier run is performed again, so the steps after it get a stream that can be read. It has no effect, so this repeats nothing.

## 10.5. Sensitive values and events

A stream has the level of its expression, like every value (secrets.md, section 2). The output of `fs.stream` is public unless the property `sensitive` marks it. Every place of section 10.2 is a protected sink.

An event never shows bytes of a stream. It shows a public stream as its source: for a file the path and the session. The notation of portability.md, section 16, has the marker `$stream` for this, as in `{"$stream": {"file": "/var/backups/db.sql.gz", "session": "web"}}`. `session` is the name of the session in the scenario, or `local` for the machine of the engine; `fs.stream` does not open the session, so it cannot know the name of the machine. A stream made of a `string` or a `bytes` value is shown as that value. The record of a run and the result of a run use the same marker.

## 10.6. The contracts

```yaml
interfaces:
  host:
    commands:
      exec:
        arguments:
          stdin:
            type: stream        # today: string
            sensitive: accept

      writefile:
        arguments:
          content:
            type: stream        # today: string
            required: true
            sensitive: accept

      fs.stream:
        primary: path

        arguments:
          path:
            type: string
            required: true

        result:
          output:
            type: stream

commands:
  read:
    primary: source

    arguments:
      source:
        type: stream
        required: true
        sensitive: accept

      limit:
        type: int
        default: 1048576
        minimum: 0

    result:
      output:
        type: bytes
        sensitive: source

    capabilities:
      cancellation: true
      inspection: true
      planning: true
      reconciliation: true
```

`sh` gets the same `stdin` as `exec`.

---

# 11. Streams in a plan, in a compiled program and in the Rust runtime

A stream costs a plan and a generator almost nothing, because it is a value and not a resource that is open.

- **The plan.** `stream` is one more type in the type grammar. A value of this type is computed and passed like every value. The plan gets no new kind of step, no handle, and no path for cleanup: an operation opens a source when it starts and has closed it when it ends.
- **Generated code.** It never reads a stream. It passes the reference to the operation that reads. The interface between generated code and the runtime library therefore gets one more kind of value and no callback.
- **The value in memory.** A small immutable value with one case for each source: the bytes of a value, or a session and a path. It owns no resource of the operating system, so the order in which values are freed does not matter.
- **The runtime library.** Every session type has one more primitive: open a file for reading, which gives a reader with the calls "read into this buffer" and "close". The operations that take a stream take a reader in the place of a block of bytes. In Rust the reader is a trait object, for example `Box<dyn Read + Send>`; in Go it is an `io.ReadCloser`.
- **Moving bytes.** One loop with a buffer of a fixed size reads from the source and writes to the place that takes the stream. A slow side slows the other, because the loop waits. The loop tests for a cancellation between two pieces, and closes both sides on every way out.
- **Over SSH.** A file is read by a process on the machine that writes it to its output, and written by a process that reads its input, as `writefile` works today. The pieces travel through the channel of the session. Nothing is needed on the machine beyond sessions.md, section 5.3.

---

# 12. What is left out, and open points

Left out, with the reasons:

- **The output of a process as a source.** A reference must be readable again, and a process that runs again on every read would hide an effect in another operation. A process writes to a file on its machine with `sh`, and the file is the source. Or it sends the data itself, with a program of the machine.
- **A URL as a source.** `http.download` and `http.upload` move data between a URL and a file of the same machine without the engine. A source that performs a `GET` when it is read fits the rules of section 10, and can follow when a scenario needs a URL and a file on different machines.
- **Places that take bytes as values.** A stream is always read by an operation. There is no reference to a place that is written.
- **Parts of a stream.** No offset, no range, no reading twice from one opening.
- **Work on the bytes inside the engine.** Compression, digests and encryption are done by programs on a machine.
- **Streams as parameters of modules, and in collections.** Section 10.3 gives the reason.
- **`HEAD` and `OPTIONS`, client certificates, cookies, and a proxy as an argument.** They can be added later without a change to the rest.

Open points:

- The name of the transfers. `http.download` and `http.upload` also speak `ftp` and `sftp`. A neutral home, such as an extension `net`, is the alternative. It would also give the requests and the check another name than the examples of gdx.md use.
- Whether `local` uses a client inside the engine. The Go engine uses `curl` on `local` too (section 3), so that one code path serves every session type. For the Rust runtime a client inside the program adds a TLS library to every program, and `curl` adds nothing.
- A check of a port that speaks no HTTP, such as a database, or SSH after a restart. `http.check` could accept `tcp://host:port`, or the check gets a home with another name. On a machine that is reached through a session it needs a program such as `nc`, or forwarding by the session type.
- A check of freshness for `http.download` without `sha256`, with the headers `ETag` and `If-Modified-Since`, so that an unchanged file is not fetched again.
- Progress of a long transfer as events.

---

# 13. Implementation steps

Each step is one pull request with its conformance cases and one issue. All ten steps are done. A run case scripts a network operation by its name, as it scripts an operation of `host`; the first step adds this to the format of README.md. The cases do not test how an operation reaches the network. That needs tests against real servers, as for the session types.

1. **The requests on the machine of the engine.** `http.get`, `http.post`, `http.put`, `http.patch` and `http.delete` with a `string` as `body`: the contract, the result fields, `expect`, `headers`, `user` and `password`, `ca`, `redirects`, `maxBody`, `changed`, and the codes `GDX5501` to `GDX5505` and `GDX5008`. The format of run cases for network operations.
2. **`http.check`.**
3. **The network operations on `ssh` and `sudo`.** `curl` through the session, with private delivery of the URL, the headers, the body and the credentials; `GDX5103` and `GDX5002`. Tests against the SSH server of the test suite.
4. **`http.download`.** Replacement in one step, `changed`, `permissions`, `sha256` with `GDX5506`, and the schemes `ftp`, `ftps` and `sftp` with `GDX5504`.
5. **`http.upload`.**
6. **The type `stream` and `bytes` as content.** The rules of section 10.3 in the checker, `bytes` and `string` in the places of section 10.2, and `writefile` of a binary resource. No file source yet.
7. **`fs.stream` on one machine.** The operation, `writefile` and `stdin` from a stream on the same session, the marker `$stream`, and run cases.
8. **Streams between machines.** Moving bytes through the engine with bounded memory between `local`, `ssh` and `sudo`; cancellation; a source that fails during a read. A test with a file that is larger than the memory that the test allows.
9. **`read`**, and `body` of a request from a stream.
10. **The network operations in a dry run**, with the modes of dry-run.md (section 9.3).
