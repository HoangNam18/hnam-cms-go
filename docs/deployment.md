# Deployment settings reference

The CMS is a single executable that runs in the foreground and stores all
content in one SQLite database. Use Go 1.26 or later to build and run it.

```sh
cms [-db path] {serve | draft | publish | db} [options]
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
open, except for the read-only database commands below. The process needs read and write access to the database file and its
directory for SQLite lock and journal files.

### Database commands

Both commands open an existing source file read-only, without applying migrations.

- `cms -db cms.db db status` shows the current and expected schema versions,
  pending migrations, journal mode, and article and revision counts. Add
  `-json` for machine-readable output. Version 1 predates the revisions table.
- `cms -db cms.db db backup -out copy.db` uses SQLite `VACUUM INTO` to take
  a consistent snapshot, then checks the copy with `PRAGMA integrity_check`.
  The output path must not exist. Protect backups like the source database
  because they contain the same user and session data.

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
  connections and attempts a graceful shutdown with a 5 second timeout.
- HTTP header read timeout is 5 seconds, write timeout is 15 seconds and idle
  timeout is 60 seconds. These values are fixed and have no command line flags.
- SQLite waits up to 5 seconds for a database lock. Avoid running several
  processes that write to the same database file at the same time.
- The executable does not daemonize, write a pid file, read a configuration
  file or read environment variables for these settings. A service manager
  must supervise the process and pass the command line flags directly.
- Pass an absolute `-db` path in a service definition, or set the working
  directory explicitly, so the database location does not depend on where the
  service manager starts the process.

## Run behind an HTTPS reverse proxy

This example runs the CMS on `127.0.0.1:8098` and exposes it at
`https://cms.example.org`. Replace the example hostname everywhere, including
the `-origin` value. The origin is the browser-facing scheme and host, with a
port if needed and no path. The CMS uses it for editorial origin validation
and HTTPS session cookies. Bind only to loopback when the proxy is on the
same machine.

### systemd service

Install the executable as `/usr/local/bin/hnam-cms`, owned by root and
executable, then install this unit as `/etc/systemd/system/hnam-cms.service`.

```ini
[Unit]
Description=HNAM CMS
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/hnam-cms -db /var/lib/hnam-cms/cms.db serve -addr 127.0.0.1:8098 -origin https://cms.example.org
DynamicUser=yes
StateDirectory=hnam-cms
StateDirectoryMode=0700
UMask=0077
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
NoNewPrivileges=yes
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

`StateDirectory` gives the service a writable directory for SQLite and its
journal or WAL files while the rest of the filesystem is protected. Leave
the database and its sidecars accessible only to the service identity.
Run maintenance or a scheduled-publication worker with the same filesystem
access model. Avoid changing ownership while the service is writing.

```sh
sudo systemd-analyze verify /etc/systemd/system/hnam-cms.service
sudo systemctl daemon-reload
sudo systemctl enable --now hnam-cms.service
```

### Nginx

Place these server blocks in the HTTP configuration. Provide real certificate
and key paths for the hostname. The port 80 block redirects HTTP to HTTPS.

```nginx
server {
    listen 80;
    server_name cms.example.org;
    return 308 https://cms.example.org$request_uri;
}

server {
    listen 443 ssl;
    server_name cms.example.org;
    ssl_certificate     /etc/ssl/cms.example.org/fullchain.pem;
    ssl_certificate_key /etc/ssl/cms.example.org/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8098;
        proxy_set_header Host cms.example.org;
        proxy_set_header X-Forwarded-Proto https;
    }
}
```

Run `sudo nginx -t` before reloading. Keep the editor and API on the same
public origin and leave the proxy cache disabled for those paths.

### Caddy

With DNS pointing to the proxy and ports 80 and 443 available, Caddy can
provision the site certificate. Place the following in the Caddyfile.

```caddyfile
cms.example.org {
    reverse_proxy 127.0.0.1:8098
}
```

Run `caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile` before
reloading. Choose one TLS proxy for the hostname.

After enabling the proxy, request `https://cms.example.org/` and test editor
login from `https://cms.example.org/admin/`. Verify that the CMS listener is
reachable on loopback only and review service logs with
`journalctl -u hnam-cms.service` if startup fails.

See [systemd service sandboxing](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html),
[Nginx proxy directives](https://nginx.org/en/docs/http/ngx_http_proxy_module.html),
and [Caddy reverse proxy](https://caddyserver.com/docs/caddyfile/directives/reverse_proxy).
