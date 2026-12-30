# Local development and testing

Run the commands from the repository root unless a command explicitly changes
directories. Use Go 1.26 or later (see [go.mod](../go.mod)). The Go build uses
the checked-in admin bundle, so it needs neither Node.js nor a browser.

## Check the Go backend

Run the same checks as [Go CI](../.github/workflows/go.yml):

```sh
go test -mod=readonly ./...
go vet -mod=readonly ./...
```

The [acceptance checks](../tests/README.md) also exercise the CLI and HTTP
server with disposable SQLite databases. They require Python 3.8 or later.

## Rebuild and check the embedded admin bundle

Install Node.js 22.12 or later with npm (the editorial workflow uses Node 24).
From the repository root:

```sh
(cd adminui && npm ci && npm run build)
git diff --exit-code --stat -- adminui/dist
test -z "$(git ls-files --others --exclude-standard -- adminui/dist)"
```

The last two commands mirror the
[editorial CI check](../.github/workflows/editorial.yml): one catches changes
to tracked assets, the other catches new, non-ignored assets. They should both
pass on a fresh checkout. If you changed the UI intentionally, review and
include the generated changes in your PR, along with any corresponding
Go/Rust UI updates described in the [contribution rules](../CONTRIBUTING.md).
Once your changes are committed, rerun the checks to confirm that the committed
files reproduce locally.

The Go binary embeds the bundle **at build time**. Rebuild the executable after
rebuilding the bundle, even if you already have a local executable.

## Run Playwright against the Go binary

After the npm install and UI build above, stay at the repository root and run:

```sh
go build -mod=readonly -o cms ./cmd/cms
(cd adminui && npx playwright install --only-shell chromium)
(cd adminui && CMS_BIN=../cms npm test)
```

On Linux, if Chromium reports missing system libraries, install its
dependencies as in CI with
`(cd adminui && npx playwright install --with-deps --only-shell chromium)`.
That may require administrator privileges. `CMS_BIN` is resolved from
`adminui/` when running these tests; use an absolute path if you build
elsewhere. The tests launch the compiled Go server on loopback with temporary
databases, so you don't need to start a server or create an account manually.

## Open a pull request

Use a descriptive title and fill in both **Summary** and **Testing** in the
[PR template](../.github/pull_request_template.md). In **Summary**, explain
what changed and why, and link the issue if there is one. In **Testing**,
record the actual commands and results, or say why a check did not apply.
Empty headings and the template's HTML comments are not counted by the
[metadata check](../.github/scripts/check-pr-metadata.py).
