# Acceptance checks

Use Python 3.8 or later. Build the executable and run the shared suite from the repository root.

```sh
acceptance_dir=$(mktemp -d)
go build -mod=readonly -o "$acceptance_dir/hnam-cms-go" ./cmd/cms
python3 tests/acceptance.py --go "$acceptance_dir/hnam-cms-go" --work-dir "$acceptance_dir"
```

To test both implementations, build the executable from [HNAM CMS for Rust](https://github.com/HoangNam18/hnam-cms-rust) and also pass `--rust /path/to/hnam-cms-rust`. The suite starts each server on an available loopback port, runs the same CLI and HTTP checks, and opens and updates copies of SQLite databases in both directions when the binaries use the same schema version. Databases and server logs are temporary.

Keep `tests/acceptance.py` identical in both repositories. Put implementation-specific assertions into the respective Go or Rust test suite.

For scheduled publication, run `python3 tests/scheduled_publication.py --producer
/path/to/cms --consumer /path/to/cms --work-dir /path/to/scratch` (as one command).
Use the same binary for a local smoke test. Then use Go as producer and Rust as
consumer, and repeat with the binaries reversed to check the shared SQLite job
contract.
