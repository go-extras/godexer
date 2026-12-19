# The YAML form of GDX

This document is normative. It belongs to [gdx.md](gdx.md), Version 2, Draft 3.

A scenario of Version 2 can be written in two forms: as a `.gdx` file, or as a YAML file. This document defines the YAML form. It says which YAML files are scenarios, which GDX text each of them stands for, and where in the YAML file a diagnostic points.

The codes are defined in [diagnostics.yaml](diagnostics.yaml). Section 10.2 lists the codes that belong to the YAML form.

---

# 1. Principles

## 1.1. One language, two forms

**A YAML scenario denotes a GDX text.** Sections 4 to 8 define a translation. For every YAML file it gives either a diagnostic or exactly one GDX text in canonical form. The YAML file means what that text means.

Everything after the parse stage is therefore defined once, in the other documents of this directory:

- Names, scopes, types and contracts.
- The value of every expression.
- The plan, the run, the events and the result.
- The code of every diagnostic of the check, of evaluation and of execution.

This document defines only what differs:

- The syntax of the YAML form and its own diagnostics (sections 2 to 7 and 10).
- The position of a diagnostic in a YAML file (section 9).

The translation is the definition. An implementation does not have to produce the text. It can build its internal form of a scenario directly from the YAML nodes, as long as the result is the one that the text gives.

The translation has one direction. This document defines no canonical YAML text and no way back from GDX to YAML. The formatter stage applies to `.gdx` files only.

## 1.2. Decisions

| Question | Decision |
|---|---|
| What a YAML scenario means | The GDX text that it denotes (section 1.1) |
| Which files are YAML scenarios | A name that ends in `.yaml`, `.yml` or `.json`, and the key `version` with the value 2 (section 2) |
| JSON | No form of its own. A `.json` file is read as YAML, by the same rules (section 2.3) |
| YAML features | One document, the tags of this document only, no anchors, no aliases, no merge keys (section 3) |
| Where a scalar is an expression | In `${{ ... }}`, and as a whole in `when`, `each` and `match` (section 4) |
| A dollar sign | An ordinary character. Only `${{` and `$[[` are special |
| Types of plain scalars | Decided by the rules of GDX literals, never by a YAML schema. A scalar that another reader could take for something else is rejected (section 4.4) |
| The style of a scalar | Does not change what it denotes, with two exceptions that YAML users know: a quoted scalar is never a number, and only a literal block holds line insertions |
| What a step is | A mapping whose first key says what the step does (section 7) |
| Arguments | The primary argument after the head, all others in `args` (section 7.2) |
| Documentation comments | The key `description` of a declaration (section 6.1) |
| Positions | Exact where the text of a scalar stands in the file as it is, otherwise the start of the scalar (section 9) |

## 1.3. Terms

A **node** is a scalar, a sequence or a mapping of the YAML document.

The **value** of a scalar is its content after YAML processed it: without quotes and indentation, with escapes replaced, with lines folded and final line breaks chomped.

The **style** of a scalar is plain, single-quoted, double-quoted, literal (`|`) or folded (`>`). A **flow scalar** is plain or quoted. A **block scalar** is literal or folded.

A YAML file **denotes** a GDX text. A node denotes a part of that text.

---

# 2. Files

## 2.1. The name of a file decides its form

In a project of Version 2, the name of a file decides how it is read (gdx.md, section 13.2).

| Name ends in | The file is read as |
|---|---|
| `.yaml`, `.yml`, `.json` | A YAML scenario, by this document |
| Anything else | A GDX file |

The comparison is exact and case-sensitive, like every comparison of paths. The rule holds for the entry file and for every file that `import`, `include`, `embed` and `fill ... with` reach. It does not hold for static resources and external templates: they are data and text, in both forms (section 11).

## 2.2. The version

The document of a YAML scenario is a mapping. Its first key is `version`, and the value of that key is the plain scalar `2`.

```yaml
version: 2

steps:
  - message: Hello
```

- Another value, such as `1`, `"2"` or `2.0`, is the error `GDX1307`, at the value.
- A file whose document is not a mapping or has no key `version`, and a file that holds no document, is not a scenario of Version 2. In a project of Version 2 this is the error `GDX1307`, at line 1, column 1 of the file.
- A key `version` that is not the first key is the error `GDX1304`, at the key (section 6).

Version 1 of godexer reads YAML and JSON files too, and it knows no key `version`. A tool that runs both versions reads a file with one of the three endings as YAML and decides by this key alone, before it applies any other rule:

1. If the root of the document is a mapping that has the key `version`, the file is a scenario of Version 2, and this document applies to it. An error in it is an error of Version 2. The file is never tried again as Version 1.
2. Otherwise the file is a scenario of Version 1. This specification does not define it.

So a scenario of Version 1 keeps its meaning, and no file is read by the rules of the wrong version (gdx.md, section 36.1). A scenario of Version 1 cannot be a module of a project of Version 2.

A file that is not well-formed YAML has no key. Which of the two versions reports it is the choice of the tool. In a project of Version 2 it is the error `GDX1301`.

## 2.3. JSON

JSON is not a third form. A file whose name ends in `.json` is read as YAML, by every rule of this document. YAML 1.2 accepts JSON text, so a program can write a scenario with the JSON encoder of its language.

A writer of JSON must know these rules:

- The order of the keys counts (section 3.3). `version` is the first key of the document, and the first key of a step says what the step does.
- A JSON string is a double-quoted scalar. It is a string of data, or an expression in `${{ ... }}`. A duration is written as an expression: `"${{ 30s }}"`.
- A number is an integer or a decimal number without an exponent (section 4.4).
- An escape of a surrogate code point, such as `\uD83D`, is not accepted, also not as half of a pair (section 3.1). A character outside the Basic Multilingual Plane is written as itself.
- JSON has no tags. `!match`, `!collect`, `!construct` and `!literal` cannot be written. A scenario that needs them is written in YAML or in GDX.

## 2.4. Text

A YAML scenario is a sequence of bytes in UTF-8, with the same rules as a GDX file (portability.md, section 17):

- Bytes that are not valid UTF-8, U+0000, and a carriage return without a line feed behind it are the error `GDX1001`.
- A byte order mark at the start of the file is the error `GDX1007`, at line 1, column 1.
- Lines and columns are counted as in a GDX file.

These rules are applied before the file is parsed as YAML.

---

# 3. The YAML subset

A YAML scenario is YAML 1.2. The frontend reads the structure of the document from a YAML parser and takes everything else from this document. It does not use the schema of the YAML library: no library decides whether `yes` is a truth value.

## 3.1. The document

- A file that is not well-formed YAML is the error `GDX1301`.
- An escape in a double-quoted scalar names a Unicode scalar value. An escape of a surrogate code point, `\uD800` to `\uDFFF`, makes the file not well-formed, also where two of them would form a pair.
- The file holds one document. A second document is the error `GDX1302`, at its start: its marker `---`, or its first node if it has no marker.
- A directive is the error `GDX1302`, at its `%`. A directive is a line that starts with `%` and stands before the document.
- The marker `---` before the document and the marker `...` after it are accepted.
- The root of the document is a mapping with the key `version` (section 2.2).

## 3.2. Tags, anchors and merge keys

- This document defines four tags: `!literal`, `!match`, `!collect` and `!construct`. Each of them is accepted on one kind of node and in certain places (sections 4.7 and 5).
- Every other tag is the error `GDX1302`, at the tag. This includes the tags of the YAML schemas, such as `!!str` and `!!int`, and the tag `!`.
- A tag of this document on the wrong kind of node or in a place that does not accept it is the error `GDX1305`, at the tag.
- An anchor (`&name`) is the error `GDX1302`, at the node that has it. An alias (`*name`) is the error `GDX1302`, at the alias.
- A plain key `<<` is the error `GDX1302`, at the key. No merge takes place anywhere.

A node of the document stands for one place in a scenario, and a diagnostic names one place in the file. An alias would break both. A scenario repeats things with values, traits, defaults and modules.

## 3.3. Keys

- The key of a mapping is a scalar without a tag, except that a key of data can have the tag `!literal` (section 4.3). Another kind of key is the error `GDX1302`, at the key.
- The text of a key is its value. It is never resolved to a number, a truth value or null: the key `80` is the text `80`, and the key `true` is the text `true`.
- Two keys of one mapping with the same value are the error `GDX1303`, at the second key. This holds for every mapping of the document.
- A mapping with fixed keys accepts no other key. An unknown key is the error `GDX1304`, at the key.
- A key that is required and missing is the error `GDX1202`. Two keys that exclude each other are the error `GDX1203`, at the second of the two. Section 10 gives the positions.

The order of the keys of a mapping is part of the scenario:

- The entries of a mapping of names or of data keep their order: parameters, fields, arguments, values, cases. The order decides the order of the fields of a record and the order of evaluation, as in GDX.
- The first key of a step says what the step does (section 7.1).
- The keys of the document stand in the order of section 6.
- The other keys of a mapping with fixed keys can stand in any order. The GDX text has them in the order that this document gives.

A tool that sorts the keys of a mapping changes the scenario or breaks it.

## 3.4. Comments and empty values

A YAML comment denotes nothing. A documentation comment of GDX is the key `description` (section 6.1).

A value that is left empty, as in `key:` or after a `-`, is never null and never an empty string. Null is written `null`, and the empty string `""`. An empty value is accepted in two places, where the GDX text has nothing either: after the head of a step that has no primary argument (section 7.2), and after a key that starts with `embed` (sections 6.3 and 6.5). Everywhere else it is the error `GDX1306`, whatever the place needs: a scalar, a sequence or a mapping.

An empty mapping `{}` denotes nothing in GDX: it is the error `GDX1305`. So is an empty sequence in a place that needs at least one entry. An empty list of data is `[]` (section 5.2), and an empty map is `${{ emptyMap() }}`.

---

# 4. Scalars

## 4.1. Three roles

The place of a scalar decides its role.

| Role | The value of the scalar is | Places |
|---|---|---|
| Source | GDX source for one rule of the grammar | Names, types, the head of a step, `when`, `each`, `match`, `forward` |
| Text | A string, as it is | Paths, names of tests and groups, documentation, keys of data |
| Data | A literal, an expression, or a string with expressions in it | Arguments, values, defaults, and every other place that holds a value |

Sections 5 to 7 give the role of every scalar.

## 4.2. Source

The value of a source scalar is read with the scanner and one rule of the grammar of gdx.md, section 33: `ID`, `QName`, `Type`, `Expr`, `Each` without its first word, and so on.

```yaml
- h.file: ${{ entry.path }}
  as: removed
  each: index, entry in files.output |> drop(keep)
  when: entry.kind == "file" and not dryRun
```

- White space and line breaks separate tokens and mean nothing else. A string literal ends on the line of the value where it starts (`GDX1004`). A comment cannot stand in the value: `#` is the error `GDX1007`.
- The style of the scalar does not matter. `when: "enabled"` is the name `enabled`, not a string. Quotes are needed where YAML would read the text in another way (section 4.9).
- A source scalar has no tag (`GDX1305`), and `${{` is not part of GDX: the `$` is the error `GDX1007`.
- The errors of the scanner and of the parser are those of GDX, with their codes: `GDX1003`, `GDX1004`, `GDX1005`, `GDX1007`, `GDX1008`, `GDX1101`, `GDX1102`, `GDX1204` and `GDX1205`. A value that ends too early is `GDX1101`, at its end (section 9.3). So is a value without a token, such as `""`.
- A name that GDX reserves is rejected as in GDX: `as: true` is the error `GDX1205`.

A key can be a source scalar too: the name of a parameter, the name and the type parameters of a type, the head of a step.

## 4.3. Text

The value of a text scalar is a string. Nothing in it is resolved: `group: 2026` is the name `2026`, and `group: yes` is the name `yes`.

- A text is static, except the name of a group. In a static text, `${{` is the error `GDX1204`, at the scalar.
- The name of a group can hold expressions, as a string of data does (section 4.5).
- The tag `!literal` is accepted. Then the text is the value, and `${{` means nothing.

The keys of data are text: the keys of `args`, `values`, `outputs`, `policy`, `using`, `settings`, `set`, of `fields` in a `!construct`, and of a record (section 5.3).

## 4.4. Data: plain scalars

A plain scalar of data is read by the first rule that applies.

| The value | Denotes | Otherwise |
|---|---|---|
| Is empty | | `GDX1306` |
| Is `null`, `true` or `false` | That literal | |
| Is another spelling of these words, or `~`, `yes`, `no`, `on`, `off`, `y`, `n`, `.inf`, `-.inf`, `+.inf` or `.nan`, in any mix of upper and lower case | | `GDX1306` |
| Starts with a digit; or with `+`, `-` or `.` and then a digit; or with `+` or `-`, then `.` and a digit | A number or a duration of GDX, with an optional `-` in front (gdx.md, section 33.11: `NUM`, `DUR`) | `GDX1003` |
| Anything else | A string (section 4.5) | |

So a plain scalar that starts like a number is a number or a duration, or it is an error. Nothing is guessed, and no value has another type than a reader of the file expects.

| Plain scalar | Denotes |
|---|---|
| `8080`, `-1` | The `int` literals `8080` and `-1` |
| `0o644` | The `int` literal `0o644`, which is 420 |
| `3.14`, `1.20` | The `float` literals `3.14` and `1.20` |
| `5s`, `1h30m`, `-250ms` | Duration literals |
| `web01`, `/opt/app`, `./lib/x.gdx`, `-v`, `v1.2` | Strings |
| `0644`, `0x1F`, `1e3`, `1_000`, `+1`, `.5`, `1.` | `GDX1003` |
| `1.26.0`, `10.0.0.11`, `2026-03-01`, `12:30`, `80/tcp`, `3rd` | `GDX1003`. As strings they are written in quotes |
| `yes`, `No`, `on`, `True`, `NULL`, `~`, `.nan` | `GDX1306`. As strings they are written in quotes |

A number or a duration keeps the text that it has in the file. Its range is checked as in GDX (`GDX2308`).

A quoted scalar and a block scalar are always strings: `"5s"`, `"true"`, `"8080"` and `"null"` are strings. There is no literal for a `datetime`; it is the result of `parse[datetime]`.

## 4.5. Data: strings and expressions

In a string of data, `${{` starts an expression and `}}` ends it. Between them stands one expression of GDX (the rule `Expr`), with the rules of section 4.2.

```yaml
- values:
    port: ${{ basePort + 1 }}
    url: https://${{ host }}:${{ basePort + 1 }}/health
    price: $5 and $HOME stay as they are
```

- **A scalar whose value is one expression and nothing else denotes that expression.** It keeps its type: `port` above is an `int`. The style does not matter: `"${{ basePort + 1 }}"` is the same expression.
- **Every other scalar denotes a string.** The values of its expressions are inserted as `$(...)` inserts them in GDX (gdx.md, section 10.4). `url` above is the string `"https://$(host):$(basePort + 1)/health"`.
- White space counts. `" ${{ x }}"` and a block scalar that ends with a line break after the expression are strings. A text converts a value with `convert[string]`, as in GDX.
- The expression ends at the first `}}` that is not inside a string literal of the expression. A string literal that is not closed runs to the end of its line of the value. If there is no such `}}`, the `$` is the error `GDX1005`. A line break between two tokens of the expression is white space.
- A dollar sign is an ordinary character. `$name`, `$(pwd)` and `$$` are text. Inside an expression the rules of GDX hold: the string literal `"Hello, $name"` in `${{ ... }}` is a GDX string with an interpolation.
- `$[[` is the error `GDX1005`, at the `$`, except where section 4.6 accepts it.
- The text `${{` itself is written with `!literal` (section 4.7), or as the expression `${{ '${{' }}`.

## 4.6. Data: line insertions

A literal block scalar (`|`) of data can hold a line insertion (gdx.md, section 22.2). It is a line that holds `$[[`, an expression and `]]`, and nothing else but spaces before it and white space after it.

```yaml
templates:
  backend:
    params:
      name: {type: string}
      members: {type: "list[string]"}
    text: |
      backend ${{ name }}
          balance roundrobin
          $[[ members ]]
```

- The spaces before `$[[` are the indentation of the inserted lines.
- The expression is everything between `$[[` and the last `]]` of the line.
- `$[[` in another place of the line, in a scalar of another style, in the name of a group, or in a place that takes an expression only (section 5.1) is the error `GDX1005`, at the `$`.

## 4.7. `!literal`

The tag `!literal` on a scalar of data or of text makes its value a string as it is. `${{` and `$[[` mean nothing in it.

```yaml
- writefile: .github/workflows/build.yaml
  args:
    content: !literal |
      env:
        TOKEN: ${{ secrets.TOKEN }}
```

The tag is accepted on a scalar of every style. On a sequence or a mapping, and on a source scalar, it is the error `GDX1305`.

## 4.8. The GDX text of a scalar

| Scalar | GDX text |
|---|---|
| Source | Its tokens in the canonical form of the formatter, on one line |
| `null`, `true`, `false`, a number, a duration | The value of the scalar |
| An expression | Its tokens in the canonical form of the formatter, on one line |
| A string without a line insertion | A string in double quotes, on one line |
| A string with a line insertion | A block literal `f\|` |
| A path, the name of a test or of a group | A string in double quotes |
| A key of data | The value, if it matches `ID`; otherwise a string in double quotes |

A string in double quotes is written like this:

| In the value | In the GDX text |
|---|---|
| `\` | `\\` |
| `"` | `\"` |
| `$` | `$$` |
| Line feed, carriage return, tab | `\n`, `\r`, `\t` |
| Another character below U+0020 | `\u` and four lowercase hexadecimal digits |
| An expression `${{ e }}` | `$(` and `)` around the expression |
| Every other character | Itself |

A block literal is written like this:

- The marker is `f|-` if the value does not end with a line feed, `f|` if it ends with one, and `f|+` if it ends with more.
- Every line of the value is a line of the block. A `$` of the text is `$$`. An expression `${{ e }}` is `$(e)`, on one line. A line insertion is its spaces and `$[e]`.
- After `f|+` follow as many empty lines as the value has line feeds at its end, less one.

## 4.9. Writing expressions in YAML

This section is not normative. It lists what YAML does to a scalar before this document sees it.

- A plain scalar ends at `: ` and at ` #`. An expression with a named argument or a `#` in a string needs quotes around the scalar: `'${{ join(names, sep: ", ") }}'`.
- A plain scalar cannot start with `"`, `'`, `[`, `{`, `!`, `&`, `*`, `|`, `>`, `%` or `@`. `when: '"debian" in families'` needs the outer quotes.
- Inside `[...]` and `{...}` a plain scalar cannot contain a brace, a bracket or a comma, and some parsers do not accept a `?` there. An expression there is quoted, and so is a type with brackets or with `?`: `["${{ a }}", "${{ b }}"]`, `{type: "list[string]?"}`.
- An expression of several lines is best written as a literal block with `|-`. Its positions are exact (section 9.2), and the scalar is still one expression:

  ```yaml
  - values:
      old: |-
        ${{ files.output
            |> sortBy("name")
            |> reverse
            |> drop(keep) }}
  ```

- A block scalar with `|` or `>` ends with a line feed. After an expression this gives a string. `|-` and `>-` do not add the line feed.

---

# 5. Values

## 5.1. Value places and expression places

GDX has places that take any value (the rule `Value`) and places that take an expression on one line (the rule `Expr`). The YAML form has the same two kinds of places for data.

| Place | Accepts |
|---|---|
| Value | A scalar, a sequence, a mapping, and a mapping with the tag `!match`, `!collect` or `!construct` |
| Expression | A scalar, and a sequence whose elements fit an expression place |

The expression places are: the primary argument of a step, `default` of a parameter or of a field, `description` of a step, `sensitive`, `concurrency`, `maxFailures`, `separator` of a section, and `key` of a `!collect`. A mapping there is the error `GDX1305`, at the mapping. A string with a line insertion there is the error `GDX1005` (section 4.6).

Every other place for data is a value place.

## 5.2. Sequences

A sequence of data denotes a list.

- If every element is a scalar that does not denote a block literal, or a sequence of which the same holds, the list is written in brackets: `["go", "build", "./..."]`.
- Otherwise it is written as a block, one element after each `-`.
- An empty sequence is `[]`.

```yaml
- values:
    ports: [80, 443]
    servers:
      - name: web01
        address: "10.0.0.11"
      - name: web02
        address: "10.0.0.12"
```

```gdx
values:
    ports: [80, 443]
    servers:
        - name: "web01"
          address: "10.0.0.11"
        - name: "web02"
          address: "10.0.0.12"
```

The flow style and the block style of YAML denote the same list.

## 5.3. Mappings

A mapping of data without a tag denotes a block of fields (gdx.md, section 11.2). Its keys are text (section 4.3) and its values stand in value places. The fields keep their order.

```yaml
- exec: [deploy, "${{ release }}"]
  args:
    env:
      APP_ENV: ${{ environment }}
      LOG_LEVEL: info
      custom-key: ${{ params.custom }}
```

```gdx
exec ["deploy", release]:
    args:
        env:
            APP_ENV: environment
            LOG_LEVEL: "info"
            "custom-key": params.custom
```

## 5.4. `!collect`

A mapping with the tag `!collect` denotes a collection (gdx.md, section 11.5).

| Key | Role | GDX |
|---|---|---|
| `each` | Source: `Each` without `each:` | `each: ...` |
| `when` | Source: `Expr` | `when: ...` |
| `key` | Data, an expression place | `key: ...` |
| `item` | Data, a value place | `item: ...` |

`each` and `item` are required.

```yaml
- values:
    addresses: !collect
      each: server in servers
      when: server.enabled
      key: ${{ server.name }}
      item: ${{ server.host }}:${{ server.port }}
```

```gdx
values:
    addresses: collect
        each: server in servers
        when: server.enabled
        key: server.name
        item: "$(server.host):$(server.port)"
```

## 5.5. `!match`

A mapping with the tag `!match` denotes a selection of a value (gdx.md, section 8.9).

| Key | Role | GDX |
|---|---|---|
| `match` | Source: `Expr` | The subject |
| `cases` | A sequence of cases, at least one | The cases, in their order |
| `else` | Data, a value place | `else: ...` |

A case is a mapping with the keys `case` and `value`. Both are required. `value` is data in a value place. `case` is a sequence of patterns, at least one.

A pattern is a scalar of data that denotes a string without an expression, a number with an optional `-`, `true` or `false`.

- An expression in a pattern is the error `GDX1204`, at the scalar.
- Another scalar, such as `null` or a duration, is the error `GDX1101`, at the scalar.
- A sequence or a mapping in the place of a pattern is the error `GDX1305`.

```yaml
- values:
    family: !match
      match: system
      cases:
        - case: [debian, ubuntu]
          value: debian
        - case: [rhel, rocky, almalinux]
          value: redhat
    state: !match
      match: probe.exitCode ?? -1
      cases:
        - case: [0]
          value: running
        - case: [3, 4]
          value: stopped
      else: unknown
```

```gdx
values:
    family: match system
        "debian", "ubuntu": "debian"
        "rhel", "rocky", "almalinux": "redhat"
    state: match probe.exitCode ?? -1
        0: "running"
        3, 4: "stopped"
        else: "unknown"
```

`"0"` in quotes is the string pattern, `0` is the number.

## 5.6. `!construct`

A mapping with the tag `!construct` denotes a typed construction (gdx.md, section 4.4).

| Key | Role | GDX |
|---|---|---|
| `type` | Source: `Type` | The type |
| `forward` | Source: `Forward` without its first word | `forward ...` |
| `fields` | A mapping of data | The fields |

`type` is required, and so is at least one of `forward` and `fields`.

```yaml
- values:
    primary: !construct
      type: Server
      forward: params only [name]
      fields:
        host: "10.0.0.11"
```

```gdx
values:
    primary: Server
        forward params only [name]
        host: "10.0.0.11"
```

---

# 6. The document

The keys of the document, in their order:

| Order | Key | Value | GDX |
|---|---|---|---|
| 1 | `version` | `2` | Nothing |
| 2 | `description` | Text | The documentation comment of the module |
| 3 | `imports` | A mapping: alias to path | `import "path" as alias` |
| 3 | `extensions` | A mapping: alias to name | `extension "name" as alias` |
| 4 | `params` | A mapping of parameters | `params:` |
| 4 | `secrets` | A mapping of secrets | `secret name: T` |
| 4 | `requiredSessions` | A mapping of sessions | `session name: T` |
| 4 | `types` | A mapping of record types | `type Name:` |
| 4 | `resources` | A mapping of static files | `resources:` |
| 4 | `sessions` | A mapping of managed sessions | `sessions:` |
| 4 | `defaults` | A sequence of defaults | `defaults:` |
| 4 | `handlers` | A mapping of handlers | `handler name:` |
| 4 | `traits` | A mapping of traits | `trait name:` |
| 4 | `templates` | A mapping of templates | `template name:` |
| 4 | `tests` | A mapping of tests | `test "name":` |
| 5 | `steps` | A sequence of steps | The steps |
| 6 | `output`, `outputType`, `outputs` | Section 7.9 | `output:`, `outputs:` |

Only `version` is required. Keys with the same number stand in any order. A key that stands after a key with a higher number is the error `GDX1304`, at the key. This is the order of a GDX file: imports, declarations, steps, output.

The GDX text has the parts in the order of the keys. The entries of one mapping follow each other in their order.

A mapping of names, such as `params` or `types`, has at least one entry. Its keys are source scalars. Unless a section says otherwise, the key is an `ID`, and the value is a mapping with fixed keys.

## 6.1. Documentation

`description` in the document, and in a declaration that the sections below name, is the documentation comment of GDX (gdx.md, section 3.4). It is static text.

- Every line of the text is a line `## ` and the text of the line. An empty line is `##`.
- White space at the end of a line and line feeds at the end of the text are dropped. A text that is empty after that gives no comment.
- The text cannot hold U+0000 or a carriage return (`GDX1001`, at the scalar). A comment of GDX cannot hold them either.
- The comment of a declaration stands directly above it. The comment of the document stands at the start of the GDX text. An empty line follows it, unless the text ends there.

`description` of a step is something else: the description that a run shows (section 7.3).

## 6.2. Imports and extensions

```yaml
imports:
  retention: ./lib/retention.yaml
  deploy: ./lib/deploy.gdx
extensions:
  http: godexer/http
```

```gdx
import "./lib/retention.yaml" as retention
import "./lib/deploy.gdx" as deploy
extension "godexer/http" as http
```

The key is an `ID`. The value is static text.

## 6.3. Parameters

```yaml
params:
  dir:
    description: The directory that holds the releases.
    type: string
    primary: true
  embed database.Params:
  keep:
    type: int
    default: 5
```

```gdx
params:
    ## The directory that holds the releases.
    primary dir: string
    embed database.Params
    keep: int = 5
```

A key of `params` is an `ID`, or the word `embed` and a `QName`. After `embed` the value is empty.

| Key of a parameter | Role | Required |
|---|---|---|
| `type` | Source: `Type` | Yes |
| `default` | Data, an expression place | No |
| `primary` | Source: the word `true` | No |
| `description` | Documentation | No |

A second parameter with `primary` is the error `GDX1201`, at its key `primary`.

The parameters of a trait and of a template (sections 6.9 and 6.10) have the same form without `primary` and without `embed`. Each of them denotes a line `param name: T = default`.

## 6.4. Secrets and required sessions

```yaml
secrets:
  deployKey:
    type: ssh.identity
requiredSessions:
  target:
    description: The machine to deploy to.
    type: host
```

```gdx
secret deployKey: ssh.identity
## The machine to deploy to.
session target: host
```

The keys of an entry are `type` (source: `Type`, required) and `description`.

## 6.5. Types

```yaml
types:
  Server:
    description: A machine that runs the application.
    fields:
      embed NetworkTarget:
      name: {type: string}
      enabled: {type: bool, default: true}
      region: {type: string, optional: true}
  Page[T]:
    fields:
      items: {type: "list[T]"}
      next: {type: "string?", optional: true}
```

```gdx
## A machine that runs the application.
type Server:
    embed NetworkTarget
    name: string
    enabled: bool = true
    region?: string
type Page[T]:
    items: list[T]
    next?: string?
```

A key of `types` is the name of the type and its type parameters: `ID Formals?`. The keys of a type are `fields` (required) and `description`.

A key of `fields` is an `ID`, or the word `embed` and a `Type`. After `embed` the value is empty.

| Key of a field | Role | Required |
|---|---|---|
| `type` | Source: `Type` | Yes |
| `default` | Data, an expression place | No |
| `optional` | Source: the word `true` | No |
| `description` | Documentation | No |

`optional` and `default` exclude each other (`GDX1203`).

## 6.6. Resources

```yaml
resources:
  startupScript: {text: ./scripts/start.sh}
  application: {bytes: ./dist/application}
```

```gdx
resources:
    startupScript: text "./scripts/start.sh"
    application: bytes "./dist/application"
```

An entry has exactly one of the keys `text` and `bytes`. Its value is static text.

## 6.7. Managed sessions

```yaml
sessions:
  here:
    type: local
  remote:
    type: ssh
    settings:
      host: ${{ server }}
      user: deploy
      identity: ${{ deployKey }}
```

```gdx
sessions:
    here: local
    remote: ssh
        host: server
        user: "deploy"
        identity: deployKey
```

The keys of an entry are `type` (source: `QName`, required) and `settings` (a mapping of data).

## 6.8. Defaults

```yaml
defaults:
  - set:
      timeout: 30s
  - for: ssh.exec
    set:
      user: deploy
      policy:
        timeout: 1m
```

```gdx
defaults:
    timeout: 30s
defaults for ssh.exec:
    user: "deploy"
    policy:
        timeout: 1m
```

`defaults` is a sequence with at least one entry. The keys of an entry are `set` (a mapping of data, required) and `for` (source: `QName`).

## 6.9. Handlers

```yaml
handlers:
  reloadNginx:
    steps:
      - exec: [nginx, -t]
      - exec: [systemctl, reload, nginx]
```

```gdx
handler reloadNginx:
    exec ["nginx", "-t"]
    exec ["systemctl", "reload", "nginx"]
```

The keys of a handler are `steps` (a sequence of steps, required) and `description`.

## 6.10. Traits

```yaml
traits:
  retry:
    for: [ssh.exec, ssh.writefile]
    params:
      count: {type: int, default: 3}
    use:
      - longRunning
      - audit:
          level: info
    defaults:
      - set:
          timeout: 1m
    set:
      user: deploy
      policy:
        attempts: ${{ count }}
```

```gdx
trait retry for ssh.exec, ssh.writefile:
    param count: int = 3
    use longRunning
    use audit:
        level: "info"
    defaults:
        timeout: 1m
    user: "deploy"
    policy:
        attempts: count
```

| Key of a trait | Value |
|---|---|
| `description` | Documentation |
| `for` | A sequence of `QName` scalars, at least one |
| `params` | Parameters (section 6.3) |
| `use` | A sequence of applied traits (below) |
| `defaults` | As in section 6.8 |
| `set` | A mapping of data: the properties that the trait sets |

A trait has at least one of `params`, `use`, `defaults` and `set`. The GDX text has them in the order of the keys.

A key of `set` is an `ID` other than `defaults`, because GDX does not quote the name of a property there. Another key is the error `GDX1101`, at the key.

An entry of `use` is a `QName` scalar, or a mapping with one key: the `QName` of the trait, with a mapping of data that holds the arguments. A second key in that mapping is the error `GDX1304`. The same form is used where a step or a group applies a trait (section 7.3).

## 6.11. Templates and their tests

```yaml
templates:
  upstream:
    returns: string
    params:
      name: {type: string}
      servers: {type: "list[Server]"}
    values:
      count: ${{ len(servers) }}
    sections:
      members:
        each: server in servers
        when: server.enabled
        separator: "\n"
        text: server ${{ server.address }};
    text: |
      # ${{ count }} servers
      upstream ${{ name }} {
          $[[ members ]]
      }
tests:
  Empty upstream:
    template: upstream
    input:
      name: app
      servers: []
    expect: "# 0 servers\nupstream app {\n}\n"
```

```gdx
template upstream returns string:
    param name: string
    param servers: list[Server]
    values:
        count: len(servers)
    section members:
        each: server in servers
        when: server.enabled
        separator: "\n"
        text: "server $(server.address);"
    text: f|
        # $(count) servers
        upstream $(name) {
            $[members]
        }
test "Empty upstream":
    template: upstream
    input:
        name: "app"
        servers: []
    expect: "# 0 servers\nupstream app {\n}\n"
```

| Key of a template | Value |
|---|---|
| `description` | Documentation |
| `returns` | Source: `Type` |
| `params` | Parameters (section 6.3) |
| `values` | A mapping of data |
| `sections` | A mapping of sections |
| `text`, `data` | Data, a value place |
| `source` | Static text: the path of an external template |

A template has exactly one of `text`, `data` and `source`: none is the error `GDX1202`, two are the error `GDX1203`. The GDX text has `params`, `values` and `sections` in the order of the keys, and the body after them.

| Key of a section | Role | Required |
|---|---|---|
| `each` | Source: `Each` without `each:` | No |
| `when` | Source: `Expr` | No |
| `separator` | Data, an expression place | No |
| `text` | Data, a value place | Yes |

The GDX text has `text` last.

A key of `tests` is static text: the name of the test. The keys of a test are `template` (source: `QName`), `input` and `expect` (data, value places). `template` and `expect` are required; a test without `input` gives the template no arguments, as in GDX. The GDX text has the keys in this order.

The file of an external template is not YAML. It is the text that gdx.md, section 22.6, defines, with `$name`, `$(...)` and `$[...]`, whichever form the template declaration has.

---

# 7. Steps

## 7.1. The first key

A step is a mapping. Its first key says what the step does.

| First key | The step | Value of the first key |
|---|---|---|
| `values` | Computed values | A mapping of data |
| `group` | A group | Text: the name of the group |
| `include`, `embed` | An invocation of a scenario | The target (section 7.4) |
| `match` | A selection of steps | Source: `Expr`, the subject |
| `slot` | A slot | Source: `ID`, the name |
| Anything else | An operation or a module invocation | The primary argument, or nothing |

A step that is not a mapping is the error `GDX1305`. `- healthCheck` is a string, not a step; the step is `- healthCheck:`.

The other keys of a step stand in any order. Each kind of step has a fixed set of them. Arguments never stand next to them: they stand in `args`. So a key that the step does not know is always an error (`GDX1304`), and an argument can have the name of a property.

A sequence of steps has at least one step.

## 7.2. Operations and module invocations

```yaml
- exec: [go, build, ./...]
  as: build
  args:
    workdir: /opt/application
    env:
      GOOS: linux
  policy:
    timeout: 2m

- healthCheck:

- retention: ${{ root + "/releases" }}
  args:
    keep: 10
  using:
    h: ${{ remote }}
```

```gdx
exec ["go", "build", "./..."] as build:
    args:
        workdir: "/opt/application"
        env:
            GOOS: "linux"
    policy:
        timeout: 2m
healthCheck
retention root + "/releases":
    args:
        keep: 10
    using:
        h: remote
```

- The first key is the head of the invocation: a source scalar with the rule `Head`. A word that cannot start an invocation in GDX is the error `GDX1101`, at the key.
- The value of the first key is the primary argument: data in an expression place. If the value is empty, the invocation has no primary argument. `null` is the primary argument null.
- `args` holds the named arguments. It denotes the block `args:` of GDX, which binds arguments exactly as properties of the invocation do (gdx.md, section 12.9).

## 7.3. Properties of a step

| Key | Value | GDX | Operation, `include`, `embed` | Group | Slot |
|---|---|---|:---:|:---:|:---:|
| `as` | Source: `ID` | `as name` | Yes | Yes | Yes |
| `each` | Source: `Each` without `each:` | `each: ...` | Yes | Yes | |
| `concurrency`, `maxFailures` | Data, an expression place | The same | Yes | Yes | |
| `when` | Source: `Expr` | `when: ...` | Yes | Yes | Yes |
| `description` | Data, an expression place | `description: ...` | Yes | | |
| `sensitive` | Data, an expression place | `sensitive: ...` | Yes | | |
| `use` | A sequence of applied traits (section 6.10) | One `use` for each entry | Yes | Yes | |
| `forward` | Source: `Forward` without its first word | `forward ...` | Yes | | |
| `args` | A mapping of data | `args:` | Yes | | Yes |
| `using` | A mapping of data | `using:` | Yes | | Yes |
| `policy` | A mapping of data | `policy:` | Yes | | |
| `notify` | Source: `ID`, or a sequence of `ID` scalars | `notify: name`, `notify: [a, b]` | Yes | | |
| `onFailure` | A sequence of steps | `on failure:` | Yes | Yes | |
| `always` | A sequence of steps | `always:` | Yes | Yes | |
| `output`, `outputType`, `outputs` | Section 7.9 | `output:`, `outputs:` | Yes | Yes | |

`concurrency` or `maxFailures` without `each` is the error `GDX1202`, at the value of the limit, for an operation and an invocation. A group can have them without `each`.

```yaml
- exec: [apt-get, install, --yes, "${{ name }}"]
  each: name in packages
  concurrency: 2
  when: family == "debian"
  description: Installing ${{ name }}
  use:
    - retry:
        count: 5
  notify: restartService
  onFailure:
    - message: Could not install ${{ name }}
```

```gdx
exec ["apt-get", "install", "--yes", name]:
    each: name in packages
    concurrency: 2
    when: family == "debian"
    description: "Installing $(name)"
    use retry:
        count: 5
    notify: restartService
    on failure:
        message "Could not install $(name)"
```

The GDX text has the properties in the order of the keys, after the line of the head with its primary argument and its `as`.

`when`, `each` and `match` hold GDX source, without `${{`. A condition, a repetition and a subject are always computed, so a marker would say nothing. Every other property that takes a value is data: `description: Installing ${{ name }}` is a string, and `concurrency: ${{ limit }}` is an expression.

## 7.4. `include`, `embed` and fills

```yaml
- include: ./deploy.yaml
  as: deployment
  forward: params only [release, environment]
  args:
    host: web01

- embed: rolling
  args:
    hosts: ${{ servers }}
  fills:
    install:
      as: target
      steps:
        - exec: [deploy-web, "${{ target.host }}", "${{ release }}"]
      outputs:
        healthUrl: https://${{ target.host }}/health
    verify:
      with: check
      args:
        strict: true
```

```gdx
include "./deploy.yaml" as deployment:
    forward params only [release, environment]
    args:
        host: "web01"
embed rolling:
    args:
        hosts: servers
    fill install as target:
        exec ["deploy-web", target.host, release]
        outputs:
            healthUrl: "https://$(target.host)/health"
    fill verify with check:
        args:
            strict: true
```

The value of `include`, of `embed` and of `with` is the target. If the value matches `ID`, it is the alias of an imported module. Otherwise it is static text, the path of a file. A path is never an `ID`, because it starts with `./` or `../`.

`include` and `embed` take the properties of an operation (section 7.3). `embed` also takes `fills`, and requires it.

`fills` is a mapping from the name of a slot (`ID`) to a fill. A fill has one of two forms:

| Form | Keys | GDX |
|---|---|---|
| Steps | `as` (source: `ID`) and an implementation (section 7.9) | `fill name as alias:` |
| A scenario | `with` (the target) and the properties of an operation except `as` | `fill name with target:` |

A fill with `with` and with `steps` is the error `GDX1203`.

## 7.5. Values

```yaml
- values:
    revision: ${{ trim(git.stdout) }}
    image: registry.example.com/app:${{ trim(git.stdout) }}
```

```gdx
values:
    revision: trim(git.stdout)
    image: "registry.example.com/app:$(trim(git.stdout))"
```

A `values` step has no other key. Computed values are always a step: the document has no key `values`.

## 7.6. Groups

```yaml
- group: Check ${{ region }}
  as: checks
  each: server in servers
  concurrency: 10
  values:
    url: https://${{ server }}/health
  sessions:
    remote:
      type: ssh
      settings:
        host: ${{ server }}
  steps:
    - http.check: ${{ url }}
      as: health
      policy:
        allowFail: true
  outputs:
    host: ${{ server }}
    healthy: ${{ health.succeeded }}
```

```gdx
group "Check $(region)" as checks:
    each: server in servers
    concurrency: 10
    values:
        url: "https://$(server)/health"
    sessions:
        remote: ssh
            host: server
    steps:
        http.check url as health:
            policy:
                allowFail: true
    outputs:
        host: server
        healthy: health.succeeded
```

A group takes the properties of section 7.3 that its column names, and these keys:

| Key | Value | GDX |
|---|---|---|
| `steps` | A sequence of steps, required | `steps:` |
| `values` | A mapping of data | `values:` |
| `defaults` | As in section 6.8 | `defaults:` |
| `sessions` | As in section 6.7 | `sessions:` |
| `handlers` | As in section 6.9 | `handler name:` |

## 7.7. `match`

```yaml
- match: machine.output.os.id
  as: install
  cases:
    - case: [debian, ubuntu]
      steps:
        - installDebian: ${{ release }}
          as: done
      output: ${{ done.output }}
    - case: [rhel]
      output: none
  else:
    steps:
      - fail: Unknown system
```

```gdx
match machine.output.os.id as install:
    "debian", "ubuntu":
        installDebian release as done
        output: done.output
    "rhel":
        output: "none"
    else:
        fail "Unknown system"
```

| Key | Value |
|---|---|
| `match` | Source: `Expr`, the subject |
| `as` | Source: `ID` |
| `cases` | A sequence of cases, at least one; required |
| `else` | An implementation (section 7.9) |

A case is a mapping with the key `case` and an implementation. `case` is a sequence of patterns, as in section 5.5.

## 7.8. Slots

```yaml
- slot: install
  as: app
  args:
    host: ${{ host }}
  returns:
    healthUrl: {type: string}
  default:
    steps:
      - message: Nothing to install
    outputs:
      healthUrl: http://localhost/health
```

```gdx
slot install as app:
    args:
        host: host
    returns:
        healthUrl: string
    default:
        message "Nothing to install"
        outputs:
            healthUrl: "http://localhost/health"
```

A slot takes the properties of section 7.3 that its column names, and these keys:

| Key | Value | GDX |
|---|---|---|
| `returns` | Fields, as `fields` of a type (section 6.5) | `returns:` |
| `default` | An implementation (section 7.9) | `default:` |
| `optional` | Source: the word `true` | `optional: true` |

`optional` and `default` exclude each other (`GDX1203`).

## 7.9. Implementations and outputs

An implementation is a list of steps with an optional output. A fill, a case of a `match` step, `else` of a `match` step and `default` of a slot hold one.

| Key | Value | GDX |
|---|---|---|
| `steps` | A sequence of steps | The steps |
| `output` | Data, a value place | `output: ...` |
| `outputType` | Source: `Type` | The type in `output: T = ...` |
| `outputs` | A mapping of data | `outputs:` |

- An implementation has `steps` or an output, or both. Without both it is the error `GDX1202`.
- `output` and `outputs` exclude each other, and so do `outputType` and `outputs` (`GDX1203`).
- `outputType` without `output` is the error `GDX1202`, at `outputType`.

The same three output keys stand in the document, in an operation, in an invocation and in a group. The GDX text of an implementation has the steps first and the output last.

```yaml
- exec: [nproc]
  as: cpu
  outputType: int
  output: ${{ parse[int](trim(result.stdout)) }}
```

```gdx
exec ["nproc"] as cpu:
    output: int = parse[int](trim(result.stdout))
```

---

# 8. The GDX text

The text that a YAML scenario denotes is in canonical form: the formatter does not change it.

Lines:

- A level of indentation is four spaces.
- Every declaration, property, field and step starts on its own line.
- A value that is a scalar or a list in brackets follows `key: ` on the same line. A block of fields, a block list, the parts of a `collect`, the cases of a `match` and the fields of a construction stand on the lines below, one level deeper.
- In a block list, an element follows `- ` on the same line. The first field of a block of fields does too, and its other fields are indented by two spaces more than the `-`. A block list inside a block list starts on the line below its `-`.
- The text has no comments except the documentation comments. It has no empty lines except the one after the documentation comment of the module and those of a block literal.
- A text that is not empty ends with a line feed. A document with the key `version` alone denotes the empty text.

Tokens of an expression and of other GDX source:

- Every token has the text that it has in the scalar. This holds for a number, and for a string literal with everything inside it.
- One space stands between two tokens, with the exceptions below.
- No space stands after `(`, `[`, `.` and a sign. None stands before `)`, `]`, `,`, `.` and `:`.
- No space stands before a `(` or a `[` that belongs to the token before it: the arguments of a call, an index, type arguments and type parameters. None stands before the `?` of a type.
- A line break of the scalar is not kept.

The translation fixes every choice that GDX leaves open. Among several GDX texts with the same meaning it always gives the same one: the block `params:` and never single `param` lines at the top of a file, `args:` and never an argument as a property, `$(name)` and never `$name`, strings in double quotes.

Conformance cases compare this text (section 12).

---

# 9. Positions

A diagnostic has a code and a position (portability.md, section 17). The position is a line and a column of the YAML file. This section says which.

## 9.1. Nodes

The position of a node is the position of its first character:

| Node | First character |
|---|---|
| A node with a tag or an anchor | The `!` of the tag or the `&` of the anchor, whichever stands first |
| A plain scalar | Its first character |
| A quoted scalar | The opening quote |
| A block scalar | The indicator `\|` or `>` |
| A sequence or a mapping in flow style | The `[` or the `{` |
| A sequence in block style | The first `-` |
| A mapping in block style | Its first key |
| An empty value | The position directly after the `:` of its key, or after the `-` of its element |

This is the position that common YAML parsers report for a node.

## 9.2. Inside a scalar

A diagnostic can point into a scalar: at a name in an expression, at an operator, at the `$` of `${{`. The position is exact where every character of the value stands in the file as it is.

| The scalar | Position of the character with the offset `k` in the value |
|---|---|
| Plain, and it ends on the line where it starts | The line of the scalar, its column plus `k` |
| Single-quoted, it ends on the line where it starts, and no `''` stands in it | The line of the scalar, its column plus 1 plus `k` |
| Double-quoted, it ends on the line where it starts, and no `\` stands in it | The same |
| Literal block (`\|`) without an indentation indicator | The position of the character in the file: the line of the content, and the column after the indentation of the block |
| Every other scalar | The position of the scalar (section 9.1) |

Offsets count code points. The other scalars are: a plain or quoted scalar of several lines, a quoted scalar with an escape, a folded block, and a literal block with an indentation indicator such as `|2`. Their characters do not map to the file one to one, so every position inside them is the start of the scalar.

Nothing points into a scalar with a tag, so these rules are needed for scalars without a tag only.

An implementation needs no end position of a scalar for this. A plain scalar ends on its line exactly if its value has no line break and the line holds the value from the position of the scalar on. A quoted scalar is tested by reading its line up to the closing quote.

The indentation of a literal block is that of its first line that is not empty. In a literal block, the first line of the value is the line after the indicator, and every further line of the value is the next line of the file.

## 9.3. Parts of a scenario

Every position that [diagnostics.yaml](diagnostics.yaml) and the other documents name is a position in the GDX text. The table says where it is in the YAML file.

| In GDX | In the YAML file |
|---|---|
| A name, a type, an operator, a bracket or any other token of an expression or of GDX source | The token inside its scalar (section 9.2) |
| The end of an expression or of GDX source | Inside `${{ }}`: the first `}` of the closing marker. In a line insertion: the first `]` of the closing `]]`. In a source scalar: the position after its last character that is not white space |
| The `$` of an interpolation | The `$` of `${{` or of `$[[` (section 9.2) |
| A literal, a string as a whole, a path, the name of an extension, of a group or of a test | The scalar |
| The target of an `include`, of an `embed` or of a fill | The value of `include`, `embed` or `with` |
| An expression as a whole | Its first token |
| A list | The sequence |
| A block of fields; "the first key of a block" | The first key of the mapping |
| A key, the name of a field, of an argument or of a property | The key |
| The name of a declaration | The key that holds it; a token inside the key for the parts of `Name[T]` and `embed T` |
| The head of an invocation, and a part of it | The first key of the step, and the token inside it |
| The first word of a construct | The key that introduces it: the first key of a step, `values`, `output`, `each`, `forward`, the key of a declaration |
| The word `collect`, the word `match` of a value | The tag |
| The type of a typed construction; the construction as a whole | The value of `type` |
| The subject of a match | The expression in the value of `match` |
| A pattern | Its scalar |
| The word `else` | The key `else` |
| The name of a trait in `use` | The scalar of the entry, or the key of its mapping |
| A documentation comment | The value of `description` |

A run reports the position of an invocation as that of its first word (gdx.md, section 13.14). In a YAML file this is the first key of the step.

## 9.4. Order

The diagnostics of a file are ordered by position, then by code (gdx.md, section 29.7). The first one is normative. The rule is the same for a YAML file, with the positions of this section. Several diagnostics can have the position of one scalar; then the code decides.

The position of `GDX1301` is not normative. YAML parsers report different places for the same mistake. A file with this error has no other diagnostic.

---

# 10. Diagnostics

## 10.1. Stages

The diagnostics of this document belong to the parse stage, like `GDX1xxx` of a GDX file. If a YAML file has one, no file of the project gets a diagnostic of the check (portability.md, section 17).

A YAML file never has `GDX1002` and `GDX1006`: its indentation belongs to YAML.

## 10.2. Codes of the YAML form

| Code | Name | Reported for | Position |
|---|---|---|---|
| `GDX1301` | MalformedYAML | A file that is not well-formed YAML 1.2; an escape of a surrogate code point | Not normative |
| `GDX1302` | UnsupportedYAML | A second document, a directive, an anchor, an alias, a merge key, a tag that this document does not define, a key that is not a scalar | The start of the second document; the `%`; the node with the anchor; the alias; the key `<<`; the tag; the key |
| `GDX1303` | DuplicateYAMLKey | A mapping with the same key twice | The second key |
| `GDX1304` | UnexpectedKey | A key that its mapping does not accept, or a key of the document that stands after a key that must follow it | The key |
| `GDX1305` | UnexpectedNode | A node of the wrong kind for its place, a tag of this document where it is not accepted, a mapping without entries, a sequence without entries where one is needed | The node; for a tag, the tag |
| `GDX1306` | AmbiguousScalar | An empty value, or a plain scalar that is a truth value or null in some YAML schema and is not `null`, `true` or `false` | The scalar |
| `GDX1307` | UnsupportedVersion | A `version` that is not `2`; a file of a project whose document is not a mapping with the key `version` | The value of `version`; line 1, column 1 |

## 10.3. Codes of GDX in a YAML file

| Code | Reported for | Position |
|---|---|---|
| `GDX1001` | Invalid text (section 2.4); U+0000 or a carriage return in a documentation text | As in GDX; the scalar |
| `GDX1003` | A plain scalar of data that starts like a number and is not one (section 4.4); a number in GDX source | The scalar; the number |
| `GDX1004` | A string literal in GDX source that is not valid | As in GDX, inside the scalar |
| `GDX1005` | `${{` that is not closed; `$[[` in a place that does not accept it; a `$` in a string literal of GDX source | The `$` |
| `GDX1007` | A byte order mark; a character that GDX source does not know, such as `#`, `}` or the `$` of `${{` in a source scalar | The character |
| `GDX1008` | An unbalanced bracket in GDX source | The bracket |
| `GDX1101` | GDX source that does not match its rule; a pattern of another kind | The first token that cannot continue the source, or its end; the scalar |
| `GDX1102` | Nesting of nodes, brackets and operators beyond the limit (portability.md, section 18) | The node or the token |
| `GDX1201` | A second primary parameter | The key `primary` |
| `GDX1202` | A required key that is missing | See below |
| `GDX1203` | Two keys that exclude each other | The second of the two keys |
| `GDX1204` | `${{` in static text; an expression in a pattern | The scalar |
| `GDX1205` | A reserved word as a name | The word |

The position of `GDX1202` is the key that introduces the mapping in which the key is missing:

- For a mapping that is the value of a key, that key. For a parameter without `type` it is the name of the parameter.
- For a mapping with a tag, the tag.
- For a mapping that is an element of a sequence, such as a step or a case, its first key.
- For a limit without `each`, the value of the limit, as in GDX. For `outputType` without `output`, the key `outputType`.

Every code of the later stages (`GDX2xxx` and above) is reported for a YAML scenario as for its GDX text, at the position that section 9 gives.

---

# 11. Projects with both forms

A project can hold files of both forms. A module is a file; its form is a property of that file alone.

```gdx
import "./lib/retention.yaml" as retention

retention "/opt/releases":
    keep: 3
```

```yaml
version: 2

imports:
  deploy: ./lib/deploy.gdx

steps:
  - deploy: ${{ release }}
```

- A path in `import`, `include`, `embed` and `fill ... with` names a file of either form, in a file of either form. Section 2.1 decides how the file is read.
- A module exports the same things in both forms (gdx.md, section 13.13): its types, its generated types `Args`, `Params` and `Output`, its templates, its traits and its scenario. The fields of `Args` and `Params` have the order of the entries of `params`.
- `./x.gdx` and `./x.yaml` are two files and two modules.
- The rules for paths, for cycles and for the root of a project are those of gdx.md, section 13.2. The name of a file in a diagnostic, in an event and in the order of diagnostics is its path from the root, with its extension.
- An error of the parse stage in a file of either form stops the check of the whole project.
- Static resources and external templates are read in the same way from both forms.

A tool handles a YAML scenario as it handles a GDX scenario: the same options, the same help, the same output, the same exit status ([command-line.md](command-line.md)). This holds for every command that takes a scenario: checking it, running it, a dry run ([dry-run.md](dry-run.md)), the history of runs, the tests of its templates, and compiling it. A compiled program holds the files of the project as they are, YAML files among them, and reads them as the executor does.

The help of a scenario shows the default of a parameter as the source writes it. In a YAML file this is the text of the scalar, such as `world` for `default: world`.

A tool decides between the two versions by the key `version` (section 2.2). A YAML or JSON file without it is a scenario of Version 1, also on the command line. A tool can read a scenario of Version 1 from standard input; this document does not require that for Version 2.

The formatter does not apply to YAML files (section 1.1).

---

# 12. Conformance

The stage `yaml` of the conformance suite tests this document. Its cases stand in `conformance/yaml/`, in files of the form that [conformance/README.md](conformance/README.md) describes.

| Key | Meaning |
|---|---|
| `name` | Unique within the file |
| `source` | Text of a YAML scenario. The name of its file is `main.yaml` |
| `gdx` | The GDX text that the source denotes (section 8) |
| `error` | The source is rejected: `code`, and `at` as `line:column` in the YAML source. A case for `GDX1301` has no `at` |
| `files` | Instead of `source`: the texts of several files by their names, for a project with both forms. The entry is `main.yaml`, or `main.gdx` if there is no such file |
| `ok` | With `files`: `true` if the check of the project finds no error |

- A case with `source` has `gdx` or `error`. A case with `files` has `ok` or `error`, and its `error` has `file` if the error is not in the entry. The error of a case with `files` can be a diagnostic of the check: it shows the positions of section 9 for the later stages.
- `error` is the first diagnostic (section 9.4).
- An implementation that produces the text compares it with `gdx`, byte for byte. An implementation that builds its internal form directly compares the form that it builds from `source` with the one that it builds from `gdx`. They are equal in everything but positions.
- The text of `gdx` is canonical: the formatter does not change it.

The later stages have no cases in the YAML form. A YAML source means what its GDX text means, and the cases of the stages `check`, `evaluate` and `run` test that meaning. An implementation that checks a scenario can show this for the cases with `gdx`: if the GDX text is a valid scenario, the source gives the same plan, except for positions and the names of files.

---

# Appendix A. Summary of the mapping

| GDX | YAML form | Section |
|---|---|---|
| `## text` above a declaration | `description` of the declaration | 6.1 |
| The documentation comment of the module | `description` of the document | 6.1 |
| `import "path" as name` | Entry of `imports` | 6.2 |
| `extension "name" as name` | Entry of `extensions` | 6.2 |
| `param name: T = value` | Entry of `params` with `type` and `default` | 6.3 |
| `primary param` | `primary: true` | 6.3 |
| `embed Q` in `params:` | Key `embed Q` in `params` | 6.3 |
| `secret name: T` | Entry of `secrets` | 6.4 |
| `session name: T` | Entry of `requiredSessions` | 6.4 |
| `type Name[T]:` | Entry of `types` with the key `Name[T]` | 6.5 |
| `name?: T = value` in a type | Entry of `fields` with `type`, `optional`, `default` | 6.5 |
| `embed T` in a type | Key `embed T` in `fields` | 6.5 |
| `resources:` | `resources`, entries with `text` or `bytes` | 6.6 |
| `sessions:` | `sessions`, entries with `type` and `settings` | 6.7 |
| `defaults:`, `defaults for q:` | Entry of `defaults` with `set` and `for` | 6.8 |
| `handler name:` | Entry of `handlers` with `steps` | 6.9 |
| `trait name for a, b:` | Entry of `traits` with `for`, `params`, `use`, `defaults`, `set` | 6.10 |
| `use q:` with arguments | Entry of `use` | 6.10 |
| `template name returns T:` | Entry of `templates` | 6.11 |
| `section name:` | Entry of `sections` | 6.11 |
| `text:`, `data:`, `source:` | The same keys | 6.11 |
| `test "name":` | Entry of `tests` | 6.11 |
| `values:` | A step with the first key `values` | 7.5 |
| `head argument as name:` | A step: the head is its first key, the argument its value; `as` | 7.2 |
| Named arguments, `args:` | `args` | 7.2 |
| `each: a, b in x` | `each` | 7.3 |
| `concurrency`, `maxFailures`, `when`, `description`, `sensitive` | The same keys | 7.3 |
| `policy:`, `using:`, `notify:` | The same keys | 7.3 |
| `forward q only [a]`, `forward q except [a]` | `forward` | 7.3 |
| `on failure:`, `always:` | `onFailure`, `always` | 7.3 |
| `output: T = value` | `output` and `outputType` | 7.9 |
| `outputs:` | `outputs` | 7.9 |
| `include target`, `embed target` | A step with the first key `include` or `embed` | 7.4 |
| `fill name as a:`, `fill name with target:` | Entry of `fills` | 7.4 |
| `group "name" as a:` | A step with the first key `group` | 7.6 |
| `match x as a:` with steps | A step with the first key `match`, `cases`, `else` | 7.7 |
| `slot name as a:` | A step with the first key `slot` | 7.8 |
| `returns:`, `default:`, `optional: true` of a slot | The same keys | 7.8 |
| `null`, `true`, `false`, numbers, durations | Plain scalars | 4.4 |
| A string | A scalar | 4.5 |
| `$(expression)` | `${{ expression }}` | 4.5 |
| `$[expression]` | `$[[ expression ]]` | 4.6 |
| A string without interpolation that holds `${{` | `!literal` | 4.7 |
| `[a, b]`, a block list | A sequence | 5.2 |
| A block of fields | A mapping | 5.3 |
| `collect` | `!collect` | 5.4 |
| `match x` as a value | `!match` | 5.5 |
| A typed construction, `forward` in it | `!construct` | 5.6 |

Not in the YAML form: comments other than documentation, and the choices of layout that section 8 fixes.

---

# Appendix B. File retention

The module of gdx.md, appendix A, in the YAML form:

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

It denotes:

```gdx
## Removes old releases from a directory.

params:
    ## The directory that holds the releases.
    primary dir: string
    ## Number of releases to preserve.
    keep: int = 5
session h: host
h.fs.list dir as files
values:
    old: files.output |> sortBy("name") |> reverse |> drop(keep)
h.exec ["rm", "-rf", "--", entry.path]:
    each: entry in old
    description: "Removing $(entry.name)"
outputs:
    removed: len(old)
```
