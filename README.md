# HNAM CMS for Go

An early-stage, open-source CMS for self-hosted websites. The CLI creates drafts and publishes articles to a public site backed by SQLite.

For a readiness probe, request `GET /healthz`. It returns `200` with
`ready` when SQLite can run the public listing query, even if there are no
published articles, or `503` with `not ready` otherwise.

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

## Edit a draft without changing the public article

The local `revisions -slug hello` command returns the current `lock_version`, the draft and published revision IDs, and the saved revisions. Pass that lock version to `edit -slug hello -title 'Updated title' -file article.txt -version VERSION`. Saving creates a new draft revision. Use `revisions` again to review it and then `publish -slug hello -revision ID -version VERSION` to publish that exact draft.

The CLI also accepts `publish -slug hello` to publish the current draft. Use the explicit ID and version when a review must apply to a specific revision. Repeating the same successful publication keeps its original timestamp and event record.

## Upgrade a SQLite v1 database

Stop the CMS and any other writers, then make a consistent SQLite backup. Start the upgraded binary using a copy first. The first command that opens the database migrates it to v2 in one transaction. Check the public site and local revision history on the copy before using it as the active database. To go back to an older binary, stop the upgraded process and restore the pre-upgrade backup.

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).

For a consistent SQLite backup before an upgrade or a rollback, see [Backup and restore](docs/backup-restore.md).
