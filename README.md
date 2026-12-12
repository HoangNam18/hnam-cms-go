# HNAM CMS for Go

An early-stage, open-source CMS for self-hosted websites. The CLI creates drafts and publishes articles to a public site backed by SQLite.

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

For flags, output, and exit statuses, see the [CLI reference](docs/cli.md).

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).
