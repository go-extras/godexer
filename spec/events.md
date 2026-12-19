# The event stream

This document is normative for an implementation that writes the events of a run as a stream. It belongs to [gdx.md](gdx.md), Version 2, Draft 3. [README.md](README.md), section "Events", lists the requirements that every report of events meets; this document gives them a format.

The format has a version of its own. This is version 1.

## 1. Form

- The stream is text in UTF-8. Each event is one JSON object on one line, followed by a line feed.
- The events come in the order in which they happened. Events of steps that run at the same time can interleave.
- A reader ignores a field it does not know. A later version of the format can add fields and events; it raises the version when it changes the meaning of a field.
- A value of the scenario is written in the notation of data files ([portability.md](portability.md), section 16). A value that is not public is `{"$redacted": true}` ([secrets.md](secrets.md), section 7).

## 2. Common fields

| Field | Value |
|---|---|
| `version` | `1` |
| `event` | `"started"`, `"waiting"`, `"finished"`, `"opening"`, `"closed"` or `"end"` |
| `time` | When the event happened, in RFC 3339 with the fraction of the second, in UTC. Tests do not compare it |
| `at` | The position of the head of the step, as `file:line:column`. Absent in `closed` and `end` |

## 3. Events of a step

A step is an operation, a module invocation, a group, or an iteration of a repeated step.

| Field | Value |
|---|---|
| `operation` | The name of the operation, the head of a module invocation, or `"group"` |
| `module` | The file that a module invocation runs. Absent otherwise |
| `group` | `true` for a group. Absent otherwise |
| `depth` | The number of groups, module invocations and hooks around the step. `0` for a step of the entry scenario |
| `description` | The description of the step, if it has one |
| `index`, `key` | For an iteration: its place in the collection, from 0, and its key if the collection is a map |
| `attempt` | The number of the try, from 1 |
| `machine` | The machine of an operation of `host` |

| Event | When | Fields of its own |
|---|---|---|
| `started` | A try of an operation starts, or a group or a module invocation starts. Every iteration of a repeated step has events of its own | `args`: the arguments, or the parameters of a module |
| `waiting` | The engine waits before the next try of an operation, or of the opening of a session | `wait`: the time, as a duration literal; `session` if it is a session that failed |
| `finished` | A step ended, or was skipped. A skipped step has no `started` | `result`: the common result fields and the fields of the operation (operations.md, section 1). In a dry run also `state`, `diff`, `failure` and `handler`. In a resumed run `taken` is `true` for a step whose result comes from the earlier run |

- The text of `message` is the argument `text` of its event `started`.
- A step whose guard is false has only the event `finished`, with the status `skipped`.
- A step that runs more than once has a `started` for every try, and one `finished`.
- The fields of a dry run ([dry-run.md](dry-run.md), section 9.1): `state` is `"planned"` or `"unknown"`. `diff` has `before` (null for a new file) and `after`. `failure` has the `code`, `message` and `at` of a failure that the dry run let pass. `handler` names a handler in the state `unknown`.
- Version 1 has no pieces of the output of a process. The result holds the complete text.

## 4. Events of a session

| Event | Fields |
|---|---|
| `opening` | `session`, and `at` of the step that needs it |
| `closed` | `session`, `machine`, and `error` with `message` if it could not be closed |

## 5. The end

The last event is `end`. It has `status`, `"success"` or `"failed"`, `duration` as a duration literal, and for a failed run `error` with `code`, `message` and `at`.

## 6. Example

```json
{"version":1,"event":"started","time":"2026-12-19T11:28:58.304532Z","at":"site.gdx:3:1","depth":0,"operation":"group","group":true,"description":"Prepare the server","attempt":1}
{"version":1,"event":"started","time":"2026-12-19T11:28:58.304769Z","at":"site.gdx:5:9","depth":1,"operation":"writefile","description":"Writing the configuration","attempt":1,"machine":"local","args":{"path":"app.conf","content":"port = 8080\n"}}
{"version":1,"event":"finished","time":"2026-12-19T11:28:58.311137Z","at":"site.gdx:5:9","depth":1,"operation":"writefile","description":"Writing the configuration","attempt":1,"machine":"local","result":{"status":"success","outcome":"completed","changed":true,"attempts":1,"duration":{"$duration":"6ms"},"error":null}}
{"version":1,"event":"end","time":"2026-12-19T11:28:58.311202Z","status":"success","duration":"7ms"}
```
