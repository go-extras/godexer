# Sessions in GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

Sections 25 and 26 of gdx.md introduce sessions. This document makes them exact: when a session is opened and closed, how it reaches a module, what the session types `local`, `ssh` and `sudo` need and do, how the operations of `host` behave on another machine, and how a lost connection is handled.

[contracts/core.yaml](contracts/core.yaml) and [contracts/ssh.yaml](contracts/ssh.yaml) hold the contracts. The codes are defined in [diagnostics.yaml](diagnostics.yaml).

---

# 1. Sessions

A session is a way to work on a machine. Its type is a session type, such as `ssh`, or an interface, such as `host`.

| Declaration | Meaning |
|---|---|
| An entry of a `sessions` block | A managed session. The scope that declares it opens it and closes it |
| `session name: T` | A required session. The caller provides it |

A session is not data. Its name stands in three places only:

- As the first name of an invocation head: `remote.exec ["uname"]`.
- As the value of a binding in `using`.
- As the value of a setting whose type is a session, such as `via`.

Everywhere else it is the error `GDX2402`, at the name.

An operation of `host` that is written without a session works on the machine that runs the engine. No declaration is needed for that, and nothing changes it: a scenario has no other default session.

The session type `ssh` belongs to the extension `godexer/ssh`. A profile that has the extension binds it to the name `ssh` without a declaration.

---

# 2. Managed sessions

A `sessions` block stands at the top of a scenario or in a group.

## 2.1. Settings

The settings of a session are the arguments of its contract. They are bound and checked like the arguments of an operation (gdx.md, section 12.9); section 8 lists the diagnostics.

They are evaluated when the run enters the scope of the block:

| Block | The settings are evaluated |
|---|---|
| At the top of a scenario | After the parameters are bound, before the first step, in the order of the source |
| In a group | After the guard, in the order of the source together with the `values` blocks of the group. With `each`, for every iteration |

A setting can read what is visible at that place: parameters, secrets, the names of `each`, values of the group that stand before it, and sessions that are declared before it. A session can therefore work only through a session that is declared earlier, and no cycle can form.

A setting that cannot be evaluated, or that is outside its limits, fails the scope: the run before its first step, or the group as a failure of its binding (execution.md, section 2).

## 2.2. Opening

A session is opened when it is first needed, not when it is declared.

- It is needed when an operation that names it is about to start, after the arguments of that operation are bound.
- It is also needed when a session that works through it is needed.

A session that no operation uses is never opened.

If the session cannot be opened, the operation that needed it fails (section 6). The session stays closed, and the next operation that needs it tries again.

In a dry run, an operation that is left out does not need its session ([dry-run.md](dry-run.md), section 8).

## 2.3. Use

An open session stays open and is used by every operation that names it, also inside the modules that borrow it.

Operations on one session can run at the same time if the contract of its type has the capability `concurrentOperations`. Otherwise the engine lets them wait for each other.

## 2.4. Closing

A session is closed when the scope that declares it ends: after its steps, its output and its hooks. For a group with `each`, this is the end of each iteration.

- The sessions of a scope are closed in the reverse order of their declarations. A session is therefore closed before the session that it works through.
- A session is closed after a failure and after a cancellation too, when the cleanup is over (execution.md, section 8).
- A session that was never opened is not closed. Neither is a session whose connection was lost and not opened again.
- A failure to close is reported as an event. It does not change the result of the run.

---

# 3. Required sessions

A module says which sessions it needs.

```gdx
session target: host
```

The caller binds each of them in `using`, with the name of a session.

```gdx
restart "nginx.service":
    using:
        target: remote
```

The bindings of `using` are evaluated after the arguments of the invocation and before the defaults of the parameters of the module. Binding a session does not open it.

- The type of the bound session must be assignable to the declared type (gdx.md, section 4.10): the same type, or a type that implements the declared interface.
- Through a name whose type is an interface, the module can use the operations of the interface and the commands whose receiver is the interface. It cannot use what only one session type has.
- The module borrows the session. It cannot close it, and it does not learn its settings.
- The session can be passed on to a further module in the same way.

A required session of the entry scenario is bound by the program that runs it. A command-line tool binds it to the machine that runs the tool, if the declared type accepts the session type `local`. Otherwise it reports an error of the arguments, and nothing runs.

---

# 4. The session types

## 4.1. local

`local` is the machine that runs the engine. It has no settings. operations.md describes its operations.

```gdx
sessions:
    here: local
```

Such a session is useful for one purpose: to bind it where a module requires a `host`.

A `local` session is always available. It is not opened or closed, so no event reports its opening or its closing.

## 4.2. ssh

`ssh` is a machine that is reached over the SSH protocol, version 2.

| Setting | Type | Without it | Meaning |
|---|---|---|---|
| `host` | `string` | Required | The name or the address of the machine |
| `port` | `int` | 22 | From 1 to 65535 |
| `user` | `string` | Required | The user on the machine |
| `identity` | `secret[ssh.identity]` | None | A private key, as text in the OpenSSH or the PEM format |
| `passphrase` | `secret[string]` | None | The passphrase of the key |
| `password` | `secret[string]` | None | The password of the user |
| `agent` | `bool` | `false` | Use the SSH agent of the environment of the engine |
| `verify` | `string` | `"known"` | `"known"` or `"new"`: see below |
| `knownHosts` | `string` | The file of the user who runs the engine | The path of a file of known hosts, in the format of OpenSSH |
| `hostKey` | `string` | None | The public key of the machine, as a key type and the key in base64 |
| `via` | `session[ssh]` | None | A session to connect through |
| `connectTimeout` | `duration` | `30s` | Above `0s`. The limit for reaching the machine and logging in |
| `keepAlive` | `duration` | `30s` | Not negative. The time between two checks of an idle connection; `0s` turns them off |
| `reconnect` | A record | One try | How often and how patiently a connection is opened: see section 6.3 |

**Logging in.** At least one of `identity`, `agent` and `password` is given (`GDX2203`, at the name of the session). The engine tries the given ones in this order: the key, the agent, the password. No other method is used, and nothing is asked on a terminal.

**The identity of the machine.** The engine accepts a machine only if it can verify its key. There is no setting that turns this off.

| Setting | A machine is accepted when |
|---|---|
| `hostKey` | Its key is this key. The file of known hosts is neither read nor written |
| `verify: "known"` | The file of known hosts has its key for this host and port |
| `verify: "new"` | As `"known"`. In addition, a machine that the file does not mention is accepted, and its key is added to the file |

A machine whose key differs from the one in the file is never accepted. A key that the file marks as revoked is never accepted. Entries for certificate authorities are not used.

`verify: "new"` is for the first contact with a machine that was just created. Where the key of a new machine is known, for example from the service that created it, `hostKey` is the safer choice.

**Through another machine.** With `via`, the connection starts from the machine of that session instead of the machine of the engine. Everything else is the same.

**A connection that goes quiet.** With `keepAlive`, the engine checks an idle connection at this interval. After three checks without an answer the connection counts as lost.

## 4.3. sudo

`sudo` is the machine of another session, used as another user.

| Setting | Type | Without it | Meaning |
|---|---|---|---|
| `via` | `session[host]` | Required | The session to work through |
| `user` | `string` | `"root"` | The user to work as |
| `password` | `secret[string]` | None | The password that `sudo` asks for |

- Every operation of the session runs as `user` on the machine of `via`.
- Without `password`, `sudo` must not ask for one. With it, the engine gives the password to `sudo` on its standard input. It is never an argument.
- The machine needs the program `sudo`, and `sudo` must work without a terminal.
- If `sudo` refuses, the operation fails with `GDX5305`.

`sudo` can work through every session that implements `host`: through `ssh`, through `local`, and through another `sudo`.

---

# 5. The operations of host on another machine

The operations of `host` give the same results on every session type. operations.md defines these results. This section says what a session type other than `local` must take care of, and where the machine itself makes a difference.

## 5.1. exec

- The elements of `cmd` reach the program exactly as they are. No shell on the way changes a character of them.
- The program is searched as operations.md, section 3.1, says, with the `PATH` that the process gets on its machine.
- The process gets the environment that the machine gives a command of the user without a terminal, with the entries of `env` added. Under `sudo` it is the environment that `sudo` gives.
- The working directory is `workdir`. Without it, it is the home directory of the user of the session. A relative `workdir` is relative to that directory. Under `sudo`, the user of the session is the user of `via`.
- `stdin` reaches the program unchanged, followed by the end of the input. Without `stdin` the input is empty.
- No terminal is given to the process. Its standard output and its standard error stay separate.
- A program that is not found, that cannot be started, or whose working directory does not exist gives `GDX5102` or `GDX5103`, as on `local`. These cases are told apart from a program that ends with the exit code 126 or 127.
- A value of `env` or of `stdin` that is not public never becomes part of a command line, on no machine. A session type that cannot guarantee this fails the operation with `GDX5002` before it starts.
- `sh` is the `exec` of a shell (operations.md, section 3.6), and all these rules hold for it. The variables of a script are entries of `env`: a value that is not public reaches the shell as privately as every such entry.

The shell of `sh` is a program of the machine of the session.

| Session type | The shell |
|---|---|
| `local` | The program `sh` in the `PATH` of the engine, after `env` was applied |
| `ssh` | The program `sh` in the `PATH` that the machine gives the user |
| `sudo` | The program `sh` in the `PATH` that `sudo` gives. The script runs as the user that `sudo` changes to |

With the argument `shell`, it is the program with that name or path, found in the same way.

When the run is canceled or a deadline passes, the engine asks the machine to end the process and gives up the operation. It does not wait for the process, and it cannot know whether it ended. The outcome is `unknown` (operations.md, section 3.5).

> One way to meet these rules over SSH: run `sh` on the machine and give it a short script on its standard input. The script sets the variables, changes the directory, checks that the program exists and then replaces the shell by the program, with every argument in single quotes. The rest of the input is the input of the program. No value appears in the command line of the SSH request.

## 5.2. Files

`readfile`, `writefile`, `fs.stat` and `fs.list` follow operations.md, section 4, with these additions:

- A relative path is relative to the home directory of the user of the session.
- `writefile` replaces a file in one step on the machine, with the rules for permissions and for the owner of operations.md, section 4.2. Sensitive content is never part of a command line.
- `modified` has the precision that the machine gives. It can be whole seconds.

## 5.3. What a machine must have

| Session type | The machine has |
|---|---|
| `ssh` | An SSH server that lets the user run a command; a POSIX shell with the name `sh`; and for the file operations the tools `cat`, `chmod`, `chown`, `ls`, `mv`, `readlink`, `rm` and `stat` |
| `sudo` | The program `sudo`; `sh`; and the same tools as `ssh` for the file operations |

No interpreter, no agent and nothing that a scenario would have to install first.

The operation `sh` needs the shell that it names. The default is the `sh` of this table. The session type `local` needs a shell for the operation `sh` only.

A machine that lacks one of these fails the operation that needs it, with `GDX5103` for a missing program and `GDX5204` for a file operation that cannot be done.

The file operations need no SFTP subsystem. `stat` can be that of GNU or of BSD.

An implementation can support more machines, for example one without `sh`. The results stay those of operations.md.

`facts` is a composed operation. It works through `exec` and `readfile` and needs nothing more than `uname` and the file `/etc/os-release`.

The state operations are composed operations too (operations.md, section 9). They work through `exec`, `readfile` and `fs.stat`, and each needs the tools of its task on the machine:

| Operation | The machine has |
|---|---|
| `directory` | `mkdir` and `chmod` |
| `package` | The package manager of the system, and `dpkg-query` or `rpm` to ask what is installed |
| `service` | `systemctl`; or `rc-service` and `rc-update` |

---

# 6. Failures of a session

## 6.1. Codes

| Code | Name | When | `outcome` | Category |
|---|---|---|---|---|
| `GDX5301` | HostUnreachable | The machine cannot be reached: its name cannot be resolved, it refuses the connection, or it does not answer within `connectTimeout` | `notStarted` | `connection` |
| `GDX5302` | HostKeyRejected | The key of the machine is not the expected one, or the machine is not known | `notStarted` | None |
| `GDX5303` | AuthenticationFailed | The machine does not accept the user with the given key, agent or password, or the key cannot be used | `notStarted` | None |
| `GDX5304` | ConnectionLost | The connection ended while the operation ran | `unknown` | `connection` |
| `GDX5305` | ElevationFailed | `sudo` refused to run the operation as the other user | `notStarted` | None |

The failure belongs to the operation that needed the session. Its position is that operation. It is a failure of the operation in the sense of execution.md, section 2: `allowFail` covers it, and the hooks run.

A failure without a category is never tried again. A wrong key or a wrong password does not get better by repeating.

A session that works through another session fails with the failure of that session.

## 6.2. A lost connection

| The connection is lost | What happens |
|---|---|
| While no operation runs | Nothing yet. The next operation that needs the session opens it again first. If that fails, the operation fails with the code of section 6.1 and the outcome `notStarted` |
| While an operation runs | Every operation that runs on the session fails with `GDX5304` and the outcome `unknown`. For `exec`, `stdout` and `stderr` hold what arrived, `exitCode` is null, and `changed` is null, or `false` with `readOnly` |

The engine cannot say whether an operation with the outcome `unknown` did its work. Whether it is tried again is decided by `recovery` (execution.md, section 3.2):

| `recovery` | After `GDX5304` |
|---|---|
| `"fail"`, the default | The operation fails. It is not tried again |
| `"retry"` | The operation is tried again, if tries are left. The author states that repeating it does no harm |
| `"reconcile"` | The operation is tried again, if tries are left. The contract of the operation states that repeating it does no harm |

`"reconcile"` needs the capability `reconciliation` in the contract of the operation (`GDX2105` otherwise). Of the operations of `host`, `readfile`, `writefile`, `fs.stat` and `fs.list` have it: reading twice changes nothing, and `writefile` compares before it writes. `exec` and `sh` do not have it; for a process the author uses `"retry"`.

After a try with an unknown outcome, `changed` of the result is not `false`, whatever the later tries report (execution.md, section 3.2).

## 6.3. Opening again

Each time a connection must be opened, for the first use or after a loss, the session type makes up to `reconnect.attempts` tries.

| Field of `reconnect` | Type | Without it |
|---|---|---|
| `attempts` | `int`, at least 1 | 1 |
| `delay` | `duration`, not negative | `0s` |
| `backoff` | `"constant"` or `"exponential"` | `"constant"` |
| `maxDelay` | `duration?` | No cap |

The waits between the tries follow the formula of execution.md, section 3.2. Only `GDX5301` leads to a further try. The tries count toward the deadline of the operation that waits.

Operations that wait for the same session share one opening. They do not each open a connection.

These tries are separate from the tries of an operation. With `reconnect.attempts: 3` and `attempts: 2` in the policy of an operation, the machine is contacted up to six times before the operation fails.

---

# 7. Many machines

The common shape is a group that is repeated over the machines, with a session for each.

```gdx
import "./deploy.gdx" as deploy

param servers: list[string]

secret deployKey: ssh.identity

group "Rollout":
    each: batch in chunk(servers, 2)

    steps:
        group "Server":
            each: server in batch
            concurrency: 2

            sessions:
                remote: ssh
                    host: server
                    user: "deploy"
                    identity: deployKey

                admin: sudo
                    via: remote

            steps:
                deploy as done:
                    using:
                        target: admin

                    policy:
                        allowFail: true
```

- Every iteration has its own sessions. They are opened when the module first uses them and closed when the iteration ends.
- A machine that cannot be reached fails the first operation of the module with `GDX5301`. The module fails, `allowFail` covers it, and the other machines go on.
- The module declares `session target: host`. It runs unchanged with `local`, `ssh` or `sudo`.

---

# 8. Diagnostics of the check

| Situation | Code | Position |
|---|---|---|
| The type of a session is not known | `GDX2005` | The type |
| The type of a session is not in the profile | `GDX2104` | The type |
| A setting that the type does not have | `GDX2202` | The name of the setting |
| A required setting is not given; `ssh` has neither `identity` nor `agent` nor `password` | `GDX2203` | The name of the session |
| A setting is given twice | `GDX2204` | The second one |
| A setting of the wrong type | Section 4.10 of gdx.md | The value |
| A constant setting outside its limits | `GDX4005` | The value |
| A sensitive value in a setting that does not accept it | `GDX2401` | The value |
| A session with a name that is declared in the same scope, or visible from outside | `GDX2006`, `GDX2007` | The name |
| A setting names a session that is declared later, or the session itself | `GDX2009` | The name |
| An operation that the type of the session does not have | `GDX2004` | The first part of the head after the session |
| A session where data is needed | `GDX2402` | The name |
| A binding in `using` that is no session, or whose type is not assignable | `GDX2301` | The value |
| A required session that is not bound | `GDX2206` | The head of the invocation |
| A name in `using` that the module does not declare | `GDX2202` | The name |
| A session used outside the scope that declares it | `GDX2009` | The name |

---

# 9. Conformance cases

A run case scripts machines by name.

| Key | Meaning |
|---|---|
| `machines` | A map from the name of a scripted machine to its description. `local` always exists and is not listed |
| `sessions` | For each required session of the entry scenario, the name of the machine that it is bound to |

A description has:

| Key | Meaning |
|---|---|
| `type` | The session type: `ssh` or `sudo` |
| `settings` | Settings that the session must have, in the notation of portability.md, section 16. A setting that is not listed is not compared. A secret stands with its real value |
| `via` | The name of the machine that the session works through |
| `open` | A list with one entry for each try to open the session. An entry is `{}` for a success, or has `failure` with a `code`. Without the key, every try succeeds |

When the engine opens a session, the harness finds the machine with this type, these settings and this `via`. A session that fits no machine fails the case.

In `calls`:

- Every try to open a session is an entry with the single key `open` and the name of the machine. Closing is an entry with the single key `close`.
- An operation on a machine has `machine` with its name, as before.
- A wait between two tries to open is a `wait` entry.

In `world`, an entry with `failure` and the code `GDX5304` also closes the connection of its machine. The next operation there must open the session again.

The script stands for the session type. A run case does not test how a session type talks to a real machine: the quoting of arguments, the SSH protocol and `sudo` itself need tests of their own, against real servers.
