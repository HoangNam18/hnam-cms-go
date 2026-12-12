# CMS command-line reference

Run `go build -o cms ./cmd/cms` from the repository root. The examples
below use the resulting executable rather than `go run`, so the shell
reports the exit status of `cms` itself.

```text
cms [-db path] {serve | draft | publish} [options]
```

Put the root flag `-db` **before** the subcommand and the subcommand flags
**after** it. `-db` defaults to `cms.db` relative to the current working
directory. A command and its options take no positional arguments.

| Command | Options | Output on success |
| --- | --- | --- |
| `draft` | `-slug`, `-title`, and `-file` (a UTF-8 text file) | Prints a draft confirmation to stdout: `Đã lưu bản nháp <slug>`. |
| `publish` | `-slug` for an existing draft | Prints the published path to stdout: `Bài viết đã xuất bản tại /articles/<slug>`. |
| `serve` | `-addr`, default `127.0.0.1:8098` | Logs the listening URL to stderr and runs until stopped. |

## Try it with a temporary database

```sh
./cms -help
./cms draft -help

demo_dir=$(mktemp -d)
printf 'Hello from HNAM CMS.\n' > "$demo_dir/article.txt"
./cms -db "$demo_dir/cms.db" draft \
  -slug hello -title 'Hello' -file "$demo_dir/article.txt"
./cms -db "$demo_dir/cms.db" publish -slug hello
./cms -db "$demo_dir/cms.db" serve -addr 127.0.0.1:8098
```

While the server is running, open
[the test article](http://127.0.0.1:8098/articles/hello). Press Ctrl+C to
shut the server down. Keep the binary's working directory consistent, or
use an absolute database path to avoid opening a different database.

## Exit status

- `0`: successful command, help (`-h` or `-help`), or no subcommand. The
  last case prints root usage. A server that shuts down successfully also
  exits with status 0.
- `1`: unknown command, unrecognized flag, extra positional argument, or
  an operational error. Errors are printed to stderr. For example,
  `./cms publish -db demo.db -slug hello` exits with status 1 because
  `-db` is a root flag, not a `publish` flag.
