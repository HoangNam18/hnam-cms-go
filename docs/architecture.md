# HNAM CMS Go architecture

| Package or directory | Responsibility |
|---|---|
| [`cmd/cms`](../cmd/cms) | Parses CLI arguments, assembles the HTTP server, and starts the SQLite worker on demand. |
| [`internal/content`](../internal/content) | Owns SQLite access, schema upgrades, accounts, sessions, revision history, publication and scheduling. |
| [`internal/admin`](../internal/admin) | Serves the embedded administration app and implements session, role and request-origin enforcement at the HTTP boundary. |
| [`internal/site`](../internal/site) | Renders public HTML and the shared article template used for private previews. |
| [`adminui`](../adminui) | Contains the React and Tiptap editorial client. Its built assets are bundled into the binary. |

## HTTP request lifecycle

- **Public reads.** The router loads the published revision from SQLite and renders HTML on the server. The public index and detail pages use the current published revision pointer. Saving a new draft changes the draft pointer and leaves the public revision in place.
- **Editorial reads and writes.** The embedded React app calls the editorial API. The backend resolves the session and checks the origin for mutations. Editors can create and revise drafts. Publishers and administrators can publish, withdraw, and schedule. Editing and publication use the article lock version to reject stale requests. Publication changes the published revision pointer and records the event in one transaction. Revision previews require an editorial session and use a private, uncached response.
- **Scheduled publication.** The HTTP API records the selected revision, article lock version, actor, and due time in SQLite. The separate `worker` command leases due jobs and rechecks the actor and revision before changing public state. Publication and the job's successful completion are committed together. Operators can inspect the queue with `worker --status`.

## SQLite schema history

The schema version is stored in `PRAGMA user_version`. A writable open initializes a new database and runs any required migrations in an immediate transaction. A database already at v6 skips migration. Unknown schema versions are rejected.

| Version | Migration | Changes |
|---|---|---|
| 1 | [`schema.sql`](../internal/content/schema.sql) | Creates the initial articles table and publication index. |
| 2 | [`revisions.sql`](../internal/content/revisions.sql) | Separates articles from revisions, backfills legacy rows, and creates publication events. |
| 3 | [`auth.sql`](../internal/content/auth.sql) | Adds user accounts, sessions, and actor attribution to publication events. |
| 4 | [`editorial.sql`](../internal/content/editorial.sql) | Adds revision author attribution and structured content blocks. |
| 5 | [`withdrawals.sql`](../internal/content/withdrawals.sql) | Records article withdrawals with the affected revision and actor. |
| 6 | [`schedules.sql`](../internal/content/schedules.sql) | Adds the durable publication-job table and its active-job and due-job indexes. |

## Go and Rust database compatibility

Both implementations use the same core tables and version numbers through v6. To switch runtimes, stop the server and worker, take a consistent SQLite backup, and test the destination binary on a copy. Keep both runtimes at the same schema version before handing the file back. Use the commands in [the acceptance guide](../tests/README.md) to verify both direction changes, including the C14 worker. A new migration should reserve the same version in both projects and cover upgrades from the previous schema before it is released.

See [the editorial API guide](editorial-api.md) for routes and the permissions required for each operation.
