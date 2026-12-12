# HNAM CMS for Go

An early-stage, open-source CMS for self-hosted websites. The CLI creates drafts and publishes articles to a public site backed by SQLite.

For a readiness probe, request `GET /healthz`. It returns `200` with
`ready` when SQLite is readable or `503` with `not ready` otherwise.

## Quick start

Install Go 1.26 or later. From the repository root:

```sh
demo_dir=$(mktemp -d)
printf 'Hello from HNAM CMS.\n' > "$demo_dir/article.txt"

go run ./cmd/cms -db "$demo_dir/cms.db" draft \
  -slug hello -title 'Hello' -file "$demo_dir/article.txt"
go run ./cmd/cms -db "$demo_dir/cms.db" publish -slug hello
go run ./cmd/cms -db "$demo_dir/cms.db" serve
```

Open [the published article](http://127.0.0.1:8098/articles/hello) while the demo is running.

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).
