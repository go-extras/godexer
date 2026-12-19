# An inventory of hosts

An inventory in GDX is typed data. There is no separate inventory format: a host is a record, the inventory is a list of records, and the scenario selects the hosts it works on.

| File | What it shows |
|---|---|
| `inventory.gdx` | The type `Host`. Each field is a variable of a host, and a default holds for every host that does not set it. Groups are a list of names |
| `hosts.yaml` | A static inventory: three hosts in the groups `web` and `db` |
| `deploy.gdx` | Selects the hosts of a group, opens an `ssh` session and a `sudo` session for each host, and configures up to five hosts at the same time |
| `dynamic.gdx` | Gets the hosts from a program that prints JSON, for example a script that asks the API of a cloud, and runs `deploy.gdx` for them |
| `list-hosts.sh` | Such a program |

Run the static inventory, all hosts or only a group:

```sh
godexer run deploy.gdx --args-file hosts.yaml --secret-file deployKey=$HOME/.ssh/id_ed25519
godexer run deploy.gdx --args-file hosts.yaml --group web --secret-file deployKey=$HOME/.ssh/id_ed25519
```

Run the dynamic inventory:

```sh
godexer run dynamic.gdx --group web --secret-file deployKey=$HOME/.ssh/id_ed25519
```

A host that does not fit the type is an error before anything runs, with its place in the file:

```text
hosts.yaml: /hosts/0/adress: unknown field; the fields are name, address, user, groups, httpPort
```

A host that cannot be reached fails its iteration. With `maxFailures: 1` the other hosts go on until a second host fails, and the result lists every host with its status. The ssh session verifies host keys against `~/.ssh/known_hosts`; add `verify: "new"` to the session to accept the key of a new host.
