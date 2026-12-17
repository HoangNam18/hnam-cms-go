# CMS command-line reference

Run `go build -mod=readonly -o cms ./cmd/cms` from the repository root. The
examples use the resulting executable so the shell reports its exit status
directly.

```text
cms [-db path] {serve | draft | edit | revisions | publish | user} [options]
cms [-db path] user {create | disable} [options]
```

Put `-db` before the command, and command flags after the command (or after
the action for `user`). The default database is `cms.db` in the current
working directory. Commands do not accept extra positional arguments.

| Command | Options | Output on success |
| --- | --- | --- |
| `draft` | `-slug`, `-title`, `-file` (UTF-8 content) | `Saved draft <slug>` on stdout |
| `edit` | `-slug`, `-title`, `-file`, `-version` (positive current lock version) | No output; saves a new draft without changing the published revision |
| `revisions` | `-slug` | JSON on stdout, including the lock version, draft and published revision IDs, and revision history |
| `publish` | `-slug`; optionally both `-revision` and `-version` (positive integers) | `Published article at /articles/<slug>` on stdout |
| `serve` | `-addr` (default `127.0.0.1:8098`), `-origin` (administration browser origin, optional) | Listening URL on stderr; stays in the foreground until stopped |
| `user create` | `-username`, `-role` (`editor`, `publisher`, or `administrator`); reads the password from non-terminal stdin | No output |
| `user disable` | `-username` | No output |

Without explicit revision and version flags, `publish` publishes the current
draft. When reviewing an exact revision, take both values from `revisions`;
an out-of-date version is rejected. See the [editorial API guide](editorial-api.md)
for account setup, password input and the browser origin.
See the [deployment settings reference](deployment.md) for service setup.

## Try it with a temporary database

```sh
./cms -help
./cms draft -help
./cms user -h

demo_dir=$(mktemp -d)
printf 'Hello from HNAM CMS.\n' > "$demo_dir/article.txt"
./cms -db "$demo_dir/cms.db" draft \
  -slug hello -title 'Hello' -file "$demo_dir/article.txt"
./cms -db "$demo_dir/cms.db" revisions -slug hello
./cms -db "$demo_dir/cms.db" publish -slug hello
./cms -db "$demo_dir/cms.db" serve -addr 127.0.0.1:8098
```

While the server is running, open [the test article](http://127.0.0.1:8098/articles/hello).
Press Ctrl+C to stop the server. Keep the working directory consistent, or
use an absolute database path to avoid opening a different database.

## Exit status

- `0`: success, help, no command, or a graceful server shutdown after SIGINT
  or SIGTERM. Use `./cms -h`, `./cms <command> -h` for commands other than
  `user`, `./cms user -h`, or `./cms user <action> -h`.
- `1`: an unknown command or action, wrong flag, extra positional argument,
  invalid input, or operational error. Errors are reported on stderr.
  For example, `./cms publish -db demo.db -slug hello` exits with status 1
  because `-db` is a root flag, not a `publish` flag.
