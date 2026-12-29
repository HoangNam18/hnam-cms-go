# Deployment settings reference

The CMS is a single executable that runs in the foreground and stores all
content in one SQLite database. Use Go 1.26 or later to build and run it.

```sh
cms [-db path] {serve | draft | publish} [options]
```

The database flag belongs before the subcommand. Subcommand options belong
after the subcommand. Builds that include editorial administration also accept
`edit`, `revisions`, `publish -revision/-version`, `serve -origin` and `user`;
the [editorial API guide](editorial-api.md) covers the browser origin and
account commands.

## Settings

### Database path

- Flag: `-db path`
- Default: `cms.db`
- Applies to: all commands

The path may be relative or absolute. Relative paths are resolved against the
process working directory and converted to an absolute path before opening. The
file is created if it does not exist, and the schema is initialized on first
open. The process needs read and write access to the database file and its
directory for SQLite lock and journal files.

### Bind address

- Flag: `-addr host:port`
- Default: `127.0.0.1:8098`
- Applies to: `serve`

The default binds to loopback only. For public traffic, keep this address behind
a reverse proxy, or set an explicit address such as `0.0.0.0:8098` and restrict
access at the network layer. When browser administration is used through a
reverse proxy, set the browser origin as described in the
[editorial API guide](editorial-api.md). The startup log reports the actual
listen address.

### Draft options

- Flag: `-slug value` (required)
- Flag: `-title value` (required)
- Flag: `-file path` (required)

The slug must be 1 to 120 characters of lowercase ASCII letters, digits and
single hyphens between words. The title must be 1 to 200 UTF-8 characters. The
file must contain non-blank UTF-8 text of at most 1 MiB.

### Publish options

- Flag: `-slug value` (required)

Publishing sets the article publication time and makes the article visible on
the public site.

## Examples with a test database

These examples use a temporary directory and a separate `cms-test.db` file so
they never touch production data.

```sh
test_dir=$(mktemp -d)
test_db="$test_dir/cms-test.db"
printf 'Hello from HNAM CMS.\n' > "$test_dir/article.txt"

go run ./cmd/cms -db "$test_db" draft \
  -slug hello -title 'Hello' -file "$test_dir/article.txt"
go run ./cmd/cms -db "$test_db" publish -slug hello
go run ./cmd/cms -db "$test_db" serve -addr 127.0.0.1:8098
```

Use this exact `cms-test.db` file as the source when backing up or restoring
a demo/test database (including any `cms-test.db-wal`, `cms-test.db-shm` or
`cms-test.db-journal` sidecars). Do not substitute the default `cms.db`:
that file was never written by these examples, so a restored copy taken from
it would be empty and previously published articles would return 404.

## Process and service expectations

- The process runs in the foreground and writes logs to standard error.
- It opens and migrates the SQLite database before running the selected
  subcommand. If the database cannot be opened or migrated, the process logs
  the error and exits with a non-zero status.
- `serve` runs until it receives SIGINT or SIGTERM. It then stops accepting
  connections and attempts a graceful shutdown. Set `-shutdown-timeout`
  to limit how long active requests can finish (default `5s`).
- The HTTP timeouts are `-read-header-timeout` (default `5s`),
  `-write-timeout` (default `15s`) and `-idle-timeout` (default `1m`).
  All four flags take positive Go durations, for example
  `cms serve -write-timeout 30s -shutdown-timeout 10s`. Invalid values
  stop startup before the database opens or the server binds a port.
- SQLite waits up to 5 seconds for a database lock. Avoid running several
  processes that write to the same database file at the same time.
- The executable does not daemonize, write a pid file, read a configuration
  file or read environment variables for these settings. A service manager
  must supervise the process and pass the command line flags directly.
- Pass an absolute `-db` path in a service definition, or set the working
  directory explicitly, so the database location does not depend on where the
  service manager starts the process.
