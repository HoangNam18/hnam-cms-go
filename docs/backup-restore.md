# Backup and restore

Continue in the same shell you used for the Quick start, so `$demo_dir` still points at the original demo directory; do not reassign it to a new `mktemp -d` directory, which would be empty and would not contain `cms-test.db`. The `hello` article from the Quick start is already published in `$demo_dir/cms-test.db`.

Use that same source file, `$demo_dir/cms-test.db`, for the draft creation and the backup below. Using a different path such as `$demo_dir/cms.db` for the draft would create a second, empty database and the restored `hello` article would return 404. The restored copy further below can still be named `cms.db`.

Create a private draft that stays unpublished:

```sh
go run ./cmd/cms -db "$demo_dir/cms-test.db" draft \
  -slug private-draft -title 'Private Draft' -file "$demo_dir/article.txt"
```

Stop the CMS process (Ctrl+C or SIGTERM) so no write is in flight and every connection is closed. With the process stopped, assign the backup path once to `$backup_file` and copy the SQLite file to exactly that path:

```sh
backup_file="$demo_dir/cms-test.db.$(date +%Y%m%d).bak"
cp "$demo_dir/cms-test.db" "$backup_file"
```

If sidecar files exist next to the database (`cms-test.db-wal`, `cms-test.db-shm`, `cms-test.db-journal`), copy them alongside `$backup_file` with the same suffix, and restore them alongside `$restore_dir/cms.db` below using the corresponding `cms.db` suffix.

Restore that exact backup file into a single fresh directory, and serve the restored copy throughout the rest of this example:

```sh
restore_dir=$(mktemp -d)
cp "$backup_file" "$restore_dir/cms.db"
go build -o "$restore_dir/cms" ./cmd/cms
"$restore_dir/cms" -db "$restore_dir/cms.db" serve &
serve_pid=$!
```

Once the server prints that it is serving on `http://127.0.0.1:8098`, verify both pages in the restored copy *before* publishing anything there:

```sh
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8098/articles/hello
# 200 — the published article survived the restore
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8098/articles/private-draft
# 404 — the private draft is not public
```

Then publish the draft in the same restored copy (`$restore_dir/cms.db`), verify it again, and stop the server:

```sh
go run ./cmd/cms -db "$restore_dir/cms.db" publish -slug private-draft
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:8098/articles/private-draft
# 200 — proving the draft row survived the restore
kill "$serve_pid"
```
