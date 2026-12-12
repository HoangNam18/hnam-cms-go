# Contributing

See [acceptance checks](tests/README.md) for CLI, HTTP and cross-runtime SQLite tests.

Report bugs or propose features through GitHub Issues. In a pull request, describe the change, the behavior you checked, and how to reproduce it.

Run these commands from the repository root with Go 1.26 or later.

```sh
go test -mod=readonly ./...
go vet -mod=readonly ./...
```
