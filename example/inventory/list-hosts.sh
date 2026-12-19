#!/bin/sh
# Prints the inventory as JSON. A real source asks the API of a cloud.
cat <<'JSON'
[
  {"name": "web1", "address": "10.0.0.11", "groups": ["web"]},
  {"name": "db1", "address": "10.0.0.21", "user": "admin", "groups": ["db"]}
]
JSON
