# Local development and testing

Run these commands from a clean checkout on Linux. Install Git and Node.js
24 with npm. CI uses Node.js 24, and the browser tests use its built-in
SQLite module to inspect disposable fixtures.

Install the Go version declared in [go.mod](../go.mod).
Use `go version` to check the toolchain on your PATH.

## Run backend checks

```sh
go vet -mod=readonly ./...
go test -mod=readonly ./...
```

## Rebuild and verify the embedded editor

```sh
(cd adminui && npm ci && npm run build)
git diff --exit-code -- adminui/dist
test -z "$(git ls-files --others --exclude-standard -- adminui/dist)"
```

A fresh checkout should rebuild the same committed files. If your change
affects these assets, inspect and commit the intentional diff. Package
installation uses the committed npm lockfile. Rebuild the server after
rebuilding the editor so the executable embeds the refreshed files.

## Build the CMS

```sh
go build -mod=readonly -o cms ./cmd/cms
./cms -h
```

## Run the browser tests

```sh
cd adminui
./node_modules/.bin/playwright install --with-deps --only-shell chromium
CMS_BIN=../cms npm test
cd ..
```

Playwright starts temporary loopback servers with independent SQLite
fixtures and test users. It uses the compiled CMS binary at `CMS_BIN`.
The browser installation step may ask for sudo when installing system
packages. If the libraries are already installed, omit `--with-deps`.

## Open a pull request

Use the repository pull request template. In `Summary`, explain the change
and its scope. In `Testing`, list the commands or checks you ran and their
results. Link the related issue and include any limitations a reviewer
needs to know. CI also verifies that the committed editor assets match
the rebuilt output.
