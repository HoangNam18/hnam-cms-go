# HNAM CMS for Go

An early-stage, open-source CMS for self-hosted websites. The CLI creates drafts and publishes articles to a public site backed by SQLite.

## Deployment settings

The database flag belongs before the subcommand:

- `-db path` (default `cms.db`): SQLite database file used by all commands.
- `serve -addr host:port` (default `127.0.0.1:8098`): HTTP bind address.
- `draft -slug value -title value -file path`: create a draft from a UTF-8 file.
- `publish -slug value`: publish an existing draft.
- `translation -slug value`: show or change the translation group of an article.

The process runs in the foreground, logs to standard error and shuts down
gracefully on SIGINT or SIGTERM. For browser administration through a reverse
proxy, the [editorial API guide](docs/editorial-api.md) documents the origin
setting and account commands. See the [deployment settings reference](docs/deployment.md)
for service expectations and examples that use a test database.

For a readiness probe, request `GET /healthz`. It returns `200` with
`ready` when SQLite can run the public listing query, even if there are no
published articles, or `503` with `not ready` otherwise.

SQLite is the default storage adapter. To select it explicitly, pass `--db-driver sqlite` before the subcommand. Use `--db` for the file path. Other driver names are rejected before opening a database.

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

For all commands, flags, output, and exit statuses, see the [CLI reference](docs/cli.md).

## Edit in a browser

Create an account with the [editorial guide](docs/editorial-api.md) using the same database as the server. Open [the editor](http://127.0.0.1:8098/admin/) and sign in. The executable includes the web interface and serves it locally.

Editors can write and preview saved revisions. Publishers and Administrators can confirm publication after reviewing a preview. Saving an edit leaves the current public page in place until the new revision is published. Use the language control to switch between Vietnamese and English.

## Edit a draft without changing the public article

The local `revisions -slug hello` command returns the current `lock_version`, the draft and published revision IDs, and the saved revisions. Pass that lock version to `edit -slug hello -title 'Updated title' -file article.txt -version VERSION`. Saving creates a new draft revision. Use `revisions` again to review it and then `publish -slug hello -revision ID -version VERSION` to publish that exact draft.

The CLI also accepts `publish -slug hello` to publish the current draft. Use the explicit ID and version when a review must apply to a specific revision. Repeating the same successful publication keeps its original timestamp and event record.

## Link translated articles

Each translation is a separate article with its own slug, drafts, revisions and publication state. Set the language of the original with `translation -slug chao-mung -language vi`, then link a translation to it with `translation -slug welcome -language en -of chao-mung`. A group holds at most one article per language. Language tags such as `vi`, `en` or `pt-br` are stored in lowercase. `translation -slug welcome` prints the group as JSON, with each article's language and whether it is published. `-remove` takes an article out of its group. Linking or unlinking does not create a revision, change the lock version or publish anything.

Translation links are stored in the `translation_groups` and `article_translations` tables. They are created when missing and do not change the SQLite schema version.

## Upgrade an existing SQLite database

Stop the CMS and any other writers, then make a consistent SQLite backup. Start the upgraded binary using a copy first. The first command that opens the database migrates it to the current schema in one transaction. Check the public site and local revision history on the copy before using it as the active database. To go back to an older binary, stop the upgraded process and restore the pre-upgrade backup.

See the [editorial API guide](docs/editorial-api.md) for local account creation, login and Editor/Publisher permissions.

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).

For a consistent SQLite backup before an upgrade or a rollback, see [Backup and restore](docs/backup-restore.md).
