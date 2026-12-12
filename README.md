# HNAM CMS for Go

An early-stage, open-source CMS for self-hosted websites. The CLI creates drafts and publishes articles to a public site backed by SQLite.

## Deployment settings

The database flag belongs before the subcommand:

- `-db path` (default `cms.db`): SQLite database file used by all commands.
- `serve -addr host:port` (default `127.0.0.1:8098`): HTTP bind address.
- `draft -slug value -title value -file path`: create a draft from a UTF-8 file.
- `publish -slug value`: publish an existing draft.

The process runs in the foreground, logs to standard error and shuts down
gracefully on SIGINT or SIGTERM. For browser administration through a reverse
proxy, the [editorial API guide](docs/editorial-api.md) documents the origin
setting and account commands. See the [deployment settings reference](docs/deployment.md)
for service expectations and examples that use a test database.

## Quick start

Install Go 1.26 or later. From the repository root:

```sh
demo_dir=$(mktemp -d)
printf 'Hello from HNAM CMS.\n' > "$demo_dir/article.txt"

go run ./cmd/cms -db "$demo_dir/cms-test.db" draft \
  -slug hello -title 'Hello' -file "$demo_dir/article.txt"
go run ./cmd/cms -db "$demo_dir/cms-test.db" publish -slug hello
go run ./cmd/cms -db "$demo_dir/cms-test.db" serve
```

Open [the published article](http://127.0.0.1:8098/articles/hello) while the demo is running.

The demo database is `$demo_dir/cms-test.db` throughout — not the default
`cms.db`. A backup or restore that continues from this Quick start must copy
that exact source file (`cms-test.db`, plus any `cms-test.db-wal`,
`cms-test.db-shm` or `cms-test.db-journal` sidecars) and serve the restored
copy from it; copying a non-existent or empty `cms.db` instead would start
an empty database and `/articles/hello` would return 404.

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).
