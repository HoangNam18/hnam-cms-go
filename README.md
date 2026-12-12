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

## Backup and restore

Stop the CMS process (Ctrl+C or SIGTERM) so no write is in flight and every connection is closed. With the process stopped, copy the SQLite file safely:

```sh
demo_dir=$(mktemp -d)
cp "$demo_dir/cms.db" "$demo_dir/cms.db.$(date +%Y%m%d).bak"
```

If sidecar files exist next to the database (`cms.db-wal`, `cms.db-shm`, `cms.db-journal`), copy them too.

Restore into a fresh directory:

```sh
restore_dir=$(mktemp -d)
cp "$demo_dir/cms.db.bak" "$restore_dir/cms.db"
go run ./cmd/cms -db "$restore_dir/cms.db" serve
```

### Verified restore example: published article and private draft

1. Create a draft and publish it:

   ```sh
   go run ./cmd/cms -db cms.db draft -slug hello -title 'Hello' -file article.txt
   go run ./cmd/cms -db cms.db publish -slug hello
   ```

2. Create a private draft that stays unpublished:

   ```sh
   go run ./cmd/cms -db cms.db draft -slug private-draft -title 'Private Draft' -file article.txt
   ```

3. Stop the process, copy `cms.db` into a fresh directory, and serve from there.
4. `GET http://127.0.0.1:8098/articles/hello` returns `200` with the published article.
5. `GET http://127.0.0.1:8098/articles/private-draft` returns `404` (drafts are not public).
6. Publish the draft in the restored copy:

   ```sh
   go run ./cmd/cms -db restore/cms.db publish -slug private-draft
   ```

   `GET http://127.0.0.1:8098/articles/private-draft` now returns `200`, proving the draft row survived the restore.

See [how to contribute](CONTRIBUTING.md) and the [Apache License 2.0](LICENSE).
