# Contributing

Follow the [local development guide](docs/contributing-guide.md) to build the CMS, verify the embedded assets, and run the browser suite.

Use English for source comments, developer documentation, CLI output, logs, and errors intended for developers or operators. Keep interface translations and multilingual test data where they are needed.

See [acceptance checks](tests/README.md) for CLI, HTTP and cross-runtime SQLite tests.

Report bugs or propose features through GitHub Issues. In a pull request, describe the change, the behavior you checked, and how to reproduce it.

Run these commands from the repository root with Go 1.26 or later.

```sh
go test -mod=readonly ./...
go vet -mod=readonly ./...
```

## Admin interface

The React, TypeScript and Tiptap sources are in `adminui/src`. The Go and Rust repositories ship the same UI source, lockfile, browser tests and compiled assets. Keep those files in sync when changing the interface. The compiled files are checked in so building the server alone does not require Node.js. Bundle notices are available at `/admin/licenses.txt`.

Use Node.js 22.12 or newer for frontend work. From the repository root, run the following commands. Rebuild the executable after changing the assets.

```sh
(cd adminui && npm ci && npm run build)
go build -mod=readonly -o cms ./cmd/cms
cd adminui
npx playwright install chromium --only-shell
CMS_BIN=../cms npm test
```

The tests start temporary servers on loopback, create disposable users and databases, and check the Editor, Publisher, Administrator and guest views in independent Chromium contexts. Set `CMS_BIN` to your build path if it differs from the example.
