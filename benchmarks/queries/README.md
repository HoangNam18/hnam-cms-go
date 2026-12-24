# SQLite query comparison

This standalone Go module compares Goqu 9.19.0 with fixed SQL on database/sql and modernc.org/sqlite. It adds no dependency to the server. Go 1.26 and Python 3 with SQLite 3.35+ are required.

From the repository root on Linux, run

```sh
out=$(mktemp -d)
go build -mod=readonly -o "$out/cms" ./cmd/cms
cd benchmarks/queries
go build -mod=readonly -o "$out/queries" .
for rows in 10000 100000 1000000; do
  python3 run.py "$out/queries" --cms "$out/cms" \
    --rows "$rows" --samples 30 > "$out/$rows.csv" 2> "$out/$rows.log" || exit 1
done
```

Omit `--cms` for an idle database. For a quick parity check use `--rows 200 --samples 2`. Each run uses a new temporary WAL database. With `--cms`, the worker publishes one scheduled revision before measurement and keeps polling. A separate process edits an unpublished draft every 100 ms plus command time. The draft matches neither measured term. The log records successful saves. Keep machine, storage and workload fixed across runs.

## What is measured

- **list** reads the public listing SQL from store.go and drains all published rows in timestamp and slug order.
- **admin** reads the current list.sql. Only the matching subquery is built dynamically. The existing CTEs, total count, page size and ordering remain intact. The state filter is empty and offset is zero.
- **public** uses a snapshot of the proposed [public search SQL](https://github.com/HoangNam18/hnam-cms-go/blob/d6a3be935207bc5b1520a4aab9232551f36dfe32/internal/content/search.sql) from #197. It searches titles and bodies with a 50-row limit. This is an experimental workload.

Both variants use bound parameters. The runner checks ordered values before timing, including missing terms and a literal containing quotes and wildcard characters. SQL and bindings go to stderr. The generated predicates retain SQLite's `instr` semantics. Another backend would still need its own text matching policy.

The CSV reports nearest-rank p95 in nanoseconds. Construction measures 1,000 builds including parameter preparation. Allocations per build use testing.AllocsPerRun. Read timing starts from prebuilt SQL, prepares and binds it for each iteration, then drains the cursor. Order alternates between variants. Decoding into application models and HTTP rendering are excluded. Compare within one language. Driver and allocator instrumentation differ between languages. Timing is diagnostic and has no CI threshold.
